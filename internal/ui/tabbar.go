package zfmui

import (
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/platform"
	"zfm/internal/theme"
)

type tabAction uint8

const (
	tabActionNone tabAction = iota
	tabActionSwitch
	tabActionClose
)

// tabDragPayload 是标签页拖拽排序的窗口内负载：只携带稳定 ID。
// 与文件拖拽负载（fileDragPayload）、收藏排序负载（bookmarkDragPayload）类型不同，
// 因此拖到文件区或收藏行不会误触发其他行为。
type tabDragPayload struct {
	ID int
}

// tabMove 是暂存到下一帧帧首的标签页排序变更，避免渲染遍历期间原地改动 Tabs。
type tabMove struct {
	from    int
	to      int
	pending bool
}

// renderTabBar 渲染方案 A 的顶部一体化多标签栏：
// 隐藏横向滚动条，将 "+" 新建按钮与溢出时的 "⌄" 标签页下拉列表永远固定在末尾；空白区支持窗口拖拽。
func (v *AppView) renderTabBar(c *ui.Context, pal *theme.Palette, bar ui.TitleBar) {
	// 先执行上一帧标签右键菜单产生的延迟操作：ContextMenu 的 build 回调
	// 可能在标签 range 渲染期间触发，若当场插入/缩容 Tabs 会让后续迭代读到错误或已置空的元素。
	v.applyPendingTabMenuAction()

	lang := v.state.Lang
	topH := max(bar.Height, headerHeight)
	leftInset := float32(10)
	if v.sidebarCollapsed {
		leftInset = max(bar.Left+10, 10)
	}
	rightInset := bar.Right + 10

	// 当新建标签页或从下拉列表切换标签页时，自动把当前激活 Tab 滚入可视区
	revealTabID := 0
	if v.state.ActiveTabID != v.lastActiveTabID {
		v.lastActiveTabID = v.state.ActiveTabID
		revealTabID = v.state.ActiveTabID
	}

	ui.Row(c).
		Height(topH).
		Padding(0, rightInset, 0, leftInset).
		Gap(4).
		AlignItems(ui.Center).
		Background(pal.ShellBg).
		BorderWidth(0, 0, 1, 0).
		BorderColor(pal.Border).
		DragWindow().
		Shrink(0).
		Children(func() {
			// 标签拖拽排序进行中时，靠近标签条左右边缘自动横向滚动，便于把标签拖到屏幕外的位置
			v.tabDragActive = false
			// 标签滚动容器：不展示横向滚动条（保留触控板/滚轮横滑）；未溢出时贴合内容宽度，溢出时收缩让位给右侧固定按钮
			scrollEl := ui.ScrollHorizontal(c).
				Shrink(1).
				MinWidth(0).
				Scrollbars(false).
				TrackScroll(&v.tabScroll).
				Children(func() {
					ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
						showClose := len(v.state.Tabs) > 1
						var closeTabID, switchTabID int
						for idx, tb := range v.state.Tabs {
							action, tabEl := v.renderTabItem(c, pal, tb, idx, tb.ID == v.state.ActiveTabID, showClose)
							if tb.ID == revealTabID {
								tabEl.ScrollIntoView()
							}
							switch action {
							case tabActionClose:
								closeTabID = tb.ID
							case tabActionSwitch:
								switchTabID = tb.ID
							}
						}

						// 遍历结束后再统一修改 Tabs / ActiveTabID，避免 range 遍历期间原地缩容底层数组
						if closeTabID > 0 {
							v.state.CloseTab(closeTabID)
						} else if switchTabID > 0 {
							v.state.SwitchTab(switchTabID)
						}
					})
				})
			v.autoscrollDuringTabDrag(c, scrollEl)

			// 新建标签页按钮（+）：永远固定在标签条末尾，不被溢出挤出视野
			if iconButton(c.Key("new-tab"), pal, icons.Plus, i18n.T(lang, i18n.NewTab), 28, false) {
				v.state.NewTab("")
			}

			// 当标签条发生横向溢出时，在 "+" 右侧显示全部标签页下拉列表按钮（⌄）
			if v.tabScroll.MaxX > 0.5 {
				v.renderTabOverflowButton(c, pal)
			}

			// 右侧可拖拽空白区：未溢出时自然铺满剩余标题栏，溢出时自动收缩至 0
			ui.Box(c).Grow(1).MinWidth(0).FillHeight().DragWindow()
		})
}

