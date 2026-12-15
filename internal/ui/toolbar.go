package zfmui

import (
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

// pathSuggestScrollGrace 是滚动结束后继续暂停悬停底色的静默期：
// 略长于一帧的位移间隔，可桥接滚轮逐档滚动与触控板的减速动画，避免底色在帧间闪回。
const pathSuggestScrollGrace = 140 * time.Millisecond

// renderToolbar 渲染方案 A 的主工作区工具栏：
// 单栏时左侧为导航与面包屑路径栏；左右双栏时导航与路径下沉至各栏顶部，顶栏保持清爽聚焦于侧边栏折叠、当前激活栏指示、实时过滤、视图切换与分栏开关。
func (v *AppView) renderToolbar(c *ui.Context, pal *theme.Palette, tb *core.Tab, pane *core.PaneState, pv *paneViewState) {
	lang := v.state.Lang
	if pane == nil {
		return
	}
	isSplit := tb != nil && tb.IsSplit()
	activeIdx := 0
	if tb != nil && tb.ActivePane == 1 {
		activeIdx = 1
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
			if isSplit || v.sidebarCollapsed {
				v.renderSidebarToggleButton(c, pal)
			}

			if !isSplit {
				// 单栏模式：保持原样（后退/前进/上级/刷新 + 面包屑或路径编辑）
				ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
					if iconButton(c.Key("nav-back"), pal, icons.ChevronLeft, i18n.T(lang, i18n.Back), 28, !pane.CanBack()) {
						v.state.BackCurrent()
					}
					if iconButton(c.Key("nav-fwd"), pal, icons.ChevronRight, i18n.T(lang, i18n.Forward), 28, !pane.CanForward()) {
						v.state.ForwardCurrent()
					}
					if iconButton(c.Key("nav-up"), pal, icons.ArrowUp, i18n.T(lang, i18n.Up), 28, pane.IsVirtual()) {
						v.state.GoUpCurrent()
					}
					if iconButton(c.Key("nav-refresh"), pal, icons.Refresh, i18n.T(lang, i18n.RefreshDir), 28, false) {
						v.state.RefreshCurrent()
					}
				})

				verticalDivider(c, pal, 16)

				if pane.EditingPath && pane.CanEditPath() {
					v.renderPathEditor(c, pal, pane, pv, 0, false)
				} else {
					v.renderBreadcrumbs(c, pal, pane, 0, false, true)
				}
			} else {
				// 左右双栏模式：去底色/去边框的轻量幽灵按钮风格，与两侧 28px 图标按钮及下方路径文字保持一致，仅保留蓝色高亮标识焦点
				roleKey := i18n.LeftPane
				if activeIdx == 1 {
					roleKey = i18n.RightPane
				}
				focusBtn := ui.ButtonBase(c.Key("toolbar-active-pane")).
					Height(28).
					Padding(0, 7).
					Gap(6).
					Radius(6).
					AlignItems(ui.Center).
					Shrink(1).
					MinWidth(0).
					Cursor(ui.CursorPointer).
					Label(i18n.T(lang, i18n.SwitchPane)).
					Tooltip(i18n.T(lang, i18n.SwitchPane))
				if focusBtn.Pressed() {
					focusBtn.Background(pal.SurfaceActive)
				} else if focusBtn.Hovered() {
					focusBtn.Background(pal.SurfaceHover)
				}
				focusBtn.Children(func() {
					ui.Box(c).Width(6).Height(6).Radius(3).Background(pal.Accent).Shrink(0)
					ui.Text(c, i18n.T(lang, roleKey)).
						FontSize(12).
						FontWeight(500).
						TextColor(pal.Accent).
						SingleLine().
						Shrink(0)
					ui.Text(c, "·").FontSize(12).TextColor(pal.TextMuted).SingleLine().Shrink(0)
					ui.Text(c, paneDisplayTitle(pane, lang)).
						FontSize(12).
						TextColor(pal.TextPrimary).
						SingleLine().
						TruncateMiddle().
						MinWidth(0)
				})
				if focusBtn.Clicked() {
					if v.state.SwitchActivePane() {
						v.focusWorkspace = true
					}
				}

				if iconButton(c.Key("nav-refresh"), pal, icons.Refresh, i18n.T(lang, i18n.RefreshDir), 28, false) {
					v.state.RefreshCurrent()
				}

				ui.Box(c).Grow(1).MinWidth(0)
			}

			// 右侧操作组：实时过滤 + 列表/网格分段按钮 + 左右分栏开关 + 在…中打开
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				// 目录快速过滤框：使用无默认边框/圆角的 TextInputBase，彻底避免默认圆角裁切光标与 placeholder
				query := pane.SearchQuery
				searchPlaceholderKey := i18n.SearchPlaceholder
				if isSplit {
					if activeIdx == 1 {
						searchPlaceholderKey = i18n.SearchRightPlaceholder
					} else {
						searchPlaceholderKey = i18n.SearchLeftPlaceholder
					}
				}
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
						Placeholder(i18n.T(lang, searchPlaceholderKey)).
						PlaceholderColor(pal.TextMuted).
						TextColor(pal.TextPrimary).
						Padding(0, 2).
						FontSize(12).
						Grow(1).
						MinWidth(0).
						Label(i18n.T(lang, searchPlaceholderKey))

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

				// 左右分栏一键开关（Cmd/Ctrl+\）
				splitTipKey := i18n.SplitView
				if isSplit {
					splitTipKey = i18n.CloseSplit
				}
				splitBtn := ui.ButtonBase(c.Key("toolbar-split-toggle")).
					Width(28).
					Height(28).
					Radius(7).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Shrink(0).
					Cursor(ui.CursorPointer).
					Label(i18n.T(lang, splitTipKey)).
					Tooltip(i18n.T(lang, splitTipKey))
				splitIconColor := pal.TextSecondary
				if isSplit {
					splitBtn.Background(pal.AccentSoft).Border(1, pal.AccentBorder)
					splitIconColor = pal.Accent
				} else {
					splitBtn.Background(pal.SurfaceBg).Border(1, pal.Border)
					if splitBtn.Pressed() {
						splitBtn.Background(pal.SurfaceActive)
					} else if splitBtn.Hovered() {
						splitBtn.Background(pal.SurfaceHover)
					}
				}
				splitBtn.Children(func() {
					ui.Icon(c, icons.Get(icons.LayoutColumns)).FontSize(14).TextColor(splitIconColor).Shrink(0)
				})
				if splitBtn.Clicked() {
					v.state.ToggleSplit()
					v.focusWorkspace = true
				}

				// 「在…中打开」快捷弹出按钮：调用访达/资源管理器、默认终端或本机已安装的 VS Code / Zed 打开当前目录。
				// 「最近打开」是跨目录聚合视图，没有对应物理目录，不展示该入口。
				if !pane.IsRecent() {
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
					})
					openInBtn.PopoverMenuButton(func(m *ui.Menu) {
						v.buildOpenInMenu(m, pane.Path, true)
					}, ui.PopoverMenuButtonOptions{
						At:   ui.AnchorBottomEnd,
						Self: ui.AnchorTopEnd,
					})
				}
			})
		})
}

