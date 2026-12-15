package zfmui

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
	"zfm/internal/theme"
)

// loadingGraceDelay 本地高速盘通常数毫秒即加载完毕，在此宽限期内不显示“正在读取目录...”文字以避免瞬时跳闪。
const loadingGraceDelay = 120 * time.Millisecond

func shouldShowLoading(pane *core.PaneState) (show bool, remaining time.Duration) {
	if pane == nil || !pane.Loading || len(pane.Visible) > 0 {
		return false, 0
	}
	if pane.LoadingSince.IsZero() {
		return true, 0
	}
	if elapsed := time.Since(pane.LoadingSince); elapsed < loadingGraceDelay {
		return false, loadingGraceDelay - elapsed
	}
	return true, 0
}

const paneHeaderHeight float32 = 36

func paneSlotKey(slotIdx int) string {
	if slotIdx == 1 {
		return "workspace-pane-1"
	}
	return "workspace-pane-0"
}

// renderWorkspaces 渲染主工作区：单栏时直接占满内容区；左右双栏时以 1px 分隔线并排渲染两栏并共享缩略图作用域。
func (v *AppView) renderWorkspaces(c *ui.Context, pal *theme.Palette, tb *core.Tab) {
	if tb == nil || len(tb.Panes) == 0 {
		return
	}
	// 通知缩略图缓存当前同屏可见的所有目录集合（单栏 1 个，双栏最多 2 个），避免双栏网格/列表互相取消解码
	if tb.IsSplit() {
		v.thumbs.SetScopes(tb.Panes[0].Path, tb.Panes[1].Path)
	} else {
		v.thumbs.SetScopes(tb.Panes[0].Path)
	}

	if !tb.IsSplit() {
		p := tb.Panes[0]
		pv := v.paneViewForSlot(p, 0)
		v.renderPaneWorkspace(c, pal, p, pv, 0, false, true)
		return
	}

	left := tb.Panes[0]
	right := tb.Panes[1]
	leftPV := v.paneViewForSlot(left, 0)
	rightPV := v.paneViewForSlot(right, 1)
	activeIdx := tb.ActivePane
	if activeIdx < 0 || activeIdx > 1 {
		activeIdx = 0
	}

	closePaneIdx := -1
	ui.Row(c).
		Grow(1).
		MinHeight(0).
		MinWidth(0).
		AlignItems(ui.Stretch).
		Background(pal.CanvasBg).
		Children(func() {
			if v.renderPaneWorkspace(c, pal, left, leftPV, 0, true, activeIdx == 0) {
				closePaneIdx = 0
			}
			ui.Box(c).
				Width(1).
				FillHeight().
				Background(pal.BorderStrong).
				Shrink(0)
			if v.renderPaneWorkspace(c, pal, right, rightPV, 1, true, activeIdx == 1) {
				closePaneIdx = 1
			}
		})

	// 在两栏都完成当帧渲染后再执行关闭，避免渲染过程中修改 tb.Panes 切片长度
	if closePaneIdx >= 0 {
		v.state.ClosePane(closePaneIdx)
		v.focusWorkspace = true
	}
}

