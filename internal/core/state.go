package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"zfm/assets/icons"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/imgurl"
	"zfm/internal/platform"
	"zfm/internal/theme"
)

// ViewMode 表示文件列表展示方式：详细列表或网格视图。
type ViewMode uint8

const (
	ViewList ViewMode = iota
	ViewGrid
)

// SidebarGroup 区分侧边栏分区。
type SidebarGroup uint8

const (
	GroupQuickAccess SidebarGroup = iota
	GroupLocations
)

// SidebarEntry 描述侧边栏的一条导航项。
type SidebarEntry struct {
	ID          string
	Path        string
	LabelKey    i18n.Key
	CustomLabel string // 非空时优先展示自定义名称（如外置卷名或盘符卷标）
	Icon        icons.Name
	Group       SidebarGroup
	Ejectable   bool // 是否支持弹出（如 macOS 挂载的 DMG / 外置盘）
	// TotalBytes / FreeBytes 是卷的总容量与可用空间；0 表示未知（网络卷、光驱、非本地文件系统），
	// 侧边栏据此决定是否显示容量，非卷条目（快速访问、收藏）始终保持 0。
	TotalBytes uint64
	FreeBytes  uint64
}

// Label 返回当前语言下的展示名称。
func (e SidebarEntry) Label(lang i18n.Lang) string {
	if e.CustomLabel != "" {
		return e.CustomLabel
	}
	return i18n.T(lang, e.LabelKey)
}

// knownFolderQuickAccess 定义「系统已知文件夹」到侧边栏展示文案与图标的静态映射。
type knownFolderQuickAccess struct {
	id    platform.KnownFolderID
	label i18n.Key
	icon  icons.Name
}

// knownFolderQuickAccessList 的顺序与平台探测顺序一致（桌面、文稿、下载、图片、音乐、影片），
// 与访达/资源管理器的常用入口顺序保持接近。
var knownFolderQuickAccessList = [...]knownFolderQuickAccess{
	{platform.KnownFolderDesktop, i18n.Desktop, icons.Desktop},
	{platform.KnownFolderDocuments, i18n.Documents, icons.FileText},
	{platform.KnownFolderDownloads, i18n.Downloads, icons.Download},
	{platform.KnownFolderPictures, i18n.Pictures, icons.Image},
	{platform.KnownFolderMusic, i18n.Music, icons.Music},
	{platform.KnownFolderMovies, i18n.Movies, icons.Film},
}

// oneDriveQuickAccessOptionID 是 Windows 多账户 OneDrive 入口在设置面板中的合并开关 ID。
const oneDriveQuickAccessOptionID = "onedrive"

// QuickAccessOption 描述设置面板中一个可开关的快速访问入口选项。
// ID 使用稳定标识（recent / home / onedrive / desktop / ...），不随语言或平台展示文案变化。
type QuickAccessOption struct {
	ID          string
	LabelKey    i18n.Key
	CustomLabel string
	Icon        icons.Name
	Visible     bool
}

// Label 返回当前语言下的选项名称：自定义名称优先，其次为内置本地化文案。
func (o QuickAccessOption) Label(lang i18n.Lang) string {
	if o.CustomLabel != "" {
		return o.CustomLabel
	}
	return i18n.T(lang, o.LabelKey)
}

// quickAccessOptionID 把快速访问条目 ID 映射到设置开关 ID：
// 多个 OneDrive 同步根（onedrive:<path>）合并为同一个 onedrive 选项。
func quickAccessOptionID(entryID string) string {
	if strings.HasPrefix(entryID, oneDriveQuickAccessOptionID+":") {
		return oneDriveQuickAccessOptionID
	}
	return entryID
}

// oneDriveQuickAccessEntries 依据平台探测到的 OneDrive 本地同步根构建快速访问入口：
// Windows 上支持多个已登录账户，每个同步根一条；同步根目录名为默认的 OneDrive 时使用内置文案，
// 否则直接使用文件夹名作为展示名（如商业版「OneDrive - 公司」）。
// ID 由规范化路径派生，保证多账户各自高亮且与个人收藏/已知文件夹 ID 不冲突。
func oneDriveQuickAccessEntries() []SidebarEntry {
	roots := platform.OneDriveRoots()
	if len(roots) == 0 {
		return nil
	}
	entries := make([]SidebarEntry, 0, len(roots))
	seen := make(map[string]struct{}, len(roots))
	for _, root := range roots {
		clean := platform.CleanPath(root.Path)
		if clean == "" || !filepath.IsAbs(clean) {
			continue
		}
		key := bookmarkPathKey(clean)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		customLabel := ""
		if base := filepath.Base(clean); base != "" && base != "." && base != string(filepath.Separator) && !strings.EqualFold(base, "OneDrive") {
			customLabel = base
		}
		entries = append(entries, SidebarEntry{
			ID:          "onedrive:" + key,
			Path:        clean,
			LabelKey:    i18n.OneDrive,
			CustomLabel: customLabel,
			Icon:        icons.Cloud,
			Group:       GroupQuickAccess,
		})
	}
	return entries
}

// defaultQuickAccess 依据平台真实探测到的「已知文件夹」与 OneDrive 同步根构建快速访问完整目录：
// 「最近打开」置顶第一位，主目录紧随其后，OneDrive 入口次之，其余仅在系统目录真实存在时出现，避免侧边栏出现点击即报错的死项。
// 平台层返回的路径已兼容 macOS 目录名、Windows 已知文件夹重定向与 OneDrive 场景。
// 返回的完整目录（含设置中被隐藏的入口）会缓存到 AppState.quickAccessCatalog，
// 供设置面板展示平台实际可选项并在开关切换后重建可见列表。
// 该分组由系统探测与内置虚拟视图驱动，不提供用户新增自定义入口；用户自己挑选的目录属于「个人收藏」（Bookmarks）。
func defaultQuickAccess(home string) []SidebarEntry {
	folders := platform.KnownFolders()
	entries := make([]SidebarEntry, 0, 2+len(folders))
	entries = append(entries, SidebarEntry{ID: "recent", Path: platform.VirtualRecentPath, LabelKey: i18n.Recent, Icon: icons.Clock, Group: GroupQuickAccess})
	entries = append(entries, SidebarEntry{ID: "home", Path: home, LabelKey: i18n.Home, Icon: icons.Home, Group: GroupQuickAccess})
	entries = append(entries, oneDriveQuickAccessEntries()...)
	for _, folder := range folders {
		for _, mapping := range knownFolderQuickAccessList {
			if mapping.id != folder.ID {
				continue
			}
			entries = append(entries, SidebarEntry{
				ID:       string(folder.ID),
				Path:     folder.Path,
				LabelKey: mapping.label,
				Icon:     mapping.icon,
				Group:    GroupQuickAccess,
			})
			break
		}
	}
	return entries
}

// Breadcrumb 表示路径栏中的单个可点击节点。
type Breadcrumb struct {
	Label string
	Path  string
}

// loadResult 封装后台目录扫描或大目录防抖过滤完成后的只读结果，通过线程安全队列交回主 UI 线程应用。
type loadResult struct {
	paneID        uint64
	seq           uint64
	filterOnly    bool // true 表示仅更新过滤/排序快照，不覆盖原始 Entries
	silent        bool // true 表示后台自动静默校验结果（不闪烁加载态、无变化不重绘、不打断重命名）
	path          string
	showHidden    bool
	foldersFirst  bool
	query         string
	sortBy        fsops.SortField
	sortAsc       bool
	entries       []fsops.Entry
	visible       []fsops.Entry
	subdirs       []fsops.Subdir // 后台顺手收集并排序好的直属子目录，供路径栏补全零延迟过滤
	unfiltered    int
	volKey        string
	fallbackDir   string // 静默校验发现当前目录不存在时，由后台提前探测好的最近已存在父目录
	notifyRefresh bool   // true 表示本次加载由手动刷新触发，完成后需弹出结果 Toast
	// suggestOnly 标记路径栏补全的轻量目录读取结果（不覆盖 Entries，也不影响加载状态）
	suggestOnly  bool
	suggestDir   string
	suggestNames []fsops.Subdir
	err          error
}

// PaneState 独立封装单个文件浏览面板的运行状态。
// 一期每个 Tab 持有 1 个 PaneState；二期扩展为最多 2 个即可无缝支持左右双栏分屏。
type PaneState struct {
	ID          uint64
	Path        string
	History     []string
	HistoryIdx  int
	SearchQuery string

	// 排序状态（默认按修改时间降序，文件夹与文件混合排列）
	SortBy  fsops.SortField
	SortAsc bool

	// 路径栏与搜索框聚焦状态
	EditingPath    bool
	PathInput      string
	FocusPathInput bool // 一次性聚焦信号，渲染层消费后复位
	FocusSearch    bool // 一次性聚焦过滤框信号（Cmd/Ctrl+F）

	// 行内重命名与异步操作后自动聚焦目标
	RenamingPath       string
	RenameInput        string
	FocusRename        bool
	PendingSelectPath  string   // 目录刷新完成后自动选中该路径（单条快捷入口）
	PendingSelectPaths []string // 目录刷新完成后自动选中该批路径（粘贴/跨栏复制移动多选）
	PendingRenamePath  string   // 目录刷新完成后自动对该路径开启行内重命名
	SelectSyncPaths    []string // 一次性选中与滚入视口信号，渲染层同步至 pv.selection 后清零

	// 异步加载与目录快照（渲染帧仅只读消费 Visible，不做任何排序/过滤重计算）
	Loading         bool
	LoadingSince    time.Time // 本次加载起始时间，供 UI 层实现短耗时防闪烁宽限期
	ErrMsg          string
	ErrIsPermission bool   // 目录读取是否因系统权限拒绝（如 macOS TCC 限制读取 ~/.Trash）
	ErrNotExist     bool   // 目录读取是否因路径不存在/卷未挂载（os.ErrNotExist），供错误页给出针对性文案
	LastGoodPath    string // 最近一次成功加载的目录，「返回上一位置」优先回到这里
	Entries         []fsops.Entry
	Visible         []fsops.Entry
	Subdirs         []fsops.Subdir // 直属子目录（已排序），供路径栏补全在渲染帧零磁盘过滤
	UnfilteredCount int            // 遵循 ShowHidden 但忽略搜索关键字的条目总数
	VolumeKey       string         // 当前目录所在卷标识（后台读取目录时一并采集，渲染帧零 I/O 判断同卷/跨卷拖拽）
	Version         uint64         // 目录切换或快照更新时递增，供 UI 层按需重建索引
	NavVersion      uint64         // 仅在路径切换时递增，用于区分切目录与排序/过滤

	// 路径栏自动补全候选（主线程读写，渲染层只读消费）：
	// SuggestDir 为选中项的拼接前缀（保留用户输入的 "~/" 写法，相对输入时回退为当前目录绝对路径），
	// Suggestions 为按当前前缀过滤后的直属子目录名称。
	SuggestDir  string
	Suggestions []string

	// 当前主选中行索引（-1 表示未选中）；多选集合由 UI 层 ui.Selection[string] 维护并按需统计
	SelectedRow int

	loadSeq           uint64
	cancelLoad        context.CancelFunc
	lastLoadedAt      time.Time          // 最近一次目录快照成功加载完成的时间，供切回冷却节流使用
	deferredLoad      bool               // true 表示从上次会话恢复的后台面板，等待首次切入激活标签时再加载
	fallbackOnMissing bool               // true 表示本次加载若目录不存在则自动回退到最近父目录或主目录（仅会话恢复首加载使用）
	silentLoading     bool               // 是否有后台静默校验在途
	silentRescan   bool               // 静默校验在途期间收到新变更事件时置位，完成后自动合并补刷一次
	refreshToast   bool               // 下一次加载由手动刷新触发时置位，结果落地后清空并弹 Toast
	cancelSilent   context.CancelFunc // 取消在途静默校验（切目录/关闭面板/手动刷新时调用）
	deferredSilent *loadResult        // 行内重命名期间暂存的静默刷新结果，退出重命名时落地
	filterSeq      uint64
	filterTimer    *time.Timer
	crumbPath      string
	crumbs         []Breadcrumb

	// 路径栏补全的后台读取状态（单目录单飞：同一目录在途时不重复读盘）
	cancelSuggest     context.CancelFunc
	suggestReadingDir string
}