func (v *AppView) renderSidebarToggleButton(c *ui.Context, pal *theme.Palette) {
	lang := v.state.Lang
	btn := ui.ButtonBase(c.Key("toolbar-sidebar-toggle")).
		Width(28).
		Height(28).
		Radius(6).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Cursor(ui.CursorPointer).
		Label(i18n.T(lang, i18n.ToggleSidebar)).
		Tooltip(i18n.T(lang, i18n.ToggleSidebar))
	iconColor := pal.TextSecondary
	if v.sidebarCollapsed {
		btn.Background(pal.AccentSoft).Border(1, pal.AccentBorder)
		iconColor = pal.Accent
	} else if btn.Pressed() {
		btn.Background(pal.SurfaceActive)
	} else if btn.Hovered() {
		btn.Background(pal.SurfaceHover)
	}
	btn.Children(func() {
		ui.Icon(c, icons.Get(icons.LayoutSidebar)).FontSize(14).TextColor(iconColor).Shrink(0)
	})
	if btn.Clicked() {
		v.sidebarCollapsed = !v.sidebarCollapsed
	}
}

func (v *AppView) renderBreadcrumbs(c *ui.Context, pal *theme.Palette, pane *core.PaneState, slotIdx int, compact, isActive bool) {
	lang := v.state.Lang
	rowH := float32(28)
	itemH := float32(26)
	maxVisibleCrumbs := 5
	if compact {
		rowH = 26
		itemH = 24
		maxVisibleCrumbs = 4
	}

	ui.Row(c).Grow(1).MinWidth(0).Height(rowH).AlignItems(ui.Center).Children(func() {
		if pane.IsTrash() {
			// 废纸篓/回收站直接展示语义化图标与名称，避免暴露 ~/.Trash 或虚拟协议路径
			ui.Row(c).
				Height(itemH).
				Padding(0, 6).
				Gap(5).
				Radius(5).
				AlignItems(ui.Center).
				Shrink(0).
				Children(func() {
					trashColor := pal.Accent
					textColor := pal.TextPrimary
					if !isActive {
						trashColor = pal.TextMuted
						textColor = pal.TextSecondary
					}
					ui.Icon(c, icons.Get(icons.Trash)).FontSize(12).TextColor(trashColor).Shrink(0)
					ui.Text(c, i18n.T(lang, i18n.Trash)).
						FontSize(12).
						FontWeight(500).
						TextColor(textColor).
						SingleLine()
				})
			// 面包屑行内紧邻标签提供「清空废纸篓/回收站…」轻量危险动作按钮（与「清空最近打开」同一位置习惯）：
			// 仅在回收站非空、加载完成且无读取错误时出现；有永久删除任务进行中时禁用，防止并发重复清空。
			// 双栏紧凑栏头空间有限，与「清空最近打开」一致仅在单栏显示，双栏仍可通过空白区右键菜单触发。
			if !compact && len(pane.Entries) > 0 && !pane.Loading && pane.ErrMsg == "" {
				emptyBusy := len(v.state.Deletes) > 0
				emptyLabel := i18n.T(lang, i18n.MenuEmptyTrash)
				emptyBtn := ui.ButtonBase(c.Key("trash-empty-btn")).
					Height(24).
					Padding(0, 8).
					Gap(4).
					Radius(5).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Shrink(0).
					Disabled(emptyBusy).
					Label(emptyLabel).
					Tooltip(emptyLabel)
				fg := pal.Danger
				if emptyBusy {
					fg = pal.TextMuted
					emptyBtn.Opacity(0.5)
				} else {
					emptyBtn.Cursor(ui.CursorPointer)
					if emptyBtn.Pressed() || emptyBtn.Hovered() {
						emptyBtn.Background(pal.DangerSoft)
					}
				}
				emptyBtn.Children(func() {
					ui.Icon(c, icons.Get(icons.Trash)).FontSize(12).TextColor(fg).Shrink(0)
					ui.Text(c, emptyLabel).
						FontSize(11).
						TextColor(fg).
						SingleLine()
				})
				if !emptyBusy && emptyBtn.Clicked() {
					v.state.RequestEmptyTrash()
				}
			}
		} else if pane.IsRecent() {
			// 「最近打开」虚拟视图直接展示语义化图标与名称，避免暴露内部协议路径；
			// 有记录时右侧提供轻量「清空」按钮，零学习成本。
			ui.Row(c).
				Height(itemH).
				Padding(0, 6).
				Gap(5).
				Radius(5).
				AlignItems(ui.Center).
				Shrink(0).
				Children(func() {
					iconColor := pal.Accent
					textColor := pal.TextPrimary
					if !isActive {
						iconColor = pal.TextMuted
						textColor = pal.TextSecondary
					}
					ui.Icon(c, icons.Get(icons.Clock)).FontSize(12).TextColor(iconColor).Shrink(0)
					ui.Text(c, i18n.T(lang, i18n.Recent)).
						FontSize(12).
						FontWeight(500).
						TextColor(textColor).
						SingleLine()
				})
			if !compact && len(pane.Entries) > 0 {
				ui.Box(c).Grow(1).MinWidth(0)
				clearBtn := ui.ButtonBase(c.Key("recent-clear-btn")).
					Height(24).
					Padding(0, 8).
					Radius(5).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Shrink(0).
					Cursor(ui.CursorPointer).
					Label(i18n.T(lang, i18n.MenuClearRecent))
				clearColor := pal.TextMuted
				if clearBtn.Pressed() {
					clearBtn.Background(pal.SurfaceActive)
					clearColor = pal.TextPrimary
				} else if clearBtn.Hovered() {
					clearBtn.Background(pal.SurfaceHover)
					clearColor = pal.TextPrimary
				}
				clearBtn.Children(func() {
					ui.Text(c, i18n.T(lang, i18n.MenuClearRecent)).
						FontSize(11).
						TextColor(clearColor).
						SingleLine()
				})
				if clearBtn.Clicked() {
					v.state.ClearRecent()
				}
			}
		} else {
			ui.ScrollHorizontal(c).Shrink(1).MinWidth(0).Scrollbars(false).Children(func() {
				crumbs := pane.Breadcrumbs()
				// 深层路径超出展示阈值时用栈数组折叠中间段为 "…"：
				// 单栏保留根 + 末 3 级；双栏紧凑头仅保留末 2 级并限制父级段宽，确保当前目录名始终完整可见。
				var collapsedBuf [4]core.Breadcrumb
				collapsed := false
				if compact {
					if len(crumbs) > 3 {
						copy(collapsedBuf[:2], crumbs[len(crumbs)-2:])
						crumbs = collapsedBuf[:2]
						collapsed = true
					}
				} else if len(crumbs) > maxVisibleCrumbs {
					collapsedBuf[0] = crumbs[0]
					copy(collapsedBuf[1:], crumbs[len(crumbs)-3:])
					crumbs = collapsedBuf[:]
					collapsed = true
				}
				ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
					if compact && collapsed {
						ui.Text(c, "…").FontSize(12).TextColor(pal.TextMuted).SingleLine()
						ui.Text(c, "/").FontSize(12).TextColor(pal.TextMuted).SingleLine()
					}
					for i, crumb := range crumbs {
						// 根路径本身就是 "/" 时，紧随其后的首级目录不再重复绘制 "/" 分隔符
						if i > 0 && !(i == 1 && crumbs[0].Label == "/") {
							ui.Text(c, "/").FontSize(12).TextColor(pal.TextMuted).SingleLine()
						}
						if !compact && collapsed && i == 1 {
							ui.Text(c, "…").FontSize(12).TextColor(pal.TextMuted).SingleLine()
							ui.Text(c, "/").FontSize(12).TextColor(pal.TextMuted).SingleLine()
						}
						isLast := i == len(crumbs)-1
						btn := ui.ButtonBase(c.Key(crumb.Path)).
							Height(itemH).
							Padding(0, 5).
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
							if compact && !isLast {
								txt.MaxWidth(120).TruncateMiddle()
							}
							switch {
							case isLast && isActive:
								txt.TextColor(pal.TextPrimary).FontWeight(500)
							case isLast:
								txt.TextColor(pal.TextSecondary).FontWeight(500)
							case isActive:
								txt.TextColor(pal.TextSecondary)
							default:
								txt.TextColor(pal.TextMuted)
							}
						})
						if btn.Clicked() {
							if !isLast {
								v.state.NavigatePane(slotIdx, crumb.Path)
							} else {
								v.activatePane(slotIdx)
							}
						}
					}
				})
			})
		}

		// 面包屑末尾空白区域：普通目录可直接点击进入手动路径编辑模式（无需独立编辑图标按钮，也可按 Cmd/Ctrl+L）；
		// 废纸篓与「最近打开」等特殊/虚拟视图没有可编辑路径，仅保留不可交互的占位空白，避免误导性悬停提示与光标。
		if pane.CanEditPath() {
			editArea := ui.ButtonBase(c.Key("edit-path-area")).
				Grow(1).
				MinWidth(20).
				Height(rowH).
				Radius(6).
				Cursor(ui.CursorText).
				Label(i18n.T(lang, i18n.EditPath)).
				Tooltip(i18n.T(lang, i18n.EditPath))
			if editArea.Hovered() {
				editArea.Background(pal.SurfaceBg)
			}
			if editArea.Clicked() {
				v.state.StartEditPathPane(slotIdx)
			}
		} else {
			ui.Box(c).Grow(1).MinWidth(20)
		}
	})
}

