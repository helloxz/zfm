package zfmui

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/internal/fsops"
)

// Markdown 预览图片加载器：把 markdown.Options.LoadImage 的一次性回调做成
// 「阻塞到拿到图/失败」的语义，并补齐本地路径解析、网络下载、磁盘缓存与
// 像素/内存预算。
//
// 设计约束（见 mygo v0.11.1 的 markdown 包）：
//   - LoadImage 每个 URL 只回调一次，返回 nil 就永远显示 alt 文本，不能像
//     ui/netimage 那样先返回 nil 等后台重绘；
//   - 整篇文档的图片会在首次构建时全部触发加载，没有视口懒加载，因此必须有
//     全局预算，避免长文档一次解码上百张图；
//   - 位图没有显式 Free，关闭预览时靠丢弃引用让 GC 与渲染器回收纹理。
const (
	// mdPreviewMaxSide 限制单张图片保留的最大边像素。预览正文宽 860 DIP，
	// 1600px 在 2x Retina 下约 0.93x，肉眼仅有轻微差异，却能省下约 39% 的解码内存。
	mdPreviewMaxSide = 1600
	// mdPreviewFallbackSide 在预算紧张时降级使用，避免一张图把整篇预算吃光。
	mdPreviewFallbackSide = 1024
	// mdPreviewImageBudget 是单次预览解码的全部光栅像素上限（64 MiB）。
	mdPreviewImageBudget int64 = 64 << 20
	// mdPreviewMaxRasters 限制单次预览的光栅图张数；SVG 不占像素预算，不计入。
	mdPreviewMaxRasters = 16
	// mdPreviewMaxSVGBytes 限制单个 SVG 的体积，避免解析巨型矢量图。
	mdPreviewMaxSVGBytes int64 = 1 << 20
	// mdPreviewCacheLimit 是磁盘缓存总量上限，超出后按最后修改时间淘汰。
	mdPreviewCacheLimit int64 = 128 << 20
	// mdPreviewCacheTTL 是源站未声明缓存时间时的默认新鲜期。
	mdPreviewCacheTTL = 7 * 24 * time.Hour
	// mdPreviewMaxFresh 把源站声明的 max-age 收敛到上限，避免磁盘缓存永久不校验。
	mdPreviewMaxFresh = 30 * 24 * time.Hour
	// mdPreviewHTTPTimeout 限制单张网络图片的下载时间。
	mdPreviewHTTPTimeout = 15 * time.Second
	// mdPreviewDownloadSlots 限制同时下载的网络图片数量。
	mdPreviewDownloadSlots = 4
	// mdPreviewDecodeSlots 限制同时执行光栅原图解码的并发数（与缩略图慢通道一致为 1）：
	// ui.DecodeBitmapScaled 会先整图解压再缩小，串行解码可避免多张高分辨率本地图或缓存命中图
	// 同时驻留 Go 堆导致瞬时峰值内存飙升，且每张解完即触发重绘逐张呈现。
	mdPreviewDecodeSlots = 1
	// mdPreviewUserAgent 标识请求来源，便于图床统计与限流。
	mdPreviewUserAgent = "zfm-markdown-preview/1.0"
)

// mdPreviewMaxBytes 限制 Markdown 预览单张图片（本地/网络/data URI）的原始字节上限。
// 压缩率极高的图片仍由 fsops 的尺寸与像素守卫兜底，这里只拦体积本身。
const mdPreviewMaxBytes int64 = 10 << 20

var (
	errMDImageTooLarge      = errors.New("markdown image: too large")
	errMDImageTooManyPixels = errors.New("markdown image: too many pixels")
	errMDImageBudget        = errors.New("markdown image: preview budget reached")
	errMDImageUnsupported   = errors.New("markdown image: unsupported format or address")
)

// mdHTTPClient 供所有预览会话复用连接；超时由每次请求的 context 控制。
var mdHTTPClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          8,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: mdPreviewHTTPTimeout,
	},
}

// mdImageMeta 记录源站的缓存协商信息，写入磁盘缓存旁的 .json 文件。
type mdImageMeta struct {
	ETag         string    `json:"etag,omitempty"`
	LastModified string    `json:"lastModified,omitempty"`
	FreshUntil   time.Time `json:"freshUntil"`
}

