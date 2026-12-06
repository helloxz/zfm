package zfmui

import (
	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

// renderWorkspace 渲染 M1 阶段的主内容占位区与中文输入法（IME）实测卡片。
// M2 将在此区域挂载虚拟化详细列表视图，M3 挂载网格视图。
func (v *AppView) renderWorkspace(c *ui.Context, pal *theme.Palette, pane *core.PaneState) {
	lang := v.state.Lang

	ui.Scroll(c).Grow(1).MinHeight(0).Background(pal.CanvasBg).Children(func() {
		ui.Column(c).
			Fill().
			Padding(32).
			Gap(20).
			AlignItems(ui.Center).
			Justify(ui.Center).
			Children(func() {
				// M1 骨架状态说明卡片
				ui.Column(c).
					Width(520).
					MaxWidth(520).
					Padding(20).
					Gap(14).
					Radius(12).
					Background(pal.SurfaceBg).
					Border(1, pal.Border).
					Children(func() {
						ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
							ui.Box(c).
								Width(34).
								Height(34).
								Radius(8).
								Background(pal.AccentSoft).
								AlignItems(ui.Center).
								Justify(ui.Center).
								Shrink(0).
								Children(func() {
									ui.Icon(c, icons.Get(icons.Folder)).FontSize(17).TextColor(pal.FolderColor)
								})

							ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
								ui.Text(c, i18n.T(lang, i18n.M1BannerTitle)).
									FontSize(14).
									Bold().
									TextColor(pal.TextPrimary).
									SingleLine()
								if pane != nil {
									ui.Text(c, pane.Path).
										FontSize(12).
										TextColor(pal.TextMuted).
										SingleLine()
								}
							})
						})

						ui.Text(c, i18n.T(lang, i18n.M1BannerDesc)).
							FontSize(12).
							TextColor(pal.TextSecondary)

						ui.Box(c).Height(1).Background(pal.Border)

						// 中文输入法（IME）实测区域：用于验证原生 GPU 文本输入框的中文拼音组合、光标和标点对齐
						ui.Column(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
							ui.Text(c, i18n.T(lang, i18n.M1IMELabel)).
								FontSize(12).
								FontWeight(500).
								TextColor(pal.TextPrimary)

							ui.TextInput(c.Key("ime-verify-input"), &v.state.IMETestText).
								Placeholder(i18n.T(lang, i18n.M1IMEPlaceholder)).
								PlaceholderColor(pal.TextMuted).
								Height(34).
								Padding(0, 10).
								Radius(7).
								Background(pal.CanvasBg).
								Border(1, pal.BorderStrong).
								FontSize(13).
								Label(i18n.T(lang, i18n.M1IMEPlaceholder))

							if v.state.IMETestText != "" {
								ui.Text(c, i18n.T(lang, i18n.M1IMEPreviewPrefix)+v.state.IMETestText).
									FontSize(12).
									TextColor(pal.Accent)
							}
						})
					})
			})
	})
}

// renderStatusBar 渲染方案 A 底部的纤细状态栏：左侧显示状态与视图模式，右侧提供隐藏文件快捷开关。
func (v *AppView) renderStatusBar(c *ui.Context, pal *theme.Palette) {
	lang := v.state.Lang
	viewLabel := i18n.T(lang, i18n.ListView)
	if v.state.ViewMode == core.ViewGrid {
		viewLabel = i18n.T(lang, i18n.GridView)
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
				ui.Text(c, i18n.T(lang, i18n.M1StatusReady)).
					FontSize(12).
					TextColor(pal.TextSecondary).
					SingleLine()
				ui.Text(c, "·").FontSize(12).TextColor(pal.TextMuted).SingleLine()
				ui.Text(c, viewLabel).
					FontSize(12).
					TextColor(pal.TextMuted).
					SingleLine()
				ui.Text(c, "·").FontSize(12).TextColor(pal.TextMuted).SingleLine()
				ui.Text(c, i18n.T(lang, i18n.M1PhaseHint)).
					FontSize(12).
					TextColor(pal.TextMuted).
					SingleLine()
			})

			// 隐藏文件开关
			hiddenBtn := ui.ButtonBase(c.Key("toggle-hidden")).
				Height(22).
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