// renderPathEditor 渲染手动路径编辑框：输入时在下方展示当前目录的直属子目录候选
// （基于 MyGo 的 ComboboxBase，自带 ↑↓ 选择、Enter/点击选中、Esc 关闭与无障碍语义），
// 既避免手输错误，也能直接逐级选择。候选全部来自 core 的只读快照，本函数不读盘。
func (v *AppView) renderPathEditor(c *ui.Context, pal *theme.Palette, pane *core.PaneState, pv *paneViewState, slotIdx int, compact bool) {
	lang := v.state.Lang
	inputH := float32(28)
	inputRadius := float32(7)
	if compact {
		inputH = 26
		inputRadius = 6
	}
	cb := ui.ComboboxBase(c.Key(slotIdx), &pane.PathInput)
	in := cb.Input.
		Bind(&pv.pathHandle).
		AutoComplete(ui.AutoCompleteList).
		Placeholder(i18n.T(lang, i18n.PathPlaceholder)).
		PlaceholderColor(pal.TextMuted).
		Height(inputH).
		Padding(0, 8).
		Radius(inputRadius).
		Background(pal.SurfaceBg).
		Border(1, pal.AccentBorder).
		FontSize(12).
		Grow(1).
		MinWidth(0).
		Label(i18n.T(lang, i18n.PathPlaceholder))

	if pane.FocusPathInput {
		pane.FocusPathInput = false
		// 新一次编辑从顶部开始：清掉上一次弹层残留的滚动跟踪，避免首帧被误判为正在滚动
		pv.suggestScroll = ui.ScrollState{}
		pv.suggestScrollY = 0
		pv.suggestScrollAt = time.Time{}
		pv.pathHandle.SelectAll(c)
		return
	}

	// 每次输入变化只重建候选快照：当前目录走内存，其他目录由 core 后台异步补齐
	if in.Changed() {
		v.state.RefreshPathSuggestions()
	}

	// 滚动期间暂停悬停底色：MyGo 的 ComboboxBase 把鼠标悬停与键盘高亮合成了同一个索引，
	// 滚动时内容会从静止指针下经过，指针的细微移动就会让背景条逐帧换行、视觉上跳闪。
	// 用“最近一次偏移变化的时间”判定滚动，覆盖滚轮/触控板由减速动画驱动的逐帧位移；
	// 静默期结束后补一帧，让底色自动恢复而不必等下一次鼠标事件。
	now := c.Now()
	if y := pv.suggestScroll.Y; y != pv.suggestScrollY {
		pv.suggestScrollY = y
		pv.suggestScrollAt = now
		c.After(pathSuggestScrollGrace)
	}
	scrolling := !pv.suggestScrollAt.IsZero() && now.Sub(pv.suggestScrollAt) < pathSuggestScrollGrace

	if len(pane.Suggestions) > 0 {
		cb.Popup(func(panel ui.Element) {
			panel.
				Margin(4, 0, 0, 0).
				Padding(4).
				Radius(8).
				Background(pal.CanvasBg).
				Border(1, pal.Border).
				Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.18))
			// 候选超出弹层高度时由滚动容器承接，键盘高亮项自动滚入视口
			ui.Scroll(c).MaxHeight(260).TrackScroll(&pv.suggestScroll).Children(func() {
				for _, name := range pane.Suggestions {
					item := cb.Item(name).
						Height(26).
						Padding(0, 6).
						Gap(7).
						Radius(5).
						AlignItems(ui.Center).
						Cursor(ui.CursorPointer)
					if !scrolling && item.Highlighted() {
						item.Background(pal.SurfaceHover)
					}
					item.Children(func() {
						ui.Icon(c, icons.Get(icons.Folder)).FontSize(12).TextColor(pal.FolderColor).Shrink(0)
						ui.Text(c, name).FontSize(12).TextColor(pal.TextPrimary).SingleLine()
					})
				}
			})
		})
		// 选中候选即拼接为完整路径并跳转，避免再按一次回车
		if name, ok := cb.Chosen(); ok {
			v.state.ApplyPathSuggestion(name)
			return
		}
	} else {
		// 候选清空时滚动容器随之卸载，复位跟踪状态让下次弹层从顶部开始
		pv.suggestScroll = ui.ScrollState{}
		pv.suggestScrollY = 0
		pv.suggestScrollAt = time.Time{}
	}

	if in.Submitted() {
		v.state.CommitEditPath()
		return
	}
	if c.Shortcut(0, ui.KeyEscape) || in.PressedOutside() || in.FocusLeft() {
		v.state.CancelEditPath()
	}
}
