package zfmui

import (
	"github.com/egoist/mygo/ui"

	appassets "zfm/assets"
	"zfm/assets/icons"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

// aboutIcon 是「关于」弹窗展示的应用图标：启动时按 160px 缩小解码并缓存，
// 渲染帧只消费位图，不读盘也不保留 1024px 大图的像素内存。
var aboutIcon = loadAboutIcon()

func loadAboutIcon() *ui.Bitmap {
	bmp, err := ui.DecodeBitmapScaled(appassets.AppIconPNG, 160)
	if err != nil {
		return nil
	}
	return bmp
}

// renderAboutModal 渲染轻量的关于弹窗：应用图标、名称、版本号、简介、资源与联系作者链接及检查更新按钮。
// 点击遮罩或按 Esc 由 MyGo ui.Modal 自动关闭；版本号使用启动时缓存的 AppVersion，渲染帧零 I/O。
func (v *AppView) renderAboutModal(c *ui.Context, pal *theme.Palette) {
	lang := v.state.Lang

	ui.Modal(c, &v.state.AboutOpen, func() {
		ui.Column(c).
			Width(400).
			Gap(18).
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

				// 应用图标 + 名称、版本号：图标按 56px 渲染，避免大图铺满弹窗
				ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
					if aboutIcon != nil {
						ui.Image(c, aboutIcon).Size(56, 56).Shrink(0)
					}

					ui.Column(c).Gap(4).AlignItems(ui.Stretch).Children(func() {
						ui.Text(c, i18n.T(lang, i18n.AppName)).
							FontSize(20).
							Bold().
							TextColor(pal.TextPrimary).
							SingleLine()

						ui.Text(c, i18n.T(lang, i18n.Version)+" "+v.versionText()).
							FontSize(12).
							TextColor(pal.TextMuted).
							SingleLine()
					})
				})

				ui.Text(c, i18n.T(lang, i18n.AboutIntro)).
					FontSize(13).
					TextColor(pal.TextSecondary)

				// 资源链接：隐私政策只展示当前界面语言对应的版本
				renderAboutSection(c, pal, i18n.T(lang, i18n.AboutResources), func() {
					privacyLabel := i18n.T(lang, i18n.AboutPrivacyZH)
					privacyURL := "https://zfm.xphub.dev/privacy"
					if lang == i18n.LangEN {
						privacyLabel = i18n.T(lang, i18n.AboutPrivacyEN)
						privacyURL = "https://zfm.xphub.dev/en/privacy"
					}
					renderAboutLinks(c, pal,
						aboutLink{i18n.T(lang, i18n.AboutWebsite), "https://zfm.xphub.dev/"},
						aboutLink{i18n.T(lang, i18n.AboutGitHub), "https://github.com/helloxz/zfm"},
						aboutLink{privacyLabel, privacyURL},
						aboutLink{i18n.T(lang, i18n.AboutFeedback), "https://github.com/helloxz/zfm/issues"},
					)
				})

				// 联系作者
				renderAboutSection(c, pal, i18n.T(lang, i18n.AboutContact), func() {
					renderAboutLinks(c, pal,
						aboutLink{i18n.T(lang, i18n.AboutBlog), "https://blog.xiaoz.org/"},
						aboutLink{"X", "https://x.com/xiaozblog"},
					)
				})

				// 底部操作：开发版/未配置 updates 的构建没有更新回调，不展示按钮
				if v.OnCheckUpdates != nil {
					ui.Row(c).
						Padding(14, 0, 0, 0).
						BorderWidth(1, 0, 0, 0).
						BorderColor(pal.Border).
						Justify(ui.End).
						Children(func() {
							btn := ui.ButtonBase(c.Key("about-check-updates")).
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
						})
				}
			})
	})
}

// renderAboutSection 渲染关于弹窗中的一个分组：12px 分组标题 + 一组文本链接。
func renderAboutSection(c *ui.Context, pal *theme.Palette, title string, rows func()) {
	ui.Column(c).Gap(6).AlignItems(ui.Stretch).Children(func() {
		ui.Text(c, title).
			FontSize(12).
			FontWeight(500).
			TextColor(pal.TextSecondary)

		rows()
	})
}

// aboutLink 是「关于」弹窗中的一条文本链接。
type aboutLink struct {
	label string
	url   string
}

// renderAboutLinks 把多条链接排成一行文本链接，用「·」分隔并按可用宽度自动换行；
// 点击任一链接由系统浏览器打开，悬停提示目标地址。
func renderAboutLinks(c *ui.Context, pal *theme.Palette, links ...aboutLink) {
	ui.Row(c).Wrap().GapX(6).GapY(4).AlignItems(ui.Center).Children(func() {
		for i, l := range links {
			if i > 0 {
				ui.Text(c, "·").FontSize(12).TextColor(pal.TextMuted).Shrink(0)
			}
			ui.Link(c, l.label, l.url).FontSize(12).Tooltip(l.url)
		}
	})
}