// renderPaneWorkspace 渲染单个面板的内容区（分栏时顶部附带紧凑路径头）：
// 统一处理加载中、权限错误与空目录状态，并按 ViewMode 无缝切换虚拟化详细列表视图或网格视图。
// 返回 true 表示用户点击了该栏的关闭按钮。
func (v *AppView) renderPaneWorkspace(c *ui.Context, pal *theme.Palette, pane *core.PaneState, pv *paneViewState, slotIdx int, isSplit, isActive bool) bool {
	if pane == nil || pv == nil {
		return false
	}

	wantClose := false
	col := ui.Column(c.Key(paneSlotKey(slotIdx))).
		Grow(1).
		MinWidth(0).
		MinHeight(0).
		AlignItems(ui.Stretch).
		Background(pal.CanvasBg)
	if isSplit {
		// 点击非激活栏任意区域（条目、空白区或表头）立即切换焦点，且返回 false 不拦截子控件自身点击
		col.HandleInput(func(ev ui.InputEvent) bool {
			if !isActive && ev.Kind == ui.InputPointerDown {
				v.activatePane(slotIdx)
			}
			return false
		})
	}
	col.Children(func() {
		if isSplit {
			wantClose = v.renderPaneHeader(c, pal, pane, pv, slotIdx, isActive)
		}

		// 内容容器承接跨栏拖拽投放与外部应用拖入（悬停非文件夹行或空白区时触发整栏落点高亮；子文件夹行作为内层落点优先命中）
		contentBox := ui.Column(c).
			Key(paneSlotKey(slotIdx) + "-content").
			Grow(1).
			MinHeight(0).
			MinWidth(0).
			AlignItems(ui.Stretch)
		if !pane.IsVirtual() {
			if v.bindDirDropTarget(c, contentBox, pane, pane.ID, pane.Path, paneDisplayTitle(pane, v.state.Lang)) {
				contentBox.Border(2, pal.AccentBorder)
			}
		}

		contentBox.Children(func() {
			if v.renderWorkspaceEmptyOrError(c, pal, pane) {
				pv.marquee.reset()
				pv.dragHoverFolderPath = ""
				return
			}

			// 若目标目录存在历史滚动记忆或待归零标记，在其加载完成且非空时一次性下发滚动请求
			pv.prepareScrollForRender(c, pane, v.state.ViewMode)

			// 切换列表 / 网格视图时，自动将当前选中条目滚入新视图可视区域并交还键盘焦点
			if pv.lastViewMode != v.state.ViewMode {
				pv.lastViewMode = v.state.ViewMode
				pv.pendingGridY = 0
				pv.marquee.reset()
				pv.dragHoverFolderPath = ""
				// 视图切换后重新判定悬浮跳转控件的阈值，避免沿用上一视图的滞回状态。
				pv.jumpTopShown, pv.jumpBottomShown = false, false
				if isActive {
					v.focusWorkspace = true
				}
				if pane.SelectedRow >= 0 && pane.SelectedRow < len(pane.Visible) {
					if v.state.ViewMode == core.ViewGrid {
						pv.grid.ScrollIntoView(pane.SelectedRow)
					} else {
						pv.table.ScrollIntoView(pane.SelectedRow)
					}
				}
			}

			// 行内重命名或任意模态弹窗打开时终止框选，避免残留选框覆盖界面
			if pv.marquee.active() && (pane.RenamingPath != "" || v.hasModalOpen()) {
				pv.marquee.reset()
			}

			// 列表与网格区使用静态 WorkspaceUI 主题（关闭行/卡片 hover 背景），与 macOS Finder 一致：
			// 滚动浏览大目录时不再出现悬停灰底跳变闪烁，仅真正选中的条目高亮显示。
			themed := ui.Themed(c, pal.WorkspaceUI).
				Grow(1).
				MinHeight(0).
				AlignItems(ui.Stretch)
			themed.Children(func() {
				if v.state.ViewMode == core.ViewGrid {
					v.renderFileGrid(c, pal, pane, pv, slotIdx, isSplit, isActive)
				} else {
					v.renderFileList(c, pal, pane, pv, slotIdx, isSplit, isActive)
				}
			})
			// 在外层容器挂接 DrawOver 绘制半透明框选矩形，避免覆盖 ui.Table 内部自绘的焦点环
			if pv.marquee.dragging {
				themed.DrawOver(func(p *ui.Painter, _ ui.Rect) {
					paintMarqueeOverlay(p, pal, pv)
				})
			}

			// 大目录快捷跳转：右侧中段的悬浮「回顶 / 到底」覆盖层。
			// 必须放在列表 / 网格之后构建，保证 Absolute 覆盖层命中优先于底层行与空白区。
			v.renderScrollJump(c, pal, pane, pv, slotIdx)

			// 空格快速预览：快捷键绑定在文件工作区容器上，而不是窗口级快捷键。
			// 这样焦点在工具栏按钮、侧边栏等控件时空格仍归它们处理（MyGo 的按键路由语义），
			// 输入框（搜索框、路径编辑、行内重命名）获得焦点时也不会触发预览。
			// 模态弹窗打开时不注册，避免抢占弹窗自身绑定的按键（如图片查看器的空格关闭）。
			// 命中后只记录意图，由下一帧开头统一打开，避免本帧继续注册并抢走后续空格。
			if !v.hasModalOpen() && !c.FocusTakesText() && contentBox.Shortcut(0, ui.KeySpace) {
				v.pendingSpacePreview = true
				v.pendingSpacePaneID = pane.ID
			}

			// 切 Tab、切分栏或切换视图后，若当前没有打开输入框或模态弹窗，将焦点交还给当前激活面板的文件视图
			if isActive &&
				v.focusWorkspace &&
				!pane.EditingPath &&
				pane.RenamingPath == "" &&
				!v.hasModalOpen() {
				v.focusWorkspace = false
				if v.state.ViewMode == core.ViewGrid {
					pv.grid.FocusWith(ui.FocusOptions{PreventScroll: true}, c)
				} else {
					pv.table.FocusWith(ui.FocusOptions{PreventScroll: true}, c)
				}
			}

			// 本帧刚下发滚动恢复/复位请求时，挂接一次性绘制完成回调以在 layout + paint 之后解除采样抑制，
			// 避免 MyGo 同帧多 Pass 在布局生效前提前调用 recordScroll 覆盖 dirMemory。
			if pv.awaitingScrollLayout {
				contentBox.DrawOver(func(_ *ui.Painter, _ ui.Rect) {
					pv.awaitingScrollLayout = false
				})
			} else {
				// 持续记录当前稳定目录的视口滚动位置
				pv.recordScroll(pane, v.state.ViewMode)
			}
		})
	})
	return wantClose
}

