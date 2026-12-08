package zfmui

import (
	"bytes"
	"image/png"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/internal/fsops"
	"zfm/internal/platform"
)

const (
	// 96px 在列表 18px 与网格 56px 下均有良好清晰度；若后续需要 2x 满血可提到 112/128。
	nativeIconPixelSize  = 96
	maxCachedNativeIcons = 256
	nativeIconQueueCap   = 64

	// typeIconTTL 是「按扩展名共享」图标的刷新间隔。
	// 这类缓存没有文件 mtime 可作为失效依据，而用户随时可能在系统里更换默认打开程序
	// （例如 .html 从 Safari 换成 Chrome），因此由时间兜底：过期后先返回旧图标，
	// 同时在后台重新取一次，既不闪烁也能在一个 TTL 内跟上关联变化。
	typeIconTTL = 60 * time.Second

	// 通用空白页检测：只看图标中心区域，统计有墨迹的像素占比。
	// 实测 macOS 下 .go/.json 这类没有程序注册专属图标的类型，系统返回的是一张纯白文档页，
	// 中心墨迹约 2.7%~7.9%；而有专属图形的类型最低约 21%（.zip）。
	// 因此取 12% 作为阈值，空白页回退应用内 Tabler 图标，避免整屏都是无信息的白纸。
	genericIconSampleLeft   = 0.25
	genericIconSampleRight  = 0.75
	genericIconSampleTop    = 0.22
	genericIconSampleBottom = 0.82
	genericIconInkRatio     = 0.12
	// genericIconLuminance / genericIconChroma 决定什么算「墨迹」：
	// 足够暗的像素（文字、线条）或足够彩的像素（品牌图形）都算。
	genericIconLuminance = 235
	genericIconChroma    = 14
)

// nativeIconKey 有两种形态，二选一：
//   - path 非空：图标随文件本身变化（macOS .app、Windows .exe/.msi 的内嵌图标），
//     以 (path, mtime, size) 作为键，文件被替换后自动重新加载。
//   - ext 非空：图标只由扩展名决定（LaunchServices / Shell 的文档类型图标），
//     同类型文件共用一条缓存，避免大目录逐文件调用系统图标接口。
type nativeIconKey struct {
	path    string
	ext     string
	modTime int64
	size    int64
}

// cachedNativeIcon 保存解码后的位图；failed 表示系统未返回可用图标，
// generic 表示系统只返回了通用空白文档页，两者都由调用方回退到应用内 Tabler 语义图标。
type cachedNativeIcon struct {
	bmp      *ui.Bitmap
	failed   bool
	generic  bool
	lastUsed uint64
	loadedAt int64 // Unix 纳秒，仅 ext 通道用于 TTL 刷新
}

// usesNativeExecutableIcon 是平台判定的可注入别名，便于无头测试覆盖 Windows 专属路径。
var usesNativeExecutableIcon = platform.UsesNativeExecutableIcon

// usesPerPathIcon 判断图标是否必须按文件路径获取：
// macOS .app 应用包与 Windows .exe/.msi 的图标嵌在文件内部，同类文件之间并不相同。
func usesPerPathIcon(entry fsops.Entry) bool {
	return entry.Kind == fsops.KindApp || usesNativeExecutableIcon(entry.Ext)
}

// usesNativeIcon 判断条目是否应使用系统原生图标：
// 文件夹保留应用内 Tabler 图标；图片保留内置缩略图（ZFM 内置图片查看器，不依赖外部应用）；
// 无扩展名的条目没有可查询的文档类型，同样保留应用内语义图标。
// 未注入宿主图标处理器时整体关闭，让网格视图继续显示扩展名角标与 Tabler 回退图标。
func usesNativeIcon(entry fsops.Entry) bool {
	if !platform.HasIconHandler() {
		return false
	}
	if entry.IsDir || entry.Kind == fsops.KindFolder || entry.Kind == fsops.KindImage {
		return false
	}
	if usesPerPathIcon(entry) {
		return true
	}
	return entry.Ext != ""
}

