package zfmui

import (
	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

const (
	// settingsModalWidth 与 settingsModalBodyMaxHeight 构成设置弹窗的固定宽度与内容区最大高度；
	// 内容超出时仅内容区纵向滚动，保证最小窗口 1120×720 下弹窗完整可见。
	settingsModalWidth           float32 = 420
	settingsModalBodyMaxHeight   float32 = 520
	settingsQuickAccessRowHeight float32 = 30
)

// renderSettingsModal 渲染居中的轻量设置弹窗，统一承载外观主题与界面语言等全局偏好。
// 点击遮罩或按 Esc 由 MyGo ui.Modal 自动关闭。
func (v *AppView) renderSettingsModal(c *ui.Context, pal *theme.Palette) {
	lang := v.state.Lang

	// 每次重新打开设置弹窗时回到顶部并将「快速访问入口」恢复为默认折叠，避免继承上次的滚动位置与展开态。
	if v.state.SettingsOpen {
		if !v.settingsWasOpen {
			v.settingsWasOpen = true
			v.settingsScroll = ui.ScrollState{}
			v.quickAccessSettingsCollapsed = true
		}
	} else {
		v.settingsWasOpen = false
	}

	ui.Modal(c, &v.state.SettingsOpen, func() {
		ui.Column(c).
			Width(settingsModalWidth).
			Gap(16).
			AlignItems(ui.Stretch).
			Children(func() {
				// 弹窗标题栏固定不随内容滚动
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

				// 设置内容区：最大高度内统一纵向滚动，滚动条按 MyGo 默认行为在悬停/滚动时显示，避免常显挤占布局。
				ui.Scroll(c.Key("settings-scroll")).
					FillWidth().
					MaxHeight(settingsModalBodyMaxHeight).
					TrackScroll(&v.settingsScroll).
					Children(func() {
						// 右侧留出窄滚动条槽位，避免滚动条覆盖开关。
						ui.Column(c).FillWidth().Padding(0, 6, 0, 0).Gap(16).AlignItems(ui.Stretch).Children(func() {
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

							// 3. 启动：恢复上次打开的标签页（默认关闭，按需开启）
							v.renderStartupSection(c, pal, lang)

							// 4. 快速访问入口显示/隐藏（可折叠，默认折叠）
							v.renderQuickAccessSettingsSection(c, pal, lang)

							// 5. 系统集成：接管访达打开（仅在 macOS 运行于 .app 包内时提供）
							if v.state.FinderTakeOverSupported {
								v.renderFinderTakeOverSection(c, pal, lang)
							}

							// 6. 隐私：匿名使用统计（默认开启，关闭后立即停止上报）
							v.renderAnonymousStatsSection(c, pal, lang)
						})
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

// renderSettingsToggleRow 渲染设置卡片里的「图标 + 标题 / 说明 + 开关」内容行。
// 开关只和标题同行并垂直居中（标题行至少 24 高，与 24 图标中心同轴）；
// 说明独占整行宽度，不再被右侧开关挤窄而出现孤字换行。
// 返回开关本帧是否被点击。
func (v *AppView) renderSettingsToggleRow(c *ui.Context, pal *theme.Palette, key string, icon icons.Name, title, desc string, on bool) bool {
	clicked := false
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
				ui.Icon(c, icons.Get(icon)).FontSize(14).TextColor(pal.Accent)
			})

		ui.Column(c).Grow(1).Gap(6).AlignItems(ui.Stretch).Children(func() {
			ui.Row(c).
				MinHeight(24).
				Gap(8).
				AlignItems(ui.Center).
				Justify(ui.SpaceBetween).
				Children(func() {
					ui.Text(c, title).
						FontSize(12).
						FontWeight(500).
						TextColor(pal.TextPrimary)
					if v.renderSettingsSwitch(c, pal, key, title, on) {
						clicked = true
					}
				})

			ui.Text(c, desc).
				FontSize(11).
				TextColor(pal.TextMuted)
		})
	})
	return clicked
}

// renderStartupSection 渲染「启动 → 恢复上次打开的标签页」开关。
// 默认关闭，开启后退出前自动保存标签页与双栏布局，下次启动按需恢复。
func (v *AppView) renderStartupSection(c *ui.Context, pal *theme.Palette, lang i18n.Lang) {
	ui.Column(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
		ui.Text(c, i18n.T(lang, i18n.SettingsStartup)).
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
				if v.renderSettingsToggleRow(c, pal, "restore-tabs-switch", icons.AppWindow,
					i18n.T(lang, i18n.SettingsRestoreTabs),
					i18n.T(lang, i18n.SettingsRestoreTabsDesc),
					v.state.RestoreTabs) {
					v.state.SetRestoreTabs(!v.state.RestoreTabs)
				}
			})
	})
}

// renderQuickAccessSettingsSection 渲染可折叠的「快速访问入口」设置分组：
// 列出当前平台实际探测到的快速访问项（OneDrive 多账户合并为一条），每行可按需开启/关闭。
func (v *AppView) renderQuickAccessSettingsSection(c *ui.Context, pal *theme.Palette, lang i18n.Lang) {
	options := v.state.QuickAccessOptions()
	if len(options) == 0 {
		return
	}
	title := i18n.T(lang, i18n.SettingsQuickAccess)
	ui.Column(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
		header := ui.ButtonBase(c.Key("quick-access-settings-toggle")).
			FillWidth().
			Height(24).
			Gap(6).
			AlignItems(ui.Center).
			Cursor(ui.CursorPointer).
			Label(title)
		chevron := icons.ChevronDown
		if v.quickAccessSettingsCollapsed {
			chevron = icons.ChevronRight
		}
		header.Children(func() {
			titleColor := pal.TextSecondary
			if header.Hovered() {
				titleColor = pal.TextPrimary
			}
			ui.Text(c, title).
				FontSize(12).
				FontWeight(500).
				TextColor(titleColor).
				SingleLine().
				Grow(1)
			ui.Icon(c, icons.Get(chevron)).FontSize(11).TextColor(pal.TextMuted).Shrink(0)
		})
		if header.Clicked() {
			v.quickAccessSettingsCollapsed = !v.quickAccessSettingsCollapsed
		}
		if v.quickAccessSettingsCollapsed {
			return
		}

		ui.Column(c).
			Padding(6, 10).
			Gap(2).
			Radius(8).
			Background(pal.SurfaceBg).
			Border(1, pal.Border).
			Children(func() {
				for _, option := range options {
					v.renderQuickAccessOptionRow(c, pal, lang, option)
				}
			})
	})
}