// renderPaneHeader 渲染左右双栏模式下每栏顶部的紧凑路径与导航条（34px）：
// 顶部 2px 强调色细条明确标识焦点归属，内置后退/前进/上级按钮、可编辑面包屑路径、非激活栏过滤提示与关闭此栏按钮。
func (v *AppView) renderPaneHeader(c *ui.Context, pal *theme.Palette, pane *core.PaneState, pv *paneViewState, slotIdx int, isActive bool) bool {
	lang := v.state.Lang
	wantClose := false

	headerBg := pal.SidebarBg
	if isActive {
		headerBg = pal.CanvasBg
	}

	ui.Column(c.Key("pane-header")).
		Height(paneHeaderHeight).
		AlignItems(ui.Stretch).
		Background(headerBg).
		BorderWidth(0, 0, 1, 0).
		BorderColor(pal.Border).
		Shrink(0).
		Children(func() {
			// 顶部 2px 焦点指示线：仅激活栏点亮强调色，零视觉噪音
			barColor := ui.Transparent
			if isActive {
				barColor = pal.Accent
			}
			ui.Box(c).FillWidth().Height(2).Background(barColor).Shrink(0)

			ui.Row(c).
				Grow(1).
				Padding(0, 8).
				Gap(4).
				AlignItems(ui.Center).
				MinWidth(0).
				Children(func() {
					// 紧凑导航按钮组（统一 26×26 与右侧路径框/关闭按钮等高对齐；点击非激活栏按钮时自动激活该栏并执行导航）
					ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
						if iconButton(c.Key("pane-back"), pal, icons.ChevronLeft, i18n.T(lang, i18n.Back), 26, !pane.CanBack()) {
							v.state.BackPane(slotIdx)
						}
						if iconButton(c.Key("pane-fwd"), pal, icons.ChevronRight, i18n.T(lang, i18n.Forward), 26, !pane.CanForward()) {
							v.state.ForwardPane(slotIdx)
						}
						if iconButton(c.Key("pane-up"), pal, icons.ArrowUp, i18n.T(lang, i18n.Up), 26, pane.IsVirtual()) {
							v.state.GoUpPane(slotIdx)
						}
					})

					verticalDivider(c, pal, 16)

					if pane.EditingPath && pane.CanEditPath() {
						v.renderPathEditor(c, pal, pane, pv, slotIdx, true)
					} else {
						v.renderBreadcrumbs(c, pal, pane, slotIdx, true, isActive)
					}

					// 非激活栏若正处于关键字过滤态，展示轻量过滤角标以免遗忘
					if !isActive && strings.TrimSpace(pane.SearchQuery) != "" {
						ui.Row(c).
							Height(22).
							Padding(0, 6).
							Gap(3).
							Radius(5).
							AlignItems(ui.Center).
							Background(pal.SurfaceBg).
							Border(1, pal.Border).
							MaxWidth(96).
							Shrink(0).
							Children(func() {
								ui.Icon(c, icons.Get(icons.Search)).FontSize(10).TextColor(pal.Accent).Shrink(0)
								ui.Text(c, pane.SearchQuery).
									FontSize(11).
									TextColor(pal.TextSecondary).
									SingleLine().
									TruncateMiddle().
									MinWidth(0)
							})
					}

					// 关闭此栏按钮（与左侧 26px 路径输入框及导航按钮保持统一高度与圆角，hover 背景齐平）
					closeBtn := ui.ButtonBase(c.Key("pane-close")).
						Width(26).
						Height(26).
						Radius(6).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Shrink(0).
						Cursor(ui.CursorPointer).
						Label(i18n.T(lang, i18n.ClosePane)).
						Tooltip(i18n.T(lang, i18n.ClosePane))
					if closeBtn.Pressed() {
						closeBtn.Background(pal.SurfaceActive)
					} else if closeBtn.Hovered() {
						closeBtn.Background(pal.SurfaceHover)
					}
					closeBtn.Children(func() {
						ui.Icon(c, icons.Get(icons.Close)).FontSize(12).TextColor(pal.TextMuted)
					})
					if closeBtn.Clicked() {
						wantClose = true
					}
				})
		})

	return wantClose
}

