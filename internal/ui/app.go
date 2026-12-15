package zfmui

import (
	"path/filepath"
	"time"

	"github.com/egoist/mygo/transfer"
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
	table                *ui.ListState
	grid                 *ui.GridState
	gridScroll           *ui.ScrollState
	savedTableFirst      int
	savedGridScrollY     float32
	hasSavedTabScroll    bool
	selection            ui.Selection[string]
	sort                 ui.SortOrder
	pathHandle           ui.Handle
	searchHandle         ui.Handle
	renameHandle         ui.Handle
	lastNavVersion       uint64
	lastVersion          uint64
	lastViewMode         core.ViewMode
	activePath           string                  // 当前屏幕实际渲染的目录路径
	pendingRestorePath   string                  // 等待异步加载完成后恢复滚动位置的目录路径
	pendingResetScroll   bool                    // 切到无记忆目录时延迟到首次非空渲染再复位顶部，避免空目录留下未消费的 ScrollTo(0)
	pendingGridY         float32                 // 网格视图恢复目标 Y（用于在同帧未 prune 被旧目录 MaxY 钳制时下一帧补正一次）
	awaitingScrollLayout bool                    // 本帧刚下发滚动恢复/复位请求，等待 layout + paint 完成后再允许 recordScroll 采样
	dirMemory            map[string]dirScrollPos // 有界目录滚动位置记忆表
	memTick              uint64
	// entryIndex 仅在 pane.Version 变化时重建一次，使状态栏统计选中大小保持 O(已选数) 而非每帧扫描全目录。
	entryIndex map[string]int
	// gridRect / gridCardHits 复用切片缓存当前视口可见网格卡片的窗口坐标，用于右键预选中与空白区框选判定。
	gridRect     ui.Rect
	gridCardHits []gridCardHit
	// listRect 与可见行上下边界缓存，用于列表视图底部空白区框选判定与行区间反推。
	listRect          ui.Rect
	listFirstRowIdx   int
	listFirstRowTop   float32
	listLastRowBottom float32
	listHasRowBounds  bool
	// marquee 维护空白区左键拖拽框选的状态机（网格与列表共用）。
	marquee marqueeState
	// jumpTopShown / jumpBottomShown 是右侧悬浮「回顶 / 到底」按钮的上一帧显隐状态，
	// 仅用于阈值滞回，避免滚动停在临界位置时控件反复淡入淡出。
	jumpTopShown    bool
	jumpBottomShown bool
	// 路径补全下拉的滚动状态：滚动期间暂停悬停底色，避免内容从静止指针下经过时背景条逐帧跳变
	// （MyGo 的 ComboboxBase 把鼠标悬停与键盘高亮合成同一索引，滚动会让它随内容反复换行）。
	suggestScroll   ui.ScrollState
	suggestScrollY  float32
	suggestScrollAt time.Time // 最近一次滚动偏移变化的时间，用于覆盖滚轮/触控板的逐帧减速动画
	// 拖拽投放悬停的文件夹路径（用于列表多列整行联动高亮）与网格多选拖拽复用路径缓冲。
	dragHoverFolderPath string
	dragPathsBuf        []string

	// 大选区状态栏统计缓存（>64 项时生效）：避免 Cmd+A 全选大目录后每帧遍历整个选中集。
	selStatsValid   bool
	selStatsDirty   bool
	selStatsVersion uint64
	selStatsRawLen  int
	selStatsCount   int
	selStatsBytes   int64
}

const (
	// selStatsCacheThreshold 超过该选区数量时启用状态栏选中统计缓存，小选区直接 O(k) 计算保证零误差。
	selStatsCacheThreshold = 64
	// largeMapResetThreshold 切目录时超过该规模的 map 直接重建以释放底层哈希桶，防止大目录内存长期常驻。
	largeMapResetThreshold = 512
)

func (pv *paneViewState) markSelectionDirty() {
	pv.selStatsDirty = true
}

// listBodyTop 返回详细列表第 0 行顶部相对于 Table 容器左上角的 Y 偏移（自动扣除表头与分割线高度）。
func (pv *paneViewState) listBodyTop() float32 {
	if !pv.listHasRowBounds {
		return 0
	}
	return (pv.listFirstRowTop - pv.listRect.Y) - float32(pv.listFirstRowIdx)*listRowHeight
}