// renderQuickAccessOptionRow 渲染单条快速访问入口开关：图标 + 单行名称（过长省略）+ 胶囊开关。
func (v *AppView) renderQuickAccessOptionRow(c *ui.Context, pal *theme.Palette, lang i18n.Lang, option core.QuickAccessOption) {
	label := option.Label(lang)
	ui.Row(c).
		Height(settingsQuickAccessRowHeight).
		Gap(8).
		AlignItems(ui.Center).
		MinWidth(0).
		Children(func() {
			ui.Icon(c, icons.Get(option.Icon)).
				FontSize(14).
				TextColor(pal.TextSecondary).
				Shrink(0)
			ui.Text(c, label).
				FontSize(12).
				TextColor(pal.TextPrimary).
				SingleLine().
				Grow(1).
				MinWidth(0)
			if v.renderSettingsSwitch(c, pal, "quick-access-switch-"+option.ID, label, option.Visible) {
				v.state.SetQuickAccessVisible(option.ID, !option.Visible)
			}
		})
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
				if v.renderSettingsToggleRow(c, pal, "finder-takeover-switch", icons.ExternalLink,
					i18n.T(lang, i18n.SettingsTakeOverFinder),
					i18n.T(lang, i18n.SettingsTakeOverFinderDesc),
					v.state.FinderTakeOver) {
					v.toggleFinderTakeOver()
				}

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
				if v.renderSettingsToggleRow(c, pal, "anonymous-stats-switch", icons.InfoCircle,
					i18n.T(lang, i18n.SettingsAnonymousStats),
					i18n.T(lang, i18n.SettingsAnonymousStatsDesc),
					v.state.AnonymousStats) {
					v.state.SetAnonymousStats(!v.state.AnonymousStats)
				}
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
		Shrink(0).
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