func (v *AppView) renderTabOverflowButton(c *ui.Context, pal *theme.Palette) {
	lang := v.state.Lang
	btn := ui.ButtonBase(c.Key("tab-overflow")).
		Width(28).
		Height(28).
		Radius(6).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Cursor(ui.CursorPointer).
		Label(i18n.T(lang, i18n.AllTabs)).
		Tooltip(i18n.T(lang, i18n.AllTabs))
	if btn.Pressed() {
		btn.Background(pal.SurfaceActive)
	} else if btn.Hovered() {
		btn.Background(pal.SurfaceHover)
	}
	btn.Children(func() {
		ui.Icon(c, icons.Get(icons.ChevronDown)).FontSize(14).TextColor(pal.TextSecondary)
	})
	btn.PopoverMenuButton(func(m *ui.Menu) {
		v.buildTabOverflowMenu(m)
	}, ui.PopoverMenuButtonOptions{
		At:   ui.AnchorBottomEnd,
		Self: ui.AnchorTopEnd,
	})
}

// buildTabOverflowMenu 构建全部已打开标签页的快速切换菜单；当存在同名目录时自动附带父目录名便于区分。
func (v *AppView) buildTabOverflowMenu(m *ui.Menu) {
	lang := v.state.Lang
	counts := make(map[string]int, len(v.state.Tabs))
	for _, tb := range v.state.Tabs {
		counts[tabDisplayTitle(tb, lang)]++
	}

	for _, tb := range v.state.Tabs {
		title := tabDisplayTitle(tb, lang)
		label := title
		if counts[title] > 1 {
			if pane := tb.Active(); pane != nil && !pane.IsTrash() && !pane.IsRecent() {
				if parent := paneParentDisplayName(pane); parent != "" {
					label = title + " — " + parent
				}
			}
		}
		if m.Item(label).Checked(tb.ID == v.state.ActiveTabID).Chosen() {
			v.state.SwitchTab(tb.ID)
		}
	}
}

// paneParentDisplayName 返回父目录的展示名，用于标签页同名去重。
// 根路径本身没有有意义的父目录名，返回空串，避免拼出 "C: — \" 之类的尾巴；
// 父目录恰好是卷根时同样使用卷名（如 "Macintosh HD"），比 "/" 更有辨识度。
func paneParentDisplayName(pane *core.PaneState) string {
	clean := filepath.Clean(pane.Path)
	if clean == "" || clean == "." || filepath.Dir(clean) == clean {
		return ""
	}
	parent := filepath.Dir(clean)
	if name, ok := platform.VolumeNameForPath(parent); ok {
		return name
	}
	base := filepath.Base(parent)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return ""
	}
	return base
}

// isVolumeRoot 判断面板是否停留在磁盘卷根路径（macOS "/"、Windows "C:\"、挂载卷根），
// 用于给标签页换用硬盘图标，与侧边栏「位置与设备」保持视觉一致。
func isVolumeRoot(pane *core.PaneState) bool {
	if pane == nil || pane.IsTrash() || pane.IsRecent() {
		return false
	}
	clean := filepath.Clean(pane.Path)
	if clean == "" || clean == "." {
		return false
	}
	return filepath.Dir(clean) == clean
}

// tabTooltip 返回标签页的完整路径提示：根目录显示卷名后，仍可悬停核对真实路径；
// 双栏标签同时展示两侧路径。废纸篓与最近打开不暴露内部协议路径。
func tabTooltip(tb *core.Tab, lang i18n.Lang) string {
	if tb == nil {
		return ""
	}
	if tb.IsSplit() {
		if len(tb.Panes) >= 2 {
			left := tabPaneTooltip(tb.Panes[0], lang)
			right := tabPaneTooltip(tb.Panes[1], lang)
			return left + " | " + right
		}
		return ""
	}
	pane := tb.Active()
	if pane == nil || pane.IsTrash() || pane.IsRecent() {
		return ""
	}
	return pane.Path
}

func tabPaneTooltip(pane *core.PaneState, lang i18n.Lang) string {
	if pane == nil {
		return ""
	}
	if pane.IsTrash() || pane.IsRecent() {
		return paneDisplayTitle(pane, lang)
	}
	return pane.Path
}

func paneDisplayTitle(pane *core.PaneState, lang i18n.Lang) string {
	if pane == nil {
		return i18n.T(lang, i18n.Home)
	}
	if pane.IsTrash() {
		return i18n.T(lang, i18n.Trash)
	}
	if pane.IsRecent() {
		return i18n.T(lang, i18n.Recent)
	}
	name := pane.DisplayName()
	// Linux 根卷没有系统卷名，DisplayName 会退化成裸分隔符；这里统一显示本地化的
	// 「根目录 / Root」，与侧边栏「位置与设备」保持同一口径。macOS/Windows 的卷根
	// 总有卷名，不会走到这个分支；面包屑与 Tooltip 仍保留真实路径。
	if isVolumeRoot(pane) && name == string(filepath.Separator) {
		return i18n.T(lang, i18n.RootVolume)
	}
	return name
}

