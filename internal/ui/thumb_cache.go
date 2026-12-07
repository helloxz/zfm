package zfmui

import (
	"bufio"
	"image"
	"io"
	"os"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"zfm/internal/fsops"
)

const (
	// 单文件体积硬上限（15 MB）与像素上限复用 fsops 统一守卫，避免缩略图与查看器标准漂移。
	maxThumbFileBytes = fsops.MaxPreviewImageBytes
	maxThumbDimension = fsops.MaxPreviewImageDimension
	maxThumbPixels    = fsops.MaxPreviewImagePixels
	// 缩略图最大边像素（176 px 对应网格 88×64 预览槽与查看器左侧缩略图条的 2x Retina 清晰度，单张常驻仅 ~80 KB）。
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
func supportsImageThumb(ext string) bool {
	return fsops.SupportsBuiltInImageExt(ext)
}

// imageThumbCache 按视口按需异步生成并 LRU 缓存图片缩略图（供网格视图、详细列表视图与图片查看器左侧缩略图条共享）：
// 渲染帧仅做 O(1) 内存查表；文件体积校验、分辨率头拦截、EXIF 方向校正与降采样均在有限后台 worker 完成。
type imageThumbCache struct {
	onReady   func()
	startOnce sync.Once
	queue     chan thumbJob
	wg        sync.WaitGroup
	gen       atomic.Uint64

	mu        sync.Mutex
	scopeDirs []string
	items     map[thumbKey]*cachedThumb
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

	// 只读图片头部元数据，零像素内存分配拦截高像素炸弹（小缓冲减少头解析 syscall）
	cfg, format, err := image.DecodeConfig(bufio.NewReaderSize(f, 4096))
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
	return ui.NewBitmap(thumb)
}
