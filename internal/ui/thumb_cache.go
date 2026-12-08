package zfmui

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/internal/fsops"
	"zfm/internal/platform"
)

const (
	// 单文件体积硬上限（15 MB）与像素上限复用 fsops 统一守卫，避免缩略图与查看器标准漂移。
	maxThumbFileBytes = fsops.MaxPreviewImageBytes
	maxThumbDimension = fsops.MaxPreviewImageDimension
	maxThumbPixels    = fsops.MaxPreviewImagePixels

	// 缩略图最大边像素（176 px 对应网格 88×64 预览槽与查看器左侧缩略图条的 2x Retina 清晰度，单张常驻仅 ~80 KB）。
	thumbMaxSide    = 176
	maxCachedThumbs = 256

	// 双通道 worker 配比：
	// - 读磁盘缓存通道（~8 KB 小文件，极低内存）：2 并发，保证滚回顶部与二次打开目录毫秒级瞬出；
	// - 解原图生成通道（可能涉及千万像素解码）：严格 1 并发，杜绝多张大图同时驻留 Go 堆导致内存飙升。
	thumbDiskWorkers  = 2
	thumbGenWorkers   = 1
	thumbDiskQueueCap = 96
	thumbGenQueueCap  = 64

	// 渲染帧宽限窗口：任务连续超过该帧数未被当前视口再次请求，说明已滚出屏幕，后台直接放弃解码。
	thumbFrameStaleGap uint64 = 2

	// 磁盘缩略图缓存配额与自动裁剪参数（无需手动清理按钮，超限后按最后访问时间后台静默淘汰）。
	thumbDiskCacheVersion        = "v1"
	thumbJPEGQuality             = 82
	thumbDiskCacheLimit    int64 = 512 << 20 // 512 MiB（约可容纳 5 万～8 万张 JPEG 或 1.5 万～2 万张透明 PNG 缩略图）
	thumbDiskPruneTarget   int64 = 410 << 20 // 触发裁剪后压至约 80%，避免临界抖动
	thumbDiskPruneInterval int64 = 32 << 20  // 累计新写入满 32 MiB 后异步检查一次配额
	thumbDiskTouchInterval       = time.Hour // 读命中磁盘缓存超过 1 小时才刷新 mtime，减少元数据写盘
	thumbMaxDiskFileBytes  int64 = 2 << 20   // 单张磁盘缓存文件安全读取上限，防异常损坏文件
)

type thumbKey struct {
	path    string
	modTime int64
	size    int64
}

type thumbQueueKind uint8

const (
	thumbQueueNone thumbQueueKind = iota
	thumbQueueDisk
	thumbQueueGen
)

type thumbJob struct {
	key       thumbKey
	ext       string
	gen       uint64
	seenFrame uint64
	queueKind thumbQueueKind
}

type cachedThumb struct {
	bmp      *ui.Bitmap
	skipped  bool // 超限、损坏或解码失败的条目记住跳过，避免每帧重复尝试
	lastUsed uint64
}

// supportsImageThumb 判断扩展名是否属于纯 Go 原生安全支持的高频光栅图片格式白名单。
func supportsImageThumb(ext string) bool {
	return fsops.SupportsBuiltInImageExt(ext)
}

// imageThumbCache 按视口按需异步生成并分级缓存图片缩略图（供网格视图、详细列表视图与图片查看器共享）：
//  1. L1 内存 LRU（上限 256 张）：渲染帧 O(1) 零阻塞直出；
//  2. L2 磁盘平铺缓存（CacheDir/thumbs，超 512 MiB 自动淘汰）：滚回顶部或重启后直接读 ~8 KB 缩略图，绕过原图重解；
//  3. 视口优先 LIFO 调度 + 帧号过滤：快速滚过大量图片时自动跳过已离屏任务，优先解当前停稳视口；
//  4. 双通道解耦：读盘（2 并发）与解原图（严格 1 并发 + macOS 原生 ImageIO 降采样）互不阻塞，彻底压低峰值内存。
type imageThumbCache struct {
	onReady   func()
	diskDir   string
	diskLimit int64
	startOnce sync.Once
	pruneOnce sync.Once
	gen       atomic.Uint64
	frameSeq  atomic.Uint64

	// 磁盘写入节流与防重入标志，以及供测试断言的轻量计数器。
	pruning         atomic.Bool
	writtenBytes    atomic.Int64
	diskHitCount    atomic.Int64
	origDecodeCount atomic.Int64

	mu         sync.Mutex
	diskCond   *sync.Cond
	genCond    *sync.Cond
	idleCond   *sync.Cond
	scopeDirs  []string
	items      map[thumbKey]*cachedThumb
	inflight   map[thumbKey]*thumbJob
	diskStack  []*thumbJob
	genStack   []*thumbJob
	activeJobs int
	tick       uint64
}

