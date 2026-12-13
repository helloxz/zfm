package zfmui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/i18n"
	"zfm/internal/imgurl"
	"zfm/internal/theme"
)

const imgURLTokenURL = "https://www.imgurl.org/account/api"

// imgURLModalState 保存独立「图床设置」弹窗内的编辑草稿与纯界面瞬态。
// 仅在弹窗打开时从 state.ImgURL 拷贝一次，点击「保存」才提交并落盘，取消或按 Esc 自动丢弃未保存改动。
type imgURLModalState struct {
	opened        bool
	draft         imgurl.Config
	showToken     bool
	lastAlbumsSeq uint64
}

// renderImgURLModal 渲染独立的 ImgURL 图床设置弹窗（左下角汉堡菜单 → 图床设置）。
func (v *AppView) renderImgURLModal(c *ui.Context, pal *theme.Palette) {
	lang := v.state.Lang

	if v.state.ImgURLOpen && !v.imgURLModal.opened {
		v.imgURLModal.opened = true
		v.imgURLModal.draft = v.state.ImgURL.Clone()
		v.imgURLModal.showToken = false
		v.imgURLModal.lastAlbumsSeq = v.state.ImgURLAlbumsSeq
	} else if !v.state.ImgURLOpen && v.imgURLModal.opened {
		v.imgURLModal.opened = false
		v.imgURLModal.showToken = false
		v.state.CloseImgURLSettings()
	}

	// 后台拉取相册成功后，将新列表同步到当前弹窗草稿中，并校准已选相册名称。
	if v.state.ImgURLOpen && v.state.ImgURLAlbumsSeq != 0 && v.state.ImgURLAlbumsSeq != v.imgURLModal.lastAlbumsSeq {
		v.imgURLModal.lastAlbumsSeq = v.state.ImgURLAlbumsSeq
		v.imgURLModal.draft.Albums = append([]imgurl.Album(nil), v.state.ImgURLFetchedAlbums...)
		if v.imgURLModal.draft.AlbumID > 0 {
			found := false
			for _, a := range v.imgURLModal.draft.Albums {
				if a.ID == v.imgURLModal.draft.AlbumID {
					v.imgURLModal.draft.AlbumName = a.Name
					found = true
					break
				}
			}
			if !found {
				v.imgURLModal.draft.AlbumID = 0
				v.imgURLModal.draft.AlbumName = ""
			}
		}
	}

	ui.Modal(c, &v.state.ImgURLOpen, func() {
		ui.Column(c).
			Width(440).
			Gap(14).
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
							ui.Icon(c, icons.Get(icons.CloudUpload)).FontSize(15).TextColor(pal.TextSecondary)
							ui.Text(c, i18n.T(lang, i18n.ImgURLModalTitle)).
								FontSize(14).
								Bold().
								TextColor(pal.TextPrimary).
								SingleLine()
						})

						if iconButton(c.Key("close-imgurl"), pal, icons.Close, i18n.T(lang, i18n.Close), 26, false) {
							v.state.CloseImgURLSettings()
						}
					})

				// 1. 启用开关卡片
				ui.Column(c).
					Padding(10).
					Radius(8).
					Background(pal.SurfaceBg).
					Border(1, pal.Border).
					Children(func() {
						if v.renderSettingsToggleRow(c, pal, "imgurl-enable-switch", icons.CloudUpload,
							i18n.T(lang, i18n.ImgURLEnable),
							i18n.T(lang, i18n.ImgURLEnableDesc),
							v.imgURLModal.draft.Enabled) {
							v.imgURLModal.draft.Enabled = !v.imgURLModal.draft.Enabled
						}
					})

				// 2. API Token + 获取相册按钮
				v.renderImgURLTokenSection(c, pal, lang)

				// 3. 目标相册下拉选择
				v.renderImgURLAlbumSection(c, pal, lang)

				// 4. 上传选项（压缩 + 内容去重）
				v.renderImgURLOptionsSection(c, pal, lang)

				// 5. 自动复制链接格式
				v.renderImgURLCopyFormatSection(c, pal, lang)

				// 底部按钮栏（取消 / 保存）
				ui.Row(c).
					Padding(12, 0, 0, 0).
					Gap(8).
					AlignItems(ui.Center).
					Justify(ui.End).
					BorderWidth(1, 0, 0, 0).
					BorderColor(pal.Border).
					Children(func() {
						if imgURLActionButton(c, pal, "imgurl-cancel", i18n.T(lang, i18n.Cancel), false, false) {
							v.state.CloseImgURLSettings()
						}
						if imgURLActionButton(c, pal, "imgurl-save", i18n.T(lang, i18n.ImgURLSave), true, false) {
							v.state.SaveImgURLConfig(v.imgURLModal.draft)
						}
					})
			})
	})
}

