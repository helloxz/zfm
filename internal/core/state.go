package core

import (
	"os"
	"path/filepath"
	"strings"

	"zfm/assets/icons"
	"zfm/internal/i18n"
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
	GroupFavorites SidebarGroup = iota
	GroupLocations
)

// SidebarEntry 描述侧边栏的一条导航项。
type SidebarEntry struct {
	ID          string
	Path        string
	LabelKey    i18n.Key
	CustomLabel string // 非空时优先展示自定义名称（如外置卷名）
	Icon        icons.Name
	Group       SidebarGroup
}

// Label 返回当前语言下的展示名称。
func (e SidebarEntry) Label(lang i18n.Lang) string {
	if e.CustomLabel != "" {
		return e.CustomLabel
	}
	return i18n.T(lang, e.LabelKey)
}

// PaneState 独立封装单个文件浏览面板的运行状态。
// 一期每个 Tab 持有 1 个 PaneState；二期扩展为最多 2 个即可无缝支持左右双栏分屏。
type PaneState struct {
	Path        string
	History     []string
	HistoryIdx  int
	SearchQuery string
	// SelectedIDs 保存当前面板选中的条目路径，关闭 Tab 时随 PaneState 一并释放。
	SelectedIDs map[string]struct{}
	ScrollY     float32
}

// NewPaneState 创建并初始化单个浏览面板状态。
func NewPaneState(initialPath string) *PaneState {
	clean := filepath.Clean(initialPath)
	return &PaneState{
		Path:        clean,
		History:     []string{clean},
		HistoryIdx:  0,
		SelectedIDs: make(map[string]struct{}),
	}
}

// Navigate 切换到新目录，并维护前进/后退历史栈。
func (p *PaneState) Navigate(target string) {
	if target == "" {
		return
	}
	clean := filepath.Clean(target)
	if clean == p.Path {
		return
	}
	// 截断当前索引之后的前进历史，控制历史栈长度避免无限增长。
	if p.HistoryIdx+1 < len(p.History) {
		p.History = p.History[:p.HistoryIdx+1]
	}
	p.History = append(p.History, clean)
	const maxHistory = 64
	if len(p.History) > maxHistory {
		p.History = p.History[len(p.History)-maxHistory:]
	}
	p.HistoryIdx = len(p.History) - 1
	p.Path = clean
	p.SearchQuery = ""
	clear(p.SelectedIDs)
	p.ScrollY = 0
}

// CanBack 返回是否可以后退。
func (p *PaneState) CanBack() bool {
	return p.HistoryIdx > 0
}

// CanForward 返回是否可以前进。
func (p *PaneState) CanForward() bool {
	return p.HistoryIdx >= 0 && p.HistoryIdx+1 < len(p.History)
}

// Back 后退到上一条浏览历史。
func (p *PaneState) Back() bool {
	if !p.CanBack() {
		return false
	}
	p.HistoryIdx--
	p.Path = p.History[p.HistoryIdx]
	p.SearchQuery = ""
	clear(p.SelectedIDs)
	p.ScrollY = 0
	return true
}

// Forward 前进到下一条浏览历史。
func (p *PaneState) Forward() bool {
	if !p.CanForward() {
		return false
	}
	p.HistoryIdx++
	p.Path = p.History[p.HistoryIdx]
	p.SearchQuery = ""
	clear(p.SelectedIDs)
	p.ScrollY = 0
	return true
}

// GoUp 跳转到当前路径的父目录。
func (p *PaneState) GoUp() bool {
	parent := filepath.Dir(p.Path)
	if parent == p.Path {
		return false
	}
	p.Navigate(parent)
	return true
}

// DisplayName 提取当前目录的末级展示名称，用于 Tab 标题展示。
func (p *PaneState) DisplayName() string {
	base := filepath.Base(p.Path)
	if base == "" || base == "." {
		return p.Path
	}
	return base
}

// Breadcrumbs 将当前路径拆分为有序面包屑片段，供路径栏渲染与跳转。
func (p *PaneState) Breadcrumbs() []Breadcrumb {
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

	if rest == "" {
		return crumbs
	}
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
	return crumbs
}

// Breadcrumb 表示路径栏中的单个可点击节点。
type Breadcrumb struct {
	Label string
	Path  string
}

// Tab 表示顶栏中的一个标签页，内部持有独立的 PaneState 列表（二期双栏预留）。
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

// AppState 为应用全局纯业务状态容器，不依赖任何 UI 渲染上下文。
type AppState struct {
	Tabs        []*Tab
	ActiveTabID int
	nextTabID   int

	// 侧边栏导航项与选中状态
	Favorites       []SidebarEntry
	Locations       []SidebarEntry
	SidebarSelected string

	// 全局浏览与外观偏好
	ViewMode     ViewMode
	ShowHidden   bool
	ThemeMode    theme.Mode
	Lang         i18n.Lang
	SettingsOpen bool

	// M1 阶段用于现场实测中文输入法（IME）的轻量输入状态，M2 将替换为真实列表内容。
	IMETestText string
	HomeDir     string
}