// renderWorkspaceEmptyOrError 统一渲染加载中、错误提示与空目录占位，返回 true 表示无需继续渲染列表/网格。
func (v *AppView) renderWorkspaceEmptyOrError(c *ui.Context, pal *theme.Palette, pane *core.PaneState) bool {
	lang := v.state.Lang
	entries := pane.Visible

	if pane.Loading && len(entries) == 0 {
		showText, remaining := shouldShowLoading(pane)
		if !showText && remaining > 0 {
			c.After(remaining)
		}
		ui.Column(c).
			Grow(1).
			MinHeight(0).
			AlignItems(ui.Center).
			Justify(ui.Center).
			Background(pal.CanvasBg).
			Children(func() {
				if showText {
					ui.Text(c, i18n.T(lang, i18n.LoadingDir)).
						FontSize(13).
						TextColor(pal.TextMuted)
				}
			})
		return true
	}

	if pane.ErrMsg != "" {
		if pane.IsTrash() && pane.ErrIsPermission && platform.SupportsFullDiskAccessSettings() {
			v.renderTrashPermissionGuide(c, pal)
			return true
		}
		v.renderDirError(c, pal, pane)
		return true
	}

	if len(entries) == 0 {
		msgKey := i18n.EmptyDir
		if strings.TrimSpace(pane.SearchQuery) != "" {
			msgKey = i18n.EmptyFilterDir
		} else if pane.IsTrash() {
			msgKey = i18n.EmptyTrashDir
		} else if pane.IsRecent() {
			msgKey = i18n.EmptyRecentDir
		}
		ui.Column(c).
			Grow(1).
			MinHeight(0).
			Gap(10).
			AlignItems(ui.Center).
			Justify(ui.Center).
			Background(pal.CanvasBg).
			ContextMenu(v.buildBackgroundMenu).
			Children(func() {
				ui.Text(c, i18n.T(lang, msgKey)).
					FontSize(13).
					TextColor(pal.TextMuted)
				if strings.TrimSpace(pane.SearchQuery) != "" {
					if ui.Button(c, i18n.T(lang, i18n.ClearSearch)).Clicked() {
						v.state.ClearSearch()
					}
				}
			})
		return true
	}

	return false
}