func (v *AppView) renderImgURLTokenSection(c *ui.Context, pal *theme.Palette, lang i18n.Lang) {
	ui.Column(c).Gap(6).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, i18n.T(lang, i18n.ImgURLTokenLabel)).
				FontSize(12).
				FontWeight(500).
				TextColor(pal.TextSecondary)

			ui.Link(c, i18n.T(lang, i18n.ImgURLGetToken), imgURLTokenURL).
				FontSize(11).
				Tooltip(imgURLTokenURL)
		})

		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			inputBox := ui.Row(c.Key("imgurl-token-box")).
				Grow(1).
				MinWidth(0).
				Height(32).
				Padding(0, 4, 0, 8).
				Gap(4).
				Radius(7).
				AlignItems(ui.Center).
				Background(pal.SurfaceBg).
				Border(1, pal.Border)

			inputBox.Children(func() {
				ti := ui.TextInputBase(c.Key("imgurl-token-input"), &v.imgURLModal.draft.Token).
					Placeholder(i18n.T(lang, i18n.ImgURLTokenPlaceholder)).
					PlaceholderColor(pal.TextMuted).
					TextColor(pal.TextPrimary).
					Padding(0, 2).
					FontSize(12).
					Grow(1).
					MinWidth(0).
					Label(i18n.T(lang, i18n.ImgURLTokenLabel))
				if !v.imgURLModal.showToken {
					ti.Password()
				}
				if ti.Focused() {
					inputBox.Border(1, pal.AccentBorder)
				}
				if ti.Submitted() && !v.state.ImgURLAlbumsBusy && strings.TrimSpace(v.imgURLModal.draft.Token) != "" {
					v.state.FetchImgURLAlbums(v.imgURLModal.draft.Token)
				}

				eyeIcon := icons.Eye
				eyeTip := i18n.T(lang, i18n.ImgURLShowToken)
				if v.imgURLModal.showToken {
					eyeIcon = icons.EyeOff
					eyeTip = i18n.T(lang, i18n.ImgURLHideToken)
				}
				eyeBtn := ui.ButtonBase(c.Key("imgurl-toggle-token")).
					Width(24).
					Height(24).
					Radius(5).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Shrink(0).
					Cursor(ui.CursorPointer).
					Label(eyeTip).
					Tooltip(eyeTip)
				if eyeBtn.Hovered() {
					eyeBtn.Background(pal.SurfaceHover)
				}
				eyeBtn.Children(func() {
					ui.Icon(c, icons.Get(eyeIcon)).FontSize(13).TextColor(pal.TextMuted)
				})
				if eyeBtn.Clicked() {
					v.imgURLModal.showToken = !v.imgURLModal.showToken
				}
			})

			fetchLabel := i18n.T(lang, i18n.ImgURLFetchAlbums)
			if v.state.ImgURLAlbumsBusy {
				fetchLabel = i18n.T(lang, i18n.ImgURLFetchingAlbums)
			}
			disabled := v.state.ImgURLAlbumsBusy || strings.TrimSpace(v.imgURLModal.draft.Token) == ""
			fetchBtn := ui.ButtonBase(c.Key("imgurl-fetch-albums")).
				Height(32).
				Padding(0, 10).
				Radius(7).
				AlignItems(ui.Center).
				Justify(ui.Center).
				Shrink(0).
				Background(pal.SurfaceBg).
				Border(1, pal.Border).
				Disabled(disabled).
				Label(fetchLabel)
			if !disabled {
				fetchBtn.Cursor(ui.CursorPointer)
				if fetchBtn.Hovered() {
					fetchBtn.Background(pal.SurfaceHover)
				}
			}
			fg := pal.TextPrimary
			if disabled {
				fg = pal.TextMuted
			}
			fetchBtn.Children(func() {
				ui.Text(c, fetchLabel).FontSize(12).TextColor(fg).SingleLine()
			})
			if !disabled && fetchBtn.Clicked() {
				v.state.FetchImgURLAlbums(v.imgURLModal.draft.Token)
			}
		})

		if v.state.ImgURLAlbumsErr != "" {
			ui.Text(c, v.state.ImgURLAlbumsErr).
				FontSize(11).
				TextColor(pal.Danger)
		} else if v.state.ImgURLAlbumsOK != "" {
			ui.Text(c, v.state.ImgURLAlbumsOK).
				FontSize(11).
				TextColor(pal.Accent)
		}
	})
}

