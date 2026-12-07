package zfmui

import (
	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

// renderSettingsModal 渲染居中的轻量设置弹窗，统一承载外观主题与界面语言等全局偏好。
// 点击遮罩或按 Esc 由 MyGo ui.Modal 自动关闭。
func (v *AppView) renderSettingsModal(c *ui.Context, pal *theme.Palette) {
	lang := v.state.Lang

	ui.Modal(c, &v.state.SettingsOpen, func() {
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
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, icons.Get(icons.Settings)).FontSize(14).TextColor(pal.TextSecondary)
							ui.Text(c, i18n.T(lang, i18n.Settings)).
								FontSize(14).
								Bold().
								TextColor(pal.TextPrimary).
								SingleLine()
						})

						if iconButton(c.Key("close-settings"), pal, icons.Close, i18n.T(lang, i18n.Close), 26, false) {
							v.state.SettingsOpen = false
						}
					})

				// 设置内容区
				ui.Column(c).Gap(16).AlignItems(ui.Stretch).Children(func() {
					// 1. 外观主题（跟随系统 / 亮色 / 暗色）
					ui.Column(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
						ui.Text(c, i18n.T(lang, i18n.SettingsAppearance)).
							FontSize(12).
							FontWeight(500).
							TextColor(pal.TextSecondary)

						ui.Row(c).
							Padding(3).
							Gap(3).
							Radius(8).
							Background(pal.SurfaceBg).
							Border(1, pal.Border).
							Children(func() {
								v.renderThemeOption(c, pal, theme.ModeSystem, icons.Globe, i18n.T(lang, i18n.ThemeSystem))
								v.renderThemeOption(c, pal, theme.ModeLight, icons.Sun, i18n.T(lang, i18n.ThemeLight))
								v.renderThemeOption(c, pal, theme.ModeDark, icons.Moon, i18n.T(lang, i18n.ThemeDark))
							})
					})

					// 2. 界面语言（简体中文 / English）
					ui.Column(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
						ui.Text(c, i18n.T(lang, i18n.SettingsLanguage)).
							FontSize(12).
							FontWeight(500).
							TextColor(pal.TextSecondary)

						ui.Row(c).
							Padding(3).
							Gap(3).
							Radius(8).
							Background(pal.SurfaceBg).
							Border(1, pal.Border).
							Children(func() {
								v.renderLangOption(c, pal, i18n.LangZH, i18n.T(lang, i18n.LangZHName))
								v.renderLangOption(c, pal, i18n.LangEN, i18n.T(lang, i18n.LangENName))
							})
					})
				})

				// 底部关于入口：与设置内容用 1px 分割线隔开，点击打开关于弹窗
				ui.Column(c).
					Padding(12, 0, 0, 0).
					BorderWidth(1, 0, 0, 0).
					BorderColor(pal.Border).
					Children(func() {
						btn := ui.ButtonBase(c.Key("open-about")).
							Height(32).
							Padding(0, 8).
							Gap(8).
							Radius(6).
							AlignItems(ui.Center).
							Justify(ui.SpaceBetween).
							Cursor(ui.CursorPointer).
							Label(i18n.T(lang, i18n.About))

						fg := pal.TextSecondary
						if btn.Pressed() {
							btn.Background(pal.SurfaceActive)
						} else if btn.Hovered() {
							btn.Background(pal.SurfaceHover)
							fg = pal.TextPrimary
						}

						btn.Children(func() {
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Icon(c, icons.Get(icons.InfoCircle)).FontSize(14).TextColor(fg)
								ui.Text(c, i18n.T(lang, i18n.About)).FontSize(12).TextColor(fg).SingleLine()
								ui.Text(c, v.versionText()).FontSize(11).TextColor(pal.TextMuted).SingleLine()
							})
							ui.Icon(c, icons.Get(icons.ChevronRight)).FontSize(13).TextColor(pal.TextMuted)
						})

						if btn.Clicked() {
							v.state.OpenAbout()
						}
					})
			})
	})
}

func (v *AppView) renderThemeOption(c *ui.Context, pal *theme.Palette, mode theme.Mode, icon icons.Name, label string) {
	active := v.state.ThemeMode == mode
	btn := ui.ButtonBase(c.Key(mode)).
		Grow(1).
		Height(30).
		Gap(6).
		Radius(6).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Cursor(ui.CursorPointer).
		Label(label)

	fg := pal.TextSecondary
	if active {
		btn.Background(pal.CanvasBg).Border(1, pal.Border)
		fg = pal.TextPrimary
	} else if btn.Hovered() {
		btn.Background(pal.SurfaceHover)
		fg = pal.TextPrimary
	}

	btn.Children(func() {
		if mode != theme.ModeSystem {
			ui.Icon(c, icons.Get(icon)).FontSize(13).TextColor(fg)
		}
		txt := ui.Text(c, label).FontSize(12).TextColor(fg).SingleLine()
		if active {
			txt.FontWeight(500)
		}
	})

	if btn.Clicked() {
		v.state.SetThemeMode(mode)
		if v.OnThemeChange != nil {
			v.OnThemeChange(mode)
		}
	}
}

func (v *AppView) renderLangOption(c *ui.Context, pal *theme.Palette, target i18n.Lang, label string) {
	active := v.state.Lang == target
	btn := ui.ButtonBase(c.Key(target)).
		Grow(1).
		Height(30).
		Radius(6).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Cursor(ui.CursorPointer).
		Label(label)

	fg := pal.TextSecondary
	if active {
		btn.Background(pal.CanvasBg).Border(1, pal.Border)
		fg = pal.TextPrimary
	} else if btn.Hovered() {
		btn.Background(pal.SurfaceHover)
		fg = pal.TextPrimary
	}

	btn.Children(func() {
		txt := ui.Text(c, label).FontSize(12).TextColor(fg).SingleLine()
		if active {
			txt.FontWeight(500)
		}
	})

	if btn.Clicked() {
		v.state.SetLang(target)
	}
}
