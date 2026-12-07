package zfmui

import (
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/theme"
)

// windowAppProbeCooldown 限制窗口切回前台时重扫本机已安装应用与外部编辑器的最小间隔，
// 避免频繁 Alt/Cmd+Tab 切换窗口反复触发全量应用目录扫描（磁盘卷挂载仍每次即时刷新）。
const windowAppProbeCooldown = 3 * time.Minute

// dirScrollPos 记录单个目录离开时的视口滚动位置与选中锚点，用于返回/前进/回到上级时恢复位置。
type dirScrollPos struct {
	anchorPath   string  // 详细列表视口首行锚点路径
	anchorIdx    int     // 详细列表视口首行索引兜底
	gridScrollY  float32 // 网格视图精确像素滚动位置
	selectedPath string  // 离开目录时的选中条目路径
	lastUsed     uint64  // LRU 序号，用于限制每个面板最多缓存 32 个目录位置
}

const maxSavedDirPositions = 32

type gridCardHit struct {
	index int
	path  string
	rect  ui.Rect
}

// paneViewState 保存单个 Pane 在 UI 层的瞬态控件状态（列表/网格滚动、共享多选、列宽、输入框句柄与路径索引）。
// 独立于 core.PaneState，保证 core 层零 UI 依赖；关闭 Tab 时同步清理以释放内存。
type paneViewState struct {
	// table / grid / gridScroll 指向 AppView 的常驻槽位控件句柄：
	// 切换或新建 Tab 时复用同一底层虚拟化视图与已测量宽高，彻底避免首帧重建导致的列数与滚动条跳闪。
	table              *ui.ListState
	grid               *ui.GridState
	gridScroll         *ui.ScrollState
	savedTableFirst    int
	savedGridScrollY   float32
	hasSavedTabScroll  bool
	selection          ui.Selection[string]
	sort               ui.SortOrder
	pathHandle         ui.Handle
	searchHandle       ui.Handle
	renameHandle       ui.Handle
	lastNavVersion     uint64
	lastVersion        uint64
	lastViewMode       core.ViewMode
	activePath         string                  // 当前屏幕实际渲染的目录路径
	pendingRestorePath string                  // 等待异步加载完成后恢复滚动位置的目录路径
	dirMemory          map[string]dirScrollPos // 有界目录滚动位置记忆表
	memTick            uint64
	// entryIndex 仅在 pane.Version 变化时重建一次，使状态栏统计选中大小保持 O(已选数) 而非每帧扫描全目录。
	entryIndex map[string]int
	// gridRect / gridCardHits 复用切片缓存当前视口可见网格卡片的窗口坐标，用于右键按下瞬间提前切换选中高亮。
	gridRect     ui.Rect
	gridCardHits []gridCardHit
	// 路径补全下拉的滚动状态：滚动期间暂停悬停底色，避免内容从静止指针下经过时背景条逐帧跳变
	// （MyGo 的 ComboboxBase 把鼠标悬停与键盘高亮合成同一索引，滚动会让它随内容反复换行）。
	suggestScroll   ui.ScrollState
	suggestScrollY  float32
	suggestScrollAt time.Time // 最近一次滚动偏移变化的时间，用于覆盖滚轮/触控板的逐帧减速动画
}

// selectedStats 在 O(已选数量) 内计算当前可视列表中被选中条目的数量与文件总字节数。
func (pv *paneViewState) selectedStats(pane *core.PaneState) (count int, totalBytes int64) {
	if pane == nil || pv.selection.Len() == 0 {
		return 0, 0
	}
	if pv.lastVersion != pane.Version || pv.entryIndex == nil {
		pv.rebuildIndex(pane)
	}
	for path := range pv.selection.All() {
		idx, ok := pv.entryIndex[path]
		if !ok || idx >= len(pane.Visible) {
			continue
		}
		e := pane.Visible[idx]
		count++
		if !e.IsDir {
			totalBytes += e.Size
		}
	}
	return count, totalBytes
}