func (v *AppView) renderImgURLAlbumSection(c *ui.Context, pal *theme.Palette, lang i18n.Lang) {
	ui.Column(c).Gap(6).AlignItems(ui.Stretch).Children(func() {
		ui.Text(c, i18n.T(lang, i18n.ImgURLAlbumLabel)).
			FontSize(12).
			FontWeight(500).
			TextColor(pal.TextSecondary)

		currentLabel := imgURLAlbumDisplayName(lang, v.imgURLModal.draft.AlbumID, v.imgURLModal.draft.AlbumName)

		btn := ui.ButtonBase(c.Key("imgurl-album-select")).
			Height(32).
			Padding(0, 10).
			Gap(8).
			Radius(7).
			AlignItems(ui.Center).
			Justify(ui.SpaceBetween).
			Background(pal.SurfaceBg).
			Border(1, pal.Border).
			Cursor(ui.CursorPointer).
			Label(currentLabel)
		if btn.Hovered() {
			btn.Background(pal.SurfaceHover)
		}
		btn.Children(func() {
			ui.Text(c, currentLabel).
				FontSize(12).
				TextColor(pal.TextPrimary).
				SingleLine().
				Grow(1).
				MinWidth(0)
			ui.Icon(c, icons.Get(icons.ChevronDown)).FontSize(13).TextColor(pal.TextMuted).Shrink(0)
		})
		btn.PopoverMenuButton(func(m *ui.Menu) {
			defLabel := i18n.T(lang, i18n.ImgURLDefaultAlbum)
			if m.Item(defLabel).Checked(v.imgURLModal.draft.AlbumID == 0).Chosen() {
				v.imgURLModal.draft.AlbumID = 0
				v.imgURLModal.draft.AlbumName = ""
			}
			for _, album := range v.imgURLModal.draft.Albums {
				a := album
				title := imgURLAlbumDisplayName(lang, a.ID, a.Name)
				if m.Item(title).Checked(v.imgURLModal.draft.AlbumID == a.ID).Chosen() {
					v.imgURLModal.draft.AlbumID = a.ID
					v.imgURLModal.draft.AlbumName = a.Name
				}
			}
		}, ui.PopoverMenuButtonOptions{
			At:   ui.AnchorBottomStart,
			Self: ui.AnchorTopStart,
			Panel: func(panel ui.Element) {
				panel.MinWidth(240).
					Background(pal.CanvasBg).
					Border(1, pal.Border).
					Radius(8)
			},
		})
	})
}