// mdImageLoader 是一个 Markdown 预览会话独占的图片加载器。
// 关闭预览时调用 Close 取消在途请求并丢弃全部引用，资源随 GC/渲染器回收。
type mdImageLoader struct {
	ctx      context.Context
	cancel   context.CancelFunc
	baseDir   string // Markdown 文件所在目录，相对图片路径基于它解析
	cacheDir  string // 网络图片磁盘缓存目录；为空则不落盘
	sem       chan struct{}
	decodeSem chan struct{}

	mu      sync.Mutex
	closed  bool
	pending int
	idle    chan struct{}
	total   int64 // 已预留的光栅像素字节数
	rasters int   // 已加载的光栅图张数
}

// newMDImageLoader 创建会话级加载器；cacheDir 为空时只做内存加载与下载，
// baseDir 用于解析文档内的相对图片路径。
func newMDImageLoader(parent context.Context, baseDir, cacheDir string) *mdImageLoader {
	ctx, cancel := context.WithCancel(parent)
	l := &mdImageLoader{
		ctx:       ctx,
		cancel:    cancel,
		baseDir:   baseDir,
		cacheDir:  cacheDir,
		sem:       make(chan struct{}, mdPreviewDownloadSlots),
		decodeSem: make(chan struct{}, mdPreviewDecodeSlots),
	}
	l.startCachePrune()
	return l
}

// Load 实现 markdown.Options.LoadImage：阻塞直到图片可用或失败。
func (l *mdImageLoader) Load(raw string) (ui.ImageSource, error) {
	if l == nil {
		return nil, errMDImageUnsupported
	}
	l.begin()
	defer l.end()

	if err := l.ctx.Err(); err != nil {
		return nil, err
	}
	data, err := l.readBytes(raw)
	if err != nil {
		return nil, err
	}
	if err := l.ctx.Err(); err != nil {
		return nil, err
	}
	return l.decodeAny(data)
}

// Close 取消在途下载并释放会话引用；不会阻塞 UI 线程等待 goroutine 结束。
func (l *mdImageLoader) Close() {
	if l == nil {
		return
	}
	l.cancel()
	l.mu.Lock()
	l.closed = true
	l.mu.Unlock()
}

// WaitIdle 等待当前所有加载完成，仅供无头测试做确定性断言。
func (l *mdImageLoader) WaitIdle() {
	for {
		l.mu.Lock()
		if l.pending == 0 {
			l.mu.Unlock()
			return
		}
		ch := l.idle
		if ch == nil {
			ch = make(chan struct{})
			l.idle = ch
		}
		l.mu.Unlock()
		<-ch
	}
}

func (l *mdImageLoader) begin() {
	l.mu.Lock()
	l.pending++
	l.mu.Unlock()
}

func (l *mdImageLoader) end() {
	l.mu.Lock()
	l.pending--
	if l.pending == 0 && l.idle != nil {
		close(l.idle)
		l.idle = nil
	}
	l.mu.Unlock()
}

// decodeAny 先按光栅图解码，失败后再按 SVG 解析，避免把普通图片误判成矢量图。
func (l *mdImageLoader) decodeAny(data []byte) (ui.ImageSource, error) {
	if len(data) == 0 {
		return nil, errMDImageUnsupported
	}
	cfg, _, cfgErr := image.DecodeConfig(bytes.NewReader(data))
	if cfgErr == nil {
		return l.decodeRaster(data, cfg)
	}
	if looksLikeSVG(data) {
		if int64(len(data)) > mdPreviewMaxSVGBytes {
			return nil, errMDImageTooLarge
		}
		return ui.ParseSVG(data)
	}
	return nil, cfgErr
}

