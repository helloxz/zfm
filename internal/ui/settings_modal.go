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
			Width(420).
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

					// 3. 系统集成：接管访达打开（仅在 macOS 运行于 .app 包内时提供）
					if v.state.FinderTakeOverSupported {
						v.renderFinderTakeOverSection(c, pal, lang)
					}

					// 4. 隐私：匿名使用统计（默认开启，关闭后立即停止上报）
					v.renderAnonymousStatsSection(c, pal, lang)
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

// renderFinderTakeOverSection 渲染「系统集成 → 接管访达打开」开关。
// 仅在 macOS 运行于 .app 包内时出现（LaunchServices 才能登记本应用为文件夹处理器）。
func (v *AppView) renderFinderTakeOverSection(c *ui.Context, pal *theme.Palette, lang i18n.Lang) {
	ui.Column(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
		ui.Text(c, i18n.T(lang, i18n.SettingsSystem)).
			FontSize(12).
			FontWeight(500).
			TextColor(pal.TextSecondary)

		ui.Column(c).
			Padding(10).
			Gap(8).
			Radius(8).
			Background(pal.SurfaceBg).
			Border(1, pal.Border).
			Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
					ui.Box(c).
						Width(24).
						Height(24).
						Radius(6).
						Background(pal.AccentSoft).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Shrink(0).
						Children(func() {
							ui.Icon(c, icons.Get(icons.ExternalLink)).FontSize(14).TextColor(pal.Accent)
						})

					ui.Column(c).Grow(1).Gap(2).AlignItems(ui.Stretch).Children(func() {
						ui.Text(c, i18n.T(lang, i18n.SettingsTakeOverFinder)).
							FontSize(12).
							FontWeight(500).
							TextColor(pal.TextPrimary)
						ui.Text(c, i18n.T(lang, i18n.SettingsTakeOverFinderDesc)).
							FontSize(11).
							TextColor(pal.TextMuted)
					})

					if v.renderSettingsSwitch(c, pal, "finder-takeover-switch", i18n.T(lang, i18n.SettingsTakeOverFinder), v.state.FinderTakeOver) {
						v.toggleFinderTakeOver()
					}
				})

				// 开启会改写系统默认打开方式，首次接管前就地二次确认
				if v.takeOverConfirm {
					ui.Column(c).
						Gap(8).
						AlignItems(ui.Stretch).
						Children(func() {
							ui.Text(c, i18n.T(lang, i18n.TakeOverConfirmDesc)).
								FontSize(11).
								TextColor(pal.TextSecondary)

							ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
								if settingsTextButton(c, pal, "finder-takeover-cancel", i18n.T(lang, i18n.Cancel), false) {
									v.takeOverConfirm = false
								}
								if settingsTextButton(c, pal, "finder-takeover-confirm", i18n.T(lang, i18n.TakeOverEnable), true) {
									v.takeOverConfirm = false
									v.state.SetSystemFileViewerTakeOver(true)
								}
							})
						})
				}
			})
	})
}

// toggleFinderTakeOver 处理开关点击：开启需二次确认，关闭立即还原为访达。
func (v *AppView) toggleFinderTakeOver() {
	if v.state.FinderTakeOverBusy {
		return
	}
	if v.state.FinderTakeOver {
		v.takeOverConfirm = false
		v.state.SetSystemFileViewerTakeOver(false)
		return
	}
	v.takeOverConfirm = !v.takeOverConfirm
}

// renderAnonymousStatsSection 渲染「隐私 → 匿名使用统计」开关。
// 只上报版本/系统/架构等非个人信息；关闭后上报器立即停止，不再产生任何请求。
func (v *AppView) renderAnonymousStatsSection(c *ui.Context, pal *theme.Palette, lang i18n.Lang) {
	ui.Column(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
		ui.Text(c, i18n.T(lang, i18n.SettingsPrivacy)).
			FontSize(12).
			FontWeight(500).
			TextColor(pal.TextSecondary)

		ui.Column(c).
			Padding(10).
			Gap(8).
			Radius(8).
			Background(pal.SurfaceBg).
			Border(1, pal.Border).
			Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
					ui.Box(c).
						Width(24).
						Height(24).
						Radius(6).
						Background(pal.AccentSoft).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Shrink(0).
						Children(func() {
							ui.Icon(c, icons.Get(icons.InfoCircle)).FontSize(14).TextColor(pal.Accent)
						})

					ui.Column(c).Grow(1).Gap(2).AlignItems(ui.Stretch).Children(func() {
						ui.Text(c, i18n.T(lang, i18n.SettingsAnonymousStats)).
							FontSize(12).
							FontWeight(500).
							TextColor(pal.TextPrimary)
						ui.Text(c, i18n.T(lang, i18n.SettingsAnonymousStatsDesc)).
							FontSize(11).
							TextColor(pal.TextMuted)
					})

					if v.renderSettingsSwitch(c, pal, "anonymous-stats-switch", i18n.T(lang, i18n.SettingsAnonymousStats), v.state.AnonymousStats) {
						v.state.SetAnonymousStats(!v.state.AnonymousStats)
					}
				})
			})
	})
}

// renderSettingsSwitch 绘制轻量胶囊开关，返回本帧是否被点击。
func (v *AppView) renderSettingsSwitch(c *ui.Context, pal *theme.Palette, key, label string, on bool) bool {
	btn := ui.ButtonBase(c.Key(key)).
		Width(36).
		Height(20).
		Radius(10).
		Padding(2).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer).
		Label(label)

	knobColor := pal.TextSecondary
	if on {
		btn.Background(pal.Accent).Justify(ui.End)
		knobColor = pal.AccentText
	} else {
		btn.Background(pal.SurfaceActive).Justify(ui.Start)
		if btn.Hovered() {
			btn.Background(pal.BorderStrong)
		}
	}

	btn.Children(func() {
		ui.Box(c).
			Width(16).
			Height(16).
			Radius(8).
			Background(knobColor).
			Shrink(0)
	})

	return btn.Clicked()
}

// settingsTextButton 渲染设置弹窗内的轻量文字按钮（用于接管确认区）。
func settingsTextButton(c *ui.Context, pal *theme.Palette, key, label string, primary bool) bool {
	btn := ui.ButtonBase(c.Key(key)).
		Height(26).
		Padding(0, 10).
		Radius(6).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Cursor(ui.CursorPointer).
		Label(label)

	fg := pal.TextSecondary
	if primary {
		btn.Background(pal.Accent)
		fg = pal.AccentText
		if btn.Hovered() {
			btn.Opacity(0.9)
		}
	} else {
		if btn.Hovered() {
			btn.Background(pal.SurfaceHover)
			fg = pal.TextPrimary
		}
	}

	btn.Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(fg).SingleLine()
	})
	return btn.Clicked()
}
