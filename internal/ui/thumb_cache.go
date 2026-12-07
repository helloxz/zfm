package zfmui

import (
	"encoding/binary"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"zfm/internal/fsops"
)

const (
	// 单文件体积硬上限（15 MB）：超限图片直接跳过，零读盘成本。
	maxThumbFileBytes int64 = 15 << 20
	// 单边像素上限（6000 px）与总像素上限（2500 万像素）：通过 DecodeConfig 头部拦截高像素内存炸弹。
	maxThumbDimension       = 6000
	maxThumbPixels    int64 = 25_000_000
	// 缩略图最大边像素（176 px 对应网格 88×64 预览槽的 2x Retina 清晰度，单张常驻仅 ~80 KB）。
	thumbMaxSide    = 176
	maxCachedThumbs = 256
	thumbWorkers    = 2
	thumbQueueCap   = 64
)

type thumbKey struct {
	path    string
	modTime int64
	size    int64
}

type thumbJob struct {
	key thumbKey
	ext string
	gen uint64
}

type cachedThumb struct {
	bmp      *ui.Bitmap
	skipped  bool // 超限、损坏或解码失败的条目记住跳过，避免每帧重复尝试
	lastUsed uint64
}

// supportsImageThumb 判断扩展名是否属于纯 Go 原生安全支持的高频光栅图片格式白名单。
// svg / heic / avif / tiff / ico / raw 等特殊或重型格式直接跳过，回退语义图标。
func supportsImageThumb(ext string) bool {
	switch ext {
	case "jpg", "jpeg", "png", "webp", "gif", "bmp":
		return true
	default:
		return false
	}
}

// imageThumbCache 按视口按需异步生成并 LRU 缓存网格视图图片缩略图：
// 渲染帧仅做 O(1) 内存查表；文件体积校验、分辨率头拦截、EXIF 方向校正与降采样均在有限后台 worker 完成。
type imageThumbCache struct {
	onReady   func()
	startOnce sync.Once
	queue     chan thumbJob
	wg        sync.WaitGroup
	gen       atomic.Uint64

	mu       sync.Mutex
	scopeDir string
	items    map[thumbKey]*cachedThumb
	inflight map[thumbKey]struct{}
	tick     uint64
}

func newImageThumbCache(onReady func()) *imageThumbCache {
	return &imageThumbCache{
		onReady:  onReady,
		queue:    make(chan thumbJob, thumbQueueCap),
		items:    make(map[thumbKey]*cachedThumb, 64),
		inflight: make(map[thumbKey]struct{}, 32),
	}
}

// SetScope 在当前浏览目录变化时递增代际号，让队列中尚未开始解码的旧目录任务立即跳过。
func (c *imageThumbCache) SetScope(dir string) {
	if c == nil || dir == "" {
		return
	}
	c.mu.Lock()
	if c.scopeDir != dir {
		c.scopeDir = dir
		c.gen.Add(1)
	}
	c.mu.Unlock()
}

// Get 尝试从内存 LRU 读取图片缩略图；未命中且通过白名单与体积守卫时非阻塞入队，立即返回 nil（显示占位图标）。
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

	c.mu.Lock()
	if item, ok := c.items[key]; ok {
		c.tick++
		item.lastUsed = c.tick
		bmp := item.bmp
		c.mu.Unlock()
		return bmp
	}
	if _, busy := c.inflight[key]; busy {
		c.mu.Unlock()
		return nil
	}
	c.inflight[key] = struct{}{}
	c.mu.Unlock()

	c.startOnce.Do(func() {
		for range thumbWorkers {
			go c.worker()
		}
	})

	job := thumbJob{
		key: key,
		ext: entry.Ext,
		gen: c.gen.Load(),
	}
	c.wg.Add(1)
	select {
	case c.queue <- job:
	default:
		// 快速滚动导致队列满时直接放弃本次入队，待视口停稳后下一帧自然补拉
		c.wg.Done()
		c.mu.Lock()
		delete(c.inflight, key)
		c.mu.Unlock()
	}
	return nil
}

// WaitIdle 等待当前已入队的所有缩略图任务完成，供单元测试精准同步。
func (c *imageThumbCache) WaitIdle() {
	if c == nil {
		return
	}
	c.wg.Wait()
}