// decodeRaster 在解码前先读取头部尺寸并做像素/预算守卫，防止内存炸弹。
// 注意 ui.DecodeBitmapScaled 会先整图解码再缩小，所以头部预检不能省。
func (l *mdImageLoader) decodeRaster(data []byte, cfg image.Config) (ui.ImageSource, error) {
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, errMDImageUnsupported
	}
	if cfg.Width > fsops.MaxPreviewImageDimension ||
		cfg.Height > fsops.MaxPreviewImageDimension ||
		int64(cfg.Width)*int64(cfg.Height) > fsops.MaxPreviewImagePixels {
		return nil, errMDImageTooManyPixels
	}

	side := mdPreviewMaxSide
	bytesNeeded := mdScaledBytes(cfg.Width, cfg.Height, side)
	if !l.reserve(bytesNeeded) {
		// 预算接近上限时降级到 1024px 再试，比直接显示 alt 文本更友好。
		side = mdPreviewFallbackSide
		bytesNeeded = mdScaledBytes(cfg.Width, cfg.Height, side)
		if !l.reserve(bytesNeeded) {
			return nil, errMDImageBudget
		}
	}

	if err := l.acquireDecode(); err != nil {
		l.unreserve(bytesNeeded)
		return nil, err
	}
	defer l.releaseDecode()

	bmp, err := ui.DecodeBitmapScaled(data, side)
	if err != nil {
		l.unreserve(bytesNeeded)
		return nil, err
	}
	return bmp, nil
}

// reserve 预留解码预算；关闭后不再允许新图片进入会话。
func (l *mdImageLoader) reserve(n int64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.rasters >= mdPreviewMaxRasters || l.total+n > mdPreviewImageBudget {
		return false
	}
	l.total += n
	l.rasters++
	return true
}

func (l *mdImageLoader) unreserve(n int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.total -= n
	if l.rasters > 0 {
		l.rasters--
	}
}

// mdScaledBytes 估算缩放后的像素内存，与 ui.DecodeBitmapScaled 的等比规则保持一致。
func mdScaledBytes(w, h, side int) int64 {
	dw, dh := w, h
	if side > 0 && (w > side || h > side) {
		if w >= h {
			dw = side
			dh = max(h*side/w, 1)
		} else {
			dh = side
			dw = max(w*side/h, 1)
		}
	}
	return int64(dw) * int64(dh) * 4
}

// readBytes 把各种图片地址统一读成字节：data URI、http(s)、file: 与本地相对路径。
func (l *mdImageLoader) readBytes(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errMDImageUnsupported
	}
	low := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(low, "data:"):
		return decodeMDDataURI(raw)
	case strings.HasPrefix(low, "http://"), strings.HasPrefix(low, "https://"):
		return l.loadRemote(raw)
	case strings.HasPrefix(low, "file:"):
		p, err := mdLocalPath(l.baseDir, raw[len("file:"):])
		if err != nil {
			return nil, err
		}
		return l.readLocalPath(p)
	case strings.Contains(raw, "://"):
		return nil, errMDImageUnsupported
	default:
		p, err := mdLocalPath(l.baseDir, raw)
		if err != nil {
			return nil, err
		}
		return l.readLocalPath(p)
	}
}

// readLocalPath 按扩展名白名单与体积上限读取本地图片。
func (l *mdImageLoader) readLocalPath(path string) ([]byte, error) {
	ext := strings.ToLower(filepath.Ext(path))
	svg := ext == ".svg"
	if !svg && !fsops.SupportsBuiltInImageExt(ext) {
		return nil, errMDImageUnsupported
	}
	limit := int64(mdPreviewMaxBytes)
	if svg {
		limit = mdPreviewMaxSVGBytes
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, errMDImageUnsupported
	}
	if info.Size() > limit {
		return nil, errMDImageTooLarge
	}
	// LimitReader 再兜一次，防止读取期间文件被替换成超大文件。
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errMDImageTooLarge
	}
	return data, nil
}

// mdLocalPath 把 Markdown 里的图片地址转换成绝对文件路径：
// 去掉查询串/锚点、解码 %20 等转义、兼容 Windows 盘符与 file:// 前缀。
func mdLocalPath(baseDir, raw string) (string, error) {
	rest := raw
	if i := strings.IndexAny(rest, "?#"); i >= 0 {
		rest = rest[:i]
	}
	if i := strings.Index(rest, "///"); i == 0 {
		rest = rest[2:] // file:///abs → /abs
	} else if strings.HasPrefix(rest, "//") {
		rest = strings.TrimPrefix(rest, "//")
	}
	if unescaped, err := url.PathUnescape(rest); err == nil {
		rest = unescaped
	}
	if rest == "" {
		return "", errMDImageUnsupported
	}
	p := filepath.FromSlash(rest)
	// Windows 下 file:///C:/a.png 会留下前导分隔符，需要去掉才能识别为绝对路径。
	if runtime.GOOS == "windows" && len(p) > 2 && p[0] == '\\' && p[2] == ':' {
		p = p[1:]
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(baseDir, p)
	}
	return filepath.Clean(p), nil
}

