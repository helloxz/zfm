package zfmui

import (
	"sync"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/platform"
)

const (
	// 32px 对应原生菜单 16×16pt 在 2x Retina 屏下的高清像素尺寸（与 mygo.NewMenuIcon 推荐尺寸一致）。
	menuIconPixelSize  = 32
	maxCachedMenuIcons = 256
	menuIconQueueCap   = 128
)

var (
	menuIconBuilderMu sync.RWMutex
	menuIconBuilderFn func(png []byte) (ui.MenuIcon, error)

	menuIconSVGBuilderMu sync.RWMutex
	menuIconSVGBuilderFn func(svg *ui.SVG) (ui.MenuIcon, error)
)

// SetMenuIconBuilder 允许入口层注入宿主菜单图标构造器（mygo.NewMenuIcon），保持 internal/ui 不直接依赖顶层 mygo 包。
func SetMenuIconBuilder(fn func(png []byte) (ui.MenuIcon, error)) {
	menuIconBuilderMu.Lock()
	menuIconBuilderFn = fn
	menuIconBuilderMu.Unlock()
}

func getMenuIconBuilder() func(png []byte) (ui.MenuIcon, error) {
	menuIconBuilderMu.RLock()
	fn := menuIconBuilderFn
	menuIconBuilderMu.RUnlock()
	return fn
}

// SetMenuIconSVGBuilder 允许入口层注入「内嵌 SVG → 原生菜单图标」的构造器（mygo.NewMenuIconSVG），
// 与 SetMenuIconBuilder 同样只为隔离顶层 mygo 包。
// 系统层面拿不到正确图标时（典型场景：Windows 的终端项，wt.exe 只是 MSIX 应用执行别名，
// Shell 只能返回和 cmd.exe 一样的通用控制台图标），菜单改用它画内置 Tabler 矢量图标。
func SetMenuIconSVGBuilder(fn func(svg *ui.SVG) (ui.MenuIcon, error)) {
	menuIconSVGBuilderMu.Lock()
	menuIconSVGBuilderFn = fn
	menuIconSVGBuilderMu.Unlock()
}

func getMenuIconSVGBuilder() func(svg *ui.SVG) (ui.MenuIcon, error) {
	menuIconSVGBuilderMu.RLock()
	fn := menuIconSVGBuilderFn
	menuIconSVGBuilderMu.RUnlock()
	return fn
}

type cachedMenuIcon struct {
	icon     ui.MenuIcon
	failed   bool
	lastUsed uint64
}

// menuIconCache 异步加载并缓存「在…中打开」与「打开方式」菜单中的原生应用图标（16pt）：
// 菜单打开帧仅做 O(1) 内存查表，PNG 获取与 NewMenuIcon 转换全部在后台 worker 完成，绝不阻塞 UI 线程。
type menuIconCache struct {
	onReady   func()
	startOnce sync.Once
	queue     chan string
	wg        sync.WaitGroup

	mu       sync.Mutex
	items    map[string]*cachedMenuIcon
	inflight map[string]struct{}
	tick     uint64
}

func newMenuIconCache(onReady func()) *menuIconCache {
	return &menuIconCache{
		onReady:  onReady,
		queue:    make(chan string, menuIconQueueCap),
		items:    make(map[string]*cachedMenuIcon, 24),
		inflight: make(map[string]struct{}, 16),
	}
}

// Prefetch 在后台预热一组应用路径的菜单图标，确保用户首次右键或展开弹出菜单时即可直接看到完整图标。
func (c *menuIconCache) Prefetch(paths []string) {
	if c == nil || !platform.HasFileIconHandler() || getMenuIconBuilder() == nil {
		return
	}
	for _, p := range paths {
		if p != "" {
			_ = c.Get(p)
		}
	}
}