func (v *AppView) renderImgURLOptionsSection(c *ui.Context, pal *theme.Palette, lang i18n.Lang) {
	ui.Column(c).Gap(6).AlignItems(ui.Stretch).Children(func() {
		ui.Text(c, i18n.T(lang, i18n.ImgURLOptionsLabel)).
			FontSize(12).
			FontWeight(500).
			TextColor(pal.TextSecondary)

		ui.Column(c).
			Padding(10).
			Gap(10).
			Radius(8).
			Background(pal.SurfaceBg).
			Border(1, pal.Border).
			AlignItems(ui.Stretch).
			Children(func() {
				if v.renderImgURLOptionRow(c, pal, "imgurl-compress-switch",
					i18n.T(lang, i18n.ImgURLCompress),
					i18n.T(lang, i18n.ImgURLCompressDesc),
					v.imgURLModal.draft.Compress) {
					v.imgURLModal.draft.Compress = !v.imgURLModal.draft.Compress
				}

				ui.Box(c).Height(1).Background(pal.Border)

				if v.renderImgURLOptionRow(c, pal, "imgurl-dedup-switch",
					i18n.T(lang, i18n.ImgURLDedup),
					i18n.T(lang, i18n.ImgURLDedupDesc),
					v.imgURLModal.draft.Dedup) {
					v.imgURLModal.draft.Dedup = !v.imgURLModal.draft.Dedup
				}
			})
	})
}

func (v *AppView) renderImgURLOptionRow(c *ui.Context, pal *theme.Palette, key, title, desc string, on bool) bool {
	clicked := false
	ui.Column(c).Gap(4).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).
			MinHeight(22).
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
	return clicked
}

func (v *AppView) renderImgURLCopyFormatSection(c *ui.Context, pal *theme.Palette, lang i18n.Lang) {
	ui.Column(c).Gap(6).AlignItems(ui.Stretch).Children(func() {
		ui.Text(c, i18n.T(lang, i18n.ImgURLCopyFormatLabel)).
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
				v.renderImgURLFormatOption(c, pal, imgurl.CopyFormatURL, i18n.T(lang, i18n.ImgURLFormatURL))
				v.renderImgURLFormatOption(c, pal, imgurl.CopyFormatMarkdown, i18n.T(lang, i18n.ImgURLFormatMarkdown))
				v.renderImgURLFormatOption(c, pal, imgurl.CopyFormatHTML, i18n.T(lang, i18n.ImgURLFormatHTML))
				v.renderImgURLFormatOption(c, pal, imgurl.CopyFormatBBCode, i18n.T(lang, i18n.ImgURLFormatBBCode))
			})
	})
}

func (v *AppView) renderImgURLFormatOption(c *ui.Context, pal *theme.Palette, target imgurl.CopyFormat, label string) {
	active := imgurl.ParseCopyFormat(string(v.imgURLModal.draft.CopyFormat)) == target
	btn := ui.ButtonBase(c.Key("imgurl-fmt-" + string(target))).
		Grow(1).
		Height(28).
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
		v.imgURLModal.draft.CopyFormat = target
	}
}

func imgURLActionButton(c *ui.Context, pal *theme.Palette, key, label string, primary, disabled bool) bool {
	btn := ui.ButtonBase(c.Key(key)).
		Height(30).
		Padding(0, 14).
		Radius(7).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Disabled(disabled).
		Label(label)

	fg := pal.TextPrimary
	if primary {
		btn.Background(pal.Accent)
		fg = pal.AccentText
		if !disabled {
			btn.Cursor(ui.CursorPointer)
			if btn.Hovered() {
				btn.Opacity(0.9)
			}
		}
	} else {
		btn.Background(pal.SurfaceBg).Border(1, pal.Border)
		if !disabled {
			btn.Cursor(ui.CursorPointer)
			if btn.Hovered() {
				btn.Background(pal.SurfaceHover)
			}
		}
	}

	btn.Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
	})
	return !disabled && btn.Clicked()
}

func imgURLAlbumDisplayName(lang i18n.Lang, id int, name string) string {
	if id <= 0 {
		return i18n.T(lang, i18n.ImgURLDefaultAlbum)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Sprintf("#%d", id)
	}
	return fmt.Sprintf("%s (#%d)", name, id)
}