// NewPaneState 创建并初始化单个浏览面板状态。
func NewPaneState(id uint64, initialPath string) *PaneState {
	clean := platform.CleanPath(initialPath)
	return &PaneState{
		ID:           id,
		Path:         clean,
		LastGoodPath: clean,
		History:      []string{clean},
		HistoryIdx:   0,
		SortBy:       fsops.SortModTime,
		SortAsc:      false,
		SelectedRow:  -1,
	}
}

// dispose 在关闭 Tab 时立即取消未完成扫描/防抖任务并清空大对象切片引用，加速 GC 回收。
func (p *PaneState) dispose() {
	if p.cancelLoad != nil {
		p.cancelLoad()
		p.cancelLoad = nil
	}
	if p.cancelSilent != nil {
		p.cancelSilent()
		p.cancelSilent = nil
	}
	p.silentLoading = false
	p.silentRescan = false
	p.deferredSilent = nil
	if p.filterTimer != nil {
		p.filterTimer.Stop()
		p.filterTimer = nil
	}
	p.Entries = nil
	p.Visible = nil
	p.PendingSelectPaths = nil
	p.SelectSyncPaths = nil
	p.Subdirs = nil
	p.History = nil
	p.crumbs = nil
	p.clearPathSuggestions()
}

// CanBack 返回是否可以后退。
func (p *PaneState) CanBack() bool {
	return p.HistoryIdx > 0
}

// CanForward 返回是否可以前进。
func (p *PaneState) CanForward() bool {
	return p.HistoryIdx >= 0 && p.HistoryIdx+1 < len(p.History)
}

// IsTrash 返回当前面板是否正位于系统废纸篓 / 回收站。
func (p *PaneState) IsTrash() bool {
	return platform.IsTrashPath(p.Path)
}

// IsVirtualTrash 返回当前面板是否正位于虚拟回收站（如 Windows 多盘聚合回收站）。
func (p *PaneState) IsVirtualTrash() bool {
	return platform.IsVirtualTrash(p.Path)
}

// IsRecent 返回当前面板是否正位于「最近打开」虚拟视图。
func (p *PaneState) IsRecent() bool {
	return platform.IsRecentPath(p.Path)
}

// IsVirtual 返回当前面板是否正位于应用内虚拟视图（如虚拟回收站、最近打开）。
func (p *PaneState) IsVirtual() bool {
	return platform.IsVirtualPath(p.Path)
}

// CanEditPath 返回当前面板是否允许手动编辑路径。
// 废纸篓（含 macOS 的 ~/.Trash 与 Windows 虚拟回收站）和「最近打开」属于特殊/虚拟视图，
// 没有对应的可编辑目录语义，也不提供子目录补全，因此不开放路径输入。
func (p *PaneState) CanEditPath() bool {
	return !p.IsTrash() && !p.IsVirtual()
}

// DisplayName 提取当前目录的末级展示名称，用于 Tab 标题展示。
// 根路径（macOS "/"、Windows "C:\"）优先展示所在卷的友好名称（如 "Macintosh HD"、
// "本地磁盘 (C:)"），避免多个盘符都退化成完全相同的 "/" 或 "\"。
func (p *PaneState) DisplayName() string {
	clean := filepath.Clean(p.Path)
	// 排除空路径（Clean 后为 "."）与虚拟协议路径，它们不参与卷名解析。
	if clean != "." && !p.IsVirtual() && filepath.Dir(clean) == clean {
		if name, ok := platform.VolumeNameForPath(clean); ok {
			return name
		}
		// 卷缓存尚未就绪时，Windows 盘符回退为 "C:"；UNC 根仍交给 filepath.Base 取共享名。
		if vol := filepath.VolumeName(clean); vol != "" && !strings.HasPrefix(vol, `\\`) {
			return vol
		}
	}
	base := filepath.Base(clean)
	if base == "" || base == "." {
		return p.Path
	}
	return base
}

// Breadcrumbs 将当前路径拆分为有序面包屑片段，供路径栏渲染与跳转。
// 按路径缓存解析结果，渲染帧内重复调用零分配。
func (p *PaneState) Breadcrumbs() []Breadcrumb {
	if p.crumbPath == p.Path && p.crumbs != nil {
		return p.crumbs
	}
	clean := filepath.Clean(p.Path)
	vol := filepath.VolumeName(clean)
	rest := strings.TrimPrefix(clean, vol)

	var crumbs []Breadcrumb
	if vol != "" {
		root := vol + string(filepath.Separator)
		crumbs = append(crumbs, Breadcrumb{Label: vol, Path: root})
		rest = strings.TrimPrefix(rest, string(filepath.Separator))
	} else if strings.HasPrefix(rest, string(filepath.Separator)) {
		crumbs = append(crumbs, Breadcrumb{Label: "/", Path: string(filepath.Separator)})
		rest = strings.TrimPrefix(rest, string(filepath.Separator))
	}

	if rest != "" {
		parts := strings.Split(rest, string(filepath.Separator))
		cur := ""
		if len(crumbs) > 0 {
			cur = crumbs[0].Path
		}
		for _, part := range parts {
			if part == "" {
				continue
			}
			if cur == "" {
				cur = part
			} else {
				cur = filepath.Join(cur, part)
			}
			crumbs = append(crumbs, Breadcrumb{Label: part, Path: cur})
		}
	}
	p.crumbPath = p.Path
	p.crumbs = crumbs
	return crumbs
}

// RebuildVisible 在排序、过滤关键字、隐藏文件或文件夹置顶开关变化时，复用切片容量重建内存可视快照。
func (p *PaneState) RebuildVisible(showHidden, foldersFirst bool) {
	if p.filterTimer != nil {
		p.filterTimer.Stop()
		p.filterTimer = nil
	}
	p.filterSeq++
	if p.IsRecent() {
		// 最近打开视图展示用户主动打开过的文件（含隐藏文件），且无需文件夹置顶。
		showHidden = true
		foldersFirst = false
	}
	p.Visible, p.UnfilteredCount = fsops.FilterAndSortInto(p.Visible, p.Entries, showHidden, p.SearchQuery, p.SortBy, p.SortAsc, foldersFirst)
	p.Version++
	if p.SelectedRow >= len(p.Visible) {
		p.SelectedRow = len(p.Visible) - 1
	}
}

// Tab 表示顶栏中的一个标签页，内部持有独立的 PaneState 列表（支持单栏或左右双栏）。
type Tab struct {
	ID         int
	Panes      []*PaneState
	ActivePane int
}

// Active 返回当前 Tab 内处于激活状态的 PaneState。
func (t *Tab) Active() *PaneState {
	if len(t.Panes) == 0 {
		return nil
	}
	if t.ActivePane < 0 || t.ActivePane >= len(t.Panes) {
		t.ActivePane = 0
	}
	return t.Panes[t.ActivePane]
}

// IsSplit 返回当前 Tab 是否处于左右双栏模式。
func (t *Tab) IsSplit() bool {
	return len(t.Panes) > 1
}

// Pane 返回当前 Tab 指定索引的面板，越界时返回 nil。
func (t *Tab) Pane(idx int) *PaneState {
	if idx < 0 || idx >= len(t.Panes) {
		return nil
	}
	return t.Panes[idx]
}

// OtherPane 在双栏模式下返回当前非激活的那一栏；单栏模式下返回 nil。
func (t *Tab) OtherPane() *PaneState {
	if len(t.Panes) < 2 {
		return nil
	}
	active := t.ActivePane
	if active < 0 || active >= len(t.Panes) {
		active = 0
	}
	return t.Panes[1-active]
}

// 左侧边栏宽度约束（DIP）：最小宽度等于默认宽度，即只允许向右拖宽；
// 上限 320 保证窗口最小宽度下主内容区仍有充足空间，双击分割线回到默认值。
const (
	DefaultSidebarWidth float32 = 216
	MinSidebarWidth     float32 = 216
	MaxSidebarWidth     float32 = 320
)

// ClampSidebarWidth 把侧边栏宽度钳制到合法区间（零值或负数回退默认宽度），
// 供设置加载与运行时拖拽共用，避免历史配置里的异常值破坏布局。
func ClampSidebarWidth(w float32) float32 {
	if w <= 0 {
		return DefaultSidebarWidth
	}
	return min(max(w, MinSidebarWidth), MaxSidebarWidth)
}

