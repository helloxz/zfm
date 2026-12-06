package zfmui

import (
	"sync"

	"github.com/egoist/mygo/ui"

	"zfm/internal/platform"
)

const (
	// 96px 对应网格 44~48 DIP 在 2x Retina 屏下的高清像素密度，同时下采样至列表 16px 亦清晰锐利。
	appIconPixelSize  = 96
	maxCachedAppIcons = 256
	iconQueueCapacity = 64
)

type appIconKey struct {
	path    string
	modTime int64
}

type cachedAppIcon struct {
	bmp      *ui.Bitmap
	failed   bool
	lastUsed uint64
}

// appIconCache 按视口按需异步加载并 LRU 缓存 macOS .app 原生应用图标：
// 渲染帧仅做纳秒级内存查表，PNG 获取与像素解码全部在单一后台 worker 完成，绝不阻塞 UI 线程。
type appIconCache struct {
	onReady   func()
	startOnce sync.Once
	queue     chan appIconKey
	wg        sync.WaitGroup

	mu       sync.Mutex
	items    map[appIconKey]*cachedAppIcon
	inflight map[appIconKey]struct{}
	tick     uint64
}

func newAppIconCache(onReady func()) *appIconCache {
	return &appIconCache{
		onReady:  onReady,
		queue:    make(chan appIconKey, iconQueueCapacity),
		items:    make(map[appIconKey]*cachedAppIcon, 32),
		inflight: make(map[appIconKey]struct{}, 16),
	}
}

// Get 尝试从内存缓存读取应用图标；未命中时非阻塞投递后台加载任务并立即返回 nil（由调用方渲染占位图标）。
func (c *appIconCache) Get(path string, modTime int64) *ui.Bitmap {
	if c == nil || path == "" || !platform.HasFileIconHandler() {
		return nil
	}
	key := appIconKey{path: path, modTime: modTime}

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
		// 队列已满（例如极速滚过数百个应用）时直接丢弃，等视口停稳后下一帧自动补拉
		c.wg.Done()
		c.mu.Lock()
		delete(c.inflight, key)
		c.mu.Unlock()
	}
	return nil
}

// WaitIdle 等待当前已入队的异步图标加载全部完成，供无头 UI 测试精准同步。
func (c *appIconCache) WaitIdle() {
	if c == nil {
		return
	}
	c.wg.Wait()
}

func (c *appIconCache) worker() {
	for key := range c.queue {
		c.loadOne(key)
		c.wg.Done()
	}
}

func (c *appIconCache) loadOne(key appIconKey) {
	raw, err := platform.FileIcon(key.path, appIconPixelSize)
	var bmp *ui.Bitmap
	if err == nil && len(raw) > 0 {
		bmp, err = ui.DecodeBitmapScaled(raw, appIconPixelSize)
	}

	c.mu.Lock()
	delete(c.inflight, key)
	c.tick++
	if err != nil || bmp == nil {
		c.items[key] = &cachedAppIcon{failed: true, lastUsed: c.tick}
	} else {
		c.items[key] = &cachedAppIcon{bmp: bmp, lastUsed: c.tick}
	}
	c.evictIfNeededLocked(key)
	c.mu.Unlock()

	if bmp != nil && c.onReady != nil {
		c.onReady()
	}
}

func (c *appIconCache) evictIfNeededLocked(keep appIconKey) {
	if len(c.items) <= maxCachedAppIcons {
		return
	}
	var oldestKey appIconKey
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