func (pv *paneViewState) rebuildIndex(pane *core.PaneState) {
	pv.lastVersion = pane.Version
	if len(pane.Visible) == 0 {
		clear(pv.entryIndex)
		return
	}
	if pv.entryIndex == nil {
		pv.entryIndex = make(map[string]int, len(pane.Visible))
	} else {
		clear(pv.entryIndex)
	}
	for i, e := range pane.Visible {
		pv.entryIndex[e.Path] = i
	}
}

// prepareScrollForRender 在目录异步加载完成后执行一次性的位置与选中态恢复。
// 返回 true 表示本帧刚下发滚动恢复请求，调用方应跳过本帧末的 recordScroll，待布局生效后再采样。
func (pv *paneViewState) prepareScrollForRender(pane *core.PaneState, mode core.ViewMode) bool {
	if pane == nil || pane.Loading || len(pane.Visible) == 0 {
		return false
	}
	if pv.pendingRestorePath != "" && pv.pendingRestorePath == pane.Path {
		pos, ok := pv.dirMemory[pane.Path]
		pv.pendingRestorePath = ""
		pv.activePath = pane.Path
		if !ok {
			return false
		}

		// 重建当前目录路径索引，O(1) 定位锚点行与之前选中的文件夹
		if pv.lastVersion != pane.Version || pv.entryIndex == nil {
			pv.rebuildIndex(pane)
		}

		// 1. 恢复之前选中条目（例如进入 A1 后返回 A，A1 仍处于高亮态）
		if pos.selectedPath != "" {
			if idx, found := pv.entryIndex[pos.selectedPath]; found {
				pane.SelectedRow = idx
				pv.selection.Clear()
				pv.selection.Add(pos.selectedPath)
			}
		}

		// 2. 计算锚点行号（优先按条目路径匹配，目录略有增删时依然精准，否则回退到旧索引）
		anchorIdx := pos.anchorIdx
		if pos.anchorPath != "" {
			if idx, found := pv.entryIndex[pos.anchorPath]; found {
				anchorIdx = idx
			}
		}
		if anchorIdx < 0 {
			anchorIdx = 0
		} else if anchorIdx >= len(pane.Visible) {
			anchorIdx = len(pane.Visible) - 1
		}

		// 3. 恢复滚动位置（列表按首行锚点，网格优先精确像素 Y 偏移）
		if mode == core.ViewGrid {
			if pos.gridScrollY > 0 {
				pv.gridScroll.Y = pos.gridScrollY
			} else if anchorIdx > 0 {
				pv.grid.ScrollTo(anchorIdx, ui.Start)
			}
		} else if anchorIdx > 0 {
			pv.table.ScrollTo(anchorIdx, ui.Start)
		}
		return true
	}

	if pv.activePath != pane.Path {
		pv.activePath = pane.Path
	}
	return false
}

// recordScroll 在每帧渲染完稳定目录后记录当前滚动位置（O(1)、零切片分配），供后续返回时恢复。
func (pv *paneViewState) recordScroll(pane *core.PaneState, mode core.ViewMode) {
	if pane == nil || pane.Loading || len(pane.Visible) == 0 {
		return
	}
	if pv.activePath != pane.Path || pv.pendingRestorePath != "" {
		return
	}
	if pv.dirMemory == nil {
		pv.dirMemory = make(map[string]dirScrollPos, 8)
	}

	prev, exists := pv.dirMemory[pane.Path]
	next := prev

	if mode == core.ViewGrid {
		next.gridScrollY = pv.gridScroll.Y
	} else {
		first, _ := pv.table.Visible()
		if first >= 0 && first < len(pane.Visible) {
			next.anchorIdx = first
			next.anchorPath = pane.Visible[first].Path
		}
	}

	if pane.SelectedRow >= 0 && pane.SelectedRow < len(pane.Visible) {
		next.selectedPath = pane.Visible[pane.SelectedRow].Path
	} else {
		next.selectedPath = ""
	}

	// 静态帧若滚动位置与选中锚点均未变化，跳过 map 写入
	if exists &&
		next.anchorIdx == prev.anchorIdx &&
		next.anchorPath == prev.anchorPath &&
		next.gridScrollY == prev.gridScrollY &&
		next.selectedPath == prev.selectedPath {
		return
	}

	pv.memTick++
	next.lastUsed = pv.memTick
	pv.dirMemory[pane.Path] = next

	// 严格限制每面板位置记忆上限，超出时淘汰最久未访问目录
	if len(pv.dirMemory) > maxSavedDirPositions {
		var oldestKey string
		var oldestTick uint64 = ^uint64(0)
		for k, v := range pv.dirMemory {
			if k == pane.Path {
				continue
			}
			if v.lastUsed < oldestTick {
				oldestTick = v.lastUsed
				oldestKey = k
			}
		}
		if oldestKey != "" {
			delete(pv.dirMemory, oldestKey)
		}
	}
}