// AppState 为应用全局纯业务状态容器，不依赖任何 UI 渲染上下文。
type AppState struct {
	Tabs        []*Tab
	ActiveTabID int
	nextTabID   int
	nextPaneID  uint64

	// 侧边栏导航项与选中状态
	QuickAccess          []SidebarEntry
	Bookmarks            []Bookmark
	quickAccessCatalog   []SidebarEntry // 启动时探测到的全部系统快速访问入口（含被隐藏项）
	quickAccessHidden    map[string]bool // 用户在设置中隐藏的快速访问选项 ID（按稳定选项 ID 持久化）
	QuickAccessCollapsed bool
	BookmarksCollapsed   bool
	LocationsCollapsed   bool
	Locations            []SidebarEntry
	SidebarSelected      string

	// 本机可用的外部打开目标与已安装应用缓存（异步探测并更新，渲染帧零 I/O 直接消费）
	OpenInTargets   []platform.OpenInTarget
	OpenInIconPaths map[platform.OpenInTarget]string
	InstalledApps   []platform.InstalledApp
	MenuAppsVersion uint64 // OpenInTargets 或 InstalledApps 更新时递增，触发 UI 层一次性预热菜单图标

	// 按文件缓存的系统「打开方式」查询结果（macOS 走 Launch Services），减少重复跨进程查询并支持后台预热
	openWithMu            sync.Mutex
	openWithCache         map[string]openWithCacheEntry
	openWithInflight      map[string]struct{}
	openWithDiscoveredSet map[string]struct{}

	// 全局浏览与外观偏好
	ViewMode     ViewMode
	ShowHidden   bool
	FoldersFirst bool // false 表示文件夹与文件按排序字段混合排列（默认）；true 表示文件夹置顶

	// 最近使用的排序（新 Tab 默认继承，并持久化到 settings.json）
	SortBy  fsops.SortField
	SortAsc bool

	// 内置文本编辑器的默认自动换行偏好（跨文件、跨会话持久化到 settings.json）
	EditorWordWrap bool

	// 左侧边栏宽度偏好（DIP，持久化到 settings.json；由界面层拖动分割线更新）
	SidebarWidth float32

	// 匿名使用统计开关（默认开启，持久化到 settings.json；入口层据此实时启停上报器）
	AnonymousStats bool

	// 启动时恢复上次关闭前的标签页与分栏布局（默认关闭，持久化到 settings.json）
	RestoreTabs     bool
	sessionRestored bool // 本次启动是否实际恢复了上次会话（用于冷启动外部打开路径时避免覆盖已恢复标签）

	ThemeMode    theme.Mode
	Lang         i18n.Lang
	SettingsOpen bool
	AboutOpen    bool
	// LogsOpen 是本地日志弹窗的开关（纯界面态，不落盘）。
	LogsOpen bool
	// ImgURLOpen 是独立 ImgURL 图床设置弹窗的开关（纯界面态，不落盘）。
	ImgURLOpen bool

	// ImgURL 图床配置、相册拉取状态与进行中的单张上传快照（主线程只读消费，零锁）。
	ImgURL              imgurl.Config
	ImgURLAlbumsBusy    bool
	ImgURLAlbumsErr     string
	ImgURLAlbumsOK      string
	ImgURLFetchedAlbums []imgurl.Album
	ImgURLAlbumsSeq     uint64 // 相册列表成功拉取后递增，通知弹窗将新相册同步进草稿下拉列表
	ImgURLUpload        *ImgURLUploadTask
	nextImgURLUploadID  uint64
	imgURLAlbumReqSeq   uint64
	imgURLClient        *imgurl.Client
	imgURLAlbumsCancel  context.CancelFunc
	imgURLUploadCancel  context.CancelFunc

	// 系统「打开文件夹 / 在访达中显示」接管状态（内存态，始终以系统实际状态为准，不落盘）
	FinderTakeOver          bool
	FinderTakeOverSupported bool
	FinderTakeOverBusy      bool

	// 「显示简介 / 属性」弹窗的纯业务会话状态（后台补齐大小、创建时间与权限）
	Properties PropertiesSession

	// M4 文件操作状态：应用内剪贴板、永久删除二次确认弹窗、同名冲突汇总弹窗、进行中传输进度与轻量 Toast 通知
	Clipboard          ClipboardState
	cutSet             map[string]struct{} // 已剪切路径集合，供渲染帧 O(1) 判断是否置灰显示
	DeleteConfirmOpen  bool
	DeleteConfirmPaths []string
	DeleteConfirmNames []string // 与 DeleteConfirmPaths 一一对应的展示名（兼容 Windows 回收站 $R* 还原原名）
	// 「清空废纸篓/回收站」二次确认弹窗状态（与单项永久删除确认分开，文案面向整桶清空）
	EmptyTrashConfirmOpen  bool
	EmptyTrashConfirmCount int
	// 「设为可执行并运行」二次确认弹窗状态（仅 Linux 白名单类型缺少执行位时出现）
	RunConfirmOpen   bool
	RunConfirmPath   string
	RunConfirmName   string
	TransferConflict TransferConflictState
	Transfers        []TransferTask // 当前正在后台进行的复制/移动任务快照（主线程只读消费，零锁）
	Deletes          []DeleteTask   // 当前正在后台进行的永久删除任务快照（主线程只读消费，零锁）
	nextDeleteID     uint64         // 永久删除任务自增 ID（仅主线程写入）

	// 内置弹窗文本编辑器、内置图片查看器、压缩包预览与右下角音频迷你播放器的纯业务会话状态（不持有 UI 控件）
	Editor         EditorSession
	ImageViewer    ImageViewerSession
	ArchivePreview ArchivePreviewSession
	Audio          AudioPreviewSession

	HomeDir string

	// CacheDir 是可随时清空重建的缓存根目录（Markdown 预览的网络图片等），
	// 由入口层按 config.ResolvePaths 注入；为空时相关功能不落盘（便于无头测试隔离）。
	CacheDir string

	// 个人收藏（用户自选目录）的自增 ID 与后台可用性探测状态。
	nextBookmarkSeq uint64

	// 跨平台「最近打开」文件历史（最多 100 条 LRU，仅主线程读写）。
	recentItems []RecentItem
	recentNow   func() time.Time // 测试注入时钟，生产为 nil 使用 time.Now()

	// 后台目录扫描与文件操作结果队列及主线程唤醒回调（避免在渲染帧内持重锁）
	asyncMu              sync.Mutex
	pending              []loadResult
	pendingOps           []opResult
	pendingTransfers     []transferEvent
	nextTransferID       uint64
	transferCancels      map[uint64]context.CancelFunc
	pendingEditor        []editorAsyncResult
	pendingImageViewer   []imageViewerAsyncResult
	pendingImgURL        []imgURLEvent
	pendingOpens         []string            // 外部应用送来的打开请求，按帧合并后统一建标签页
	pendingWatch         []watchRefreshEvent // 操作系统目录监听合并防抖后的待刷新目录队列
	toasts               []ToastNotice
	volumesLoading       bool
	openInLoading        bool
	installedAppsLoading bool
	finderLoading        bool
	bookmarksChecking    bool
	onWake               func()
	onPrefsChange        func()
	// onBookmarksChange 在收藏增删改排序后触发，由入口层异步写入独立的 bookmarks.json。
	onBookmarksChange func()
	// onSessionChange 在标签页/分栏增删切或目录导航后触发，由入口层按开关状态防抖落盘到 session.json。
	onSessionChange func()
	// onRecentChange 在「最近打开」新增、移除、清空或路径联动更新后触发，由入口层异步落盘到 recent.json。
	onRecentChange func()
	// onImgURLChange 在 ImgURL 图床设置保存后触发，由入口层异步落盘到独立的 imgurl.json。
	onImgURLChange func()
	loadGroup      sync.WaitGroup

	// 可见面板单层目录监听与动态节流状态（独立细粒度锁，不阻塞主渲染帧）
	watchMu       sync.Mutex
	dirWatcher    *platform.DirWatcher
	windowActive  bool
	watchTimers   map[string]*watchTimerState
	watchDirSizes map[string]int
	// watchHolds 记录正被永久删除持有（引用计数）的目录：>0 时暂停该目录的监听静默刷新，
	// 避免大目录逐项 unlink 期间每秒被全量重扫一次，删除结束后由最终一次刷新统一校准。
	watchHolds  map[string]int
	watchPolicy watchPolicy

	// 路径栏补全的最近目录缓存（单槽，主线程读写）：避免在同一父目录内来回输入/退格时重复读盘
	suggestCacheDir   string
	suggestCacheNames []fsops.Subdir
}

// NewAppState 构建默认应用状态，自动探测当前用户主目录与系统卷/盘符。
func NewAppState() *AppState {
	return NewAppStateWithPath(platform.HomeDir())
}

// NewAppStateWithPath 使用指定初始目录创建应用状态（便于单测与无头 UI 测试隔离文件系统）。
func NewAppStateWithPath(initialPath string) *AppState {
	home := platform.HomeDir()
	if initialPath == "" {
		initialPath = home
	}

	s := &AppState{
		nextTabID:  1,
		nextPaneID: 1,
		ViewMode:   ViewList,
		SortBy:     fsops.SortModTime,
		SortAsc:    false,
		ThemeMode:  theme.ModeSystem,
		Lang:       i18n.LangZH,
		HomeDir:    home,
		// 侧边栏宽度默认等于最小值（config.Apply 会用磁盘偏好覆盖）
		SidebarWidth: DefaultSidebarWidth,
		// 匿名使用统计默认开启（config.Apply 会在启动时用磁盘偏好覆盖）
		AnonymousStats: true,
		ImgURL:         imgurl.DefaultConfig(),
		OpenInTargets:  platform.DefaultOpenInTargets(),
		windowActive:   true,
		watchPolicy:    defaultWatchPolicy(),
	}

	s.quickAccessCatalog = defaultQuickAccess(home)
	s.rebuildQuickAccess()

	s.RefreshVolumes()
	s.RefreshOpenInTargetsAsync()
	s.RefreshInstalledAppsAsync()
	s.NewTab(initialPath)
	return s
}

// SetOnWake 注册后台 I/O 完成后的 UI 刷新回调（例如 mygo Window.Invalidate）。
func (s *AppState) SetOnWake(fn func()) {
	s.asyncMu.Lock()
	s.onWake = fn
	s.asyncMu.Unlock()
}

// Wake 线程安全地触发已注册的 UI 刷新回调，供异步图标加载等后台任务完成后请求重绘。
func (s *AppState) Wake() {
	s.asyncMu.Lock()
	wake := s.onWake
	s.asyncMu.Unlock()
	if wake != nil {
		wake()
	}
}

// SetOnPrefsChange 注册用户偏好变更回调（主题、语言、视图模式、隐藏文件），供入口层异步落盘保存。
func (s *AppState) SetOnPrefsChange(fn func()) {
	s.onPrefsChange = fn
}