func (c *imageThumbCache) worker() {
	for job := range c.queue {
		c.processJob(job)
		c.wg.Done()
	}
}

func (c *imageThumbCache) processJob(job thumbJob) {
	// 若已切换目录，直接放弃排队中的过期任务并释放 inflight 占位（不写入 skipped，回头再进该目录仍可加载）
	if job.gen != c.gen.Load() {
		c.mu.Lock()
		delete(c.inflight, job.key)
		c.mu.Unlock()
		return
	}

	bmp := decodeThumbnailFile(job.key.path, job.ext, job.key.size)

	c.mu.Lock()
	delete(c.inflight, job.key)
	c.tick++
	if bmp == nil {
		c.items[job.key] = &cachedThumb{skipped: true, lastUsed: c.tick}
	} else {
		c.items[job.key] = &cachedThumb{bmp: bmp, lastUsed: c.tick}
	}
	c.evictIfNeededLocked(job.key)
	c.mu.Unlock()

	if bmp != nil && c.onReady != nil {
		c.onReady()
	}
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

// decodeThumbnailFile 执行完整的安全缩略图解码流水线：
// 1. 复核文件体积；2. DecodeConfig 仅读文件头拦截超大分辨率；3. JPEG 读取 EXIF 方向；
// 4. 解码原图并立刻区域平均降采样至 <= 176px；5. 对小图应用 EXIF 旋转校正后封装为 ui.Bitmap。
func decodeThumbnailFile(path, ext string, expectedSize int64) *ui.Bitmap {
	if expectedSize <= 0 || expectedSize > maxThumbFileBytes {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	if info, err := f.Stat(); err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxThumbFileBytes {
		return nil
	}

	// 只读图片头部元数据，零像素内存分配拦截高像素炸弹
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return nil
	}
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > maxThumbDimension || cfg.Height > maxThumbDimension ||
		int64(cfg.Width)*int64(cfg.Height) > maxThumbPixels {
		return nil
	}

	orient := 1
	if ext == "jpg" || ext == "jpeg" {
		if _, err := f.Seek(0, io.SeekStart); err == nil {
			orient = readJPEGExifOrientation(f)
		}
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	src, _, err := image.Decode(f)
	if err != nil {
		return nil
	}

	// 先降采样成小图再做 EXIF 旋转，大幅降低峰值内存并让原图 src 立即脱离引用便于 GC
	thumb := scaleDownArea(src, thumbMaxSide)
	src = nil
	if orient > 1 && orient <= 8 {
		thumb = applyOrientation(thumb, orient)
	}
	return ui.NewBitmap(thumb)
}

// scaleDownArea 使用区域平均（Box/Area Averaging）将原图等比缩小至最大边不超过 maxSide，
// 相比普通双线性采样在大幅缩小（如 4000px -> 176px）时边缘更干净、无摩尔纹锯齿。
func scaleDownArea(src image.Image, maxSide int) *image.NRGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return image.NewNRGBA(image.Rect(0, 0, 1, 1))
	}

	dw, dh := sw, sh
	if sw > maxSide || sh > maxSide {
		if sw >= sh {
			dw = maxSide
			dh = max(sh*maxSide/sw, 1)
		} else {
			dh = maxSide
			dw = max(sw*maxSide/sh, 1)
		}
	}

	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	switch img := src.(type) {
	case *image.YCbCr:
		scaleAreaYCbCr(dst, img, b, sw, sh, dw, dh)
	case *image.NRGBA:
		scaleAreaNRGBA(dst, img, b, sw, sh, dw, dh)
	case *image.RGBA:
		scaleAreaRGBA(dst, img, b, sw, sh, dw, dh)
	default:
		scaleAreaGeneric(dst, src, b, sw, sh, dw, dh)
	}
	return dst
}

