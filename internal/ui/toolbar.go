package zfmui

import (
	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

// renderToolbar 渲染方案 A 的主工作区工具栏：
// 左侧为后退/前进/返回上级/刷新与可编辑面包屑路径栏，右侧为实时过滤框、列表/网格切换与新建文件夹按钮。
func (v *AppView) renderToolbar(c *ui.Context, pal *theme.Palette, pane *core.PaneState, pv *paneViewState) {
	lang := v.state.Lang
	if pane == nil {
		return
	}

	ui.Row(c).
		Height(toolbarHeight).
		Padding(0, 12).
		Gap(8).
		AlignItems(ui.Center).
		Background(pal.CanvasBg).
		BorderWidth(0, 0, 1, 0).
		BorderColor(pal.Border).
		Shrink(0).
		Children(func() {
			// 导航控制按钮组
			ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
				if iconButton(c.Key("nav-back"), pal, icons.ChevronLeft, i18n.T(lang, i18n.Back), 28, !pane.CanBack()) {
					v.state.BackCurrent()
				}
				if iconButton(c.Key("nav-fwd"), pal, icons.ChevronRight, i18n.T(lang, i18n.Forward), 28, !pane.CanForward()) {
					v.state.ForwardCurrent()
				}
				if iconButton(c.Key("nav-up"), pal, icons.ArrowUp, i18n.T(lang, i18n.Up), 28, false) {
					v.state.GoUpCurrent()
				}
				if iconButton(c.Key("nav-refresh"), pal, icons.Refresh, i18n.T(lang, i18n.RefreshDir), 28, false) {
					v.state.RefreshCurrent()
				}
			})

			verticalDivider(c, pal, 16)

			// 面包屑路径栏 / 手动编辑路径输入框
			if pane.EditingPath {
				v.renderPathEditor(c, pal, pane, pv)
			} else {
				v.renderBreadcrumbs(c, pal, pane)
			}

			// 右侧操作组：实时过滤 + 列表/网格分段按钮 + 新建文件夹
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				// 目录快速过滤框：变更时立即重建内存可视快照
				query := pane.SearchQuery
				ui.Row(c).
					Width(172).
					Height(28).
					Padding(0, 8).
					Gap(6).
					Radius(7).
					AlignItems(ui.Center).
					Background(pal.SurfaceBg).
					Border(1, pal.Border).
					Children(func() {
						ui.Icon(c, icons.Get(icons.Search)).FontSize(13).TextColor(pal.TextMuted)
						searchInput := ui.TextInput(c.Key("toolbar-search"), &query).
							Placeholder(i18n.T(lang, i18n.SearchPlaceholder)).
							PlaceholderColor(pal.TextMuted).
							Background(ui.Transparent).
							Border(0, ui.Transparent).
							Padding(0).
							FontSize(12).
							Grow(1).
							MinWidth(0)
						if searchInput.Changed() {
							v.state.SetSearchQuery(query)
						}
					})

				// 列表 / 网格分段切换控件
				ui.Row(c).
					Padding(2).
					Gap(2).
					Radius(7).
					AlignItems(ui.Center).
					Background(pal.SurfaceBg).
					Border(1, pal.Border).
					Children(func() {
						if segmentedIconButton(c.Key("view-list"), pal, icons.List, i18n.T(lang, i18n.ListView), v.state.ViewMode == core.ViewList) {
							v.state.SetViewMode(core.ViewList)
						}
						if segmentedIconButton(c.Key("view-grid"), pal, icons.Grid, i18n.T(lang, i18n.GridView), v.state.ViewMode == core.ViewGrid) {
							v.state.SetViewMode(core.ViewGrid)
						}
					})

				// 主操作按钮：新建文件夹（M4 接入实际磁盘创建与行内重命名）
				newBtn := ui.ButtonBase(c.Key("new-folder")).
					Height(28).
					Padding(0, 10).
					Gap(5).
					Radius(7).
					AlignItems(ui.Center).
					Cursor(ui.CursorPointer).
					Background(pal.Accent).
					Label(i18n.T(lang, i18n.NewFolder))
				if newBtn.Hovered() {
					newBtn.Background(pal.AccentHover)
				}
				newBtn.Children(func() {
					ui.Icon(c, icons.Get(icons.Plus)).FontSize(13).TextColor(pal.AccentText)
					ui.Text(c, i18n.T(lang, i18n.NewFolder)).
						FontSize(12).
						FontWeight(500).
						TextColor(pal.AccentText).
						SingleLine()
				})
			})
		})
}