// SetOnBookmarksChange 注册收藏变更回调，供入口层把个人收藏异步写入独立的 bookmarks.json。
func (s *AppState) SetOnBookmarksChange(fn func()) {
	s.onBookmarksChange = fn
}

func (s *AppState) notifyPrefsChange() {
	if s.onPrefsChange != nil {
		s.onPrefsChange()
	}
}

// RefreshVolumes 重新枚举当前系统的磁盘卷/盘符（初始化或单测使用）。
func (s *AppState) RefreshVolumes() {
	s.applyVolumes(platform.Volumes())
}

// RefreshVolumesAsync 在后台 goroutine 异步刷新系统挂载卷列表（零阻塞 UI 线程，带并发去重）。
func (s *AppState) RefreshVolumesAsync() {
	s.asyncMu.Lock()
	if s.volumesLoading {
		s.asyncMu.Unlock()
		return
	}
	s.volumesLoading = true
	s.asyncMu.Unlock()

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		vols := platform.Volumes()
		s.asyncMu.Lock()
		s.volumesLoading = false
		s.pendingOps = append(s.pendingOps, opResult{volumes: &vols})
		wake := s.onWake
		s.asyncMu.Unlock()
		if wake != nil {
			wake()
		}
	}()
}

// RefreshOpenInTargetsAsync 在后台 goroutine 异步探测本机已安装的外部打开目标（VS Code / Zed 等，带并发去重）。
func (s *AppState) RefreshOpenInTargetsAsync() {
	s.asyncMu.Lock()
	if s.openInLoading {
		s.asyncMu.Unlock()
		return
	}
	s.openInLoading = true
	s.asyncMu.Unlock()

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		targets := platform.DetectOpenInTargets()
		iconPaths := make(map[platform.OpenInTarget]string, len(targets))
		for _, t := range targets {
			if p := platform.OpenInTargetIconPath(t); p != "" {
				iconPaths[t] = p
			}
		}
		s.asyncMu.Lock()
		s.openInLoading = false
		s.pendingOps = append(s.pendingOps, opResult{
			openInTargets:   &targets,
			openInIconPaths: iconPaths,
		})
		wake := s.onWake
		s.asyncMu.Unlock()
		if wake != nil {
			wake()
		}
	}()
}

func (s *AppState) applyVolumes(vols []platform.Volume) {
	locs := make([]SidebarEntry, 0, len(vols))
	for _, v := range vols {
		labelKey := i18n.LocalDisk
		// Linux 根卷由平台留空 Name（无卷标），此处回退到本地化的「根目录 / Root」，
		// 避免在英文界面里出现硬编码中文；macOS/Windows 的卷名由系统提供，不受影响。
		if v.Name == "" && filepath.Clean(v.Path) == platform.RootDir() {
			labelKey = i18n.RootVolume
		}
		locs = append(locs, SidebarEntry{
			ID:          v.ID,
			Path:        v.Path,
			LabelKey:    labelKey,
			CustomLabel: v.Name,
			Icon:        icons.HardDrive,
			Group:       GroupLocations,
			Ejectable:   v.Ejectable,
			TotalBytes:  v.TotalBytes,
			FreeBytes:   v.FreeBytes,
		})
	}
	s.Locations = locs
	s.syncSidebarHighlight()
	// 磁盘挂载会改变收藏目录的可用性：卷列表变化后顺带在后台复查一次（空列表时零开销）。
	s.RefreshBookmarkAvailabilityAsync()
}

// ActiveTab 返回当前激活的标签页。
func (s *AppState) ActiveTab() *Tab {
	for _, tb := range s.Tabs {
		if tb.ID == s.ActiveTabID {
			return tb
		}
	}
	if len(s.Tabs) > 0 {
		s.ActiveTabID = s.Tabs[0].ID
		return s.Tabs[0]
	}
	return nil
}

// ActivePane 返回当前激活标签页中的激活面板。
func (s *AppState) ActivePane() *PaneState {
	tb := s.ActiveTab()
	if tb == nil {
		return nil
	}
	return tb.Active()
}

// IsSplit 返回当前激活标签页是否开启了左右双栏。
func (s *AppState) IsSplit() bool {
	tb := s.ActiveTab()
	return tb != nil && tb.IsSplit()
}

// newPaneFromBase 创建新的浏览面板；若与 base 路径一致且快照就绪，先复用其只读目录快照再后台静默校验，避免白屏闪烁。
func (s *AppState) newPaneFromBase(path string, base *PaneState) *PaneState {
	p := NewPaneState(s.nextPaneID, path)
	if p.IsRecent() {
		// 最近打开视图始终默认按最近打开时间降序排列，不沿用普通目录的按名称/大小排序。
		p.SortBy = fsops.SortModTime
		p.SortAsc = false
	} else {
		p.SortBy = s.SortBy
		p.SortAsc = s.SortAsc
	}
	s.nextPaneID++

	if base != nil && !base.Loading && base.ErrMsg == "" && base.Path == p.Path {
		// 复用已有快照时不会触发加载成功分支，这里补齐「最近成功目录」标记。
		p.LastGoodPath = p.Path
		p.Entries = base.Entries
		p.Subdirs = base.Subdirs
		p.VolumeKey = base.VolumeKey
		if base.SearchQuery == "" && base.SortBy == p.SortBy && base.SortAsc == p.SortAsc {
			p.Visible = slices.Clone(base.Visible)
			p.UnfilteredCount = base.UnfilteredCount
			p.Version++
		} else {
			p.RebuildVisible(s.ShowHidden, s.FoldersFirst)
		}
	}
	return p
}

// ToggleSplit 一键切换当前标签页的「单栏 ↔ 左右双栏」状态：
// 开启时复制当前目录至右栏并聚焦右栏；关闭时保留当前激活栏、释放另一栏内存。
func (s *AppState) ToggleSplit() bool {
	tb := s.ActiveTab()
	if tb == nil {
		return false
	}
	if tb.IsSplit() {
		otherIdx := 1 - tb.ActivePane
		if otherIdx < 0 || otherIdx >= len(tb.Panes) {
			otherIdx = len(tb.Panes) - 1
		}
		s.ClosePane(otherIdx)
		return false
	}
	cur := tb.Active()
	target := s.HomeDir
	if cur != nil && cur.Path != "" {
		target = cur.Path
	}
	right := s.newPaneFromBase(target, cur)
	if cur != nil {
		cur.EditingPath = false
		cur.FocusPathInput = false
		cur.clearPathSuggestions()
		cur.RenamingPath = ""
		cur.RenameInput = ""
		cur.FocusRename = false
		s.flushDeferredSilent(cur)
	}
	tb.Panes = append(tb.Panes, right)
	tb.ActivePane = 1
	s.syncSidebarHighlight()
	s.syncWatchedDirs()
	s.triggerLoad(right)
	s.notifySessionChange()
	return true
}

// ClosePane 关闭当前标签页中指定索引的分栏（仅双栏模式下生效），保留另一栏并立即释放被关闭面板内存。
func (s *AppState) ClosePane(idx int) bool {
	tb := s.ActiveTab()
	if tb == nil || len(tb.Panes) <= 1 || idx < 0 || idx >= len(tb.Panes) {
		return false
	}
	removed := tb.Panes[idx]
	keep := tb.Panes[1-idx]
	removed.dispose()
	tb.Panes[0] = keep
	tb.Panes[1] = nil
	tb.Panes = tb.Panes[:1]
	tb.ActivePane = 0
	s.syncSidebarHighlight()
	s.syncWatchedDirs()
	s.notifySessionChange()
	return true
}

// SetActivePane 将当前标签页的焦点切换到指定分栏（0=左栏，1=右栏），并清理原激活栏的瞬态编辑态。
func (s *AppState) SetActivePane(idx int) bool {
	tb := s.ActiveTab()
	if tb == nil || idx < 0 || idx >= len(tb.Panes) || tb.ActivePane == idx {
		return false
	}
	if prev := tb.Active(); prev != nil {
		prev.EditingPath = false
		prev.FocusPathInput = false
		prev.clearPathSuggestions()
		prev.RenamingPath = ""
		prev.RenameInput = ""
		prev.FocusRename = false
		s.flushDeferredSilent(prev)
	}
	tb.ActivePane = idx
	s.syncSidebarHighlight()
	s.notifySessionChange()
	return true
}

// SwitchActivePane 在左右双栏之间轮换焦点。
func (s *AppState) SwitchActivePane() bool {
	tb := s.ActiveTab()
	if tb == nil || !tb.IsSplit() {
		return false
	}
	return s.SetActivePane(1 - tb.ActivePane)
}

// OpenInOtherPane 在对侧分栏中打开目标目录；若当前为单栏则自动开启左右分栏并在右栏打开该目录。
func (s *AppState) OpenInOtherPane(targetPath string) {
	tb := s.ActiveTab()
	if tb == nil || targetPath == "" {
		return
	}
	clean := platform.ExpandPath(targetPath)
	if clean == "" {
		return
	}
	if !tb.IsSplit() {
		cur := tb.Active()
		right := s.newPaneFromBase(clean, cur)
		if cur != nil {
			cur.EditingPath = false
			cur.FocusPathInput = false
			cur.clearPathSuggestions()
			cur.RenamingPath = ""
			cur.RenameInput = ""
			cur.FocusRename = false
			s.flushDeferredSilent(cur)
		}
		tb.Panes = append(tb.Panes, right)
		tb.ActivePane = 1
		s.syncSidebarHighlight()
		s.syncWatchedDirs()
		s.triggerLoad(right)
		s.notifySessionChange()
		return
	}
	otherIdx := 1 - tb.ActivePane
	s.SetActivePane(otherIdx)
	s.NavigateCurrent(clean)
}

// NewTab 新建一个标签页、切换为当前激活标签并异步加载目录内容。
// 若新建目标与当前已就绪激活面板路径一致，先继承其只读目录快照（Visible 浅拷贝隔离）再后台静默校验，彻底消除切 Tab 瞬间的白屏跳闪。
func (s *AppState) NewTab(path string) *Tab {
	cur := s.ActivePane()
	if path == "" {
		if cur != nil && cur.Path != "" {
			path = cur.Path
		} else {
			path = s.HomeDir
		}
	}
	p := s.newPaneFromBase(path, cur)

	tb := &Tab{
		ID:         s.nextTabID,
		Panes:      []*PaneState{p},
		ActivePane: 0,
	}
	s.nextTabID++
	s.Tabs = append(s.Tabs, tb)
	s.ActiveTabID = tb.ID
	s.syncSidebarHighlight()
	s.syncWatchedDirs()
	s.triggerLoad(p)
	s.notifySessionChange()
	return tb
}