func newImageThumbCache(onReady func()) *imageThumbCache {
	return newImageThumbCacheWithDisk(onReady, "")
}

func newImageThumbCacheWithDisk(onReady func(), diskDir string) *imageThumbCache {
	c := &imageThumbCache{
		onReady:   onReady,
		diskDir:   strings.TrimSpace(diskDir),
		diskLimit: thumbDiskCacheLimit,
		items:     make(map[thumbKey]*cachedThumb, 64),
		inflight:  make(map[thumbKey]*thumbJob, 32),
		diskStack: make([]*thumbJob, 0, thumbDiskQueueCap),
		genStack:  make([]*thumbJob, 0, thumbGenQueueCap),
	}
	c.diskCond = sync.NewCond(&c.mu)
	c.genCond = sync.NewCond(&c.mu)
	c.idleCond = sync.NewCond(&c.mu)
	return c
}

// BeginFrame 在每帧渲染入口递增帧号，用于识别并丢弃已经滚出视口的过期缩略图任务。
// 单元测试中若未调用 BeginFrame（frameSeq == 0），则自动禁用离屏帧过滤。
func (c *imageThumbCache) BeginFrame() {
	if c == nil {
		return
	}
	c.frameSeq.Add(1)
}

// SetScope 在当前浏览目录变化时递增代际号，让队列中尚未开始解码的旧目录任务立即跳过。
func (c *imageThumbCache) SetScope(dir string) {
	if dir == "" {
		return
	}
	c.SetScopes(dir)
}

// SetScopes 更新当前同屏可见的所有目录集合（单栏 1 个，左右双栏最多 2 个）；
// 仅当去重后的目录集合实际发生变化时才递增代际号，避免双栏并排浏览不同目录时互相取消解码任务。
func (c *imageThumbCache) SetScopes(dirs ...string) {
	if c == nil || len(dirs) == 0 {
		return
	}
	var uniq [2]string
	n := 0
	for _, d := range dirs {
		if d == "" {
			continue
		}
		dup := false
		for i := 0; i < n; i++ {
			if uniq[i] == d {
				dup = true
				break
			}
		}
		if !dup {
			if n < len(uniq) {
				uniq[n] = d
				n++
			}
		}
	}
	if n == 0 {
		return
	}

	c.mu.Lock()
	same := len(c.scopeDirs) == n
	if same {
		for i := 0; i < n; i++ {
			if c.scopeDirs[i] != uniq[i] {
				same = false
				break
			}
		}
	}
	if !same {
		c.scopeDirs = append(c.scopeDirs[:0], uniq[:n]...)
		c.gen.Add(1)
	}
	c.mu.Unlock()
}

// Get 尝试从内存 LRU 读取图片缩略图；未命中且通过白名单与体积守卫时以视口优先顺序非阻塞入队，立即返回 nil。
func (c *imageThumbCache) Get(entry fsops.Entry) *ui.Bitmap {
	if c == nil || entry.IsDir || entry.Kind != fsops.KindImage {
		return nil
	}
	if !supportsImageThumb(entry.Ext) {
		return nil
	}
	if entry.Size <= 0 || entry.Size > maxThumbFileBytes {
		return nil
	}

	key := thumbKey{
		path:    entry.Path,
		modTime: entry.ModTime,
		size:    entry.Size,
	}
	curFrame := c.frameSeq.Load()
	curGen := c.gen.Load()

	c.mu.Lock()
	if item, ok := c.items[key]; ok {
		c.tick++
		item.lastUsed = c.tick
		bmp := item.bmp
		c.mu.Unlock()
		return bmp
	}

	if existing, busy := c.inflight[key]; busy {
		// 仍在视口内的排队任务：刷新活跃帧号与代际，并提升至栈顶优先处理。
		existing.seenFrame = curFrame
		existing.gen = curGen
		switch existing.queueKind {
		case thumbQueueDisk:
			c.diskStack = promoteThumbJob(c.diskStack, existing)
		case thumbQueueGen:
			c.genStack = promoteThumbJob(c.genStack, existing)
		}
		c.mu.Unlock()
		return nil
	}

	job := &thumbJob{
		key:       key,
		ext:       entry.Ext,
		gen:       curGen,
		seenFrame: curFrame,
	}
	c.inflight[key] = job
	c.activeJobs++

	useDisk := c.diskDir != ""
	if useDisk {
		c.pushDiskLocked(job)
	} else {
		c.pushGenLocked(job)
	}
	c.mu.Unlock()

	c.ensureWorkersStarted()
	return nil
}