// Get 尝试从内存缓存读取应用菜单图标；未命中时非阻塞投递后台加载任务并立即返回 nil。
func (c *menuIconCache) Get(appPath string) ui.MenuIcon {
	if c == nil || appPath == "" || !platform.HasFileIconHandler() || getMenuIconBuilder() == nil {
		return nil
	}

	c.mu.Lock()
	if entry, ok := c.items[appPath]; ok {
		c.tick++
		entry.lastUsed = c.tick
		icon := entry.icon
		c.mu.Unlock()
		return icon
	}
	if _, busy := c.inflight[appPath]; busy {
		c.mu.Unlock()
		return nil
	}
	c.inflight[appPath] = struct{}{}
	c.mu.Unlock()

	c.startOnce.Do(func() {
		go c.worker()
	})

	c.wg.Add(1)
	select {
	case c.queue <- appPath:
	default:
		c.wg.Done()
		c.mu.Lock()
		delete(c.inflight, appPath)
		c.mu.Unlock()
	}
	return nil
}

// Failed 报告某个应用路径的菜单图标是否已确认加载失败：
// 与「仍在后台加载」区分开，后者返回 nil 图标只是本帧还没命中，稍后会自动出现；
// 只有确认失败时才值得回退到内嵌矢量图标，避免每次打开菜单都先闪一个占位图标。
func (c *menuIconCache) Failed(appPath string) bool {
	if c == nil || appPath == "" {
		return false
	}
	c.mu.Lock()
	entry, ok := c.items[appPath]
	c.mu.Unlock()
	return ok && entry.failed
}

// WaitIdle 等待所有已入队的菜单图标后台加载任务完成，供无头 UI 测试精准同步。
func (c *menuIconCache) WaitIdle() {
	if c == nil {
		return
	}
	c.wg.Wait()
}

func (c *menuIconCache) worker() {
	for appPath := range c.queue {
		c.loadOne(appPath)
		c.wg.Done()
	}
}

func (c *menuIconCache) loadOne(appPath string) {
	builder := getMenuIconBuilder()
	var icon ui.MenuIcon
	var err error
	if builder != nil {
		var raw []byte
		raw, err = platform.FileIcon(appPath, menuIconPixelSize)
		if err == nil && len(raw) > 0 {
			icon, err = builder(raw)
		}
	}

	c.mu.Lock()
	delete(c.inflight, appPath)
	c.tick++
	if err != nil || icon == nil {
		c.items[appPath] = &cachedMenuIcon{failed: true, lastUsed: c.tick}
	} else {
		c.items[appPath] = &cachedMenuIcon{icon: icon, lastUsed: c.tick}
	}
	c.evictIfNeededLocked(appPath)
	c.mu.Unlock()

	if icon != nil && c.onReady != nil {
		c.onReady()
	}
}

func (c *menuIconCache) evictIfNeededLocked(keep string) {
	if len(c.items) <= maxCachedMenuIcons {
		return
	}
	var oldestKey string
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
	if oldestKey != "" {
		delete(c.items, oldestKey)
	}
}

// builtinMenuIcons 缓存由内嵌 Tabler SVG 光栅化出的菜单图标，每个图标只构造一次：
// 菜单每次打开只做一次 map 查表，栅格化不在菜单构建帧内发生（渲染帧零重计算红线）。
// 失败结果同样缓存，避免每次打开菜单都重试同一次必然失败的构造。
var (
	builtinMenuIconMu sync.Mutex
	builtinMenuIcons  = make(map[icons.Name]ui.MenuIcon, 4)
)

// builtinMenuIcon 返回内嵌矢量图标的原生菜单图标；未注入 SVG 构造器时返回 nil。
func builtinMenuIcon(name icons.Name) ui.MenuIcon {
	builder := getMenuIconSVGBuilder()
	if builder == nil {
		return nil
	}
	builtinMenuIconMu.Lock()
	defer builtinMenuIconMu.Unlock()
	if icon, ok := builtinMenuIcons[name]; ok {
		return icon
	}
	var icon ui.MenuIcon
	if svg := icons.Get(name); svg != nil {
		if built, err := builder(svg); err == nil && built != nil && built.PlatformMenuIcon() != nil {
			icon = built
		}
	}
	builtinMenuIcons[name] = icon
	return icon
}

// resetBuiltinMenuIcons 清空内嵌菜单图标缓存，供无头测试在切换 SVG 构造器后重新栅格化。
func resetBuiltinMenuIcons() {
	builtinMenuIconMu.Lock()
	builtinMenuIcons = make(map[icons.Name]ui.MenuIcon, 4)
	builtinMenuIconMu.Unlock()
}