func scaleAreaYCbCr(dst *image.NRGBA, src *image.YCbCr, b image.Rectangle, sw, sh, dw, dh int) {
	for dy := range dh {
		y0 := b.Min.Y + dy*sh/dh
		y1 := b.Min.Y + (dy+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for dx := range dw {
			x0 := b.Min.X + dx*sw/dw
			x1 := b.Min.X + (dx+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sr, sg, sb, count uint32
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					yi := src.YOffset(sx, sy)
					ci := src.COffset(sx, sy)
					r, g, bl := color.YCbCrToRGB(src.Y[yi], src.Cb[ci], src.Cr[ci])
					sr += uint32(r)
					sg += uint32(g)
					sb += uint32(bl)
					count++
				}
			}
			off := dst.PixOffset(dx, dy)
			dst.Pix[off] = uint8(sr / count)
			dst.Pix[off+1] = uint8(sg / count)
			dst.Pix[off+2] = uint8(sb / count)
			dst.Pix[off+3] = 255
		}
	}
}

func scaleAreaNRGBA(dst *image.NRGBA, src *image.NRGBA, b image.Rectangle, sw, sh, dw, dh int) {
	for dy := range dh {
		y0 := b.Min.Y + dy*sh/dh
		y1 := b.Min.Y + (dy+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for dx := range dw {
			x0 := b.Min.X + dx*sw/dw
			x1 := b.Min.X + (dx+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sr, sg, sb, sa, count uint32
			for sy := y0; sy < y1; sy++ {
				rowOff := (sy - src.Rect.Min.Y) * src.Stride
				for sx := x0; sx < x1; sx++ {
					off := rowOff + (sx-src.Rect.Min.X)*4
					a := uint32(src.Pix[off+3])
					sr += uint32(src.Pix[off]) * a
					sg += uint32(src.Pix[off+1]) * a
					sb += uint32(src.Pix[off+2]) * a
					sa += a
					count++
				}
			}
			off := dst.PixOffset(dx, dy)
			avgA := sa / count
			if sa > 0 {
				dst.Pix[off] = uint8(sr / sa)
				dst.Pix[off+1] = uint8(sg / sa)
				dst.Pix[off+2] = uint8(sb / sa)
			}
			dst.Pix[off+3] = uint8(avgA)
		}
	}
}

func scaleAreaRGBA(dst *image.NRGBA, src *image.RGBA, b image.Rectangle, sw, sh, dw, dh int) {
	for dy := range dh {
		y0 := b.Min.Y + dy*sh/dh
		y1 := b.Min.Y + (dy+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for dx := range dw {
			x0 := b.Min.X + dx*sw/dw
			x1 := b.Min.X + (dx+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sr, sg, sb, sa, count uint32
			for sy := y0; sy < y1; sy++ {
				rowOff := (sy - src.Rect.Min.Y) * src.Stride
				for sx := x0; sx < x1; sx++ {
					off := rowOff + (sx-src.Rect.Min.X)*4
					sr += uint32(src.Pix[off])
					sg += uint32(src.Pix[off+1])
					sb += uint32(src.Pix[off+2])
					sa += uint32(src.Pix[off+3])
					count++
				}
			}
			off := dst.PixOffset(dx, dy)
			avgA := sa / count
			if sa > 0 {
				dst.Pix[off] = uint8(min(sr*255/sa, 255))
				dst.Pix[off+1] = uint8(min(sg*255/sa, 255))
				dst.Pix[off+2] = uint8(min(sb*255/sa, 255))
			}
			dst.Pix[off+3] = uint8(avgA)
		}
	}
}

func scaleAreaGeneric(dst *image.NRGBA, src image.Image, b image.Rectangle, sw, sh, dw, dh int) {
	for dy := range dh {
		y0 := b.Min.Y + dy*sh/dh
		y1 := b.Min.Y + (dy+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for dx := range dw {
			x0 := b.Min.X + dx*sw/dw
			x1 := b.Min.X + (dx+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sr, sg, sb, sa, count uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					r, g, bl, a := src.At(sx, sy).RGBA()
					sr += uint64(r)
					sg += uint64(g)
					sb += uint64(bl)
					sa += uint64(a)
					count++
				}
			}
			off := dst.PixOffset(dx, dy)
			avgA := sa / count
			if sa > 0 {
				dst.Pix[off] = uint8(min((sr*255)/sa, 255))
				dst.Pix[off+1] = uint8(min((sg*255)/sa, 255))
				dst.Pix[off+2] = uint8(min((sb*255)/sa, 255))
			}
			dst.Pix[off+3] = uint8(avgA >> 8)
		}
	}
}

// readJPEGExifOrientation 轻量扫描 JPEG 前 64 KB 中的 APP1 EXIF 段，提取 TIFF IFD0 Orientation（1..8）。
// 仅解析必需字节，不引入第三方 EXIF 库，任何格式异常安全返回 1（无旋转）。
func readJPEGExifOrientation(r io.Reader) int {
	const maxHeaderBytes = 64 << 10
	buf, err := io.ReadAll(io.LimitReader(r, maxHeaderBytes))
	if err != nil || len(buf) < 4 || buf[0] != 0xFF || buf[1] != 0xD8 {
		return 1
	}

	pos := 2
	for pos+4 <= len(buf) {
		// 跳过可能出现的填充 0xFF 字节
		for pos < len(buf) && buf[pos] == 0xFF {
			pos++
		}
		if pos >= len(buf) {
			return 1
		}
		marker := buf[pos]
		pos++

		// SOS（0xDA）或 EOI（0xD9）之后为压缩图像数据，无需继续扫描
		if marker == 0xDA || marker == 0xD9 {
			return 1
		}
		// 无长度负载的独立标记（RST0..RST7 / TEM）
		if (marker >= 0xD0 && marker <= 0xD7) || marker == 0x01 {
			continue
		}
		if pos+2 > len(buf) {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(buf[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(buf) {
			return 1
		}
		payload := buf[pos+2 : pos+segLen]
		pos += segLen

		// APP1 (0xE1) 且以 "Exif\x00\x00" 开头
		if marker == 0xE1 && len(payload) >= 14 &&
			payload[0] == 'E' && payload[1] == 'x' && payload[2] == 'i' && payload[3] == 'f' &&
			payload[4] == 0 && payload[5] == 0 {
			return parseTIFFOrientation(payload[6:])
		}
	}
	return 1
}

func parseTIFFOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I':
		order = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M':
		order = binary.BigEndian
	default:
		return 1
	}
	if order.Uint16(tiff[2:4]) != 0x002A {
		return 1
	}
	ifdOff := int(order.Uint32(tiff[4:8]))
	if ifdOff < 8 || ifdOff+2 > len(tiff) {
		return 1
	}
	numEntries := int(order.Uint16(tiff[ifdOff : ifdOff+2]))
	entryPos := ifdOff + 2
	for range numEntries {
		if entryPos+12 > len(tiff) {
			break
		}
		tag := order.Uint16(tiff[entryPos : entryPos+2])
		if tag == 0x0112 {
			typ := order.Uint16(tiff[entryPos+2 : entryPos+4])
			count := order.Uint32(tiff[entryPos+4 : entryPos+8])
			if typ == 3 && count >= 1 {
				val := int(order.Uint16(tiff[entryPos+8 : entryPos+10]))
				if val >= 1 && val <= 8 {
					return val
				}
			}
			return 1
		}
		entryPos += 12
	}
	return 1
}

// applyOrientation 根据 EXIF Orientation (2..8) 对已降采样的小缩略图进行旋转/翻转校正。
func applyOrientation(src *image.NRGBA, orient int) *image.NRGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w <= 0 || h <= 0 || orient <= 1 || orient > 8 {
		return src
	}

	dw, dh := w, h
	if orient >= 5 {
		dw, dh = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))

	for y := range h {
		for x := range w {
			var nx, ny int
			switch orient {
			case 2: // 水平翻转
				nx, ny = w-1-x, y
			case 3: // 旋转 180°
				nx, ny = w-1-x, h-1-y
			case 4: // 垂直翻转
				nx, ny = x, h-1-y
			case 5: // 主对角线转置
				nx, ny = y, x
			case 6: // 顺时针旋转 90°
				nx, ny = h-1-y, x
			case 7: // 副对角线转置
				nx, ny = h-1-y, w-1-x
			case 8: // 逆时针旋转 90°
				nx, ny = y, w-1-x
			}
			sOff := src.PixOffset(x, y)
			dOff := dst.PixOffset(nx, ny)
			copy(dst.Pix[dOff:dOff+4], src.Pix[sOff:sOff+4])
		}
	}
	return dst
}