func (c *imageThumbCache) ensureWorkersStarted() {
	c.startOnce.Do(func() {
		if c.diskDir != "" {
			for range thumbDiskWorkers {
				go c.diskWorker()
			}
			c.scheduleInitialPrune()
		}
		for range thumbGenWorkers {
			go c.genWorker()
		}
	})
}

// WaitIdle 等待当前所有已入队及正在落盘的缩略图任务完成，供单元测试精准同步。
func (c *imageThumbCache) WaitIdle() {
	if c == nil {
		return
	}
	c.mu.Lock()
	for c.activeJobs > 0 {
		c.idleCond.Wait()
	}
	c.mu.Unlock()
}

func (c *imageThumbCache) pushDiskLocked(job *thumbJob) {
	job.queueKind = thumbQueueDisk
	if len(c.diskStack) >= thumbDiskQueueCap {
		// 队列已满说明正在快速滚动：丢弃栈底最早离屏的旧任务，给当前视口让位。
		dropped := c.diskStack[0]
		copy(c.diskStack, c.diskStack[1:])
		c.diskStack[len(c.diskStack)-1] = job
		dropped.queueKind = thumbQueueNone
		delete(c.inflight, dropped.key)
		c.finishJobLocked()
	} else {
		c.diskStack = append(c.diskStack, job)
	}
	c.diskCond.Signal()
}

func (c *imageThumbCache) pushGenLocked(job *thumbJob) {
	job.queueKind = thumbQueueGen
	if len(c.genStack) >= thumbGenQueueCap {
		dropped := c.genStack[0]
		copy(c.genStack, c.genStack[1:])
		c.genStack[len(c.genStack)-1] = job
		dropped.queueKind = thumbQueueNone
		delete(c.inflight, dropped.key)
		c.finishJobLocked()
	} else {
		c.genStack = append(c.genStack, job)
	}
	c.genCond.Signal()
}

// promoteThumbJob 将仍在队列中的任务移至栈顶，确保最近一帧可见卡片最先被后台弹出处理。
func promoteThumbJob(stack []*thumbJob, target *thumbJob) []*thumbJob {
	n := len(stack)
	if n <= 1 || stack[n-1] == target {
		return stack
	}
	for i := n - 2; i >= 0; i-- {
		if stack[i] == target {
			copy(stack[i:], stack[i+1:])
			stack[n-1] = target
			return stack
		}
	}
	return stack
}

func (c *imageThumbCache) finishJobLocked() {
	c.activeJobs--
	if c.activeJobs <= 0 {
		c.activeJobs = 0
		c.idleCond.Broadcast()
	}
}

func (c *imageThumbCache) isJobStaleLocked(job *thumbJob) bool {
	if job.gen != c.gen.Load() {
		return true
	}
	curFrame := c.frameSeq.Load()
	if curFrame > 0 && job.seenFrame > 0 && curFrame > job.seenFrame+thumbFrameStaleGap {
		return true
	}
	return false
}

// diskWorker 是快通道 worker：优先从磁盘缓存直接读取已生成的 ~8 KB 缩略图，未命中才交由慢通道解原图。
func (c *imageThumbCache) diskWorker() {
	for {
		c.mu.Lock()
		for len(c.diskStack) == 0 {
			c.diskCond.Wait()
		}
		last := len(c.diskStack) - 1
		job := c.diskStack[last]
		c.diskStack[last] = nil
		c.diskStack = c.diskStack[:last]
		job.queueKind = thumbQueueNone

		if c.isJobStaleLocked(job) {
			delete(c.inflight, job.key)
			c.finishJobLocked()
			c.mu.Unlock()
			continue
		}
		c.mu.Unlock()

		c.processDiskJob(job)
	}
}