func tabDisplayTitle(tb *core.Tab, lang i18n.Lang) string {
	if tb == nil {
		return i18n.T(lang, i18n.Home)
	}
	if tb.IsSplit() {
		return paneDisplayTitle(tb.Panes[0], lang) + " | " + paneDisplayTitle(tb.Panes[1], lang)
	}
	return paneDisplayTitle(tb.Active(), lang)
}

func (v *AppView) renderTabItem(c *ui.Context, pal *theme.Palette, tb *core.Tab, idx int, active, showClose bool) (tabAction, ui.Element) {
	lang := v.state.Lang
	title := tabDisplayTitle(tb, lang)
	isTrash := false
	isRecent := false
	isVolume := false
	if pane := tb.Active(); pane != nil {
		isTrash = pane.IsTrash()
		isRecent = pane.IsRecent()
		isVolume = !isTrash && !isRecent && isVolumeRoot(pane)
	}

	maxW := float32(176)
	if tb.IsSplit() {
		maxW = 228
	}

	tab := ui.Row(c.Key(tb.ID)).
		Height(28).
		MinWidth(96).
		MaxWidth(maxW).
		Padding(0, 8, 0, 10).
		Gap(6).
		Radius(7).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer).
		Shrink(0).
		Label(title).
		ContextMenu(func(m *ui.Menu) {
			v.buildTabContextMenu(m, tb)
		})
	if tip := tabTooltip(tb, lang); tip != "" {
		tab.Tooltip(tip)
	}

	// 中键按下即关闭该标签页；仅剩一个标签页时 CloseTab 内部会拒绝，保持不变量。
	bindMiddleClick(tab, func() {
		v.state.CloseTab(tb.ID)
	})

	// 该标签页拥有音频迷你播放器时改用音乐图标与音频语义色，方便在多个标签页之间辨认。
	hasAudio := v.state.Audio.Open && v.state.Audio.TabID == tb.ID

	iconName := icons.Folder
	switch {
	case hasAudio:
		iconName = icons.Music
	case isTrash:
		iconName = icons.Trash
	case isRecent:
		iconName = icons.Clock
	case isVolume:
		// 磁盘卷根使用硬盘图标，与侧边栏「位置与设备」保持一致
		iconName = icons.HardDrive
	}
	iconColor := pal.TextMuted
	textColor := pal.TextSecondary
	if hasAudio {
		// 非激活标签页也保留音频色，便于一眼看出哪个标签页挂着播放器
		iconColor = pal.AudioColor
	}
	if active {
		tab.Background(pal.CanvasBg).Border(1, pal.Border).KeepFocus()
		switch {
		case hasAudio:
			iconColor = pal.AudioColor
		case isTrash || isRecent:
			iconColor = pal.Accent
		default:
			iconColor = pal.FolderColor
		}
		textColor = pal.TextPrimary
	} else if tab.Hovered() {
		tab.Background(pal.SurfaceHover)
		textColor = pal.TextPrimary
	}

	// 拖拽排序：拖到目标标签即占据该标签的位置（与侧边栏收藏排序语义一致）。
	// 起拖与落点均按稳定 ID 定位，避免依赖渲染时下标。
	if payload, ok := ui.Drop[tabDragPayload](tab); ok {
		if payload.ID != tb.ID {
			if from := v.state.TabIndex(payload.ID); from >= 0 && from != idx {
				v.pendingTabMove = tabMove{from: from, to: idx, pending: true}
			}
		}
	}
	if payload, ok := ui.DragOver[tabDragPayload](tab); ok && payload.ID != tb.ID {
		tab.Background(pal.AccentSoft)
		textColor = pal.TextPrimary
	}
	tab.Drag(tabDragPayload{ID: tb.ID})

	closed := false
	tab.Children(func() {
		ui.Icon(c, icons.Get(iconName)).FontSize(13).TextColor(iconColor).Shrink(0)
		lbl := ui.Text(c, title).
			FontSize(12).
			TextColor(textColor).
			SingleLine().
			Grow(1).
			MinWidth(0)
		if active {
			lbl.FontWeight(500)
		}

		if showClose {
			closeBtn := ui.ButtonBase(c.Key("close")).
				Width(18).
				Height(18).
				Radius(4).
				AlignItems(ui.Center).
				Justify(ui.Center).
				Cursor(ui.CursorPointer).
				Shrink(0).
				Label(i18n.T(lang, i18n.CloseTab))
			if closeBtn.Hovered() {
				closeBtn.Background(pal.SurfaceActive)
			}
			closeBtn.Children(func() {
				ui.Icon(c, icons.Get(icons.Close)).FontSize(10).TextColor(pal.TextMuted)
			})
			if closeBtn.Clicked() {
				closed = true
			}
		}
	})

	if tab.Dragging() {
		v.tabDragActive = true
	}
	if closed {
		return tabActionClose, tab
	}
	if tab.Clicked() && !active {
		return tabActionSwitch, tab
	}
	return tabActionNone, tab
}

