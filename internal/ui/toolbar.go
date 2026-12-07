package zfmui

import (
	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

// renderToolbar 渲染方案 A 的主工作区工具栏：
// 左侧为后退/前进/返回上级/刷新与可编辑面包屑路径栏，右侧为实时过滤框与列表/网格切换。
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
				if iconButton(c.Key("nav-up"), pal, icons.ArrowUp, i18n.T(lang, i18n.Up), 28, pane.IsVirtualTrash()) {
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

			// 右侧操作组：实时过滤 + 列表/网格分段按钮（新建文件夹收口至右键菜单与 Cmd/Ctrl+Shift+N）
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				// 目录快速过滤框：使用无默认边框/圆角的 TextInputBase，彻底避免默认圆角裁切光标与 placeholder
				query := pane.SearchQuery
				searchBox := ui.Row(c).
					Width(186).
					Height(28).
					Padding(0, 6, 0, 8).
					Gap(5).
					Radius(7).
					AlignItems(ui.Center).
					Background(pal.SurfaceBg).
					Border(1, pal.Border)
				searchBox.Children(func() {
					ui.Icon(c, icons.Get(icons.Search)).FontSize(13).TextColor(pal.TextMuted).Shrink(0)
					searchInput := ui.TextInputBase(c.Key("toolbar-search"), &query).
						Bind(&pv.searchHandle).
						Placeholder(i18n.T(lang, i18n.SearchPlaceholder)).
						PlaceholderColor(pal.TextMuted).
						TextColor(pal.TextPrimary).
						Padding(0, 2).
						FontSize(12).
						Grow(1).
						MinWidth(0).
						Label(i18n.T(lang, i18n.SearchPlaceholder))

					if searchInput.Focused() {
						searchBox.Border(1, pal.AccentBorder)
					}
					if pane.FocusSearch {
						pane.FocusSearch = false
						pv.searchHandle.SelectAll(c)
					}
					if searchInput.Changed() {
						v.state.SetSearchQuery(query)
					}
					if searchInput.Focused() && query != "" && c.Shortcut(0, ui.KeyEscape) {
						v.state.ClearSearch()
					}

					if pane.SearchQuery != "" {
						clearBtn := ui.ButtonBase(c.Key("clear-search")).
							Width(18).
							Height(18).
							Radius(4).
							AlignItems(ui.Center).
							Justify(ui.Center).
							Cursor(ui.CursorPointer).
							Shrink(0).
							Label(i18n.T(lang, i18n.ClearSearch)).
							Tooltip(i18n.T(lang, i18n.ClearSearch))
						if clearBtn.Hovered() {
							clearBtn.Background(pal.SurfaceHover)
						}
						clearBtn.Children(func() {
							ui.Icon(c, icons.Get(icons.Close)).FontSize(10).TextColor(pal.TextMuted)
						})
						if clearBtn.Clicked() {
							v.state.ClearSearch()
						}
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

				// 「在…中打开」快捷弹出按钮：调用访达/资源管理器、默认终端或本机已安装的 VS Code / Zed 打开当前目录
				openInBtn := ui.ButtonBase(c.Key("toolbar-open-in")).
					Height(28).
					Padding(0, 7).
					Gap(3).
					Radius(7).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Shrink(0).
					Cursor(ui.CursorPointer).
					Background(pal.SurfaceBg).
					Border(1, pal.Border).
					Label(i18n.T(lang, i18n.OpenIn)).
					Tooltip(i18n.T(lang, i18n.OpenIn))
				if openInBtn.Pressed() {
					openInBtn.Background(pal.SurfaceActive)
				} else if openInBtn.Hovered() {
					openInBtn.Background(pal.SurfaceHover)
				}
				openInBtn.Children(func() {
					ui.Icon(c, icons.Get(icons.ExternalLink)).FontSize(13).TextColor(pal.TextSecondary).Shrink(0)
					ui.Icon(c, icons.Get(icons.ChevronDown)).FontSize(10).TextColor(pal.TextMuted).Shrink(0)
				})
				openInBtn.PopoverMenuButton(func(m *ui.Menu) {
					v.buildOpenInMenu(m, pane.Path, true)
				}, ui.PopoverMenuButtonOptions{
					At:   ui.AnchorBottomEnd,
					Self: ui.AnchorTopEnd,
				})
			})
		})
}

func (v *AppView) renderBreadcrumbs(c *ui.Context, pal *theme.Palette, pane *core.PaneState) {
	lang := v.state.Lang
	ui.Row(c).Grow(1).MinWidth(0).Height(28).AlignItems(ui.Center).Children(func() {
		if pane.IsTrash() {
			// 废纸篓/回收站直接展示语义化图标与名称，避免暴露 ~/.Trash 或虚拟协议路径
			ui.Row(c).
				Height(26).
				Padding(0, 6).
				Gap(5).
				Radius(5).
				AlignItems(ui.Center).
				Shrink(0).
				Children(func() {
					ui.Icon(c, icons.Get(icons.Trash)).FontSize(12).TextColor(pal.Accent).Shrink(0)
					ui.Text(c, i18n.T(lang, i18n.Trash)).
						FontSize(12).
						FontWeight(500).
						TextColor(pal.TextPrimary).
						SingleLine()
				})
		} else {
			ui.ScrollHorizontal(c).Shrink(1).MinWidth(0).Children(func() {
				crumbs := pane.Breadcrumbs()
				// 深层路径超过 5 级时用栈数组折叠中间段为 "…"，零堆分配且始终展示末级与近期父目录
				const maxVisibleCrumbs = 5
				var collapsedBuf [4]core.Breadcrumb
				collapsed := false
				if len(crumbs) > maxVisibleCrumbs {
					collapsedBuf[0] = crumbs[0]
					copy(collapsedBuf[1:], crumbs[len(crumbs)-3:])
					crumbs = collapsedBuf[:]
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
		}

		// 面包屑末尾空白区域：直接点击即可进入手动路径编辑模式（无需独立编辑图标按钮，也可按 Cmd/Ctrl+L）
		editArea := ui.ButtonBase(c.Key("edit-path-area")).
			Grow(1).
			MinWidth(28).
			Height(28).
			Radius(6).
			Cursor(ui.CursorText).
			Label(i18n.T(lang, i18n.EditPath)).
			Tooltip(i18n.T(lang, i18n.EditPath))
		if editArea.Hovered() {
			editArea.Background(pal.SurfaceBg)
		}
		if editArea.Clicked() {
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
		return
	}

	if ti.Submitted() {
		v.state.CommitEditPath()
		return
	}
	if c.Shortcut(0, ui.KeyEscape) || ti.PressedOutside() || ti.FocusLeft() {
		v.state.CancelEditPath()
	}
}
