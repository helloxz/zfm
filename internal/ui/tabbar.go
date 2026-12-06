package zfmui

import (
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
// 空白区域支持窗口拖拽，右侧自动预留 Windows 窗口控制按钮安全区（bar.Right），不堆放低频设置项。
func (v *AppView) renderTabBar(c *ui.Context, pal *theme.Palette, bar ui.TitleBar) {
	lang := v.state.Lang
	topH := max(bar.Height, headerHeight)
	rightInset := bar.Right + 10

	ui.Row(c).
		Height(topH).
		Padding(0, rightInset, 0, 10).
		Gap(6).
		AlignItems(ui.Center).
		Background(pal.ShellBg).
		BorderWidth(0, 0, 1, 0).
		BorderColor(pal.Border).
		DragWindow().
		Shrink(0).
		Children(func() {
			// 标签列表区域：可横向滚动，避免标签过多时挤压窗口
			ui.ScrollHorizontal(c).Grow(1).MinWidth(0).Children(func() {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					showClose := len(v.state.Tabs) > 1
					var closeTabID, switchTabID int
					for _, tb := range v.state.Tabs {
						switch v.renderTabItem(c, pal, tb, tb.ID == v.state.ActiveTabID, showClose) {
						case tabActionClose:
							closeTabID = tb.ID
						case tabActionSwitch:
							switchTabID = tb.ID
						}
					}

					// 遍历结束后再统一修改 Tabs / ActiveTabID，避免 range 遍历期间原地缩容底层数组导致读到 nil 崩溃或漏渲染
					if closeTabID > 0 {
						v.state.CloseTab(closeTabID)
					} else if switchTabID > 0 {
						v.state.SwitchTab(switchTabID)
					}

					// 新建标签页按钮（+）
					if iconButton(c.Key("new-tab"), pal, icons.Plus, i18n.T(lang, i18n.NewTab), 28, false) {
						v.state.NewTab("")
					}
				})
			})
		})
}

func (v *AppView) renderTabItem(c *ui.Context, pal *theme.Palette, tb *core.Tab, active, showClose bool) tabAction {
	lang := v.state.Lang
	pane := tb.Active()
	title := i18n.T(lang, i18n.Home)
	if pane != nil {
		title = pane.DisplayName()
	}

	tab := ui.Row(c.Key(tb.ID)).
		Height(28).
		MinWidth(96).
		MaxWidth(176).
		Padding(0, 8, 0, 10).
		Gap(6).
		Radius(7).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer).
		Shrink(0).
		Label(title)

	folderColor := pal.TextMuted
	textColor := pal.TextSecondary
	if active {
		tab.Background(pal.CanvasBg).Border(1, pal.Border)
		folderColor = pal.FolderColor
		textColor = pal.TextPrimary
	} else if tab.Hovered() {
		tab.Background(pal.SurfaceHover)
		textColor = pal.TextPrimary
	}

	closed := false
	tab.Children(func() {
		ui.Icon(c, icons.Get(icons.Folder)).FontSize(13).TextColor(folderColor)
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
		return tabActionClose
	}
	if tab.Clicked() && !active {
		return tabActionSwitch
	}
	return tabActionNone
}