func (c *imageThumbCache) processDiskJob(job *thumbJob) {
	if bmp := c.readDiskThumb(job.key); bmp != nil {
		c.diskHitCount.Add(1)
		c.mu.Lock()
		delete(c.inflight, job.key)
		c.putCachedLocked(job.key, bmp, false)
		c.finishJobLocked()
		c.mu.Unlock()

		if c.onReady != nil {
			c.onReady()
		}
		return
	}

	// 磁盘未命中：复核仍在当前视口后转交慢通道解原图（沿用同一 inflight 与 activeJobs 计数）。
	c.mu.Lock()
	if c.isJobStaleLocked(job) {
		delete(c.inflight, job.key)
		c.finishJobLocked()
		c.mu.Unlock()
		return
	}
	c.pushGenLocked(job)
	c.mu.Unlock()
}

// genWorker 是慢通道单并发 worker：负责原图安全守卫、macOS ImageIO / 纯 Go 缩略图生成与磁盘异步落盘。
func (c *imageThumbCache) genWorker() {
	for {
		c.mu.Lock()
		for len(c.genStack) == 0 {
			c.genCond.Wait()
		}
		last := len(c.genStack) - 1
		job := c.genStack[last]
		c.genStack[last] = nil
		c.genStack = c.genStack[:last]
		job.queueKind = thumbQueueNone

		if c.isJobStaleLocked(job) {
			delete(c.inflight, job.key)
			c.finishJobLocked()
			c.mu.Unlock()
			continue
		}
		c.mu.Unlock()

		c.processGenJob(job)
	}
}

func (c *imageThumbCache) processGenJob(job *thumbJob) {
	c.origDecodeCount.Add(1)
	thumbImg := decodeThumbnailImage(job.key.path, job.ext, job.key.size)

	var bmp *ui.Bitmap
	if thumbImg != nil {
		bmp = ui.NewBitmap(thumbImg)
	}

	// 先写入内存 LRU 并立即唤醒 UI 渲染，再将小缩略图落盘，确保首屏响应零等待；
	// finishJobLocked 放在落盘之后，保证 WaitIdle() 对磁盘写入也有确定性同步语义。
	c.mu.Lock()
	delete(c.inflight, job.key)
	c.putCachedLocked(job.key, bmp, bmp == nil)
	c.mu.Unlock()

	if bmp != nil && c.onReady != nil {
		c.onReady()
	}

	if thumbImg != nil && c.diskDir != "" {
		c.writeDiskThumb(job.key, thumbImg)
	}

	c.mu.Lock()
	c.finishJobLocked()
	c.mu.Unlock()
}

func (c *imageThumbCache) putCachedLocked(key thumbKey, bmp *ui.Bitmap, skipped bool) {
	c.tick++
	if skipped || bmp == nil {
		c.items[key] = &cachedThumb{skipped: true, lastUsed: c.tick}
	} else {
		c.items[key] = &cachedThumb{bmp: bmp, lastUsed: c.tick}
	}
	c.evictIfNeededLocked(key)
}

func (c *imageThumbCache) evictIfNeededLocked(keep thumbKey) {
	if len(c.items) <= maxCachedThumbs {
		return
	}
	var oldestKey thumbKey
	var oldestTick uint64 = ^uint64(0)
	for k, v := range c.items {
		if k == keep {
			continue
		}
		if v.lastUsed < oldestTick {
			oldestTick = v.lastUsed
			oldestKey = k
		}
	}
	if oldestKey.path != "" {
		delete(c.items, oldestKey)
	}
}

// decodeThumbnailImage 执行完整的安全缩略图生成流水线：
// 1. 复核文件体积（<= 15 MB）；
// 2. DecodeConfig 仅读文件头拦截超高分辨率像素炸弹；
// 3. macOS 优先走原生 ImageIO 硬件/DCT 降采样（避免千万像素原图解压进 Go 堆）；
// 4. 其他平台或特殊格式（如动态 WebP）无缝回退至纯 Go 解码 + 区域平均降采样 + EXIF 旋转校正。
func decodeThumbnailImage(path, ext string, expectedSize int64) image.Image {
	if expectedSize <= 0 || expectedSize > maxThumbFileBytes {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}

	if info, err := f.Stat(); err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxThumbFileBytes {
		f.Close()
		return nil
	}

	// 只读图片头部元数据，零像素内存分配拦截高像素炸弹（小缓冲减少头解析 syscall）
	cfg, format, err := image.DecodeConfig(bufio.NewReaderSize(f, 4096))
	if err != nil {
		f.Close()
		return nil
	}
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > maxThumbDimension || cfg.Height > maxThumbDimension ||
		int64(cfg.Width)*int64(cfg.Height) > maxThumbPixels {
		f.Close()
		return nil
	}

	// macOS 优先调用系统 ImageIO 直接按目标边长生成缩略图并自动校正 EXIF 方向
	if nativeThumb, ok := platform.GenerateImageThumbnail(path, thumbMaxSide); ok && nativeThumb != nil {
		f.Close()
		return nativeThumb
	}

	defer f.Close()
	orient := 1
	if ext == "jpg" || ext == "jpeg" {
		if _, err := f.Seek(0, io.SeekStart); err == nil {
			orient = fsops.ReadJPEGExifOrientation(f)
		}
	}

	src, err := fsops.DecodeImage(f, format)
	if err != nil {
		return nil
	}

	// 先降采样成小图再做 EXIF 旋转，大幅降低峰值内存并让原图 src 立即脱离引用便于 GC
	thumb := fsops.ScaleDownArea(src, thumbMaxSide)
	src = nil
	if orient > 1 && orient <= 8 {
		thumb = fsops.ApplyOrientation(thumb, orient)
	}
	return thumb
}