// AppView 负责将纯业务状态（core.AppState）按方案 A 渲染为 MyGo 原生界面。
// 不直接持有底层窗口句柄，便于单元测试（ui.NewTester）与跨平台复用。
type AppView struct {
	state            *core.AppState
	paneViews        map[uint64]*paneViewState
	nativeIcons      *nativeIconCache
	menuIcons        *menuIconCache
	thumbs           *imageThumbCache
	lastMenuAppsVer  uint64
	slotTable        ui.ListState
	slotGrid         ui.GridState
	slotGridScroll   ui.ScrollState
	activeSlotPaneID uint64
	focusWorkspace   bool // 切 Tab 或切换视图后一次性将键盘焦点归还给当前文件视图
	tabScroll        ui.ScrollState
	lastActiveTabID  int
	windowActiveSet  bool
	lastWindowActive bool
	lastAppProbeAt   time.Time
	editorView       editorViewState
	imageViewerView  imageViewerViewState
	// takeOverConfirm 记录「接管访达打开」的首次确认是否展开（UI 瞬态，不落盘）。
	takeOverConfirm bool
	// AppVersion 是启动时缓存的版本号，供设置/关于弹窗在渲染帧零 I/O 读取。
	AppVersion string
	// OnCheckUpdates 触发手动检查更新；由入口层注入 mygo 原生更新插件的 CheckForUpdates。
	// 为 nil 时关于弹窗不显示检查更新按钮（例如单元测试）。
	OnCheckUpdates func()
	// OnThemeChange 在用户手动切换暗/亮色时触发，供入口层同步系统窗口标题栏按钮外观。
	OnThemeChange func(mode theme.Mode)
}

// versionText 返回带 v 前缀的版本号；开发版无版本信息时显示 dev。
func (v *AppView) versionText() string {
	if v.AppVersion == "" {
		return "dev"
	}
	return "v" + v.AppVersion
}

// NewAppView 创建主界面渲染控制器。
func NewAppView(state *core.AppState, onThemeChange func(mode theme.Mode)) *AppView {
	return &AppView{
		state:          state,
		paneViews:      make(map[uint64]*paneViewState),
		nativeIcons:    newNativeIconCache(state.Wake),
		menuIcons:      newMenuIconCache(state.Wake),
		thumbs:         newImageThumbCache(state.Wake),
		lastAppProbeAt: time.Now(),
		OnThemeChange:  onThemeChange,
	}
}

// HandleCloseCommand 响应原生菜单栏「关闭标签页 (Cmd+W)」：
// 若内置图片查看器、文本编辑器、关于或设置弹窗处于打开态则优先安全关闭弹窗，否则关闭当前激活标签页。
func (v *AppView) HandleCloseCommand() {
	if v.state.ImageViewer.Open {
		v.closeImageViewer()
		return
	}
	if v.state.Editor.Open {
		if !v.editorView.unsavedConfirm {
			v.requestCloseEditor()
		}
		return
	}
	if v.state.Properties.Open {
		v.state.CloseProperties()
		return
	}
	if v.state.AboutOpen {
		v.state.AboutOpen = false
		return
	}
	if v.state.SettingsOpen {
		v.state.SettingsOpen = false
		return
	}
	if v.state.DeleteConfirmOpen {
		return
	}
	if tb := v.state.ActiveTab(); tb != nil {
		v.state.CloseTab(tb.ID)
	}
}