// decodeMDDataURI 解码 data:image/...;base64,... 形式的内嵌图片。
func decodeMDDataURI(raw string) ([]byte, error) {
	rest := raw[len("data:"):]
	comma := strings.IndexByte(rest, ',')
	if comma < 0 {
		return nil, errMDImageUnsupported
	}
	header := strings.ToLower(rest[:comma])
	payload := strings.TrimSpace(rest[comma+1:])
	if !strings.Contains(header, ";base64") {
		return nil, errMDImageUnsupported
	}
	if int64(len(payload)) > mdPreviewMaxBytes*4/3+16 {
		return nil, errMDImageTooLarge
	}
	if data, err := base64.StdEncoding.DecodeString(payload); err == nil {
		return data, nil
	}
	if data, err := base64.RawStdEncoding.DecodeString(payload); err == nil {
		return data, nil
	}
	return nil, errMDImageUnsupported
}

func looksLikeSVG(data []byte) bool {
	head := data
	if len(head) > 4096 {
		head = head[:4096]
	}
	return bytes.Contains(bytes.ToLower(head), []byte("<svg"))
}

// loadRemote 走磁盘缓存：新鲜则直接读盘；过期做条件请求；源站故障时回退陈旧副本。
func (l *mdImageLoader) loadRemote(raw string) ([]byte, error) {
	body, meta, hasBody := l.readCache(raw)
	if hasBody && time.Now().Before(meta.FreshUntil) {
		return body, nil
	}
	if err := l.acquire(); err != nil {
		if hasBody {
			return body, nil
		}
		return nil, err
	}
	defer l.release()

	data, next, err := l.download(raw, meta)
	if err != nil {
		if hasBody {
			return body, nil
		}
		return nil, err
	}
	if data == nil {
		// 304 Not Modified：沿用磁盘正文，并顺延新鲜期。
		if !hasBody {
			return nil, errMDImageUnsupported
		}
		data = body
		next = meta
		next.FreshUntil = time.Now().Add(mdPreviewCacheTTL)
	}
	l.writeCache(raw, data, next)
	return data, nil
}

func (l *mdImageLoader) acquire() error {
	select {
	case l.sem <- struct{}{}:
		if err := l.ctx.Err(); err != nil {
			<-l.sem
			return err
		}
		return nil
	case <-l.ctx.Done():
		return l.ctx.Err()
	}
}

func (l *mdImageLoader) release() { <-l.sem }

func (l *mdImageLoader) acquireDecode() error {
	if l.decodeSem == nil {
		return l.ctx.Err()
	}
	select {
	case l.decodeSem <- struct{}{}:
		if err := l.ctx.Err(); err != nil {
			<-l.decodeSem
			return err
		}
		return nil
	case <-l.ctx.Done():
		return l.ctx.Err()
	}
}

func (l *mdImageLoader) releaseDecode() {
	if l.decodeSem != nil {
		<-l.decodeSem
	}
}

// download 下载一张网络图片；返回 (nil, meta, nil) 表示 304 未修改。
func (l *mdImageLoader) download(raw string, meta mdImageMeta) ([]byte, mdImageMeta, error) {
	ctx, cancel := context.WithTimeout(l.ctx, mdPreviewHTTPTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, meta, err
	}
	req.Header.Set("User-Agent", mdPreviewUserAgent)
	req.Header.Set("Accept", "image/*")
	if meta.ETag != "" {
		req.Header.Set("If-None-Match", meta.ETag)
	}
	if meta.LastModified != "" {
		req.Header.Set("If-Modified-Since", meta.LastModified)
	}

	resp, err := mdHTTPClient.Do(req)
	if err != nil {
		return nil, meta, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusNotModified:
		return nil, meta, nil
	case http.StatusOK:
	default:
		return nil, meta, fmt.Errorf("markdown image: %s: %s", raw, resp.Status)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, mdPreviewMaxBytes+1))
	if err != nil {
		return nil, meta, err
	}
	if int64(len(data)) > mdPreviewMaxBytes {
		return nil, meta, errMDImageTooLarge
	}
	if len(data) == 0 {
		return nil, meta, errMDImageUnsupported
	}
	next := mdImageMeta{
		ETag:         resp.Header.Get("ETag"),
		LastModified: resp.Header.Get("Last-Modified"),
		FreshUntil:   time.Now().Add(mdFreshness(resp.Header)),
	}
	return data, next, nil
}

