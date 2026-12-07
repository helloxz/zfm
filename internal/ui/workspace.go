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

// renderWorkspace 渲染方案 A 的主内容区：
// 统一处理加载中、权限错误与空目录状态，并按 ViewMode 无缝切换虚拟化详细列表视图或网格视图。
func (v *AppView) renderWorkspace(c *ui.Context, pal *theme.Palette, pane *core.PaneState, pv *paneViewState) {
	if pane == nil {
		return
	}
	// 切目录时通知缩略图缓存推进代际，立即跳过队列中旧目录的待解码任务。
	// 列表与网格视图共用同一缩略图缓存，故不按 ViewMode 区分，保证两种视图下缩略图都能按需加载。
	v.thumbs.SetScope(pane.Path)

	ui.Column(c).
		Grow(1).
		MinHeight(0).
		AlignItems(ui.Stretch).
		Background(pal.CanvasBg).
		Children(func() {
			if v.renderWorkspaceEmptyOrError(c, pal, pane) {
				return
			}

			// 若目标目录存在历史滚动记忆，在其异步加载完成后一次性恢复滚动位置与选中态
			restored := pv.prepareScrollForRender(pane, v.state.ViewMode)

			// 切换列表 / 网格视图时，自动将当前选中条目滚入新视图可视区域并交还键盘焦点
			if pv.lastViewMode != v.state.ViewMode {
				pv.lastViewMode = v.state.ViewMode
				v.focusWorkspace = true
				if pane.SelectedRow >= 0 && pane.SelectedRow < len(pane.Visible) {
					if v.state.ViewMode == core.ViewGrid {
						pv.grid.ScrollIntoView(pane.SelectedRow)
					} else {
						pv.table.ScrollIntoView(pane.SelectedRow)
					}
				}
			}

			// 列表与网格区使用静态 WorkspaceUI 主题（关闭行/卡片 hover 背景），与 macOS Finder 一致：
			// 滚动浏览大目录时不再出现悬停灰底跳变闪烁，仅真正选中的条目高亮显示。
			ui.Themed(c, pal.WorkspaceUI).
				Grow(1).
				MinHeight(0).
				AlignItems(ui.Stretch).
				Children(func() {
					if v.state.ViewMode == core.ViewGrid {
						v.renderFileGrid(c, pal, pane, pv)
					} else {
						v.renderFileList(c, pal, pane, pv)
					}
				})

			// 切 Tab 或切换视图后，若当前没有打开输入框或模态弹窗，将焦点交还给当前活跃的文件视图
			if v.focusWorkspace &&
				!pane.EditingPath &&
				pane.RenamingPath == "" &&
				!v.state.SettingsOpen &&
				!v.state.DeleteConfirmOpen {
				v.focusWorkspace = false
				if v.state.ViewMode == core.ViewGrid {
					v.slotGrid.FocusWith(ui.FocusOptions{PreventScroll: true}, c)
				} else {
					v.slotTable.Focus(c)
				}
			}

			// 持续记录当前稳定目录的视口滚动位置，恢复当帧跳过采样以避免旧布局覆盖刚恢复的位置
			if !restored {
				pv.recordScroll(pane, v.state.ViewMode)
			}
		})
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
		ui.Column(c).
			Grow(1).
			MinHeight(0).
			Padding(24).
			Gap(12).
			AlignItems(ui.Center).
			Justify(ui.Center).
			Background(pal.CanvasBg).
			Children(func() {
				ui.Text(c, i18n.T(lang, i18n.ReadDirError)).
					FontSize(14).
					Bold().
					TextColor(pal.TextPrimary)
				ui.Text(c, pane.ErrMsg).
					FontSize(12).
					TextColor(pal.TextMuted)
				if ui.Button(c, i18n.T(lang, i18n.Retry)).Clicked() {
					v.state.RefreshCurrent()
				}
			})
		return true
	}

	if len(entries) == 0 {
		msgKey := i18n.EmptyDir
		if strings.TrimSpace(pane.SearchQuery) != "" {
			msgKey = i18n.EmptyFilterDir
		} else if pane.IsTrash() {
			msgKey = i18n.EmptyTrashDir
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
// 左侧显示当前目录项目数（过滤时展示匹配数/总数）与 O(已选) 统计的选中项总大小，右侧提供隐藏文件开关。
func (v *AppView) renderStatusBar(c *ui.Context, pal *theme.Palette, pane *core.PaneState, pv *paneViewState) {
	lang := v.state.Lang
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

	ui.Row(c).
		Height(statusHeight).
		Padding(0, 14).
		AlignItems(ui.Center).
		Justify(ui.SpaceBetween).
		Background(pal.SidebarBg).
		BorderWidth(1, 0, 0, 0).
		BorderColor(pal.Border).
		Shrink(0).
		Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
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

			// 右侧快捷辅助区：排序下拉弹出按钮 + 隐藏文件开关
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if pane != nil {
					sortBtn := ui.ButtonBase(c.Key("status-sort")).
						Height(24).
						Padding(0, 8).
						Gap(5).
						Radius(5).
						AlignItems(ui.Center).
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
