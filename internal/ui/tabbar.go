package zfmui

import (
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

type tabAction uint8

const (
	tabActionNone tabAction = iota
	tabActionSwitch
	tabActionClose
)

// renderTabBar 渲染方案 A 的顶部一体化多标签栏：
// 隐藏横向滚动条，将 "+" 新建按钮与溢出时的 "⌄" 标签页下拉列表永远固定在末尾；空白区支持窗口拖拽。
func (v *AppView) renderTabBar(c *ui.Context, pal *theme.Palette, bar ui.TitleBar) {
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
			// 标签滚动容器：不展示横向滚动条（保留触控板/滚轮横滑）；未溢出时贴合内容宽度，溢出时收缩让位给右侧固定按钮
			ui.ScrollHorizontal(c).
				Shrink(1).
				MinWidth(0).
				Scrollbars(false).
				TrackScroll(&v.tabScroll).
				Children(func() {
					ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
						showClose := len(v.state.Tabs) > 1
						var closeTabID, switchTabID int
						for _, tb := range v.state.Tabs {
							action, tabEl := v.renderTabItem(c, pal, tb, tb.ID == v.state.ActiveTabID, showClose)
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
			if pane := tb.Active(); pane != nil && !pane.IsTrash() {
				parent := filepath.Base(filepath.Dir(pane.Path))
				if parent != "" && parent != "." && parent != string(filepath.Separator) {
					label = title + " — " + parent
				}
			}
		}
		if m.Item(label).Checked(tb.ID == v.state.ActiveTabID).Chosen() {
			v.state.SwitchTab(tb.ID)
		}
	}
}

func paneDisplayTitle(pane *core.PaneState, lang i18n.Lang) string {
	if pane == nil {
		return i18n.T(lang, i18n.Home)
	}
	if pane.IsTrash() {
		return i18n.T(lang, i18n.Trash)
	}
	return pane.DisplayName()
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

func (v *AppView) renderTabItem(c *ui.Context, pal *theme.Palette, tb *core.Tab, active, showClose bool) (tabAction, ui.Element) {
	lang := v.state.Lang
	title := tabDisplayTitle(tb, lang)
	isTrash := false
	if pane := tb.Active(); pane != nil {
		isTrash = pane.IsTrash()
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
		Label(title)

	iconName := icons.Folder
	if isTrash {
		iconName = icons.Trash
	}
	iconColor := pal.TextMuted
	textColor := pal.TextSecondary
	if active {
		tab.Background(pal.CanvasBg).Border(1, pal.Border).KeepFocus()
		if isTrash {
			iconColor = pal.Accent
		} else {
			iconColor = pal.FolderColor
		}
		textColor = pal.TextPrimary
	} else if tab.Hovered() {
		tab.Background(pal.SurfaceHover)
		textColor = pal.TextPrimary
	}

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

	if closed {
		return tabActionClose, tab
	}
	if tab.Clicked() && !active {
		return tabActionSwitch, tab
	}
	return tabActionNone, tab
}