// mdFreshness 解析 Cache-Control: max-age，缺失时回退默认新鲜期。
func mdFreshness(h http.Header) time.Duration {
	for _, part := range strings.Split(h.Get("Cache-Control"), ",") {
		part = strings.TrimSpace(part)
		value, ok := strings.CutPrefix(strings.ToLower(part), "max-age=")
		if !ok {
			continue
		}
		secs, err := strconv.Atoi(strings.Trim(value, `"`))
		if err != nil || secs <= 0 {
			continue
		}
		fresh := time.Duration(secs) * time.Second
		if fresh > mdPreviewMaxFresh {
			return mdPreviewMaxFresh
		}
		return fresh
	}
	return mdPreviewCacheTTL
}

func (l *mdImageLoader) cachePaths(raw string) (body, meta string) {
	if l.cacheDir == "" {
		return "", ""
	}
	sum := sha256.Sum256([]byte(raw))
	name := hex.EncodeToString(sum[:])
	return filepath.Join(l.cacheDir, name), filepath.Join(l.cacheDir, name+".json")
}

func (l *mdImageLoader) readCache(raw string) ([]byte, mdImageMeta, bool) {
	var meta mdImageMeta
	bodyPath, metaPath := l.cachePaths(raw)
	if bodyPath == "" {
		return nil, meta, false
	}
	body, err := os.ReadFile(bodyPath)
	if err != nil || len(body) == 0 {
		return nil, meta, false
	}
	if data, err := os.ReadFile(metaPath); err == nil {
		_ = json.Unmarshal(data, &meta)
	}
	return body, meta, true
}

func (l *mdImageLoader) writeCache(raw string, data []byte, meta mdImageMeta) {
	bodyPath, metaPath := l.cachePaths(raw)
	if bodyPath == "" {
		return
	}
	if err := os.MkdirAll(l.cacheDir, 0o755); err != nil {
		return
	}
	if !writeFileAtomic(bodyPath, data) {
		return
	}
	if encoded, err := json.Marshal(meta); err == nil {
		writeFileAtomic(metaPath, encoded)
	}
}

// writeFileAtomic 先写临时文件再重命名，避免半截缓存被下次预览读到。
func writeFileAtomic(path string, data []byte) bool {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".tmp-md-*")
	if err != nil {
		return false
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return false
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return false
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return false
	}
	return true
}

var mdCachePruneOnce sync.Once

// startCachePrune 在首次创建加载器时后台裁剪一次磁盘缓存，不在渲染帧做 I/O。
func (l *mdImageLoader) startCachePrune() {
	if l.cacheDir == "" {
		return
	}
	dir := l.cacheDir
	mdCachePruneOnce.Do(func() {
		go pruneMDImageCache(dir, mdPreviewCacheLimit)
	})
}

// pruneMDImageCache 按最后修改时间从旧到新淘汰，直到总量不超过 limit。
func pruneMDImageCache(dir string, limit int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type cachedFile struct {
		name string
		size int64
		mod  time.Time
	}
	items := make([]cachedFile, 0, len(entries))
	var total int64
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		// 写入中断留下的临时文件直接清掉，避免占住缓存配额。
		if strings.HasPrefix(entry.Name(), ".tmp-md-") {
			os.Remove(filepath.Join(dir, entry.Name()))
			continue
		}
		if strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		items = append(items, cachedFile{name: entry.Name(), size: info.Size(), mod: info.ModTime()})
		total += info.Size()
	}
	if total <= limit {
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.Before(items[j].mod) })
	for _, item := range items {
		if total <= limit {
			return
		}
		body := filepath.Join(dir, item.name)
		if err := os.Remove(body); err != nil {
			continue
		}
		os.Remove(body + ".json")
		total -= item.size
	}
}