// diskCachePath 根据文件绝对路径、修改时间、体积与缩略图规格生成两级分桶的磁盘缓存路径。
func (c *imageThumbCache) diskCachePath(key thumbKey) string {
	if c.diskDir == "" {
		return ""
	}
	var buf [256]byte
	raw := buf[:0]
	raw = append(raw, thumbDiskCacheVersion...)
	raw = append(raw, 0)
	raw = append(raw, key.path...)
	raw = append(raw, 0)
	raw = strconv.AppendInt(raw, key.modTime, 10)
	raw = append(raw, 0)
	raw = strconv.AppendInt(raw, key.size, 10)
	raw = append(raw, 0)
	raw = strconv.AppendInt(raw, thumbMaxSide, 10)

	sum := sha256.Sum256(raw)
	hexName := hex.EncodeToString(sum[:])
	return filepath.Join(c.diskDir, hexName[:2], hexName+".thumb")
}

// readDiskThumb 尝试读取并解码已落盘的缩略图文件；若文件损坏则静默移除以便后续重建。
func (c *imageThumbCache) readDiskThumb(key thumbKey) *ui.Bitmap {
	cachePath := c.diskCachePath(key)
	if cachePath == "" {
		return nil
	}
	f, err := os.Open(cachePath)
	if err != nil {
		return nil
	}
	info, statErr := f.Stat()
	if statErr != nil || info.IsDir() || info.Size() <= 0 || info.Size() > thumbMaxDiskFileBytes {
		f.Close()
		return nil
	}
	data, readErr := io.ReadAll(io.LimitReader(f, thumbMaxDiskFileBytes+1))
	f.Close()
	if readErr != nil || len(data) == 0 || int64(len(data)) > thumbMaxDiskFileBytes {
		return nil
	}

	bmp, err := ui.DecodeBitmap(data)
	if err != nil || bmp == nil {
		_ = os.Remove(cachePath)
		return nil
	}

	// 命中超过 1 小时才刷新修改时间，作为后台配额裁剪的真实 LRU 访问依据。
	if now := time.Now(); now.Sub(info.ModTime()) >= thumbDiskTouchInterval {
		_ = os.Chtimes(cachePath, now, now)
	}
	return bmp
}

// writeDiskThumb 将已缩放的缩略图编码（不透明存 JPEG，含透明通道存 PNG）并原子写入磁盘缓存。
func (c *imageThumbCache) writeDiskThumb(key thumbKey, img image.Image) {
	cachePath := c.diskCachePath(key)
	if cachePath == "" || img == nil {
		return
	}
	encoded, err := encodeThumbnailBytes(img)
	if err != nil || len(encoded) == 0 {
		return
	}
	bucketDir := filepath.Dir(cachePath)
	if err := os.MkdirAll(bucketDir, 0o755); err != nil {
		return
	}
	if !writeThumbFileAtomic(cachePath, encoded) {
		return
	}

	if c.writtenBytes.Add(int64(len(encoded))) >= thumbDiskPruneInterval {
		c.writtenBytes.Store(0)
		c.triggerPruneAsync()
	}
}

func (c *imageThumbCache) scheduleInitialPrune() {
	if c.diskDir == "" {
		return
	}
	c.pruneOnce.Do(func() {
		c.triggerPruneAsync()
	})
}

func (c *imageThumbCache) triggerPruneAsync() {
	if c.diskDir == "" || c.diskLimit <= 0 {
		return
	}
	if !c.pruning.CompareAndSwap(false, true) {
		return
	}
	dir := c.diskDir
	limit := c.diskLimit
	target := thumbDiskPruneTarget
	if target <= 0 || target >= limit {
		target = limit * 4 / 5
	}
	go func() {
		defer c.pruning.Store(false)
		pruneThumbDiskCache(dir, limit, target)
	}()
}