// DuplicateTab 复制指定标签页为一个内容相同的标签页（含左右分栏）：
// 复制各面板目录路径、分栏布局与激活栏位置，插入到源标签右侧并激活。
// 不复制前进/后退历史与选中项；同路径可复用源面板的只读快照，避免新标签白屏。
func (s *AppState) DuplicateTab(id int) *Tab {
	idx := s.TabIndex(id)
	if idx < 0 {
		return nil
	}
	src := s.Tabs[idx]
	if src == nil || len(src.Panes) == 0 {
		return nil
	}

	panes := make([]*PaneState, 0, len(src.Panes))
	for _, sp := range src.Panes {
		if sp == nil {
			continue
		}
		p := s.newPaneFromBase(sp.Path, sp)
		// newPaneFromBase 默认继承全局最近排序；复制标签应忠实保留源面板各自的排序偏好。
		if p.SortBy != sp.SortBy || p.SortAsc != sp.SortAsc {
			p.SortBy, p.SortAsc = sp.SortBy, sp.SortAsc
			p.RebuildVisible(s.ShowHidden, s.FoldersFirst)
		}
		panes = append(panes, p)
	}
	if len(panes) == 0 {
		return nil
	}

	active := src.ActivePane
	if active < 0 || active >= len(panes) {
		active = 0
	}
	tb := &Tab{
		ID:         s.nextTabID,
		Panes:      panes,
		ActivePane: active,
	}
	s.nextTabID++

	// 紧贴源标签右侧插入并激活，符合主流浏览器/文件管理器的复制标签位置直觉。
	s.Tabs = slices.Insert(s.Tabs, idx+1, tb)
	s.ActiveTabID = tb.ID
	s.syncSidebarHighlight()
	s.syncWatchedDirs()
	for _, p := range panes {
		s.triggerLoad(p)
	}
	s.notifySessionChange()
	return tb
}

// SwitchTab 切换到指定 ID 的标签页，同步目录监听并按需加载或触发带冷却的静默校验。
func (s *AppState) SwitchTab(id int) {
	if s.ActiveTabID == id {
		return
	}
	for _, tb := range s.Tabs {
		if tb.ID == id {
			s.ActiveTabID = id
			s.syncSidebarHighlight()
			s.syncWatchedDirs()
			s.ensureActiveTabLoaded()
			s.notifySessionChange()
			return
		}
	}
}

// CloseTab 关闭指定 ID 的标签页；至少保留 1 个标签页，取消其后台任务并释放引用。
func (s *AppState) CloseTab(id int) bool {
	if len(s.Tabs) <= 1 {
		return false
	}
	for i, tb := range s.Tabs {
		if tb.ID != id {
			continue
		}
		for _, p := range tb.Panes {
			p.dispose()
		}
		// 显式置空尾部元素，避免底层切片继续持有已关闭 Tab 的 PaneState 内存引用。
		copy(s.Tabs[i:], s.Tabs[i+1:])
		s.Tabs[len(s.Tabs)-1] = nil
		s.Tabs = s.Tabs[:len(s.Tabs)-1]

		activeClosed := s.ActiveTabID == id
		if activeClosed {
			nextIdx := i
			if nextIdx >= len(s.Tabs) {
				nextIdx = len(s.Tabs) - 1
			}
			s.ActiveTabID = s.Tabs[nextIdx].ID
		}
		s.syncSidebarHighlight()
		if activeClosed {
			s.syncWatchedDirs()
			s.ensureActiveTabLoaded()
		}
		s.notifySessionChange()
		return true
	}
	return false
}

// TabIndex 返回指定 ID 的标签页在标签栏中的位置；不存在时返回 -1。
func (s *AppState) TabIndex(id int) int {
	for i, tb := range s.Tabs {
		if tb.ID == id {
			return i
		}
	}
	return -1
}

// MoveTab 把 from 位置的标签页移动到 to（拖拽排序落点：目标标签占据的位置）。
// 仅调整 Tabs 顺序，不改变激活标签、面板快照与监听状态（均按 ID 关联）；
// 顺序变化触发会话快照更新，开启「启动时恢复标签页」时会保留新顺序。
// 采用原地搬移且不分配新切片，避免让已渲染的 Tab 指针或底层数组短暂失效。
func (s *AppState) MoveTab(from, to int) bool {
	n := len(s.Tabs)
	if from < 0 || from >= n || to < 0 || to >= n || from == to {
		return false
	}
	tb := s.Tabs[from]
	if from < to {
		copy(s.Tabs[from:], s.Tabs[from+1:to+1])
	} else {
		copy(s.Tabs[to+1:], s.Tabs[to:from])
	}
	s.Tabs[to] = tb
	s.notifySessionChange()
	return true
}

// CloseTabsLeftOf 关闭指定标签左侧的全部标签页，anchor 自身始终保留；返回实际关闭数量。
func (s *AppState) CloseTabsLeftOf(id int) int {
	return s.closeTabsOnSide(id, true)
}

// CloseTabsRightOf 关闭指定标签右侧的全部标签页，anchor 自身始终保留；返回实际关闭数量。
func (s *AppState) CloseTabsRightOf(id int) int {
	return s.closeTabsOnSide(id, false)
}

// closeTabsOnSide 批量关闭 anchor 某一侧的全部标签页。
// anchor 本身永不进入删除范围，因此天然满足“至少保留 1 个标签页”的不变量；
// 若当前激活标签位于被关闭的一侧，激活权回退到 anchor，避免 ActiveTabID 悬空。
func (s *AppState) closeTabsOnSide(anchorID int, left bool) int {
	anchor := s.TabIndex(anchorID)
	if anchor < 0 {
		return 0
	}
	from, to := 0, anchor
	if !left {
		from, to = anchor+1, len(s.Tabs)
	}
	if from >= to {
		return 0
	}

	activeClosed := false
	for _, tb := range s.Tabs[from:to] {
		if tb.ID == s.ActiveTabID {
			activeClosed = true
		}
		for _, p := range tb.Panes {
			p.dispose()
		}
	}

	// 原地把保留区前移覆盖被关闭区间，再显式清空旧尾部引用，
	// 避免底层切片继续持有已关闭 Tab 的内存；copy 自身可安全处理重叠区间。
	n := copy(s.Tabs[from:], s.Tabs[to:])
	for i := from + n; i < len(s.Tabs); i++ {
		s.Tabs[i] = nil
	}
	s.Tabs = s.Tabs[:from+n]

	if activeClosed {
		s.ActiveTabID = anchorID
	}
	s.syncSidebarHighlight()
	if activeClosed {
		s.syncWatchedDirs()
		s.ensureActiveTabLoaded()
	}
	s.notifySessionChange()
	return to - from
}

// NavigateCurrent 导航当前激活面板到目标路径并触发异步加载。
func (s *AppState) NavigateCurrent(target string) {
	s.navigatePane(s.ActivePane(), target)
}

// NavigatePane 激活指定分栏并导航到目标路径。
func (s *AppState) NavigatePane(idx int, target string) {
	s.SetActivePane(idx)
	s.NavigateCurrent(target)
}

// BackPane 激活指定分栏并执行后退。
func (s *AppState) BackPane(idx int) bool {
	s.SetActivePane(idx)
	return s.BackCurrent()
}

// ForwardPane 激活指定分栏并执行前进。
func (s *AppState) ForwardPane(idx int) bool {
	s.SetActivePane(idx)
	return s.ForwardCurrent()
}

// GoUpPane 激活指定分栏并返回父目录。
func (s *AppState) GoUpPane(idx int) bool {
	s.SetActivePane(idx)
	return s.GoUpCurrent()
}

// StartEditPathPane 激活指定分栏并开启路径编辑。
func (s *AppState) StartEditPathPane(idx int) {
	s.SetActivePane(idx)
	s.StartEditPath()
}

// SetSortPane 激活指定分栏并更新其排序方式。
func (s *AppState) SetSortPane(idx int, field fsops.SortField, asc bool) {
	s.SetActivePane(idx)
	s.SetSort(field, asc)
}

// OpenEntryInPane 激活指定分栏并打开对应条目。
func (s *AppState) OpenEntryInPane(idx int, entry fsops.Entry) error {
	s.SetActivePane(idx)
	return s.OpenEntry(entry)
}

func (s *AppState) navigatePane(p *PaneState, target string) {
	if p == nil || target == "" {
		return
	}
	clean := platform.ExpandPath(target)
	if clean == "" {
		return
	}
	p.EditingPath = false
	p.clearPathSuggestions()
	p.RenamingPath = ""
	p.RenameInput = ""
	p.FocusRename = false
	if clean == p.Path && p.ErrMsg == "" && !p.Loading {
		return
	}

	pathChanged := clean != p.Path
	// 重试失败路径（clean 与 p.Path 相同）同样视为一次导航，成功后应进入历史；
	// 但历史末尾已是同一路径时不再重复入栈（例如错误态下重复点击侧边栏同一项）。
	atHistoryTail := p.HistoryIdx >= 0 && p.HistoryIdx < len(p.History) && p.History[p.HistoryIdx] == clean
	if (pathChanged || p.ErrMsg != "") && !atHistoryTail {
		if p.HistoryIdx+1 < len(p.History) {
			p.History = p.History[:p.HistoryIdx+1]
		}
		p.History = append(p.History, clean)
		const maxHistory = 64
		if len(p.History) > maxHistory {
			p.History = p.History[len(p.History)-maxHistory:]
		}
		p.HistoryIdx = len(p.History) - 1
	}
	if pathChanged {
		wasRecent := p.IsRecent()
		p.Path = clean
		if p.IsRecent() {
			p.SortBy = fsops.SortModTime
			p.SortAsc = false
		} else if wasRecent {
			p.SortBy = s.SortBy
			p.SortAsc = s.SortAsc
		}
		p.deferredLoad = false
		p.fallbackOnMissing = false
		p.SearchQuery = ""
		p.Entries = nil
		p.Visible = nil
		p.Subdirs = nil
		p.SelectedRow = -1
		p.NavVersion++
	}

	s.syncSidebarHighlight()
	s.syncWatchedDirs()
	s.triggerLoad(p)
	if pathChanged {
		s.notifySessionChange()
	}
}