// dirErrorAction 描述错误页上的一个恢复动作；首个动作按主操作（强调色）渲染。
type dirErrorAction struct {
	key     string
	label   string
	onClick func()
}

// renderDirError 渲染目录读取失败占位：按「路径不存在 / 无访问权限 / 其它」分类给出本地化文案与恢复入口。
func (v *AppView) renderDirError(c *ui.Context, pal *theme.Palette, pane *core.PaneState) {
	lang := v.state.Lang
	title := i18n.ReadDirError
	detail := pane.ErrMsg
	switch {
	case pane.ErrNotExist:
		title = i18n.DirNotExistTitle
		detail = i18n.T(lang, i18n.DirNotExistHint)
	case pane.ErrIsPermission:
		title = i18n.DirPermissionTitle
		detail = i18n.T(lang, i18n.DirPermissionHint)
	}

	actions := make([]dirErrorAction, 0, 4)
	// 返回上一位置是首选出口：输错路径后通常只想回到刚才的目录，而不是一路退回主目录。
	if pane.LastGoodPath != "" && platform.CleanPath(pane.LastGoodPath) != platform.CleanPath(pane.Path) {
		actions = append(actions, dirErrorAction{"err-back", i18n.T(lang, i18n.ErrBackToLastGood), func() { v.state.RecoverToLastGood() }})
	}
	if pane.ErrIsPermission && platform.SupportsFullDiskAccessSettings() {
		actions = append(actions, dirErrorAction{"err-fda", i18n.T(lang, i18n.OpenSystemSettings), v.state.OpenFullDiskAccessSettings})
	}
	// 重试保留给「卷稍后才挂载 / 权限刚变更」这类瞬时错误，删除即可再点一次。
	actions = append(actions, dirErrorAction{"err-retry", i18n.T(lang, i18n.Retry), v.state.RefreshCurrent})
	if v.state.HomeDir != "" && platform.CleanPath(v.state.HomeDir) != platform.CleanPath(pane.Path) {
		actions = append(actions, dirErrorAction{"err-home", i18n.T(lang, i18n.ErrGoHome), func() { v.state.GoHome() }})
	}

	ui.Column(c).
		Grow(1).
		MinHeight(0).
		Padding(24).
		Gap(12).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Background(pal.CanvasBg).
		Children(func() {
			ui.Text(c, i18n.T(lang, title)).
				FontSize(14).
				Bold().
				TextColor(pal.TextPrimary)
			ui.Text(c, detail).
				FontSize(12).
				TextColor(pal.TextMuted).
				SingleLine()
			ui.Row(c).
				Gap(8).
				AlignItems(ui.Center).
				Children(func() {
					for i, action := range actions {
						v.renderDirErrorAction(c, pal, action, i == 0)
					}
				})
		})
}

