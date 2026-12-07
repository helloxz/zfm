package zfmui

import (
	"sync"

	"github.com/egoist/mygo/ui"

	"zfm/internal/fsops"
	"zfm/internal/platform"
)

const (
	// 96px 在列表 16px 与网格 56px 下均有良好清晰度；若后续需要 2x 满血可提到 112/128。
	nativeIconPixelSize  = 96
	maxCachedNativeIcons = 256
	nativeIconQueueCap   = 64
)

type nativeIconKey struct {
	path    string
	modTime int64
	size    int64
}

type cachedNativeIcon struct {
	bmp      *ui.Bitmap
	failed   bool
	lastUsed uint64
}

// usesNativeExecutableIcon 是平台判定的可注入别名，便于无头测试覆盖 Windows 专属路径。
var usesNativeExecutableIcon = platform.UsesNativeExecutableIcon

// usesNativeIcon 判断条目是否应使用系统原生图标：
// macOS 的 .app 应用包，以及 Windows 下由 Shell 提供图标的 .exe/.msi。
// 其他平台/类型继续使用应用内 Tabler 语义图标，保持视觉一致。
func usesNativeIcon(entry fsops.Entry) bool {
	if entry.Kind == fsops.KindApp {
		return true
	}
	return usesNativeExecutableIcon(entry.Ext)
}

// nativeIconCache 按视口按需异步加载并 LRU 缓存系统原生图标：
// macOS .app 应用图标与 Windows .exe/.msi 内嵌图标。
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
// size 参与缓存键，避免同一秒内被替换（mtime 相同）的 exe/msi 继续使用旧图标。
func (c *nativeIconCache) Get(path string, modTime, size int64) *ui.Bitmap {
	if c == nil || path == "" || !platform.HasFileIconHandler() {
		return nil
	}
	key := nativeIconKey{path: path, modTime: modTime, size: size}

	c.mu.Lock()
	if entry, ok := c.items[key]; ok {
		c.tick++
		entry.lastUsed = c.tick
		bmp := entry.bmp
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
		go c.worker()
	})

	c.wg.Add(1)
	select {
	case c.queue <- key:
	default:
		// 队列已满（例如极速滚过数百个 exe）时直接丢弃，等视口停稳后下一帧自动补拉
		c.wg.Done()
		c.mu.Lock()
		delete(c.inflight, key)
		c.mu.Unlock()
	}
	return nil
}

// WaitIdle 等待当前已入队的异步图标加载全部完成，供无头 UI 测试精准同步。
func (c *nativeIconCache) WaitIdle() {
	if c == nil {
		return
	}
	c.wg.Wait()
}

func (c *nativeIconCache) worker() {
	for key := range c.queue {
		c.loadOne(key)
		c.wg.Done()
	}
}

func (c *nativeIconCache) loadOne(key nativeIconKey) {
	raw, err := platform.FileIcon(key.path, nativeIconPixelSize)
	var bmp *ui.Bitmap
	if err == nil && len(raw) > 0 {
		bmp, err = ui.DecodeBitmapScaled(raw, nativeIconPixelSize)
	}

	c.mu.Lock()
	delete(c.inflight, key)
	c.tick++
	if err != nil || bmp == nil {
		c.items[key] = &cachedNativeIcon{failed: true, lastUsed: c.tick}
	} else {
		c.items[key] = &cachedNativeIcon{bmp: bmp, lastUsed: c.tick}
	}
	c.evictIfNeededLocked(key)
	c.mu.Unlock()

	if bmp != nil && c.onReady != nil {
		c.onReady()
	}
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
	if oldestKey.path != "" {
		delete(c.items, oldestKey)
	}
}
