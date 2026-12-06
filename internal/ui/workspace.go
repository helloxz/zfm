package zfmui

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

// renderWorkspace 渲染方案 A 的主内容区：
// M2 阶段挂载虚拟化详细列表视图，M3 将在此切换网格视图。
func (v *AppView) renderWorkspace(c *ui.Context, pal *theme.Palette, pane *core.PaneState, pv *paneViewState) {
	if pane == nil {
		return
	}
	lang := v.state.Lang

	ui.Column(c).
		Grow(1).
		MinHeight(0).
		AlignItems(ui.Stretch).
		Background(pal.CanvasBg).
		Children(func() {
			// M2 阶段若切换到网格视图，顶部轻量提示 M3 接入，同时继续保持详细列表可正常浏览
			if v.state.ViewMode == core.ViewGrid {
				ui.Row(c).
					Height(28).
					Padding(0, 14).
					AlignItems(ui.Center).
					Background(pal.AccentSoft).
					BorderWidth(0, 0, 1, 0).
					BorderColor(pal.Border).
					Shrink(0).
					Children(func() {
						ui.Text(c, i18n.T(lang, i18n.GridComingSoon)).
							FontSize(12).
							TextColor(pal.TextSecondary).
							SingleLine()
					})
			}

			v.renderFileList(c, pal, pane, pv)
		})
}

// renderStatusBar 渲染方案 A 底部的状态栏（与左侧底栏统一 36px 高度对齐分割线）：
// 左侧显示当前目录项目数与选中统计，右侧提供隐藏文件快捷开关。
func (v *AppView) renderStatusBar(c *ui.Context, pal *theme.Palette, pane *core.PaneState, pv *paneViewState) {
	lang := v.state.Lang
	itemCount := 0
	var selectedCount int
	var selectedBytes int64
	if pane != nil {
		itemCount = len(pane.Visible)
		if pv != nil && pv.selection.Len() > 0 {
			for _, e := range pane.Visible {
				if pv.selection.Has(e.Path) {
					selectedCount++
					if !e.IsDir {
						selectedBytes += e.Size
					}
				}
			}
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
				if pane != nil && pane.Loading {
					ui.Text(c, i18n.T(lang, i18n.LoadingDir)).
						FontSize(12).
						TextColor(pal.TextSecondary).
						SingleLine()
				} else {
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
}