// BackCurrent 当前激活面板后退并加载历史目录。
func (s *AppState) BackCurrent() bool {
	p := s.ActivePane()
	if p == nil {
		return false
	}
	if p.ErrMsg != "" && p.HistoryIdx >= 0 && p.HistoryIdx < len(p.History) && p.History[p.HistoryIdx] != p.Path {
		// 错误态：当前路径从未成功打开，加载失败时已从历史回滚，
		// History[HistoryIdx] 就是上一位置，直接回去（不能再递减，否则会越过它）。
		p.Path = p.History[p.HistoryIdx]
	} else {
		if !p.CanBack() {
			return false
		}
		p.HistoryIdx--
		p.Path = p.History[p.HistoryIdx]
	}
	wasRecent := p.IsRecent()
	if p.IsRecent() {
		p.SortBy = fsops.SortModTime
		p.SortAsc = false
	} else if wasRecent {
		p.SortBy = s.SortBy
		p.SortAsc = s.SortAsc
	}
	p.deferredLoad = false
	p.fallbackOnMissing = false
	p.SearchQuery = ""
	p.Entries = nil
	p.Visible = nil
	p.Subdirs = nil
	p.PendingSelectPaths = nil
	p.SelectSyncPaths = nil
	p.EditingPath = false
	p.clearPathSuggestions()
	p.RenamingPath = ""
	p.RenameInput = ""
	p.FocusRename = false
	p.SelectedRow = -1
	p.NavVersion++
	s.syncSidebarHighlight()
	s.syncWatchedDirs()
	s.triggerLoad(p)
	s.notifySessionChange()
	return true
}

// ForwardCurrent 当前激活面板前进并加载历史目录。
func (s *AppState) ForwardCurrent() bool {
	p := s.ActivePane()
	if p == nil || !p.CanForward() {
		return false
	}
	wasRecent := p.IsRecent()
	p.HistoryIdx++
	p.Path = p.History[p.HistoryIdx]
	if p.IsRecent() {
		p.SortBy = fsops.SortModTime
		p.SortAsc = false
	} else if wasRecent {
		p.SortBy = s.SortBy
		p.SortAsc = s.SortAsc
	}
	p.deferredLoad = false
	p.fallbackOnMissing = false
	p.SearchQuery = ""
	p.Entries = nil
	p.Visible = nil
	p.Subdirs = nil
	p.PendingSelectPaths = nil
	p.SelectSyncPaths = nil
	p.EditingPath = false
	p.clearPathSuggestions()
	p.RenamingPath = ""
	p.RenameInput = ""
	p.FocusRename = false
	p.SelectedRow = -1
	p.NavVersion++
	s.syncSidebarHighlight()
	s.syncWatchedDirs()
	s.triggerLoad(p)
	s.notifySessionChange()
	return true
}

// GoUpCurrent 当前激活面板返回父目录。
func (s *AppState) GoUpCurrent() bool {
	p := s.ActivePane()
	if p == nil || p.IsVirtual() {
		return false
	}
	parent := filepath.Dir(p.Path)
	if parent == p.Path {
		return false
	}
	s.NavigateCurrent(parent)
	return true
}

// RecoverToLastGood 从错误态回到最近一次成功加载的目录（输错路径后的一键回退）。
// 这里不做同步 os.Stat：网络卷上可能长时间阻塞 UI 线程；目标若也已失效，错误页会再次出现并提供其它出口。
func (s *AppState) RecoverToLastGood() bool {
	p := s.ActivePane()
	if p == nil {
		return false
	}
	if p.LastGoodPath != "" && platform.CleanPath(p.LastGoodPath) != platform.CleanPath(p.Path) {
		s.NavigateCurrent(p.LastGoodPath)
		return true
	}
	return s.GoHome()
}

// GoHome 导航到用户主目录；主目录未知或已在主目录时返回 false。
func (s *AppState) GoHome() bool {
	p := s.ActivePane()
	if p == nil || s.HomeDir == "" || platform.CleanPath(s.HomeDir) == platform.CleanPath(p.Path) {
		return false
	}
	s.NavigateCurrent(s.HomeDir)
	return true
}

// RefreshCurrent 重新异步读取当前激活面板目录。
func (s *AppState) RefreshCurrent() {
	if p := s.ActivePane(); p != nil {
		p.refreshToast = true
		s.triggerLoad(p)
	}
	s.RefreshVolumesAsync()
}

// RefreshDir 重新异步读取所有正停留在 dir 目录的面板（用于外部应用移走文件后同步视图）。
func (s *AppState) RefreshDir(dir string) {
	clean := platform.CleanPath(dir)
	if clean == "" {
		return
	}
	for _, tb := range s.Tabs {
		for _, p := range tb.Panes {
			if p != nil && platform.CleanPath(p.Path) == clean {
				s.triggerLoad(p)
			}
		}
	}
}

// OpenEntry 打开指定文件条目：目录则进入导航，支持内置预览的图片打开内置图片查看器，
// Linux 白名单内的可执行包（.appimage/.run/.bin）直接运行，其余交由系统默认关联程序打开。
func (s *AppState) OpenEntry(entry fsops.Entry) error {
	if entry.IsDir {
		s.NavigateCurrent(entry.Path)
		return nil
	}
	if fsops.CanPreviewImageEntry(entry) {
		s.OpenImageViewer(entry)
		return nil
	}
	if CanRunEntry(entry) {
		s.RunEntry(entry)
		return nil
	}
	if err := platform.OpenDefault(entry.Path); err != nil {
		// 之前调用方直接丢弃该错误，xdg-open 缺失等场景会表现为「双击没反应」，这里统一给出提示。
		s.pushToast(i18n.T(s.Lang, i18n.ToastOpFailed), err.Error(), true)
		return err
	}
	s.RecordRecentFile(entry.Path)
	return nil
}

// SelectSidebar 处理侧边栏左键点击事件：在当前激活标签页内导航。
func (s *AppState) SelectSidebar(entry SidebarEntry) {
	s.SidebarSelected = entry.ID
	s.NavigateCurrent(entry.Path)
}

// OpenSidebarInNewTab 在新建标签页中打开侧边栏条目（中键或 Cmd/Ctrl+左键触发）；
// 与 SelectSidebar 的差别仅在于落在新标签页，左键默认行为保持不变。
// 一律新建、不查重：与浏览器“总是再开一个”的直觉一致。
func (s *AppState) OpenSidebarInNewTab(entry SidebarEntry) {
	if strings.TrimSpace(entry.Path) == "" {
		return
	}
	s.NewTab(entry.Path)
}

// StartEditPath 进入当前面板的路径编辑模式。
// 废纸篓与「最近打开」等特殊/虚拟视图禁用路径编辑（Cmd/Ctrl+L 与面包屑尾部点击均由此统一拦截）。
func (s *AppState) StartEditPath() {
	p := s.ActivePane()
	if p == nil || !p.CanEditPath() {
		return
	}
	p.EditingPath = true
	if p.IsVirtual() {
		p.PathInput = ""
	} else {
		p.PathInput = p.Path
	}
	p.FocusPathInput = true
	// 进入编辑即预计算一次候选：输入框停在当前目录时可直接用内存快照
	// （打开后按 ↓ 或点击输入框即可看到直属子目录）。
	s.RefreshPathSuggestions()
}

// CancelEditPath 退出路径编辑模式。
func (s *AppState) CancelEditPath() {
	if p := s.ActivePane(); p != nil {
		p.EditingPath = false
		p.FocusPathInput = false
		p.clearPathSuggestions()
	}
}

// CommitEditPath 提交用户输入的路径并跳转。
func (s *AppState) CommitEditPath() {
	p := s.ActivePane()
	if p == nil {
		return
	}
	raw := strings.TrimSpace(p.PathInput)
	p.EditingPath = false
	p.FocusPathInput = false
	p.clearPathSuggestions()
	if raw == "" {
		return
	}
	s.NavigateCurrent(raw)
}

// SetSort 更新当前激活面板的排序字段与顺序，并重建内存可视快照；
// 同时记住为全局最近排序（新 Tab 继承）并异步持久化到 settings.json。
func (s *AppState) SetSort(field fsops.SortField, asc bool) {
	p := s.ActivePane()
	if p == nil {
		return
	}
	if p.SortBy == field && p.SortAsc == asc {
		return
	}
	p.SortBy = field
	p.SortAsc = asc
	p.RebuildVisible(s.ShowHidden, s.FoldersFirst)
	// 最近打开视图的临时表头重排不覆盖普通目录的全局排序偏好。
	if p.IsRecent() {
		return
	}
	// 排序可能由单个 Tab 触发，但作为「最近使用的排序」全局只在真正变化时落盘一次
	s.SortBy = field
	s.SortAsc = asc
	s.notifyPrefsChange()
}

// FocusSearchBox 触发当前面板工具栏过滤框的一次性聚焦（Cmd/Ctrl+F）。
func (s *AppState) FocusSearchBox() {
	if p := s.ActivePane(); p != nil {
		p.EditingPath = false
		p.FocusSearch = true
		p.clearPathSuggestions()
	}
}

// ClearSearch 清空当前面板过滤关键字并立即恢复完整列表。
func (s *AppState) ClearSearch() {
	s.SetSearchQuery("")
}

// SetSearchQuery 更新当前面板过滤关键字，并重建内存可视快照。
// 普通目录（<= 2000 项）即时零延迟过滤；超大目录采用 80ms 防抖在后台过滤，保证快速打字不卡顿。
func (s *AppState) SetSearchQuery(query string) {
	p := s.ActivePane()
	if p == nil || p.SearchQuery == query {
		return
	}
	p.SearchQuery = query
	const debounceThreshold = 2000
	if len(p.Entries) <= debounceThreshold || query == "" {
		p.RebuildVisible(s.ShowHidden, s.FoldersFirst)
		return
	}
	s.scheduleDebouncedFilter(p)
}

func (s *AppState) scheduleDebouncedFilter(p *PaneState) {
	if p.filterTimer != nil {
		p.filterTimer.Stop()
	}
	p.filterSeq++
	paneID := p.ID
	seq := p.filterSeq
	entries := p.Entries // 扫描完成后的只读切片，后台并发读取安全
	showHidden := s.ShowHidden
	foldersFirst := s.FoldersFirst
	if p.IsRecent() {
		showHidden = true
		foldersFirst = false
	}
	query := p.SearchQuery
	sortBy := p.SortBy
	sortAsc := p.SortAsc

	p.filterTimer = time.AfterFunc(80*time.Millisecond, func() {
		visible, unfiltered := fsops.FilterAndSortInto(nil, entries, showHidden, query, sortBy, sortAsc, foldersFirst)
		s.asyncMu.Lock()
		s.pending = append(s.pending, loadResult{
			paneID:     paneID,
			seq:        seq,
			filterOnly: true,
			visible:    visible,
			unfiltered: unfiltered,
		})
		wake := s.onWake
		s.asyncMu.Unlock()
		if wake != nil {
			wake()
		}
	})
}