// selectedStats 在 O(已选数量) 内计算当前可视列表中被选中条目的数量与文件总字节数。
// 大选区（>64 项）在目录版本与选中集合未变化时直接命中缓存，避免全选万级目录后每帧重复遍历。
func (pv *paneViewState) selectedStats(pane *core.PaneState) (count int, totalBytes int64) {
	if pane == nil {
		return 0, 0
	}
	selLen := pv.selection.Len()
	if selLen == 0 {
		pv.selStatsValid = false
		pv.selStatsDirty = false
		return 0, 0
	}
	if selLen > selStatsCacheThreshold &&
		pv.selStatsValid &&
		!pv.selStatsDirty &&
		pv.selStatsVersion == pane.Version &&
		pv.selStatsRawLen == selLen {
		return pv.selStatsCount, pv.selStatsBytes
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
	if selLen > selStatsCacheThreshold {
		pv.selStatsValid = true
		pv.selStatsDirty = false
		pv.selStatsVersion = pane.Version
		pv.selStatsRawLen = selLen
		pv.selStatsCount = count
		pv.selStatsBytes = totalBytes
	} else {
		pv.selStatsValid = false
		pv.selStatsDirty = false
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

// prepareScrollForRender 在目录异步加载完成且非空（本帧确定会构建并布局列表/网格）时，
// 执行一次性的位置恢复、首次进目录归零或网格同帧钳制补正。
// 任何滚动请求下发后都会置位 pv.awaitingScrollLayout，直到本帧 layout + paint 完成后才放行 recordScroll，
// 防止 MyGo 同帧多 Pass 期间在布局生效前误采旧偏移覆盖 dirMemory。
func (pv *paneViewState) prepareScrollForRender(c *ui.Context, pane *core.PaneState, mode core.ViewMode) {
	if pane == nil || pane.Loading || len(pane.Visible) == 0 {
		return
	}
	if pv.pendingRestorePath != "" && pv.pendingRestorePath == pane.Path {
		pos, ok := pv.dirMemory[pane.Path]
		pv.pendingRestorePath = ""
		pv.pendingResetScroll = false
		pv.pendingGridY = 0
		pv.activePath = pane.Path
		if !ok {
			return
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
				pv.markSelectionDirty()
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
				// 若目录在点击返回的同一帧 Pass 0→1 之间迅速加载完成，旧 GridView 节点尚未 prune，
				// MyGo 可能按上一个短目录的 contentH 暂时钳制 Y；记录目标并请求下一帧复核一次。
				if pv.gridScroll.MaxY < pos.gridScrollY {
					pv.pendingGridY = pos.gridScrollY
					c.Invalidate()
				}
			} else if anchorIdx > 0 {
				pv.grid.ScrollTo(anchorIdx, ui.Start)
			}
		} else if anchorIdx > 0 {
			pv.table.ScrollTo(anchorIdx, ui.Start)
		}
		pv.awaitingScrollLayout = true
		return
	}

	if pv.pendingResetScroll {
		// 延迟到非空渲染帧才按当前视图模式精准下发 ScrollTo(0)：
		// 既不会在空目录/加载态残留未消费的 req，也不会在列表模式下向未渲染的 GridState 写入悬空请求。
		pv.pendingResetScroll = false
		pv.pendingGridY = 0
		pv.activePath = pane.Path
		if mode == core.ViewGrid {
			pv.grid.ScrollTo(0, ui.Start)
			pv.gridScroll.Y = 0
		} else {
			pv.table.ScrollTo(0, ui.Start)
		}
		pv.awaitingScrollLayout = true
		return
	}

	// 若本帧已由切 Tab（syncSlotsForTab）下发网格恢复目标且旧槽位 MaxY 小于目标，主动请求下一帧复核一次。
	if pv.awaitingScrollLayout && pv.pendingGridY > 0 && mode == core.ViewGrid && pv.gridScroll.MaxY < pv.pendingGridY {
		c.Invalidate()
		return
	}

	// 网格恢复后的单次复核（布局完成后执行）：若上一帧因旧节点未 prune 被短目录 MaxY 钳制，
	// 此时 GridView 已按新目录高度更新了 MaxY，补写一次精确偏移即可无缝归位且不再干涉后续滚动。
	if !pv.awaitingScrollLayout && pv.pendingGridY > 0 {
		targetY := pv.pendingGridY
		pv.pendingGridY = 0
		if mode == core.ViewGrid && pv.gridScroll.MaxY > 0 {
			if targetY > pv.gridScroll.MaxY {
				targetY = pv.gridScroll.MaxY
			}
			diff := pv.gridScroll.Y - targetY
			if diff < -1 || diff > 1 {
				pv.gridScroll.Y = targetY
				pv.awaitingScrollLayout = true
				return
			}
		}
	}

	if pv.activePath != pane.Path {
		pv.activePath = pane.Path
	}
}

// recordScroll 在每帧渲染完稳定目录后记录当前滚动位置（O(1)、零切片分配），供后续返回时恢复。
func (pv *paneViewState) recordScroll(pane *core.PaneState, mode core.ViewMode) {
	if pane == nil || pane.Loading || len(pane.Visible) == 0 {
		return
	}
	if pv.activePath != pane.Path || pv.pendingRestorePath != "" || pv.pendingResetScroll || pv.awaitingScrollLayout {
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

// paneSlot 保存主工作区单个可见槽位（单栏=槽0；左右双栏=槽0/槽1）常驻复用的虚拟化控件句柄，
// 切换 Tab 或开关分栏时复用已测量宽高，彻底消除首帧列数与滚动条跳闪。
type paneSlot struct {
	table      ui.ListState
	grid       ui.GridState
	gridScroll ui.ScrollState
	paneID     uint64
}

// AppView 负责将纯业务状态（core.AppState）按方案 A 渲染为 MyGo 原生界面。
// 不直接持有底层窗口句柄，便于单元测试（ui.NewTester）与跨平台复用。
type AppView struct {
	state                   *core.AppState
	paneViews               map[uint64]*paneViewState
	nativeIcons             *nativeIconCache
	menuIcons                  *menuIconCache
	thumbs                     *imageThumbCache
	lastMenuAppsVer            uint64
	lastPrefetchedOpenWithPath string
	slots                   [2]paneSlot
	sidebarCollapsed        bool
	sidebarWidth            float32               // 侧边栏实际渲染宽度（ui.Split 拖动时直接写入）
	sidebarWidthLastFrame   float32               // 上一帧宽度，用于判断拖动是否已停下
	sidebarWidthDirty       bool                  // 宽度变化后等待一次落盘提交
	focusWorkspace          bool                  // 切 Tab、切分栏或切换视图后一次性将键盘焦点归还给当前激活文件视图
	activeDropHint          dropHint              // 当帧鼠标拖过有效目标时的动作提示（由底部状态栏展示，零布局抖动）
	activeNativeDrag        *fileDragPayload      // 本窗口发起的当前原生系统拖拽元数据，延迟到结束后的下一帧末尾清空
	nativeDragEnded         bool                  // 标记系统拖拽 Done 已触发（Done 早于消费 DropData 的渲染帧执行）
	nativeDragEndedOp       transfer.Operation    // Done 回调报告的最终原生操作结果
	nativeDragDroppedInApp  bool                  // 标记当前原生拖拽是否已在本应用内落盘，用于区分外部移动刷新
	lastNativeDropSuggested transfer.Operation    // 最近一帧原生拖拽悬停的修饰键建议（Option/Ctrl 复制、Cmd/Shift 移动）
	onNativeDragDone        func(transfer.Result) // 复用的原生拖拽结束回调，避免每个可见单元格每帧分配闭包
	disableNativeDrag       bool                  // 仅用于无头测试器模拟窗口内 Press/Move/Release 拖拽，生产环境始终为 false
	tabScroll               ui.ScrollState
	lastActiveTabID         int
	pendingTabMenu          tabMenuAction // 标签右键菜单的延迟操作，避免在 Tab 遍历渲染期间原地缩容
	windowActiveSet         bool
	lastWindowActive        bool
	lastAppProbeAt          time.Time
	editorView              editorViewState
	imageViewerView         imageViewerViewState
	archiveView             archiveModalViewState
	audioBar                audioBarViewState
	// pendingPreview 记录通过空格快速预览打开、等待内容加载完成后自动进入
	// 预览态的路径（UI 瞬态，不落盘）；路径不匹配或弹窗关闭时立即清除。
	// Markdown 走排版预览，其余文本走只读文本预览。
	pendingPreview string
	// pendingSpacePreview 记录本帧空格触发的快速预览，延迟到下一帧开头执行：
	// 若在渲染中直接打开弹窗，本帧仍会注册工作区空格快捷键，下一帧按键会被
	// 路由回文件区而不是弹窗，导致图片查看器无法用空格关闭。
	pendingSpacePreview   bool
	pendingSpacePaneID    uint64
	transferPopoverOpen   bool
	transferPopoverScroll ui.ScrollState
	visibleTransfersBuf   []core.TransferTask
	visibleDeletesBuf     []core.DeleteTask
	// takeOverConfirm 记录「接管访达打开」的首次确认是否展开（UI 瞬态，不落盘）。
	takeOverConfirm bool
	// 设置弹窗内容区的滚动与快速访问分组的折叠态（UI 瞬态，不落盘）。
	settingsScroll               ui.ScrollState
	settingsWasOpen              bool
	quickAccessSettingsCollapsed bool
	// logs 是本地日志弹窗的界面态（快照、筛选与展开行）。
	logs logsViewState
	// imgURLModal 保存独立「图床设置」弹窗的草稿与瞬态（取消时丢弃，保存时写回核心状态）。
	imgURLModal imgURLModalState
	// 侧边栏收藏的行内重命名瞬态（不落盘，关闭即释放）。
	bookmarkRenameID     string
	bookmarkRenameText   string
	bookmarkRenameFocus  bool
	bookmarkRenameHandle ui.Handle
	// pendingBookmarkMove 暂存拖拽排序结果，在下一帧开头落地，
	// 避免在遍历收藏列表的渲染过程中原地改动切片顺序。
	pendingBookmarkMove bookmarkMove
	// bookmarkDragActive 标记本帧是否正在拖动收藏项，用于侧边栏拖拽自动滚动。
	bookmarkDragActive bool
	// pendingTabMove 暂存标签页拖拽排序结果，在下一帧开头落地，
	// 避免在遍历标签页的渲染过程中原地改动 Tabs 顺序。
	pendingTabMove tabMove
	// tabDragActive 标记本帧是否正在拖动标签页，用于标签条横向拖拽自动滚动。
	tabDragActive bool
	sidebarScroll      ui.ScrollState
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
	thumbDiskDir := ""
	if state != nil && state.CacheDir != "" {
		thumbDiskDir = filepath.Join(state.CacheDir, "thumbs")
	}
	v := &AppView{
		state:          state,
		paneViews:      make(map[uint64]*paneViewState),
		nativeIcons:    newNativeIconCache(state.Wake),
		menuIcons:      newMenuIconCache(state.Wake),
		thumbs:         newImageThumbCacheWithDisk(state.Wake, thumbDiskDir),
		lastAppProbeAt: time.Now(),
		OnThemeChange:  onThemeChange,
	}
	// 侧边栏宽度来自持久化偏好；ui.Split 直接写入该字段，宽度稳定后再异步落盘。
	if state != nil {
		v.sidebarWidth = core.ClampSidebarWidth(state.SidebarWidth)
		v.sidebarWidthLastFrame = v.sidebarWidth
	}
	// 内置编辑器的自动换行是全局偏好：启动时从 settings.json 注入，切换后由 AppState 异步落盘。
	if state != nil {
		v.editorView.softWrap = state.EditorWordWrap
	}
	return v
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
	if v.state.ImgURLOpen {
		v.state.CloseImgURLSettings()
		return
	}
	if v.state.DeleteConfirmOpen || v.state.EmptyTrashConfirmOpen {
		return
	}
	if v.state.TransferConflict.Open {
		v.state.CancelTransferConflict()
		return
	}
	if tb := v.state.ActiveTab(); tb != nil {
		v.state.CloseTab(tb.ID)
	}
}

// View 是 MyGo 每帧调用的声明式渲染入口。
// 注意：渲染帧内仅读取内存状态与静态缓存，严禁执行阻塞磁盘 I/O 或高频大对象分配。
func (v *AppView) View(c *ui.Context) {
	// 侧边栏宽度由 ui.Split 在拖动/方向键调整时直接写入 v.sidebarWidth。
	// 拖动期间宽度每帧都在变，这里等宽度连续一帧不再变化后才提交一次，
	// 避免每帧触发 settings.json 异步落盘。
	if v.sidebarWidth != v.sidebarWidthLastFrame {
		v.sidebarWidthLastFrame = v.sidebarWidth
		v.sidebarWidthDirty = true
	} else if v.sidebarWidthDirty {
		v.sidebarWidthDirty = false
		v.state.SetSidebarWidth(v.sidebarWidth)
	}
	// 递增缩略图渲染帧号，使后台 worker 能即时跳过快速滚动中已经离屏的过期解码任务。
	v.thumbs.BeginFrame()
	// 窗口从后台重新激活时，即时异步刷新系统挂载卷列表（感知新挂载的 DMG / 移动盘）
	// 并对当前可见面板执行带冷却的静默目录校验（感知外部工具修改、网络盘及后台标签变更）；
	// 已安装应用与外部打开目标变化极少，按冷却间隔节流，避免每次切回窗口重复全量扫描应用目录。
	active := c.WindowActive()
	if !v.windowActiveSet {
		v.windowActiveSet = true
		v.lastWindowActive = active
		v.state.SetWindowActive(active)
	} else if !v.lastWindowActive && active {
		v.lastWindowActive = true
		v.state.SetWindowActive(true)
		v.state.RefreshVolumesAsync()
		v.state.RefreshVisibleSilent()
		v.state.ClearOpenWithCache()
		v.lastPrefetchedOpenWithPath = ""
		if v.lastAppProbeAt.IsZero() || time.Since(v.lastAppProbeAt) >= windowAppProbeCooldown {
			v.lastAppProbeAt = time.Now()
			v.state.RefreshOpenInTargetsAsync()
			v.state.RefreshInstalledAppsAsync()
		}
	} else if v.lastWindowActive != active {
		v.lastWindowActive = active
		v.state.SetWindowActive(active)
	}

	// 主线程每帧先批量消费已完成的后台目录扫描、文件操作结果与 Toast 提示
	v.state.DrainAsync()
	// 上一帧松手的收藏拖拽排序在此落地（早于任何侧边栏渲染，避免渲染中改动切片顺序）
	if v.pendingBookmarkMove.pending {
		v.state.MoveBookmark(v.pendingBookmarkMove.from, v.pendingBookmarkMove.to)
		v.pendingBookmarkMove = bookmarkMove{}
	}
	// 上一帧松手的标签页拖拽排序同样在帧首落地，避免渲染遍历期间改动 Tabs 切片
	if v.pendingTabMove.pending {
		v.state.MoveTab(v.pendingTabMove.from, v.pendingTabMove.to)
		v.pendingTabMove = tabMove{}
	}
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
	tb := v.state.ActiveTab()
	pane := v.state.ActivePane()
	pv := v.paneViewFor(pane)

	// 当前单选焦点落在普通文件时，在后台轻量预查询系统「打开方式」与菜单图标，
	// 使后续右键菜单展开时直接命中内存缓存（零阻塞且首次即显示全部图标）。
	if pane != nil && !pane.IsVirtualTrash() && pane.SelectedRow >= 0 && pane.SelectedRow < len(pane.Visible) {
		sel := pane.Visible[pane.SelectedRow]
		if !sel.IsDir && sel.Kind != fsops.KindApp && sel.Path != "" && sel.Path != v.lastPrefetchedOpenWithPath {
			v.lastPrefetchedOpenWithPath = sel.Path
			v.state.PrefetchOpenWithForPathAsync(sel.Path)
		}
	}

	// 上一帧空格触发的快速预览在此落地：此时尚未渲染，弹窗打开后本帧不会再注册
	// 工作区空格快捷键，后续空格才能落到弹窗自身（图片查看器关闭）。
	if v.pendingSpacePreview {
		v.pendingSpacePreview = false
		if pane != nil && pane.ID == v.pendingSpacePaneID {
			v.previewSelected(pane, pv)
		}
	}

	// 处理全局导航、文件操作、分栏与标签页快捷键
	v.handleGlobalShortcuts(c, pane, pv)

	// 右侧一体化主工作区（顶栏 Tab + 工具栏 + 单/双栏内容区 + 共享状态栏）。
	// 抽成闭包，折叠与展开侧边栏时复用同一套渲染顺序。
	renderMain := func() {
		ui.Column(c).
			Grow(1).
			MinWidth(0).
			AlignItems(ui.Stretch).
			Children(func() {
				v.renderTabBar(c, pal, bar)
				// 若 Tab 栏当帧触发了新建/切换/关闭标签页，立刻同步本帧的激活面板与复用槽位，避免错位半帧
				tb = v.state.ActiveTab()
				v.syncSlotsForTab(tb)
				// 同步后台粘贴、跨栏复制/移动、新建/重命名或外部定位产生的一次性选中集与滚动定位
				v.syncPendingSelections(tb)
				pane = v.state.ActivePane()
				pv = v.paneViewFor(pane)
				v.renderToolbar(c, pal, tb, pane, pv)
				v.activeDropHint = dropHint{}
				v.renderWorkspaces(c, pal, tb)
				v.finalizeEndedNativeDrag()
				v.renderStatusBar(c, pal, tb, pane, pv)
			})
	}

	// 方案 A 顶层结构：左侧通栏边栏（支持分栏时折叠）+ 右侧主工作区。
	// 展开状态下由 ui.Split 承载侧边栏，中间分割线可左右拖动：
	// 宽度限制在 216（默认即最小，只能向右拖宽）~320，主内容区至少保留 480；
	// 命中区、悬停高亮、双击复位与聚焦后方向键微调均由 MyGo 内建实现。
	ui.Row(c).
		Fill().
		AlignItems(ui.Stretch).
		Background(pal.CanvasBg).
		Children(func() {
			if v.sidebarCollapsed {
				renderMain()
			} else {
				ui.Split(c, &v.sidebarWidth, func() {
					v.renderSidebar(c, pal, bar)
				}, renderMain).
					SplitLimits(ui.SplitLimits{
						FirstMin:  core.MinSidebarWidth,
						FirstMax:  core.MaxSidebarWidth,
						SecondMin: sidebarMinContentWidth,
					}).
					SplitReset(core.DefaultSidebarWidth).
					Fill()
			}

			// 右下角悬浮音频迷你条：绝对定位、非模态，盖在内容之上但不拦截面板外点击。
			// 必须最后渲染，保证绘制在文件区与状态栏之上；模态弹窗随后绘制会盖住它。
			v.renderAudioBar(c, pal)
		})

	// 模态弹窗覆盖层：设置/图床设置/关于/日志弹窗 + 显示简介/属性弹窗 + 永久删除确认 + 同名冲突汇总确认 + 内置文本编辑器 + 内置图片查看器
	v.renderSettingsModal(c, pal)
	v.renderImgURLModal(c, pal)
	v.renderAboutModal(c, pal)
	v.renderLogsModal(c, pal)
	v.renderPropertiesModal(c, pal)
	v.renderDeleteConfirmModal(c, pal)
	v.renderEmptyTrashConfirmModal(c, pal)
	v.renderRunConfirmModal(c, pal)
	v.renderConflictModal(c, pal)
	v.renderTextEditorModal(c, pal)
	v.renderImageViewerModal(c, pal)
	v.renderArchiveModal(c, pal)
}

// syncPendingSelections 将 core 层一次性下发的选中目标（粘贴、跨栏复制/移动、新建、重命名、外部定位）
// 同步到各槽位的多选集 pv.selection 并滚入可视区域，确保目标文件立刻高亮可见。
func (v *AppView) syncPendingSelections(tb *core.Tab) {
	if tb == nil {
		return
	}
	for slotIdx, p := range tb.Panes {
		if slotIdx >= len(v.slots) || p == nil {
			break
		}
		spv := v.paneViewForSlot(p, slotIdx)
		if spv == nil {
			continue
		}
		if len(p.SelectSyncPaths) > 0 {
			spv.selection.Clear()
			for _, targetPath := range p.SelectSyncPaths {
				spv.selection.Add(targetPath)
			}
			spv.markSelectionDirty()
			p.SelectSyncPaths = nil
			spv.pendingRestorePath = ""
			spv.pendingResetScroll = false
			spv.pendingGridY = 0
			if p.SelectedRow >= 0 && p.SelectedRow < len(p.Visible) {
				if v.state.ViewMode == core.ViewGrid {
					spv.grid.ScrollIntoView(p.SelectedRow)
				} else {
					spv.table.ScrollIntoView(p.SelectedRow)
				}
			}
			continue
		}
		if p.FocusRename && p.SelectedRow >= 0 && p.SelectedRow < len(p.Visible) {
			targetPath := p.Visible[p.SelectedRow].Path
			spv.selection.Clear()
			spv.selection.Add(targetPath)
			spv.markSelectionDirty()
			if v.state.ViewMode == core.ViewGrid {
				spv.grid.ScrollIntoView(p.SelectedRow)
			} else {
				spv.table.ScrollIntoView(p.SelectedRow)
			}
		}
	}
}

func (v *AppView) slotIndexFor(pane *core.PaneState) int {
	if pane == nil {
		return 0
	}
	if tb := v.state.ActiveTab(); tb != nil {
		for i, p := range tb.Panes {
			if p == pane && i < len(v.slots) {
				return i
			}
		}
	}
	return 0
}

func (v *AppView) paneViewFor(pane *core.PaneState) *paneViewState {
	return v.paneViewForSlot(pane, v.slotIndexFor(pane))
}

func (v *AppView) paneViewForSlot(pane *core.PaneState, slotIdx int) *paneViewState {
	if pane == nil {
		return nil
	}
	if slotIdx < 0 || slotIdx >= len(v.slots) {
		slotIdx = 0
	}
	slot := &v.slots[slotIdx]
	pv := v.paneViews[pane.ID]
	if pv == nil {
		pv = &paneViewState{
			table:          &slot.table,
			grid:           &slot.grid,
			gridScroll:     &slot.gridScroll,
			lastNavVersion: pane.NavVersion,
			lastViewMode:   v.state.ViewMode,
		}
		v.paneViews[pane.ID] = pv
	} else {
		// 面板在关闭左栏后可能从槽位 1 晋升到槽位 0，始终绑定到当前所属槽位的常驻控件句柄
		pv.table = &slot.table
		pv.grid = &slot.grid
		pv.gridScroll = &slot.gridScroll
	}
	// 切换目录时清空旧目录的选中集合：若目标目录有历史滚动记忆则等待异步加载后恢复，否则回到顶部。
	// Go 的 clear(map) 不缩容底层哈希桶：访问过大目录后超过阈值直接重建，避免空桶数组在长生命周期 Tab 中常驻。
	if pv.lastNavVersion != pane.NavVersion {
		pv.lastNavVersion = pane.NavVersion
		pv.marquee.reset()
		if pv.selection.Len() > largeMapResetThreshold {
			pv.selection = ui.Selection[string]{}
		} else {
			pv.selection.Clear()
		}
		pv.markSelectionDirty()
		if len(pv.entryIndex) > largeMapResetThreshold {
			pv.entryIndex = nil
		} else {
			clear(pv.entryIndex)
		}
		if cap(pv.dragPathsBuf) > 0 {
			clear(pv.dragPathsBuf[:cap(pv.dragPathsBuf)])
			pv.dragPathsBuf = nil
		}
		pv.activePath = ""
		pv.hasSavedTabScroll = false
		pv.pendingGridY = 0
		pv.awaitingScrollLayout = false

		if _, remembered := pv.dirMemory[pane.Path]; remembered {
			pv.pendingRestorePath = pane.Path
			pv.pendingResetScroll = false
		} else {
			pv.pendingRestorePath = ""
			pv.pendingResetScroll = true
		}
	} else if pv.lastVersion != pane.Version {
		// 目录原地刷新/静默同步或过滤变更后：重建路径索引并剔除已被外部删除的残留选中项，保留仍存在的条目高亮
		pv.rebuildIndex(pane)
		if pv.selection.Len() > 0 {
			var stale []string
			for path := range pv.selection.All() {
				if _, exists := pv.entryIndex[path]; !exists {
					stale = append(stale, path)
				}
			}
			for _, path := range stale {
				pv.selection.Remove(path)
			}
			if len(stale) > 0 {
				pv.markSelectionDirty()
			}
		}
	}
	return pv
}

// activatePane 将焦点切换到指定分栏（仅双栏模式下切换非激活栏时生效），并请求归还键盘焦点。
func (v *AppView) activatePane(slotIdx int) {
	if v.state.SetActivePane(slotIdx) {
		v.focusWorkspace = true
	}
}

// syncSlotsForTab 在切 Tab、开关分栏或关闭某侧分栏时同步槽位 0/1 的滚动位置：
// 先统一保存即将离槽的旧面板滚动状态，再按新归属恢复，确保右栏晋升为单栏时滚动位置无缝衔接且无首帧跳闪。
func (v *AppView) syncSlotsForTab(tb *core.Tab) {
	var target [2]*core.PaneState
	activeIdx := 0
	if tb != nil {
		for i := 0; i < len(tb.Panes) && i < len(target); i++ {
			target[i] = tb.Panes[i]
		}
		if tb.ActivePane >= 0 && tb.ActivePane < len(tb.Panes) {
			activeIdx = tb.ActivePane
		}
	}

	// 1. 先保存所有即将变更槽位的旧面板滚动位置（避免关闭左栏后右栏晋升槽位 0 时相互覆盖）
	var hadPrev [2]bool
	for i := range v.slots {
		prevID := v.slots[i].paneID
		var nextID uint64
		if target[i] != nil {
			nextID = target[i].ID
		}
		if prevID != 0 && prevID != nextID {
			hadPrev[i] = true
			if oldPV := v.paneViews[prevID]; oldPV != nil {
				// 仅当旧面板已在该槽位稳定渲染过时，才保存其槽位滚动位置；
				// 若旧面板一直停留在空目录/加载态，避免把上一个面板残留在槽位中的偏移误记给它。
				if !oldPV.pendingResetScroll && oldPV.pendingRestorePath == "" && !oldPV.awaitingScrollLayout {
					first, _ := v.slots[i].table.Visible()
					if first < 0 {
						first = 0
					}
					oldPV.savedTableFirst = first
					oldPV.savedGridScrollY = v.slots[i].gridScroll.Y
					oldPV.hasSavedTabScroll = true
				}
				oldPV.marquee.reset()
			}
		}
	}

	// 2. 将新面板绑定进对应槽位并恢复其滚动偏移
	for i := range v.slots {
		p := target[i]
		if p == nil {
			v.slots[i].paneID = 0
			continue
		}
		pv := v.paneViewForSlot(p, i)
		if v.slots[i].paneID == p.ID {
			continue
		}
		v.slots[i].paneID = p.ID
		if i == activeIdx && hadPrev[i] {
			// 切换/新建 Tab 或分栏变更后自动把键盘焦点交还给当前激活文件工作区
			v.focusWorkspace = true
		}
		if pv != nil && pv.hasSavedTabScroll {
			pv.pendingResetScroll = false
			if !p.Loading && len(p.Visible) > 0 {
				if v.state.ViewMode == core.ViewGrid {
					if pv.savedGridScrollY > 0 {
						v.slots[i].gridScroll.Y = pv.savedGridScrollY
						pv.pendingGridY = pv.savedGridScrollY
					} else {
						v.slots[i].grid.ScrollTo(0, ui.Start)
						v.slots[i].gridScroll.Y = 0
						pv.pendingGridY = 0
					}
				} else {
					v.slots[i].table.ScrollTo(pv.savedTableFirst, ui.Start)
					pv.pendingGridY = 0
				}
				pv.awaitingScrollLayout = true
			}
		} else if pv != nil && pv.pendingRestorePath == "" {
			// 新 Tab 或从未稳定渲染过的面板延迟到非空渲染时再复位顶部，
			// 防止空目录/加载中 Tab 向常驻槽位写入未消费的 grid.ScrollTo(0) 影响其他 Tab 恢复。
			pv.pendingResetScroll = true
			pv.pendingGridY = 0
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

func (v *AppView) hasModalOpen() bool {
	return v.state.SettingsOpen ||
		v.state.ImgURLOpen ||
		v.state.AboutOpen ||
		v.state.LogsOpen ||
		v.state.Properties.Open ||
		v.state.DeleteConfirmOpen ||
		v.state.EmptyTrashConfirmOpen ||
		v.state.TransferConflict.Open ||
		v.state.Editor.Open ||
		v.state.ImageViewer.Open ||
		v.state.ArchivePreview.Open
}

// previewSelected 处理文件工作区的空格快速预览：
// 仅当恰好选中一个文件时生效——内置图片查看器支持的格式打开查看器，
// 文本类文件打开内置编辑器并在内容加载完成后自动进入预览态
// （Markdown 走排版预览，其余文本走只读文本预览），
// 目录、多选与其余类型一律无动作。虚拟回收站条目的路径不可靠，直接跳过。
func (v *AppView) previewSelected(pane *core.PaneState, pv *paneViewState) {
	if pane == nil || pv == nil || v.hasModalOpen() || pane.IsVirtualTrash() {
		return
	}
	if pv.selection.Len() != 1 {
		return
	}
	var target fsops.Entry
	found := false
	for _, e := range pane.Visible {
		if pv.selection.Has(e.Path) {
			target, found = e, true
			break
		}
	}
	if !found || target.IsDir {
		return
	}
	// 图片：复用内置查看器（同目录图片可左右切换），空格再次按下关闭查看器
	if fsops.CanPreviewImageEntry(target) {
		v.state.OpenImageViewer(target)
		return
	}
	// 音频：右下角非模态迷你播放器；当前曲目再按空格切换播放/暂停
	if fsops.CanPreviewAudioEntry(target) {
		v.state.PreviewAudio(target)
		return
	}
	// 压缩包：内置只读预览弹窗（按层级浏览包内文件，底部提供解压按钮）
	if fsops.CanPreviewArchiveEntry(target) {
		v.state.OpenArchivePreview(pane, target)
		return
	}
	if !fsops.CanEditEntry(target) {
		return
	}
	// 文本：打开内置编辑器；系统废纸篓内沿用只读语义，避免误改已删除文件
	v.state.OpenTextEditor(target, pane.IsTrash())
	// 所有可编辑文本都记录待自动预览路径，由编辑器在内容加载完成那一帧消费；
	// 超过编辑器体积上限的文件不会真正打开，不记录待预览状态。
	if target.Size <= fsops.MaxEditableFileSize {
		v.pendingPreview = target.Path
	}
}

func (v *AppView) handleGlobalShortcuts(c *ui.Context, pane *core.PaneState, pv *paneViewState) {
	// 内置文本编辑器、图片查看器或压缩包预览弹窗打开时独占键盘输入，避免全局文件管理器快捷键误触发
	if v.state.Editor.Open || v.state.ImageViewer.Open || v.state.ArchivePreview.Open {
		return
	}
	// 属性弹窗为应用级模态，Esc 与关闭按钮由弹窗自身处理，避免全局文件快捷键误触发
	if v.state.Properties.Open {
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyComma) {
		v.state.ToggleSettings()
	}
	// 查看本地日志（错误与文件操作概要）。
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyL) {
		v.state.ToggleLogs()
	}
	if v.state.SettingsOpen || v.state.ImgURLOpen || v.state.AboutOpen || v.state.LogsOpen || v.state.DeleteConfirmOpen || v.state.EmptyTrashConfirmOpen || v.state.TransferConflict.Open {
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
	// 先匹配带 Shift 的切换分栏焦点（Cmd/Ctrl+Shift+\），再匹配左右分栏开关（Cmd/Ctrl+\）
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyBackslash) {
		if v.state.SwitchActivePane() {
			v.focusWorkspace = true
		}
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyBackslash) {
		v.state.ToggleSplit()
		v.focusWorkspace = true
		return
	}

	// 当焦点位于文本输入框（路径编辑 / 过滤框 / 行内重命名）时，避免劫持复制粘贴删除等文本快捷键
	if c.FocusTakesText() {
		return
	}

	// 鼠标侧键前进/后退（MyGo 在 macOS/Windows/Linux 统一映射为无修饰键的 KeyBack / KeyForward，
	// macOS 触控板横滑也复用同一按键）：只作用于当前激活面板的后退/前进历史栈。
	if c.Shortcut(0, ui.KeyBack) {
		v.state.BackCurrent()
	}
	if c.Shortcut(0, ui.KeyForward) {
		v.state.ForwardCurrent()
	}

	// 个人收藏：Cmd/Ctrl+D 收藏或取消收藏当前目录（与浏览器书签一致，且未被其它快捷键占用）
	if c.Shortcut(ui.Cmd, ui.KeyD) {
		v.state.ToggleCurrentDirBookmark()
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