// View 是 MyGo 每帧调用的声明式渲染入口。
// 注意：渲染帧内仅读取内存状态与静态缓存，严禁执行阻塞磁盘 I/O 或高频大对象分配。
func (v *AppView) View(c *ui.Context) {
	// 窗口从后台重新激活时，即时异步刷新系统挂载卷列表（感知新挂载的 DMG / 移动盘）；
	// 已安装应用与外部打开目标变化极少，按冷却间隔节流，避免每次切回窗口重复全量扫描应用目录。
	active := c.WindowActive()
	if !v.windowActiveSet {
		v.windowActiveSet = true
		v.lastWindowActive = active
	} else if !v.lastWindowActive && active {
		v.lastWindowActive = true
		v.state.RefreshVolumesAsync()
		if v.lastAppProbeAt.IsZero() || time.Since(v.lastAppProbeAt) >= windowAppProbeCooldown {
			v.lastAppProbeAt = time.Now()
			v.state.RefreshOpenInTargetsAsync()
			v.state.RefreshInstalledAppsAsync()
		}
	} else {
		v.lastWindowActive = active
	}

	// 主线程每帧先批量消费已完成的后台目录扫描、文件操作结果与 Toast 提示
	v.state.DrainAsync()
	// 当后台探测到新的外部打开目标或本机应用列表时，一次性异步预热菜单 16pt 应用图标
	if v.state.MenuAppsVersion != v.lastMenuAppsVer {
		v.lastMenuAppsVer = v.state.MenuAppsVersion
		v.menuIcons.Prefetch(v.state.OpenWithCandidateAppPaths())
	}
	for _, n := range v.state.DrainToasts() {
		kind := "success"
		if n.IsError {
			kind = "error"
		}
		c.AddToast(ui.Toast{Title: n.Title, Description: n.Desc, Type: kind})
	}

	// 解析当前生效色板（零分配返回静态单例）并注入 MyGo 内置控件主题
	systemDark := c.Theme().Dark
	pal := theme.Resolve(v.state.ThemeMode, systemDark)
	c.SetTheme(pal.UI)

	// 回收已关闭 Tab 对应的控件缓存
	v.prunePaneViews()

	bar := c.TitleBar()
	pane := v.state.ActivePane()
	pv := v.paneViewFor(pane)

	// 若后台新建/重命名完成后定位了目标行，同步高亮到共享多选集并滚入视口
	if pane != nil && pv != nil && pane.FocusRename && pane.SelectedRow >= 0 && pane.SelectedRow < len(pane.Visible) {
		targetPath := pane.Visible[pane.SelectedRow].Path
		pv.selection.Clear()
		pv.selection.Add(targetPath)
		if v.state.ViewMode == core.ViewGrid {
			pv.grid.ScrollIntoView(pane.SelectedRow)
		} else {
			pv.table.ScrollIntoView(pane.SelectedRow)
		}
	}

	// 处理全局导航、文件操作与标签页快捷键
	v.handleGlobalShortcuts(c, pane, pv)

	// 方案 A 顶层结构：左侧通栏边栏 + 右侧一体化主工作区（顶栏 Tab + 工具栏 + 内容区 + 状态栏）
	ui.Row(c).
		Fill().
		AlignItems(ui.Stretch).
		Background(pal.CanvasBg).
		Children(func() {
			v.renderSidebar(c, pal, bar)

			ui.Column(c).
				Grow(1).
				MinWidth(0).
				AlignItems(ui.Stretch).
				Children(func() {
					v.renderTabBar(c, pal, bar)
					// 若 Tab 栏当帧触发了新建/切换/关闭标签页，立刻同步本帧的激活面板与复用槽位，避免错位半帧
					pane = v.state.ActivePane()
					pv = v.paneViewFor(pane)
					v.syncSlotPane(pane, pv)
					v.renderToolbar(c, pal, pane, pv)
					v.renderWorkspace(c, pal, pane, pv)
					v.renderStatusBar(c, pal, pane, pv)
				})
		})

	// 模态弹窗覆盖层：设置/关于弹窗 + 显示简介/属性弹窗 + 永久删除二次确认弹窗 + 内置文本编辑器弹窗 + 内置图片查看器弹窗
	v.renderSettingsModal(c, pal)
	v.renderAboutModal(c, pal)
	v.renderPropertiesModal(c, pal)
	v.renderDeleteConfirmModal(c, pal)
	v.renderTextEditorModal(c, pal)
	v.renderImageViewerModal(c, pal)
}