// autoscrollDuringTabDrag 在拖拽标签页时按指针位置自动横向滚动标签条：
// 左右各 36 DIP 为热区，每帧滚动 14 DIP，并持续请求下一帧，
// 让指针停在边缘不动时也能继续滚向标签条两端被遮住的标签。
func (v *AppView) autoscrollDuringTabDrag(c *ui.Context, scrollEl ui.Element) {
	if !v.tabDragActive {
		return
	}
	x, _, over := scrollEl.PointerPosition()
	if !over {
		return
	}
	const (
		edge = 36.0
		step = 14.0
	)
	w := scrollEl.Bounds().W
	if x < edge && v.tabScroll.X > 0 {
		v.tabScroll.X = max(0, v.tabScroll.X-step)
		c.AnimationFrame()
		return
	}
	if x > w-edge && v.tabScroll.X < v.tabScroll.MaxX {
		v.tabScroll.X = min(v.tabScroll.MaxX, v.tabScroll.X+step)
		c.AnimationFrame()
	}
}

// tabMenuActionKind 标识标签页右键菜单触发的延迟操作。
type tabMenuActionKind uint8

const (
	tabMenuNone tabMenuActionKind = iota
	tabMenuDuplicate
	tabMenuClose
	tabMenuCloseLeft
	tabMenuCloseRight
)

// tabMenuAction 记录菜单选中后待执行的操作与目标标签，延迟到下一帧帧首统一应用。
type tabMenuAction struct {
	kind  tabMenuActionKind
	tabID int
}

// applyPendingTabMenuAction 在标签栏渲染前统一执行右键菜单选中的操作。
func (v *AppView) applyPendingTabMenuAction() {
	act := v.pendingTabMenu
	if act.kind == tabMenuNone {
		return
	}
	v.pendingTabMenu = tabMenuAction{}
	switch act.kind {
	case tabMenuDuplicate:
		v.state.DuplicateTab(act.tabID)
	case tabMenuClose:
		v.state.CloseTab(act.tabID)
	case tabMenuCloseLeft:
		v.state.CloseTabsLeftOf(act.tabID)
	case tabMenuCloseRight:
		v.state.CloseTabsRightOf(act.tabID)
	}
}

// buildTabContextMenu 构建标签页右键菜单：
// 支持复制标签页、关闭自身与批量关闭左右两侧标签；右键命中的标签始终保留，
// 因此“关闭左侧/右侧”不会把标签栏清空，边界侧自动置灰。
// 右键不切换激活标签，菜单只作用于被右键的那个标签。
//
// 菜单操作只登记到 pendingTabMenu，由 applyPendingTabMenuAction 在帧首执行，
// 避免 Chosen 回调在标签遍历渲染期间修改 Tabs 切片。
func (v *AppView) buildTabContextMenu(m *ui.Menu, tb *core.Tab) {
	if tb == nil {
		return
	}
	lang := v.state.Lang
	idx := v.state.TabIndex(tb.ID)
	if idx < 0 {
		return
	}

	if m.Item(i18n.T(lang, i18n.DuplicateTab)).Chosen() {
		v.pendingTabMenu = tabMenuAction{kind: tabMenuDuplicate, tabID: tb.ID}
	}
	m.Separator()
	if m.Item(i18n.T(lang, i18n.CloseTab)).Disabled(len(v.state.Tabs) <= 1).Chosen() {
		v.pendingTabMenu = tabMenuAction{kind: tabMenuClose, tabID: tb.ID}
	}
	m.Separator()
	if m.Item(i18n.T(lang, i18n.CloseLeftTabs)).Disabled(idx <= 0).Chosen() {
		v.pendingTabMenu = tabMenuAction{kind: tabMenuCloseLeft, tabID: tb.ID}
	}
	if m.Item(i18n.T(lang, i18n.CloseRightTabs)).Disabled(idx >= len(v.state.Tabs)-1).Chosen() {
		v.pendingTabMenu = tabMenuAction{kind: tabMenuCloseRight, tabID: tb.ID}
	}
}