// nativeIconKeyFor 按条目生成缓存键；未启用原生图标的条目由 usesNativeIcon 先行过滤。
func nativeIconKeyFor(entry fsops.Entry) nativeIconKey {
	if usesPerPathIcon(entry) {
		return nativeIconKey{path: entry.Path, modTime: entry.ModTime, size: entry.Size}
	}
	return nativeIconKey{ext: entry.Ext}
}

// nativeIconCache 按视口按需异步加载并 LRU 缓存系统原生图标：
// 文档类型图标（按扩展名共享）与 macOS .app / Windows .exe/.msi 的应用图标（按路径）。
// 渲染帧仅做纳秒级内存查表，PNG 获取与像素解码全部在单一后台 worker 完成，绝不阻塞 UI 线程。
type nativeIconCache struct {
	onReady   func()
	startOnce sync.Once
	queue     chan nativeIconKey
	wg        sync.WaitGroup

	mu       sync.Mutex
	items    map[nativeIconKey]*cachedNativeIcon
	inflight map[nativeIconKey]struct{}
	tick     uint64
}

func newNativeIconCache(onReady func()) *nativeIconCache {
	return &nativeIconCache{
		onReady:  onReady,
		queue:    make(chan nativeIconKey, nativeIconQueueCap),
		items:    make(map[nativeIconKey]*cachedNativeIcon, 32),
		inflight: make(map[nativeIconKey]struct{}, 16),
	}
}

// Get 尝试从内存缓存读取原生图标；未命中时非阻塞投递后台加载任务并立即返回 nil（由调用方渲染占位图标）。
// path 通道以 mtime/size 作为键，避免同一秒内被替换（mtime 相同）的 exe/msi 继续使用旧图标。
func (c *nativeIconCache) Get(entry fsops.Entry) *ui.Bitmap {
	if c == nil || !usesNativeIcon(entry) {
		return nil
	}
	key := nativeIconKeyFor(entry)
	now := time.Now().UnixNano()

	c.mu.Lock()
	if item, ok := c.items[key]; ok {
		c.tick++
		item.lastUsed = c.tick
		bmp := item.bmp
		stale := key.path == "" && now-item.loadedAt >= int64(typeIconTTL)
		c.mu.Unlock()
		if stale {
			// 关联关系可能在系统里变更：先继续用旧图标，后台重新取一次。
			c.request(key)
		}
		return bmp
	}
	c.mu.Unlock()

	c.request(key)
	return nil
}

// request 以非阻塞方式投递一次后台加载；同一键在加载中不会重复入队。
func (c *nativeIconCache) request(key nativeIconKey) {
	c.mu.Lock()
	if _, busy := c.inflight[key]; busy {
		c.mu.Unlock()
		return
	}
	c.inflight[key] = struct{}{}
	c.mu.Unlock()

	c.startOnce.Do(func() {
		go c.worker()
	})

	c.wg.Add(1)
	select {
	case c.queue <- key:
	default:
		// 队列已满（例如极速滚过数百个文件）时直接丢弃，等视口停稳后下一帧自动补拉
		c.wg.Done()
		c.mu.Lock()
		delete(c.inflight, key)
		c.mu.Unlock()
	}
}

// WaitIdle 等待当前已入队的异步图标加载全部完成，供无头 UI 测试精准同步。
func (c *nativeIconCache) WaitIdle() {
	if c == nil {
		return
	}
	c.wg.Wait()
}

// InvalidateTypeIcons 清空按扩展名共享的图标缓存（不影响 .app/.exe 路径缓存），
// 供「打开方式 → 始终使用」等会改变系统默认程序的流程主动调用。
func (c *nativeIconCache) InvalidateTypeIcons() {
	if c == nil {
		return
	}
	c.mu.Lock()
	for key := range c.items {
		if key.path == "" {
			delete(c.items, key)
		}
	}
	c.mu.Unlock()
}