func (v *AppView) paneViewFor(pane *core.PaneState) *paneViewState {
	if pane == nil {
		return nil
	}
	pv := v.paneViews[pane.ID]
	if pv == nil {
		pv = &paneViewState{
			table:          &v.slotTable,
			grid:           &v.slotGrid,
			gridScroll:     &v.slotGridScroll,
			lastNavVersion: pane.NavVersion,
			lastViewMode:   v.state.ViewMode,
		}
		v.paneViews[pane.ID] = pv
	}
	// 切换目录时清空旧目录的选中集合：若目标目录有历史滚动记忆则等待异步加载后恢复，否则回到顶部
	if pv.lastNavVersion != pane.NavVersion {
		pv.lastNavVersion = pane.NavVersion
		pv.selection.Clear()
		clear(pv.entryIndex)
		pv.activePath = ""
		pv.hasSavedTabScroll = false

		if _, remembered := pv.dirMemory[pane.Path]; remembered {
			pv.pendingRestorePath = pane.Path
		} else {
			pv.pendingRestorePath = ""
			pv.table.ScrollTo(0, ui.Start)
			pv.grid.ScrollTo(0, ui.Start)
			pv.gridScroll.Y = 0
		}
	}
	return pv
}

// syncSlotPane 在激活 Tab 切换时保存离开 Tab 的视口滚动位置，并为目标 Tab 恢复滚动位置；
// 由于底层始终复用同一个 slotTable / slotGrid，切换或新建 Tab 时不会丢弃已测量的容器宽高，彻底消除首帧列数/滚动条跳闪。
func (v *AppView) syncSlotPane(pane *core.PaneState, pv *paneViewState) {
	if pane == nil || pv == nil || v.activeSlotPaneID == pane.ID {
		return
	}
	prevPaneID := v.activeSlotPaneID
	if prevPaneID != 0 {
		if oldPV := v.paneViews[prevPaneID]; oldPV != nil {
			first, _ := v.slotTable.Visible()
			if first < 0 {
				first = 0
			}
			oldPV.savedTableFirst = first
			oldPV.savedGridScrollY = v.slotGridScroll.Y
			oldPV.hasSavedTabScroll = true
		}
		// 切换/新建 Tab 后自动把键盘焦点交还给当前文件工作区（与 macOS Finder 一致）：
		// 保持网格选中项为蓝色活跃高亮，并立即可用方向键/回车继续操作。
		v.focusWorkspace = true
	}
	v.activeSlotPaneID = pane.ID
	if pv.hasSavedTabScroll {
		v.slotTable.ScrollTo(pv.savedTableFirst, ui.Start)
		v.slotGridScroll.Y = pv.savedGridScrollY
	} else {
		// 仅当当前视口未处于顶部时才归零，避免顶部新建 Tab 触发多余的滚动重排
		if first, _ := v.slotTable.Visible(); first > 0 {
			v.slotTable.ScrollTo(0, ui.Start)
		}
		if v.slotGridScroll.Y != 0 {
			v.slotGrid.ScrollTo(0, ui.Start)
			v.slotGridScroll.Y = 0
		}
	}
}

func (v *AppView) prunePaneViews() {
	if len(v.paneViews) == 0 {
		return
	}
	// 直接校验每个缓存键是否仍属于活跃标签页（通常仅数个键，纳秒级），确保关闭 Tab 后首帧立即释放其视图缓存
	for id := range v.paneViews {
		if !v.hasPane(id) {
			delete(v.paneViews, id)
		}
	}
}

func (v *AppView) hasPane(id uint64) bool {
	for _, tb := range v.state.Tabs {
		for _, p := range tb.Panes {
			if p.ID == id {
				return true
			}
		}
	}
	return false
}