// renderDirErrorAction 绘制错误页的恢复按钮：主操作用强调色，其余沿用应用默认按钮外观。
func (v *AppView) renderDirErrorAction(c *ui.Context, pal *theme.Palette, action dirErrorAction, primary bool) {
	if !primary {
		// 次操作直接复用主题按钮，与确认弹窗等处的按钮保持一致。
		if ui.Button(c.Key(action.key), action.label).Clicked() {
			action.onClick()
		}
		return
	}
	btn := ui.ButtonBase(c.Key(action.key)).
		Height(30).
		Padding(0, 14).
		Radius(7).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Cursor(ui.CursorPointer).
		Background(pal.Accent).
		Label(action.label)
	if btn.Hovered() {
		btn.Opacity(0.9)
	}
	btn.Children(func() {
		ui.Text(c, action.label).
			FontSize(12).
			FontWeight(500).
			TextColor(pal.AccentText).
			SingleLine()
	})
	if btn.Clicked() {
		action.onClick()
	}
}

// renderTrashPermissionGuide 在 macOS 读取 ~/.Trash 因 TCC 权限受限时，展示友好的「完全磁盘访问权限」授权引导与访达兜底入口。
func (v *AppView) renderTrashPermissionGuide(c *ui.Context, pal *theme.Palette) {
	lang := v.state.Lang
	ui.Column(c).
		Grow(1).
		MinHeight(0).
		Padding(28).
		Gap(14).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Background(pal.CanvasBg).
		Children(func() {
			ui.Box(c).
				Width(44).
				Height(44).
				Radius(12).
				Background(pal.AccentSoft).
				AlignItems(ui.Center).
				Justify(ui.Center).
				Children(func() {
					ui.Icon(c, icons.Get(icons.Trash)).FontSize(20).TextColor(pal.Accent)
				})

			ui.Text(c, i18n.T(lang, i18n.TrashPermTitle)).
				FontSize(15).
				Bold().
				TextColor(pal.TextPrimary)

			ui.Column(c).MaxWidth(420).AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.T(lang, i18n.TrashPermDesc)).
					FontSize(12).
					TextColor(pal.TextSecondary).
					TextAlign(ui.Center)
			})

			ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(4, 0, 0, 0).Children(func() {
				settingsBtn := ui.ButtonBase(c.Key("open-fda-settings")).
					Height(30).
					Padding(0, 14).
					Radius(7).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Cursor(ui.CursorPointer).
					Background(pal.Accent).
					Label(i18n.T(lang, i18n.OpenSystemSettings))
				if settingsBtn.Hovered() {
					settingsBtn.Opacity(0.92)
				}
				settingsBtn.Children(func() {
					ui.Text(c, i18n.T(lang, i18n.OpenSystemSettings)).
						FontSize(12).
						FontWeight(500).
						TextColor(pal.AccentText).
						SingleLine()
				})
				if settingsBtn.Clicked() {
					v.state.OpenFullDiskAccessSettings()
				}

				if ui.Button(c.Key("open-trash-external"), i18n.T(lang, i18n.OpenInSystemTrash)).Clicked() {
					v.state.OpenTrashExternal()
				}

				if ui.Button(c.Key("retry-trash"), i18n.T(lang, i18n.Retry)).Clicked() {
					v.state.RefreshCurrent()
				}
			})
		})
}