// SetViewMode 切换详细列表或网格视图。
func (s *AppState) SetViewMode(mode ViewMode) {
	if p := s.ActivePane(); p != nil && p.RenamingPath != "" {
		s.CancelRename()
	}
	if s.ViewMode == mode {
		return
	}
	s.ViewMode = mode
	s.notifyPrefsChange()
}

// SetEditorWordWrap 更新内置编辑器的默认自动换行偏好并触发异步落盘。
func (s *AppState) SetEditorWordWrap(on bool) {
	if s.EditorWordWrap == on {
		return
	}
	s.EditorWordWrap = on
	s.notifyPrefsChange()
}

// SetSidebarWidth 记录用户拖动后的侧边栏宽度并触发异步落盘；
// 越界值统一钳制到 [MinSidebarWidth, MaxSidebarWidth]，非法值回退默认宽度。
func (s *AppState) SetSidebarWidth(w float32) {
	w = ClampSidebarWidth(w)
	if s.SidebarWidth == w {
		return
	}
	s.SidebarWidth = w
	s.notifyPrefsChange()
}

// rebuildQuickAccess 依据完整系统入口目录与当前隐藏集合重建侧边栏可见的 QuickAccess 列表。
// 仅在启动、加载设置或用户切换开关时调用，渲染帧直接消费结果，不做过滤计算。
func (s *AppState) rebuildQuickAccess() {
	visible := make([]SidebarEntry, 0, len(s.quickAccessCatalog))
	for _, e := range s.quickAccessCatalog {
		if s.quickAccessHidden[quickAccessOptionID(e.ID)] {
			continue
		}
		visible = append(visible, e)
	}
	if len(visible) == 0 {
		s.QuickAccess = nil
		return
	}
	s.QuickAccess = visible
}

// QuickAccessOptions 返回设置面板可展示的快速访问入口选项（按侧边栏顺序，平台实际探测到的项，
// 多账户 OneDrive 合并为单个 onedrive 选项）。数据来自启动时缓存目录，渲染帧零 I/O。
func (s *AppState) QuickAccessOptions() []QuickAccessOption {
	if len(s.quickAccessCatalog) == 0 {
		return nil
	}
	options := make([]QuickAccessOption, 0, len(s.quickAccessCatalog))
	seen := make(map[string]struct{}, len(s.quickAccessCatalog))
	for _, e := range s.quickAccessCatalog {
		id := quickAccessOptionID(e.ID)
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		labelKey, customLabel, icon := e.LabelKey, e.CustomLabel, e.Icon
		if id == oneDriveQuickAccessOptionID {
			labelKey = i18n.OneDrive
			customLabel = ""
			icon = icons.Cloud
		}
		options = append(options, QuickAccessOption{
			ID:          id,
			LabelKey:    labelKey,
			CustomLabel: customLabel,
			Icon:        icon,
			Visible:     !s.quickAccessHidden[id],
		})
	}
	return options
}

// hasQuickAccessOption 判断选项 ID 是否对应当前平台实际探测到的快速访问入口。
func (s *AppState) hasQuickAccessOption(id string) bool {
	for _, e := range s.quickAccessCatalog {
		if quickAccessOptionID(e.ID) == id {
			return true
		}
	}
	return false
}

// SetQuickAccessVisible 在设置中显示或隐藏某个快速访问入口：
// 仅内存重建可见列表与侧边栏高亮，并通过既有偏好回调异步落盘；不重新探测平台目录。
func (s *AppState) SetQuickAccessVisible(id string, visible bool) bool {
	if !s.hasQuickAccessOption(id) {
		return false
	}
	wasHidden := s.quickAccessHidden[id]
	if visible == !wasHidden {
		return false
	}
	if visible {
		delete(s.quickAccessHidden, id)
		if len(s.quickAccessHidden) == 0 {
			s.quickAccessHidden = nil
		}
	} else {
		if s.quickAccessHidden == nil {
			s.quickAccessHidden = make(map[string]bool)
		}
		s.quickAccessHidden[id] = true
	}
	s.rebuildQuickAccess()
	s.syncSidebarHighlight()
	s.notifyPrefsChange()
	return true
}

// ApplyQuickAccessHidden 在启动加载设置时应用隐藏选项集合（保持未知 ID，避免账户暂时离线时丢失偏好）。
// 仅重建内存列表与高亮，不触发偏好落盘回调。
func (s *AppState) ApplyQuickAccessHidden(ids []string) {
	var hidden map[string]bool
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if hidden == nil {
			hidden = make(map[string]bool, len(ids))
		}
		hidden[id] = true
	}
	s.quickAccessHidden = hidden
	s.rebuildQuickAccess()
	s.syncSidebarHighlight()
}