// encodeThumbnailBytes 对 176px 缩略图选择最紧凑的无损/高质格式：
// 全不透明图片编码为 JPEG（~5–10 KB），含透明像素时反预乘后编码为 PNG 保留完整 Alpha 通道。
func encodeThumbnailBytes(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if !thumbHasTransparency(img) {
		buf.Grow(8 * 1024)
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: thumbJPEGQuality}); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}

	pngSrc := img
	if rgba, ok := img.(*image.RGBA); ok {
		pngSrc = rgbaToNRGBA(rgba)
	}
	buf.Grow(16 * 1024)
	if err := png.Encode(&buf, pngSrc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func thumbHasTransparency(img image.Image) bool {
	switch m := img.(type) {
	case *image.RGBA:
		for i := 3; i < len(m.Pix); i += 4 {
			if m.Pix[i] != 255 {
				return true
			}
		}
		return false
	case *image.NRGBA:
		for i := 3; i < len(m.Pix); i += 4 {
			if m.Pix[i] != 255 {
				return true
			}
		}
		return false
	default:
		b := img.Bounds()
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				if _, _, _, a := img.At(x, y).RGBA(); a != 0xffff {
					return true
				}
			}
		}
		return false
	}
}

// rgbaToNRGBA 将 CoreGraphics 输出的预乘 RGBA 缩略图反预乘为直通 NRGBA，避免半透明 PNG 边缘发黑。
func rgbaToNRGBA(src *image.RGBA) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		sRow := y * src.Stride
		dRow := y * dst.Stride
		for x := range w {
			sOff := sRow + x*4
			dOff := dRow + x*4
			a := src.Pix[sOff+3]
			switch a {
			case 0:
			case 255:
				dst.Pix[dOff] = src.Pix[sOff]
				dst.Pix[dOff+1] = src.Pix[sOff+1]
				dst.Pix[dOff+2] = src.Pix[sOff+2]
				dst.Pix[dOff+3] = 255
			default:
				a32 := uint32(a)
				half := a32 / 2
				dst.Pix[dOff] = uint8(min((uint32(src.Pix[sOff])*255+half)/a32, 255))
				dst.Pix[dOff+1] = uint8(min((uint32(src.Pix[sOff+1])*255+half)/a32, 255))
				dst.Pix[dOff+2] = uint8(min((uint32(src.Pix[sOff+2])*255+half)/a32, 255))
				dst.Pix[dOff+3] = a
			}
		}
	}
	return dst
}

// writeThumbFileAtomic 先写同目录临时文件再原子重命名，避免中断留下半截缓存。
func writeThumbFileAtomic(path string, data []byte) bool {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".tmp-thumb-*")
	if err != nil {
		return false
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		_ = os.Remove(tmp)
		return false
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return false
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return false
	}
	return true
}

// pruneThumbDiskCache 扫描缩略图磁盘缓存分桶目录，清理中断残留的临时文件，
// 并在总占用超过 limit 时按最后修改时间（近似 LRU）淘汰最旧缩略图直至不超过 target。
func pruneThumbDiskCache(dir string, limit, target int64) {
	if dir == "" || limit <= 0 {
		return
	}
	if target <= 0 || target > limit {
		target = limit
	}
	buckets, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	type cachedFile struct {
		path string
		size int64
		mod  time.Time
	}
	var (
		items []cachedFile
		total int64
	)
	scanFile := func(fullPath string, entry os.DirEntry) {
		name := entry.Name()
		if strings.HasPrefix(name, ".tmp-thumb-") {
			_ = os.Remove(fullPath)
			return
		}
		if !strings.HasSuffix(name, ".thumb") {
			return
		}
		info, err := entry.Info()
		if err != nil {
			return
		}
		items = append(items, cachedFile{path: fullPath, size: info.Size(), mod: info.ModTime()})
		total += info.Size()
	}

	for _, b := range buckets {
		p := filepath.Join(dir, b.Name())
		if !b.IsDir() {
			scanFile(p, b)
			continue
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			scanFile(filepath.Join(p, entry.Name()), entry)
		}
	}

	if total <= limit {
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.Before(items[j].mod) })
	for _, item := range items {
		if total <= target {
			return
		}
		if err := os.Remove(item.path); err == nil {
			total -= item.size
		}
	}
}