func (v *AppView) renderBreadcrumbs(c *ui.Context, pal *theme.Palette, pane *core.PaneState) {
	lang := v.state.Lang
	ui.Row(c).Grow(1).MinWidth(0).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.ScrollHorizontal(c).Grow(1).MinWidth(0).Children(func() {
			crumbs := pane.Breadcrumbs()
			// 深层路径超过 5 级时自动折叠中间段为 "…"，保证末级与近期父目录始终一目了然
			const maxVisibleCrumbs = 5
			collapsed := false
			if len(crumbs) > maxVisibleCrumbs {
				crumbs = append([]core.Breadcrumb{crumbs[0]}, crumbs[len(crumbs)-3:]...)
				collapsed = true
			}
			ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
				for i, crumb := range crumbs {
					// 根路径本身就是 "/" 时，紧随其后的首级目录不再重复绘制 "/" 分隔符
					if i > 0 && !(i == 1 && crumbs[0].Label == "/") {
						ui.Text(c, "/").FontSize(12).TextColor(pal.TextMuted).SingleLine()
					}
					if collapsed && i == 1 {
						ui.Text(c, "…").FontSize(12).TextColor(pal.TextMuted).SingleLine()
						ui.Text(c, "/").FontSize(12).TextColor(pal.TextMuted).SingleLine()
					}
					isLast := i == len(crumbs)-1
					btn := ui.ButtonBase(c.Key(crumb.Path)).
						Height(26).
						Padding(0, 6).
						Radius(5).
						AlignItems(ui.Center).
						Cursor(ui.CursorPointer).
						Label(crumb.Label)
					if btn.Hovered() {
						btn.Background(pal.SurfaceHover)
					}
					btn.Children(func() {
						txt := ui.Text(c, crumb.Label).
							FontSize(12).
							SingleLine()
						if isLast {
							txt.TextColor(pal.TextPrimary).FontWeight(500)
						} else {
							txt.TextColor(pal.TextSecondary)
						}
					})
					if btn.Clicked() && !isLast {
						v.state.NavigateCurrent(crumb.Path)
					}
				}
			})
		})

		// 轻量路径编辑入口按钮（也可按 Cmd/Ctrl+L 触发）
		if iconButton(c.Key("edit-path"), pal, icons.Edit, i18n.T(lang, i18n.EditPath), 26, false) {
			v.state.StartEditPath()
		}
	})
}

func (v *AppView) renderPathEditor(c *ui.Context, pal *theme.Palette, pane *core.PaneState, pv *paneViewState) {
	lang := v.state.Lang
	ti := ui.TextInput(c.Key("path-editor"), &pane.PathInput).
		Bind(&pv.pathHandle).
		Placeholder(i18n.T(lang, i18n.PathPlaceholder)).
		PlaceholderColor(pal.TextMuted).
		Height(28).
		Padding(0, 8).
		Radius(7).
		Background(pal.SurfaceBg).
		Border(1, pal.AccentBorder).
		FontSize(12).
		Grow(1).
		MinWidth(0).
		Label(i18n.T(lang, i18n.PathPlaceholder))

	if pane.FocusPathInput {
		pane.FocusPathInput = false
		pv.pathHandle.SelectAll(c)
	}

	if ti.Submitted() {
		v.state.CommitEditPath()
		return
	}
	if c.Shortcut(0, ui.KeyEscape) {
		v.state.CancelEditPath()
	}
}