// Unavailable 报告该条目的系统图标已确认不可用（类型只有通用空白页，或调用失败），
// 渲染层据此恢复应用内 Tabler 图标与网格扩展名角标。
func (c *nativeIconCache) Unavailable(entry fsops.Entry) bool {
	if c == nil || !usesNativeIcon(entry) {
		return false
	}
	key := nativeIconKeyFor(entry)
	c.mu.Lock()
	item, ok := c.items[key]
	c.mu.Unlock()
	return ok && (item.failed || item.generic)
}

func (c *nativeIconCache) worker() {
	for key := range c.queue {
		c.loadOne(key)
		c.wg.Done()
	}
}

func (c *nativeIconCache) loadOne(key nativeIconKey) {
	var raw []byte
	var err error
	if key.path != "" {
		raw, err = platform.FileIcon(key.path, nativeIconPixelSize)
	} else {
		raw, err = platform.TypeIcon(key.ext, nativeIconPixelSize)
	}

	generic := false
	var bmp *ui.Bitmap
	if err == nil && len(raw) > 0 {
		// 类型图标可能只是系统给出的通用空白页（该类型没有程序注册专属图标）：
		// 先做一次轻量像素判定，判定为空白的直接走 Tabler 回退。
		if key.path == "" {
			generic = typeIconLooksGeneric(raw)
		}
		if !generic {
			bmp, err = ui.DecodeBitmapScaled(raw, nativeIconPixelSize)
		}
	}

	c.mu.Lock()
	delete(c.inflight, key)
	c.tick++
	switch {
	case generic:
		c.items[key] = &cachedNativeIcon{generic: true, lastUsed: c.tick, loadedAt: time.Now().UnixNano()}
	case err != nil || bmp == nil:
		c.items[key] = &cachedNativeIcon{failed: true, lastUsed: c.tick, loadedAt: time.Now().UnixNano()}
	default:
		c.items[key] = &cachedNativeIcon{bmp: bmp, lastUsed: c.tick, loadedAt: time.Now().UnixNano()}
	}
	c.evictIfNeededLocked(key)
	c.mu.Unlock()

	if bmp != nil && c.onReady != nil {
		c.onReady()
	}
}

// typeIconLooksGeneric 判断系统是否为该类型只返回了一张通用空白文档页。
// 系统图标是固定尺寸的 PNG，这里在 worker 线程解码一次（每个扩展名仅首帧一次），
// 取中心区域统计「墨迹」像素占比：空白页几乎没有墨迹，有专属图标的类型远高于阈值。
// 解码失败或图标没有不透明内容时不做判定，按正常图标处理。
func typeIconLooksGeneric(raw []byte) bool {
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 8 || h < 8 {
		return false
	}
	x0 := b.Min.X + int(float64(w)*genericIconSampleLeft)
	x1 := b.Min.X + int(float64(w)*genericIconSampleRight)
	y0 := b.Min.Y + int(float64(h)*genericIconSampleTop)
	y1 := b.Min.Y + int(float64(h)*genericIconSampleBottom)
	if x1 <= x0 || y1 <= y0 {
		return false
	}
	opaque, ink := 0, 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			r, g, bl, a := img.At(x, y).RGBA()
			if a>>8 < 16 { // 半透明/透明像素不参与统计，避免把透明占位图误判为空白页
				continue
			}
			opaque++
			r8, g8, b8 := int(r>>8), int(g>>8), int(bl>>8)
			lum := (299*r8 + 587*g8 + 114*b8) / 1000
			chroma := max(r8, g8, b8) - min(r8, g8, b8)
			if lum < genericIconLuminance || chroma > genericIconChroma {
				ink++
			}
		}
	}
	// 中心区域几乎全透明（例如异常或极简图标）时没有足够依据，按正常图标保留。
	if opaque*2 < (x1-x0)*(y1-y0) {
		return false
	}
	return float64(ink)/float64(opaque) < genericIconInkRatio
}

func (c *nativeIconCache) evictIfNeededLocked(keep nativeIconKey) {
	if len(c.items) <= maxCachedNativeIcons {
		return
	}
	var oldestKey nativeIconKey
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
	if oldestKey.path != "" || oldestKey.ext != "" {
		delete(c.items, oldestKey)
	}
}