// NewAppState 构建默认应用状态，自动探测当前用户主目录作为初始路径。
func NewAppState() *AppState {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = string(filepath.Separator)
	}
	home = filepath.Clean(home)

	s := &AppState{
		nextTabID: 1,
		ViewMode:  ViewList,
		ThemeMode: theme.ModeSystem,
		Lang:      i18n.LangZH,
		HomeDir:   home,
	}

	s.Favorites = []SidebarEntry{
		{ID: "home", Path: home, LabelKey: i18n.Home, Icon: icons.Home, Group: GroupFavorites},
		{ID: "desktop", Path: filepath.Join(home, "Desktop"), LabelKey: i18n.Desktop, Icon: icons.Desktop, Group: GroupFavorites},
		{ID: "documents", Path: filepath.Join(home, "Documents"), LabelKey: i18n.Documents, Icon: icons.File, Group: GroupFavorites},
		{ID: "downloads", Path: filepath.Join(home, "Downloads"), LabelKey: i18n.Downloads, Icon: icons.Download, Group: GroupFavorites},
	}

	rootPath := string(filepath.Separator)
	if vol := filepath.VolumeName(home); vol != "" {
		rootPath = vol + string(filepath.Separator)
	}
	s.Locations = []SidebarEntry{
		{ID: "root-disk", Path: rootPath, LabelKey: i18n.LocalDisk, Icon: icons.HardDrive, Group: GroupLocations},
	}

	s.NewTab(home)
	s.syncSidebarHighlight()
	return s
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

// NewTab 新建一个标签页并切换为当前激活标签。
func (s *AppState) NewTab(path string) *Tab {
	if path == "" {
		path = s.HomeDir
	}
	tb := &Tab{
		ID:         s.nextTabID,
		Panes:      []*PaneState{NewPaneState(path)},
		ActivePane: 0,
	}
	s.nextTabID++
	s.Tabs = append(s.Tabs, tb)
	s.ActiveTabID = tb.ID
	s.syncSidebarHighlight()
	return tb
}

// SwitchTab 切换到指定 ID 的标签页。
func (s *AppState) SwitchTab(id int) {
	for _, tb := range s.Tabs {
		if tb.ID == id {
			s.ActiveTabID = id
			s.syncSidebarHighlight()
			return
		}
	}
}

// CloseTab 关闭指定 ID 的标签页；至少保留 1 个标签页，并及时释放关闭标签页的引用以便 GC 回收。
func (s *AppState) CloseTab(id int) bool {
	if len(s.Tabs) <= 1 {
		return false
	}
	for i, tb := range s.Tabs {
		if tb.ID != id {
			continue
		}
		// 显式置空尾部元素，避免底层切片继续持有已关闭 Tab 的 PaneState 内存引用。
		copy(s.Tabs[i:], s.Tabs[i+1:])
		s.Tabs[len(s.Tabs)-1] = nil
		s.Tabs = s.Tabs[:len(s.Tabs)-1]

		if s.ActiveTabID == id {
			nextIdx := i
			if nextIdx >= len(s.Tabs) {
				nextIdx = len(s.Tabs) - 1
			}
			s.ActiveTabID = s.Tabs[nextIdx].ID
		}
		s.syncSidebarHighlight()
		return true
	}
	return false
}

// NavigateCurrent 导航当前激活面板到目标路径。
func (s *AppState) NavigateCurrent(path string) {
	p := s.ActivePane()
	if p == nil {
		return
	}
	p.Navigate(path)
	s.syncSidebarHighlight()
}

// SelectSidebar 处理侧边栏点击事件。
func (s *AppState) SelectSidebar(entry SidebarEntry) {
	s.SidebarSelected = entry.ID
	s.NavigateCurrent(entry.Path)
}

// SetViewMode 切换详细列表或网格视图。
func (s *AppState) SetViewMode(mode ViewMode) {
	s.ViewMode = mode
}

// ToggleHidden 切换隐藏文件显示开关。
func (s *AppState) ToggleHidden() {
	s.ShowHidden = !s.ShowHidden
}

// SetLang 直接设置界面语言。
func (s *AppState) SetLang(lang i18n.Lang) {
	s.Lang = lang
}

// ToggleLang 切换中英文界面语言。
func (s *AppState) ToggleLang() {
	s.Lang = i18n.Toggle(s.Lang)
}

// SetThemeMode 设置主题模式（跟随系统 / 亮色 / 暗色）。
func (s *AppState) SetThemeMode(mode theme.Mode) {
	s.ThemeMode = mode
}

// ToggleTheme 在暗色与亮色之间切换。
func (s *AppState) ToggleTheme(curDark bool) {
	s.ThemeMode = theme.ToggleDarkLight(curDark)
}

// ToggleSettings 打开或关闭设置弹窗。
func (s *AppState) ToggleSettings() {
	s.SettingsOpen = !s.SettingsOpen
}

// syncSidebarHighlight 根据当前激活面板路径同步侧边栏选中态。
func (s *AppState) syncSidebarHighlight() {
	p := s.ActivePane()
	if p == nil {
		s.SidebarSelected = ""
		return
	}
	for _, e := range s.Favorites {
		if filepath.Clean(e.Path) == p.Path {
			s.SidebarSelected = e.ID
			return
		}
	}
	for _, e := range s.Locations {
		if filepath.Clean(e.Path) == p.Path {
			s.SidebarSelected = e.ID
			return
		}
	}
	s.SidebarSelected = ""
}