// renderStatusBar 渲染方案 A 底部的状态栏（与左侧底栏统一 36px 高度对齐分割线）：
// 左侧显示当前激活栏标识（分栏时）、目录项目数与 O(已选) 统计的选中项总大小，右侧提供排序与隐藏文件开关。
func (v *AppView) renderStatusBar(c *ui.Context, pal *theme.Palette, tb *core.Tab, pane *core.PaneState, pv *paneViewState) {
	lang := v.state.Lang
	isSplit := tb != nil && tb.IsSplit()
	itemCount := 0
	unfiltered := 0
	filtering := false
	var selectedCount int
	var selectedBytes int64

	if pane != nil {
		itemCount = len(pane.Visible)
		unfiltered = pane.UnfilteredCount
		filtering = strings.TrimSpace(pane.SearchQuery) != ""
		if pv != nil && pv.selection.Len() > 0 {
			selectedCount, selectedBytes = pv.selectedStats(pane)
		}
	}

	// 容量默认常驻左侧「位置与设备」，侧边栏展开时底栏不再重复同一组数字。
	// 只有侧边栏收起时才在底栏兜底：仍限定当前目录正好是卷根且未选中条目，
	// 进入子目录后不显示，避免误以为「可用 / 共」属于当前文件夹；
	// 网络卷、回收站与容量未知时整段省略。
	var capacityFree, capacityTotal uint64
	capacityKnown := false
	if pane != nil && v.sidebarCollapsed && selectedCount == 0 {
		capacityFree, capacityTotal, capacityKnown = platform.VolumeCapacityAtRoot(pane.Path)
	}

	ui.Row(c).
		Height(statusHeight).
		Padding(0, 14).
		Gap(12).
		AlignItems(ui.Center).
		Justify(ui.SpaceBetween).
		Background(pal.SidebarBg).
		BorderWidth(1, 0, 0, 0).
		BorderColor(pal.Border).
		Shrink(0).
		Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
				// 拖拽悬停在有效投放目标上时，临时在底栏清晰提示当前是「移动」还是「复制」以及修饰键切换提示（零布局抖动）
				if v.activeDropHint.Active {
					actionKey := i18n.DragActionMove
					descTpl := i18n.DragMoveTo
					if !v.activeDropHint.Move {
						actionKey = i18n.DragActionCopy
						descTpl = i18n.DragCopyTo
					}
					ui.Row(c).
						Height(20).
						Padding(0, 6).
						Radius(4).
						AlignItems(ui.Center).
						Background(pal.AccentSoft).
						Shrink(0).
						Children(func() {
							ui.Text(c, i18n.T(lang, actionKey)).
								FontSize(11).
								FontWeight(500).
								TextColor(pal.Accent).
								SingleLine()
						})
					ui.Text(c, fmt.Sprintf(i18n.T(lang, descTpl), v.activeDropHint.DestName)).
						FontSize(12).
						TextColor(pal.TextPrimary).
						SingleLine()
					ui.Text(c, "·").FontSize(12).TextColor(pal.TextMuted).SingleLine()
					ui.Text(c, dragModifierHint(lang, v.activeDropHint.Move)).
						FontSize(12).
						TextColor(pal.TextMuted).
						SingleLine()
					return
				}
				if isSplit {
					roleKey := i18n.LeftPane
					if tb.ActivePane == 1 {
						roleKey = i18n.RightPane
					}
					ui.Row(c).
						Height(20).
						Padding(0, 6).
						Radius(4).
						AlignItems(ui.Center).
						Background(pal.AccentSoft).
						Shrink(0).
						Children(func() {
							ui.Text(c, i18n.T(lang, roleKey)).
								FontSize(11).
								FontWeight(500).
								TextColor(pal.Accent).
								SingleLine()
						})
				}
				showLoading, _ := shouldShowLoading(pane)
				switch {
				case showLoading:
					ui.Text(c, i18n.T(lang, i18n.LoadingDir)).
						FontSize(12).
						TextColor(pal.TextSecondary).
						SingleLine()
				case filtering:
					ui.Text(c, fmt.Sprintf("%s %d / %d %s", i18n.T(lang, i18n.MatchedPrefix), itemCount, unfiltered, i18n.T(lang, i18n.ItemsUnit))).
						FontSize(12).
						TextColor(pal.TextSecondary).
						SingleLine()
				default:
					ui.Text(c, fmt.Sprintf("%d %s", itemCount, i18n.T(lang, i18n.ItemsUnit))).
						FontSize(12).
						TextColor(pal.TextSecondary).
						SingleLine()
				}

				if capacityKnown {
					ui.Text(c, "·").FontSize(12).TextColor(pal.TextMuted).SingleLine()
					ui.Text(c, fmt.Sprintf(i18n.T(lang, i18n.SpaceLine),
						fsops.FormatCapacity(capacityFree), fsops.FormatCapacity(capacityTotal))).
						FontSize(12).
						TextColor(pal.TextMuted).
						SingleLine().
						Grow(1).
						MinWidth(0)
				}

				if selectedCount > 0 {
					ui.Text(c, "·").FontSize(12).TextColor(pal.TextMuted).SingleLine()
					selText := fmt.Sprintf("%s %d %s", i18n.T(lang, i18n.SelectedPrefix), selectedCount, i18n.T(lang, i18n.SelectedUnit))
					if selectedBytes > 0 {
						selText += " · " + fsops.FormatSize(selectedBytes)
					}
					ui.Text(c, selText).
						FontSize(12).
						TextColor(pal.TextPrimary).
						SingleLine()
				}
			})

			// 右侧快捷辅助区：进行中传输/删除/图床上传进度胶囊 + 排序下拉弹出按钮 + 隐藏文件开关
			ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
				if v.renderStatusTransferProgress(c, pal) {
					verticalDivider(c, pal, 14)
				}
				if v.renderStatusDeleteProgress(c, pal) {
					verticalDivider(c, pal, 14)
				}
				if v.renderStatusImgURLProgress(c, pal) {
					verticalDivider(c, pal, 14)
				}
				if pane != nil {
					sortBtn := ui.ButtonBase(c.Key("status-sort")).
						Height(24).
						Padding(0, 8).
						Gap(5).
						Radius(5).
						AlignItems(ui.Center).
						Shrink(0).
						Cursor(ui.CursorPointer).
						Label(i18n.T(lang, i18n.SortBy)).
						Tooltip(i18n.T(lang, i18n.SortBy))
					if sortBtn.Hovered() {
						sortBtn.Background(pal.SurfaceHover)
					}
					sortBtn.Children(func() {
						ui.Icon(c, icons.Get(icons.ArrowUpDown)).FontSize(12).TextColor(pal.TextMuted)
						ui.Text(c, sortButtonText(lang, pane.SortBy, pane.SortAsc)).
							FontSize(12).
							TextColor(pal.TextSecondary).
							SingleLine()
					})
					sortBtn.PopoverMenuButton(func(m *ui.Menu) {
						v.buildSortMenu(m, pane)
					}, ui.PopoverMenuButtonOptions{
						At:   ui.AnchorTopEnd,
						Self: ui.AnchorBottomEnd,
					})
				}

				// 隐藏文件开关
				hiddenBtn := ui.ButtonBase(c.Key("toggle-hidden")).
					Height(24).
					Padding(0, 8).
					Gap(5).
					Radius(5).
					AlignItems(ui.Center).
					Shrink(0).
					Cursor(ui.CursorPointer).
					Label(i18n.T(lang, i18n.HiddenFiles))
				if hiddenBtn.Hovered() {
					hiddenBtn.Background(pal.SurfaceHover)
				}
				hiddenColor := pal.TextMuted
				hiddenIcon := icons.EyeOff
				if v.state.ShowHidden {
					hiddenColor = pal.Accent
					hiddenIcon = icons.Eye
				}
				hiddenBtn.Children(func() {
					ui.Icon(c, icons.Get(hiddenIcon)).FontSize(12).TextColor(hiddenColor)
					ui.Text(c, i18n.T(lang, i18n.HiddenFiles)).
						FontSize(12).
						TextColor(hiddenColor).
						SingleLine()
				})
				if hiddenBtn.Clicked() {
					v.state.ToggleHidden()
				}
			})
		})
}

func sortButtonText(lang i18n.Lang, field fsops.SortField, asc bool) string {
	var fieldKey i18n.Key
	switch field {
	case fsops.SortModTime:
		fieldKey = i18n.ColModified
	case fsops.SortKind:
		fieldKey = i18n.ColKind
	case fsops.SortSize:
		fieldKey = i18n.ColSize
	default:
		fieldKey = i18n.ColName
	}
	arrow := "↑"
	if !asc {
		arrow = "↓"
	}
	return i18n.T(lang, fieldKey) + " " + arrow
}
