package zfmui

import (
	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

// renderPropertiesModal 渲染「显示简介 / 属性」弹窗。
// 渲染帧只消费 PropertiesSession 中已格式化好的字符串：目录大小、创建时间与权限
// 均由后台 goroutine 收集后一次性回填，绝不在帧内执行 stat 或目录遍历。
func (v *AppView) renderPropertiesModal(c *ui.Context, pal *theme.Palette) {
	lang := v.state.Lang
	sess := &v.state.Properties

	ui.Modal(c, &sess.Open, func() {
		ui.Column(c).
			Width(420).
			Gap(14).
			AlignItems(ui.Stretch).
			Children(func() {
				// 标题栏
				ui.Row(c).
					Padding(0, 0, 12, 0).
					AlignItems(ui.Center).
					Justify(ui.SpaceBetween).
					BorderWidth(0, 0, 1, 0).
					BorderColor(pal.Border).
					Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, icons.Get(icons.InfoCircle)).
								FontSize(14).
								TextColor(pal.TextSecondary)
							ui.Text(c, i18n.T(lang, i18n.PropertiesTitle)).
								FontSize(14).
								Bold().
								TextColor(pal.TextPrimary).
								SingleLine()
						})

						if iconButton(c.Key("close-properties"), pal, icons.Close, i18n.T(lang, i18n.Close), 26, false) {
							sess.Open = false
						}
					})

				// 条目身份：语义图标 + 名称 + 类型
				ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.Get(entryIcon(sess.Kind))).
						FontSize(30).
						TextColor(entryColor(pal, sess.Kind)).
						Shrink(0)
					ui.Column(c).Gap(3).Grow(1).MinWidth(0).Children(func() {
						ui.Text(c, sess.Name).
							FontSize(15).
							FontWeight(600).
							TextColor(pal.TextPrimary).
							MaxLines(2)
						ui.Text(c, entryKindLabel(lang, sess.Kind)).
							FontSize(12).
							TextColor(pal.TextSecondary).
							SingleLine()
					})
				})

				// 元数据读取失败（已删除、权限受限等）时给出明确提示
				if sess.ErrMsg != "" {
					ui.Column(c).
						Gap(2).
						Padding(10).
						Radius(8).
						Background(pal.DangerSoft).
						Children(func() {
							ui.Text(c, i18n.T(lang, i18n.PropUnavailable)).
								FontSize(11).
								TextColor(pal.Danger)
							ui.Text(c, sess.ErrMsg).
								FontSize(10).
								TextColor(pal.TextMuted).
								SingleLine()
						})
				}

				// 基本信息键值卡
				sizeText := sess.SizeText
				if sizeText == "" {
					if sess.Loading {
						sizeText = i18n.T(lang, i18n.PropCalculating)
					} else {
						sizeText = "--"
					}
				}

				rows := make([]infoKV, 0, 8)
				rows = append(rows, infoKV{i18n.T(lang, i18n.ColSize), sizeText})
				if sess.IsDir {
					fileCountText := sess.FileCountText
					folderCountText := sess.FolderCountText
					if sess.Loading {
						fileCountText = i18n.T(lang, i18n.PropCalculating)
						folderCountText = fileCountText
					}
					rows = append(rows,
						infoKV{i18n.T(lang, i18n.PropFiles), fileCountText},
						infoKV{i18n.T(lang, i18n.PropFolders), folderCountText},
					)
				}
				rows = append(rows,
					infoKV{i18n.T(lang, i18n.ColModified), sess.ModifiedText},
					infoKV{i18n.T(lang, i18n.PropCreated), sess.CreatedText},
					infoKV{i18n.T(lang, i18n.PropPermissions), sess.PermText},
					infoKV{i18n.T(lang, i18n.PropLocation), sess.LocationText},
				)
				if sess.LinkTarget != "" {
					rows = append(rows, infoKV{i18n.T(lang, i18n.PropSymlink), sess.LinkTarget})
				}

				ui.Column(c).Gap(6).AlignItems(ui.Stretch).Children(func() {
					renderInfoSectionTitle(c, pal, i18n.T(lang, i18n.PropGeneral))
					renderInfoKVCard(c, pal, rows)
				})

				// 部分子目录无权限时说明统计不完整
				if sess.Partial {
					ui.Text(c, i18n.T(lang, i18n.PropPartial)).
						FontSize(10).
						TextColor(pal.TextMuted)
				}

				// 完整路径 + 一键复制
				if sess.Path != "" {
					ui.Column(c).Gap(6).AlignItems(ui.Stretch).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
							renderInfoSectionTitle(c, pal, i18n.T(lang, i18n.PropPath))

							copyLabel := i18n.T(lang, i18n.MenuCopyPath)
							copyBtn := ui.ButtonBase(c.Key("prop-copy-path")).
								Height(22).
								Padding(0, 6).
								Gap(4).
								Radius(5).
								AlignItems(ui.Center).
								Justify(ui.Center).
								Cursor(ui.CursorPointer).
								Label(copyLabel).
								Tooltip(copyLabel)
							fg := pal.TextMuted
							if copyBtn.Pressed() {
								copyBtn.Background(pal.SurfaceActive)
								fg = pal.TextPrimary
							} else if copyBtn.Hovered() {
								copyBtn.Background(pal.SurfaceHover)
								fg = pal.TextPrimary
							}
							copyBtn.Children(func() {
								ui.Icon(c, icons.Get(icons.Copy)).FontSize(12).TextColor(fg)
								ui.Text(c, copyLabel).FontSize(11).TextColor(fg).SingleLine()
							})
							if copyBtn.Clicked() {
								v.state.CopyPathText([]string{sess.Path})
								c.AddToast(ui.Toast{
									Title: i18n.T(lang, i18n.ToastPathCopied),
									Type:  "success",
								})
							}
						})

						ui.Box(c).
							FillWidth().
							Padding(8, 10).
							Radius(8).
							Background(pal.SurfaceBg).
							Border(1, pal.Border).
							Children(func() {
								ui.Text(c, sess.Path).
									FontSize(11).
									TextColor(pal.TextSecondary).
									FillWidth().
									MinWidth(0)
							})
					})
				}
			})
	})

	// 弹窗通过 Esc、遮罩或关闭按钮关闭后，立即取消后台遍历并释放会话数据
	if !sess.Open {
		v.state.CloseProperties()
	}
}
