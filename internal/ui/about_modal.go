package zfmui

import (
	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

// renderAboutModal 渲染轻量的关于弹窗：应用名、一句话介绍、版本号与项目主页。
// 点击遮罩或按 Esc 由 MyGo ui.Modal 自动关闭；版本号使用启动时缓存的 AppVersion，渲染帧零 I/O。
func (v *AppView) renderAboutModal(c *ui.Context, pal *theme.Palette) {
	lang := v.state.Lang

	ui.Modal(c, &v.state.AboutOpen, func() {
		ui.Column(c).
			Width(360).
			Gap(16).
			AlignItems(ui.Stretch).
			Children(func() {
				// 弹窗标题栏
				ui.Row(c).
					Padding(0, 0, 12, 0).
					AlignItems(ui.Center).
					Justify(ui.SpaceBetween).
					BorderWidth(0, 0, 1, 0).
					BorderColor(pal.Border).
					Children(func() {
						ui.Text(c, i18n.T(lang, i18n.About)).
							FontSize(14).
							Bold().
							TextColor(pal.TextPrimary).
							SingleLine()

						if iconButton(c.Key("close-about"), pal, icons.Close, i18n.T(lang, i18n.Close), 26, false) {
							v.state.AboutOpen = false
						}
					})

				// 应用名、介绍与版本号
				ui.Column(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
					ui.Text(c, i18n.T(lang, i18n.AppName)).
						FontSize(24).
						Bold().
						TextColor(pal.TextPrimary).
						SingleLine()

					ui.Text(c, i18n.T(lang, i18n.AboutIntro)).
						FontSize(13).
						TextColor(pal.TextSecondary)

					ui.Text(c, i18n.T(lang, i18n.Version)+" "+v.versionText()).
						FontSize(12).
						TextColor(pal.TextMuted).
						SingleLine()
				})

				// 底部：检查更新 + 项目主页
				ui.Row(c).
					Padding(12, 0, 0, 0).
					AlignItems(ui.Center).
					Justify(ui.SpaceBetween).
					BorderWidth(1, 0, 0, 0).
					BorderColor(pal.Border).
					Children(func() {
						if v.OnCheckUpdates != nil {
							btn := ui.ButtonBase(c.Key("check-updates")).
								Height(30).
								Padding(0, 12).
								Gap(6).
								Radius(7).
								AlignItems(ui.Center).
								Background(pal.SurfaceBg).
								Border(1, pal.Border).
								Cursor(ui.CursorPointer).
								Label(i18n.T(lang, i18n.CheckForUpdates))

							if btn.Hovered() {
								btn.Background(pal.SurfaceHover)
							}

							btn.Children(func() {
								ui.Icon(c, icons.Get(icons.Refresh)).FontSize(13).TextColor(pal.TextSecondary)
								ui.Text(c, i18n.T(lang, i18n.CheckForUpdates)).
									FontSize(12).
									TextColor(pal.TextPrimary).
									SingleLine()
							})

							if btn.Clicked() {
								v.OnCheckUpdates()
							}
						}

						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, icons.Get(icons.ExternalLink)).FontSize(13).TextColor(pal.TextMuted)
							ui.Link(c, "GitHub", "https://github.com/helloxz/zfm").FontSize(12)
						})
					})
			})
	})
}