func (v *AppView) handleGlobalShortcuts(c *ui.Context, pane *core.PaneState, pv *paneViewState) {
	// 内置文本编辑器或图片查看器打开时独占键盘输入，避免全局文件管理器快捷键误触发
	if v.state.Editor.Open || v.state.ImageViewer.Open {
		return
	}
	// 属性弹窗为应用级模态，Esc 与关闭按钮由弹窗自身处理，避免全局文件快捷键误触发
	if v.state.Properties.Open {
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyComma) {
		v.state.ToggleSettings()
	}
	if v.state.SettingsOpen || v.state.AboutOpen || v.state.DeleteConfirmOpen {
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyT) {
		v.state.NewTab("")
	}
	if c.Shortcut(ui.Cmd, ui.KeyW) {
		if tb := v.state.ActiveTab(); tb != nil {
			v.state.CloseTab(tb.ID)
		}
	}
	if c.Shortcut(ui.Cmd, ui.KeyL) {
		v.state.StartEditPath()
	}
	if c.Shortcut(ui.Cmd, ui.KeyF) {
		v.state.FocusSearchBox()
	}
	if c.Shortcut(ui.Cmd, ui.KeyR) {
		v.state.RefreshCurrent()
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyN) {
		v.state.CreateNewFolder()
	}
	if c.Shortcut(ui.Cmd, ui.Key1) {
		v.state.SetViewMode(core.ViewList)
	}
	if c.Shortcut(ui.Cmd, ui.Key2) {
		v.state.SetViewMode(core.ViewGrid)
	}

	// 当焦点位于文本输入框（路径编辑 / 过滤框 / 行内重命名）时，避免劫持复制粘贴删除等文本快捷键
	if c.FocusTakesText() {
		return
	}

	// 显示简介 / 属性：与访达一致使用 Cmd+I（Windows 为 Ctrl+I），仅作用于当前选中行
	if c.Shortcut(ui.Cmd, ui.KeyI) {
		if pane != nil && pane.SelectedRow >= 0 && pane.SelectedRow < len(pane.Visible) {
			v.state.OpenProperties(pane.Visible[pane.SelectedRow])
		}
		return
	}

	if c.Shortcut(ui.Cmd, ui.KeyUp) {
		v.state.GoUpCurrent()
	}
	if c.Shortcut(0, ui.KeyF2) && pane != nil && pane.SelectedRow >= 0 && pane.SelectedRow < len(pane.Visible) {
		e := pane.Visible[pane.SelectedRow]
		v.state.StartRename(e.Path, e.Name)
	}
	if (c.Shortcut(ui.Cmd, ui.KeyE) || c.Shortcut(0, ui.KeyF4)) && pane != nil && pane.SelectedRow >= 0 && pane.SelectedRow < len(pane.Visible) {
		e := pane.Visible[pane.SelectedRow]
		if fsops.CanEditEntry(e) {
			v.state.OpenTextEditor(e, pane.IsTrash() || pane.IsVirtualTrash())
		}
	}
	// 先匹配带修饰键的「复制路径」（Opt+Cmd+C / Ctrl+Shift+C），再匹配普通复制（Cmd/Ctrl+C）
	cpMod, cpKey := copyPathShortcut()
	if c.Shortcut(cpMod, cpKey) {
		if pane != nil && !pane.IsVirtualTrash() {
			v.state.CopyPathText(selectedPaths(pane, pv))
		}
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyC) {
		v.state.CopyPaths(selectedPaths(pane, pv))
	}
	if c.Shortcut(ui.Cmd, ui.KeyX) {
		v.state.CutPaths(selectedPaths(pane, pv))
	}
	if c.Shortcut(ui.Cmd, ui.KeyV) {
		v.state.PasteIntoCurrent()
	}
	// 先匹配带 Shift 的永久删除，再匹配默认移入回收站，避免修饰键顺序冲突
	pMod, pKey := permDeleteShortcut()
	if c.Shortcut(pMod, pKey) {
		v.state.RequestPermanentDelete(selectedPaths(pane, pv))
		return
	}
	tMod, tKey := trashShortcut()
	if c.Shortcut(tMod, tKey) {
		v.state.TrashPaths(selectedPaths(pane, pv))
	}
}