// QuickAccessHiddenIDs 返回按字典序排序的隐藏选项 ID 列表，供 settings.json 稳定落盘。
func (s *AppState) QuickAccessHiddenIDs() []string {
	if len(s.quickAccessHidden) == 0 {
		return nil
	}
	ids := make([]string, 0, len(s.quickAccessHidden))
	for id := range s.quickAccessHidden {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// SetQuickAccessCollapsed 记忆「快速访问」分组的折叠状态，并触发全局偏好异步落盘。
// 快速访问由系统探测生成、用户不可增删，折叠只影响展示，不改动条目本身。
func (s *AppState) SetQuickAccessCollapsed(collapsed bool) {
	if s.QuickAccessCollapsed == collapsed {
		return
	}
	s.QuickAccessCollapsed = collapsed
	s.notifyPrefsChange()
}

// SetLocationsCollapsed 记忆「位置与设备」分组的折叠状态，并触发全局偏好异步落盘。
func (s *AppState) SetLocationsCollapsed(collapsed bool) {
	if s.LocationsCollapsed == collapsed {
		return
	}
	s.LocationsCollapsed = collapsed
	s.notifyPrefsChange()
}

// SetAnonymousStats 切换匿名使用统计开关并触发异步落盘；
// 上报器由入口层在 onPrefsChange 中同步启停，关闭后不再产生任何网络请求。
func (s *AppState) SetAnonymousStats(on bool) {
	if s.AnonymousStats == on {
		return
	}
	s.AnonymousStats = on
	s.notifyPrefsChange()
}

// ToggleHidden 切换隐藏文件显示开关，并刷新所有已打开标签页的内存过滤快照。
func (s *AppState) ToggleHidden() {
	s.ShowHidden = !s.ShowHidden
	for _, tb := range s.Tabs {
		for _, p := range tb.Panes {
			p.RebuildVisible(s.ShowHidden, s.FoldersFirst)
		}
	}
	s.notifyPrefsChange()
}

// ToggleFoldersFirst 切换「文件夹置顶」与「文件/文件夹混合排序」，立即重建所有标签页快照并持久化。
func (s *AppState) ToggleFoldersFirst() {
	s.FoldersFirst = !s.FoldersFirst
	for _, tb := range s.Tabs {
		for _, p := range tb.Panes {
			p.RebuildVisible(s.ShowHidden, s.FoldersFirst)
		}
	}
	s.notifyPrefsChange()
}

// SetLang 直接设置界面语言。
func (s *AppState) SetLang(lang i18n.Lang) {
	if s.Lang == lang {
		return
	}
	s.Lang = lang
	s.notifyPrefsChange()
}

// ToggleLang 切换中英文界面语言。
func (s *AppState) ToggleLang() {
	s.Lang = i18n.Toggle(s.Lang)
	s.notifyPrefsChange()
}

// SetThemeMode 设置主题模式（跟随系统 / 亮色 / 暗色）。
func (s *AppState) SetThemeMode(mode theme.Mode) {
	if s.ThemeMode == mode {
		return
	}
	s.ThemeMode = mode
	s.notifyPrefsChange()
}

// ToggleTheme 在暗色与亮色之间切换。
func (s *AppState) ToggleTheme(curDark bool) {
	s.ThemeMode = theme.ToggleDarkLight(curDark)
	s.notifyPrefsChange()
}

// ToggleSettings 打开或关闭设置弹窗；打开设置时关闭其他应用级模态，避免两个模态叠加。
func (s *AppState) ToggleSettings() {
	s.SettingsOpen = !s.SettingsOpen
	if s.SettingsOpen {
		s.AboutOpen = false
		s.LogsOpen = false
		s.CloseImgURLSettings()
	}
}

// OpenLogs 打开本地日志弹窗（菜单入口），并关闭其他应用级模态。
func (s *AppState) OpenLogs() {
	s.SettingsOpen = false
	s.AboutOpen = false
	s.CloseImgURLSettings()
	s.LogsOpen = true
}

// ToggleLogs 打开/关闭本地日志弹窗；与设置、关于、图床互斥，保证同一时间只显示一个应用级模态。
func (s *AppState) ToggleLogs() {
	s.LogsOpen = !s.LogsOpen
	if s.LogsOpen {
		s.SettingsOpen = false
		s.AboutOpen = false
		s.CloseImgURLSettings()
	}
}

// CloseLogs 关闭日志弹窗。
func (s *AppState) CloseLogs() {
	s.LogsOpen = false
}

// OpenAbout 打开关于弹窗，并关闭其他应用级模态，保证同一时间只显示一个应用级模态。
func (s *AppState) OpenAbout() {
	s.SettingsOpen = false
	s.LogsOpen = false
	s.CloseImgURLSettings()
	s.AboutOpen = true
}

// triggerLoad 取消该面板上一次未完成的读取任务，并在后台 goroutine 异步扫描新目录。
func (s *AppState) triggerLoad(p *PaneState) {
	if p.cancelLoad != nil {
		p.cancelLoad()
	}
	if p.cancelSilent != nil {
		p.cancelSilent()
		p.cancelSilent = nil
	}
	if p.filterTimer != nil {
		p.filterTimer.Stop()
		p.filterTimer = nil
	}
	p.filterSeq++
	p.silentLoading = false
	p.silentRescan = false
	p.deferredSilent = nil
	ctx, cancel := context.WithCancel(context.Background())
	p.cancelLoad = cancel
	p.loadSeq++
	p.Loading = true
	p.LoadingSince = time.Now()
	p.ErrMsg = ""
	p.ErrIsPermission = false
	p.ErrNotExist = false
	// 手动刷新的一次性提示标记：仅随本次加载提交，被后续导航覆盖时自然丢弃。
	notifyRefresh := p.refreshToast
	p.refreshToast = false
	// 会话恢复首加载的一次性失效目录回退标记：消费后立即复位，避免影响后续普通导航的错误提示语义。
	p.deferredLoad = false
	fallbackOnMissing := p.fallbackOnMissing
	p.fallbackOnMissing = false

	paneID := p.ID
	seq := p.loadSeq
	targetPath := p.Path
	homeDir := s.HomeDir
	isRecent := platform.IsRecentPath(targetPath)
	var recentSnap []RecentItem
	if isRecent {
		recentSnap = s.RecentSnapshot()
	}
	showHidden := s.ShowHidden
	foldersFirst := s.FoldersFirst
	if isRecent {
		showHidden = true
		foldersFirst = false
	}
	query := p.SearchQuery
	sortBy := p.SortBy
	sortAsc := p.SortAsc

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		var (
			entries []fsops.Entry
			err     error
		)
		if isRecent {
			entries, err = loadRecentEntries(ctx, recentSnap, homeDir)
		} else {
			entries, err = fsops.ReadDir(ctx, targetPath)
		}
		if errors.Is(err, context.Canceled) {
			return
		}
		// 过滤与排序均在后台 goroutine 提前完成，主线程拿到结果后直接替换切片指针即可。
		var visible []fsops.Entry
		var subdirs []fsops.Subdir
		var unfiltered int
		var volKey string
		var fallbackDir string
		if err == nil {
			visible, unfiltered = fsops.FilterAndSortInto(nil, entries, showHidden, query, sortBy, sortAsc, foldersFirst)
			if !isRecent {
				// 顺手提取并排序直属子目录：路径栏补全随后只需内存前缀过滤
				subdirs = fsops.CollectSubdirs(entries)
				volKey = platform.VolumeKey(targetPath)
			}
		} else if fallbackOnMissing && errors.Is(err, os.ErrNotExist) && !platform.IsVirtualPath(targetPath) {
			// 后台探测最近存在的父目录，若磁盘卷整体卸载导致祖先均不可达则回退主目录，零阻塞主线程。
			fallbackDir = nearestExistingAncestor(targetPath)
			if fallbackDir == "" && homeDir != "" {
				fallbackDir = platform.CleanPath(homeDir)
			}
		}

		s.asyncMu.Lock()
		s.pending = append(s.pending, loadResult{
			paneID:        paneID,
			seq:           seq,
			path:          targetPath,
			showHidden:    showHidden,
			foldersFirst:  foldersFirst,
			query:         query,
			sortBy:        sortBy,
			sortAsc:       sortAsc,
			entries:       entries,
			visible:       visible,
			subdirs:       subdirs,
			unfiltered:    unfiltered,
			volKey:        volKey,
			fallbackDir:   fallbackDir,
			notifyRefresh: notifyRefresh,
			err:           err,
		})
		wake := s.onWake
		s.asyncMu.Unlock()

		if wake != nil {
			wake()
		}
	}()
}

// DrainAsync 在主 UI 线程渲染前批量应用已完成的异步目录加载与文件操作结果。
// 自动丢弃已关闭面板或已被新导航覆盖的过期结果（通过 paneID + loadSeq 校验）。
func (s *AppState) DrainAsync() bool {
	s.asyncMu.Lock()
	batch := s.pending
	s.pending = nil
	ops := s.pendingOps
	s.pendingOps = nil
	transferEvs := s.pendingTransfers
	s.pendingTransfers = nil
	edResults := s.pendingEditor
	s.pendingEditor = nil
	ivResults := s.pendingImageViewer
	s.pendingImageViewer = nil
	imgURLEvs := s.pendingImgURL
	s.pendingImgURL = nil
	opens := s.pendingOpens
	s.pendingOpens = nil
	watchEvs := s.pendingWatch
	s.pendingWatch = nil
	s.asyncMu.Unlock()

	applied := false
	// 外部打开请求先交给后台解析（含文件系统 stat），同一帧内的多条请求合并为最少标签页
	if len(opens) > 0 {
		s.resolveExternalOpensAsync(opens)
		applied = true
	}
	// 操作系统目录监听事件已做防抖合并，此处在主线程为匹配的可见面板派发静默校验
	if len(watchEvs) > 0 {
		if s.drainWatchEvents(watchEvs) {
			applied = true
		}
	}
	for _, edRes := range edResults {
		s.applyEditorResult(edRes)
		applied = true
	}
	for _, ivRes := range ivResults {
		s.applyImageViewerResult(ivRes)
		applied = true
	}
	if len(imgURLEvs) > 0 {
		s.applyImgURLEvents(imgURLEvs)
		applied = true
	}
	if len(transferEvs) > 0 {
		s.applyTransferEvents(transferEvs)
		applied = true
	}
	for _, op := range ops {
		s.applyOpResult(op)
		applied = true
	}

	for _, res := range batch {
		p := s.findPane(res.paneID)
		if p == nil {
			continue
		}
		if res.suggestOnly {
			s.applyPathSuggestResult(p, res)
			applied = true
			continue
		}
		if res.filterOnly {
			if p.filterSeq != res.seq {
				continue
			}
			p.Visible = res.visible
			p.UnfilteredCount = res.unfiltered
			if p.SelectedRow >= len(p.Visible) {
				p.SelectedRow = len(p.Visible) - 1
			}
			p.Version++
			applied = true
			continue
		}
		if res.silent {
			if s.applySilentLoadResult(p, res) {
				applied = true
			}
			continue
		}
		if p.loadSeq != res.seq {
			continue
		}
		p.Loading = false
		p.LoadingSince = time.Time{}
		if res.err != nil {
			// 会话恢复时若原目录已被删除或外置卷已卸载，静默回退到后台探测好的最近父目录/主目录，
			// 并清理死路径历史，避免用户启动后面对报错空页。
			if res.fallbackDir != "" && res.fallbackDir != p.Path {
				p.Path = res.fallbackDir
				p.LastGoodPath = res.fallbackDir
				p.History = []string{res.fallbackDir}
				p.HistoryIdx = 0
				p.Entries = nil
				p.Visible = nil
				p.Subdirs = nil
				p.UnfilteredCount = 0
				p.SelectedRow = -1
				p.NavVersion++
				p.Version++
				s.syncSidebarHighlight()
				s.syncWatchedDirs()
				s.triggerLoad(p)
				s.notifySessionChange()
				applied = true
				continue
			}
			p.Entries = nil
			p.Visible = nil
			p.Subdirs = nil
			p.UnfilteredCount = 0
			p.ErrMsg = res.err.Error()
			p.ErrIsPermission = os.IsPermission(res.err) || errors.Is(res.err, os.ErrPermission)
			p.ErrNotExist = errors.Is(res.err, os.ErrNotExist)
			// 本次导航失败：回滚刚写入的历史条目，历史栈里不保留从未成功打开过的死路径。
			// 回滚后 History[HistoryIdx] 即上一位置，由 BackCurrent 的错误态分支直接回去。
			if p.HistoryIdx > 0 && p.HistoryIdx == len(p.History)-1 && p.History[p.HistoryIdx] == p.Path {
				p.History = p.History[:p.HistoryIdx]
				p.HistoryIdx--
			}
			if res.notifyRefresh {
				s.pushToast(i18n.T(s.Lang, i18n.ToastRefreshFailed), res.err.Error(), true)
			}
		} else {
			p.ErrMsg = ""
			p.ErrIsPermission = false
			p.ErrNotExist = false
			p.LastGoodPath = p.Path
			p.lastLoadedAt = time.Now()
			s.updateWatchedDirSize(p.Path, len(res.entries))
			p.Entries = res.entries
			p.Subdirs = res.subdirs
			p.VolumeKey = res.volKey
			// 条件未变时直接复用后台 goroutine 已排好序的可视切片，避免主线程重复排序
			wantShowHidden := s.ShowHidden
			wantFoldersFirst := s.FoldersFirst
			if p.IsRecent() {
				wantShowHidden = true
				wantFoldersFirst = false
			}
			if res.showHidden == wantShowHidden && res.foldersFirst == wantFoldersFirst && res.query == p.SearchQuery && res.sortBy == p.SortBy && res.sortAsc == p.SortAsc {
				p.Visible = res.visible
				p.UnfilteredCount = res.unfiltered
			} else {
				p.Visible, p.UnfilteredCount = fsops.FilterAndSortInto(nil, res.entries, wantShowHidden, p.SearchQuery, p.SortBy, p.SortAsc, wantFoldersFirst)
			}
			// 用户在目录加载完成前就打开了路径编辑：用刚就绪的子目录快照补齐候选
			if p.EditingPath {
				split, base, dir := pathSuggestTarget(p)
				if dir == p.Path {
					p.SuggestDir = base
					p.Suggestions = fsops.FilterSubdirs(p.Subdirs, strings.ToLower(split.prefix), true, maxPathSuggestions)
				}
			}
			// 目录刷新完成后，自动定位到刚刚新建或重命名的条目并按需开启行内重命名
			s.applyPendingFocus(p)
			if res.notifyRefresh {
				s.pushToast(i18n.T(s.Lang, i18n.ToastDirRefreshed), "", false)
			}
		}
		p.Version++
		applied = true
	}
	return applied
}

// WaitAsync 等待当前所有后台扫描任务完成并应用结果（主要供单元测试使用，避免 sleep）。
func (s *AppState) WaitAsync() {
	s.loadGroup.Wait()
	s.DrainAsync()
}

func (s *AppState) findPane(id uint64) *PaneState {
	for _, tb := range s.Tabs {
		for _, p := range tb.Panes {
			if p.ID == id {
				return p
			}
		}
	}
	return nil
}

// syncSidebarHighlight 根据当前激活面板路径同步侧边栏选中态。
func (s *AppState) syncSidebarHighlight() {
	p := s.ActivePane()
	if p == nil {
		s.SidebarSelected = ""
		return
	}
	if p.IsTrash() {
		s.SidebarSelected = "trash"
		return
	}
	for _, e := range s.QuickAccess {
		if platform.CleanPath(e.Path) == p.Path {
			s.SidebarSelected = e.ID
			return
		}
	}
	// 用户收藏优先于系统卷参与高亮：同一路径被收藏后点侧边栏能正确定位到收藏项。
	for _, b := range s.Bookmarks {
		if b.Path == p.Path {
			s.SidebarSelected = b.ID
			return
		}
	}
	for _, e := range s.Locations {
		if platform.CleanPath(e.Path) == p.Path {
			s.SidebarSelected = e.ID
			return
		}
	}
	s.SidebarSelected = ""
}
