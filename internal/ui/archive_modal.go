package zfmui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

const (
	archiveModalMinW        = 500
	archiveModalMaxW        = 680
	archiveModalMinH        = 360
	archiveModalMaxH        = 560
	archiveModalRowHeight   = 32
	archiveModalCheckColW   = 24
	archiveModalModColWidth = 132
	archiveModalSizeWidth   = 82
)

// archiveModalViewState 保存压缩包预览弹窗的 UI 瞬态与预格式化摘要缓存。
// 弹窗关闭时立即清空，避免保留列表控件状态。
type archiveModalViewState struct {
	listState ui.ListState
	focusInit bool

	lastVersion uint64
	cachedVer   uint64
	cachedLang  i18n.Lang
	cachedMeta  string
	cachedCount string
}

func (av *archiveModalViewState) reset() {
	av.listState = ui.ListState{}
	av.focusInit = false
	av.lastVersion = 0
	av.cachedVer = 0
	av.cachedMeta = ""
	av.cachedCount = ""
}

func (av *archiveModalViewState) refreshSummary(sess *core.ArchivePreviewSession, lang i18n.Lang) {
	if av.cachedVer == sess.Version && av.cachedLang == lang && av.cachedMeta != "" {
		return
	}
	av.cachedVer = sess.Version
	av.cachedLang = lang

	var parts [4]string
	n := 0
	if label := sess.Format.Label(); label != "" {
		parts[n] = label
		n++
	}
	if sess.SizeText != "" {
		parts[n] = sess.SizeText
		n++
	}
	if sess.Index != nil && !sess.Index.TooLarge {
		parts[n] = fmt.Sprintf(i18n.T(lang, i18n.ArchiveSummaryFilesDirs), sess.Index.TotalFiles, sess.Index.TotalDirs)
		n++
		if sess.Index.UnpackedSize > 0 {
			parts[n] = fmt.Sprintf(i18n.T(lang, i18n.ArchiveSummaryUnpacked), fsops.FormatSize(sess.Index.UnpackedSize))
			n++
		}
	}
	av.cachedMeta = strings.Join(parts[:n], "  ·  ")

	if sess.Index != nil && !sess.Index.TooLarge {
		av.cachedCount = fmt.Sprintf(i18n.T(lang, i18n.ArchiveSummaryItems), len(sess.CurrentNodes))
	} else {
		av.cachedCount = ""
	}
}

func (v *AppView) closeArchiveModal() {
	v.state.CloseArchivePreview()
	v.archiveView.reset()
}

// renderArchiveModal 渲染压缩包空格预览居中弹窗：
// 顶部标题与元信息 + 面包屑导航栏 + 虚拟化目录层级列表（或超限/加载/错误提示）+ 底部解压操作栏。
func (v *AppView) renderArchiveModal(c *ui.Context, pal *theme.Palette) {
	sess := &v.state.ArchivePreview
	av := &v.archiveView
	if !sess.Open {
		if av.focusInit || av.lastVersion != 0 {
			av.reset()
		}
		return
	}

	lang := v.state.Lang
	if av.lastVersion != sess.Version {
		av.lastVersion = sess.Version
		av.listState.RowHeight = archiveModalRowHeight
		av.listState.ScrollTo(0, ui.Start)
	}
	av.refreshSummary(sess, lang)

	winW, winH := c.Size()
	modalW := clampFloat32(winW*0.64, archiveModalMinW, archiveModalMaxW)
	modalH := clampFloat32(winH*0.72, archiveModalMinH, archiveModalMaxH)
	if winW > 24 && modalW > winW-24 {
		modalW = winW - 24
	}
	if winH > 24 && modalH > winH-24 {
		modalH = winH - 24
	}

	ui.Overlay(c, func() {
		back := ui.Box(c.Key("archive-modal-backdrop")).
			Absolute().
			Left(0).Top(0).Right(0).Bottom(0).
			Center().
			Background(ui.RGBA(0, 0, 0, 0.48)).
			Modal()

		// 弹窗级快捷键：空格 / Esc / Cmd+W 立即关闭；Backspace 返回包内上一级目录。
		if back.OverlayShortcut(ui.Cmd, ui.KeyW) ||
			back.OverlayShortcut(0, ui.KeyEscape) ||
			back.OverlayShortcut(0, ui.KeySpace) {
			v.closeArchiveModal()
			return
		}
		if back.OverlayShortcut(0, ui.KeyBackspace) {
			v.state.ArchiveGoUp()
		}

		var panel ui.Element
		back.Children(func() {
			panel = ui.Column(c.Key("archive-modal-panel")).
				TabStop(false).
				FocusRing(false).
				Width(modalW).
				Height(modalH).
				Radius(10).
				Background(pal.CanvasBg).
				Border(1, pal.BorderStrong).
				Shadow(0, 18, 44, 0, ui.RGBA(0, 0, 0, 0.36)).
				Clip().
				AlignItems(ui.Stretch).
				Children(func() {
					v.renderArchiveHeader(c, pal, lang, sess, av)
					if !sess.Loading && sess.ErrMsg == "" && sess.Index != nil && !sess.Index.TooLarge {
						v.renderArchiveBreadcrumbs(c, pal, lang, sess)
					}
					v.renderArchiveBody(c, pal, lang, sess, av)
					v.renderArchiveNotices(c, pal, lang, sess)
					v.renderArchiveFooter(c, pal, lang, sess, av)
				})
		})

		// 打开首帧将焦点交到弹窗面板，避免底层文件列表截走空格键翻页。
		if !av.focusInit {
			av.focusInit = true
			panel.Focus(ui.FocusOptions{PreventScroll: true})
		}
	})
}

func (v *AppView) renderArchiveHeader(c *ui.Context, pal *theme.Palette, lang i18n.Lang, sess *core.ArchivePreviewSession, av *archiveModalViewState) {
	ui.Row(c).
		Padding(12, 14, 10, 14).
		Gap(10).
		AlignItems(ui.Center).
		Justify(ui.SpaceBetween).
		BorderWidth(0, 0, 1, 0).
		BorderColor(pal.Border).
		Shrink(0).
		Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
				ui.Box(c).
					Width(30).
					Height(30).
					Radius(7).
					Background(pal.SurfaceBg).
					Border(1, pal.Border).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Shrink(0).
					Children(func() {
						ui.Icon(c, icons.Get(icons.Archive)).
							FontSize(16).
							TextColor(entryColor(pal, fsops.KindArchive))
					})

				ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, sess.ArchiveName).
						FontSize(13.5).
						FontWeight(600).
						TextColor(pal.TextPrimary).
						SingleLine().
						TruncateMiddle()
					if av.cachedMeta != "" {
						ui.Text(c, av.cachedMeta).
							FontSize(11).
							TextColor(pal.TextSecondary).
							FontFeatures("tnum").
							SingleLine()
					}
				})
			})

			if iconButton(c.Key("archive-modal-close"), pal, icons.Close, i18n.T(lang, i18n.Close), 26, false) {
				v.closeArchiveModal()
			}
		})
}

func (v *AppView) renderArchiveBreadcrumbs(c *ui.Context, pal *theme.Palette, lang i18n.Lang, sess *core.ArchivePreviewSession) {
	inSubdir := sess.CurrentDir != ""
	ui.Row(c).
		Height(34).
		Padding(0, 12).
		Gap(4).
		AlignItems(ui.Center).
		Background(pal.SurfaceBg).
		BorderWidth(0, 0, 1, 0).
		BorderColor(pal.Border).
		Shrink(0).
		Children(func() {
			// 返回上一级按钮：图标用 12px 并加 1px 顶部视觉补偿，抵消字体基线偏下带来的“图标偏高”错觉
			upBtn := ui.ButtonBase(c.Key("archive-go-up")).
				TabStop(false).
				Width(24).
				Height(24).
				Radius(5).
				AlignItems(ui.Center).
				Justify(ui.Center).
				Shrink(0).
				Label(i18n.T(lang, i18n.ArchiveGoUp)).
				Tooltip(i18n.T(lang, i18n.ArchiveGoUp))
			upColor := pal.TextMuted
			if inSubdir {
				upBtn.Cursor(ui.CursorPointer)
				upColor = pal.TextSecondary
				if upBtn.Hovered() {
					upBtn.Background(pal.SurfaceHover)
					upColor = pal.TextPrimary
				}
			} else {
				upBtn.Opacity(0.45)
			}
			upBtn.Children(func() {
				ui.Box(c).Padding(1, 0, 0, 0).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					ui.Icon(c, icons.Get(icons.ChevronLeft)).FontSize(12).TextColor(upColor)
				})
			})
			if inSubdir && upBtn.Clicked() {
				v.state.ArchiveGoUp()
			}

			// 参照主工具栏用细竖线区隔返回按钮与路径面包屑，避免尖括号紧贴小写文件名顶边
			verticalDivider(c, pal, 14)

			// 根目录段
			rootBtn := ui.ButtonBase(c.Key("archive-crumb-root")).
				TabStop(false).
				Height(24).
				Padding(0, 6).
				Radius(5).
				AlignItems(ui.Center).
				Justify(ui.Center).
				Shrink(0).
				Label(sess.ArchiveName)
			rootFg := pal.TextPrimary
			if inSubdir {
				rootFg = pal.TextSecondary
				rootBtn.Cursor(ui.CursorPointer)
				if rootBtn.Hovered() {
					rootBtn.Background(pal.SurfaceHover)
					rootFg = pal.TextPrimary
				}
			}
			rootBtn.Children(func() {
				t := ui.Text(c, sess.ArchiveName).
					FontSize(12).
					TextColor(rootFg).
					SingleLine().
					TruncateMiddle().
					MaxWidth(160)
				if !inSubdir {
					t.FontWeight(500)
				}
			})
			if inSubdir && rootBtn.Clicked() {
				v.state.ArchiveNavigateDir("")
			}

			// 子目录路径段
			acc := ""
			for i, seg := range sess.Breadcrumbs {
				if i == 0 {
					acc = seg
				} else {
					acc += "/" + seg
				}
				targetPath := acc
				isLast := i == len(sess.Breadcrumbs)-1

				ui.Box(c).Padding(1, 0, 0, 0).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
					ui.Icon(c, icons.Get(icons.ChevronRight)).
						FontSize(11).
						TextColor(pal.TextMuted)
				})

				segBtn := ui.ButtonBase(c.Key("archive-crumb-" + strconv.Itoa(i))).
					TabStop(false).
					Height(24).
					Padding(0, 6).
					Radius(5).
					AlignItems(ui.Center).
					Justify(ui.Center).
					MinWidth(0).
					Label(seg)
				segFg := pal.TextPrimary
				if !isLast {
					segFg = pal.TextSecondary
					segBtn.Cursor(ui.CursorPointer)
					if segBtn.Hovered() {
						segBtn.Background(pal.SurfaceHover)
						segFg = pal.TextPrimary
					}
				}
				segBtn.Children(func() {
					t := ui.Text(c, seg).
						FontSize(12).
						TextColor(segFg).
						SingleLine().
						TruncateMiddle().
						MaxWidth(140)
					if isLast {
						t.FontWeight(500)
					}
				})
				if !isLast && segBtn.Clicked() {
					v.state.ArchiveNavigateDir(targetPath)
				}
			}
		})
}

func (v *AppView) renderArchiveBody(c *ui.Context, pal *theme.Palette, lang i18n.Lang, sess *core.ArchivePreviewSession, av *archiveModalViewState) {
	body := ui.Column(c).
		Grow(1).
		MinHeight(0).
		FillWidth().
		AlignItems(ui.Stretch)

	body.Children(func() {
		switch {
		case sess.Loading:
			ui.Column(c).
				Grow(1).
				AlignItems(ui.Center).
				Justify(ui.Center).
				Gap(8).
				Children(func() {
					ui.Icon(c, icons.Get(icons.Archive)).FontSize(26).TextColor(pal.TextMuted)
					ui.Text(c, i18n.T(lang, i18n.ArchiveLoading)).
						FontSize(12.5).
						TextColor(pal.TextSecondary)
				})

		case sess.ErrMsg != "":
			ui.Column(c).
				Grow(1).
				Padding(24).
				AlignItems(ui.Center).
				Justify(ui.Center).
				Gap(8).
				Children(func() {
					ui.Box(c).
						Width(40).
						Height(40).
						Radius(10).
						Background(pal.DangerSoft).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Children(func() {
							ui.Icon(c, icons.Get(icons.Archive)).FontSize(20).TextColor(pal.Danger)
						})
					ui.Text(c, i18n.T(lang, i18n.ArchiveReadFailed)).
						FontSize(13.5).
						FontWeight(600).
						TextColor(pal.TextPrimary)
					ui.Text(c, sess.ErrMsg).
						FontSize(11.5).
						TextColor(pal.TextSecondary).
						MaxLines(3)
				})

		case sess.Index != nil && sess.Index.TooLarge:
			limitBytes := sess.Index.PreviewLimit
			if limitBytes <= 0 {
				limitBytes = sess.Format.StreamPreviewLimit()
			}
			if limitBytes <= 0 {
				limitBytes = fsops.ArchiveStreamPreviewMaxBytes
			}
			desc := fmt.Sprintf(
				i18n.T(lang, i18n.ArchiveTooLargeDesc),
				fsops.FormatSize(sess.Index.ArchiveSize),
				fsops.FormatSize(limitBytes),
			)
			ui.Column(c).
				Grow(1).
				Padding(28).
				AlignItems(ui.Center).
				Justify(ui.Center).
				Gap(10).
				Children(func() {
					ui.Box(c).
						Width(44).
						Height(44).
						Radius(11).
						Background(pal.SurfaceBg).
						Border(1, pal.Border).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Children(func() {
							ui.Icon(c, icons.Get(icons.Archive)).
								FontSize(22).
								TextColor(entryColor(pal, fsops.KindArchive))
						})
					ui.Text(c, i18n.T(lang, i18n.ArchiveTooLargeTitle)).
						FontSize(14).
						FontWeight(600).
						TextColor(pal.TextPrimary)
					ui.Text(c, desc).
						FontSize(12).
						TextColor(pal.TextSecondary).
						TextAlign(ui.Center).
						MaxWidth(420)
				})

		case len(sess.CurrentNodes) == 0:
			emptyMsg := i18n.T(lang, i18n.ArchiveEmpty)
			if sess.CurrentDir != "" {
				emptyMsg = i18n.T(lang, i18n.ArchiveDirEmpty)
			}
			ui.Column(c).
				Grow(1).
				AlignItems(ui.Center).
				Justify(ui.Center).
				Gap(8).
				Children(func() {
					ui.Icon(c, icons.Get(icons.Folder)).FontSize(24).TextColor(pal.TextMuted)
					ui.Text(c, emptyMsg).FontSize(12.5).TextColor(pal.TextSecondary)
				})

		default:
			v.renderArchiveList(c, pal, lang, sess, av)
		}
	})
}

func (v *AppView) renderArchiveList(c *ui.Context, pal *theme.Palette, lang i18n.Lang, sess *core.ArchivePreviewSession, av *archiveModalViewState) {
	canExtract := sess.CanExtract()
	allSelected := sess.AllCurrentSelected()

	// 轻量表头：全选框 / 名称 / 修改日期 / 大小
	ui.Row(c).
		Height(28).
		Padding(0, 14, 0, 10).
		Gap(8).
		AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).
		BorderColor(pal.Border).
		Shrink(0).
		Children(func() {
			if archiveCheckButton(c, pal, "archive-select-all", i18n.T(lang, i18n.ArchiveSelectAll), allSelected) {
				v.state.ArchiveToggleSelectAll()
			}
			ui.Text(c, i18n.T(lang, i18n.ColName)).
				FontSize(11).
				FontWeight(500).
				TextColor(pal.TextMuted).
				Grow(1).
				MinWidth(0).
				SingleLine()
			ui.Text(c, i18n.T(lang, i18n.ColModified)).
				FontSize(11).
				FontWeight(500).
				TextColor(pal.TextMuted).
				Width(archiveModalModColWidth).
				SingleLine().
				Shrink(0)
			ui.Text(c, i18n.T(lang, i18n.ColSize)).
				FontSize(11).
				FontWeight(500).
				TextColor(pal.TextMuted).
				Width(archiveModalSizeWidth).
				TextAlign(ui.End).
				SingleLine().
				Shrink(0)
		})

	nodes := sess.CurrentNodes
	var enterDir string
	var togglePath string
	var extractSinglePath string
	ui.Themed(c, pal.WorkspaceUI).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.List(c.Key("archive-entry-list"), &av.listState, len(nodes), func(i int) {
			node := nodes[i]
			checked := sess.IsSelected(node.Path)

			rowWrap := ui.Row(c.Key("archive-row-" + node.Path)).
				FillWidth().
				Height(archiveModalRowHeight).
				Padding(0, 14, 0, 10).
				Gap(8).
				AlignItems(ui.Center).
				ContextMenu(func(m *ui.Menu) {
					if m.Item(i18n.T(lang, i18n.ArchiveMenuExtractHere)).Disabled(!canExtract).Chosen() {
						extractSinglePath = node.Path
					}
				})

			if checked {
				rowWrap.Background(pal.AccentSoft)
			} else if rowWrap.Hovered() {
				rowWrap.Background(pal.SurfaceHover)
			}

			rowWrap.Children(func() {
				// 行首轻勾选框：点击仅切换勾选态，不触发目录钻取
				if archiveCheckButton(c, pal, "archive-chk-"+node.Path, "select "+node.Name, checked) {
					togglePath = node.Path
				}

				// 右侧主体：文件夹单击进入子目录；普通文件单击也可顺手切换勾选
				mainBtn := ui.ButtonBase(c.Key(node.Path)).
					TabStop(false).
					Grow(1).
					MinWidth(0).
					FillHeight().
					Gap(10).
					AlignItems(ui.Center).
					Cursor(ui.CursorPointer).
					Label(node.Name)

				mainBtn.Children(func() {
					// 图标 + 名称（文件夹末尾带进入箭头提示）
					ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
						ui.Icon(c, icons.Get(entryIcon(node.Kind))).
							FontSize(15).
							TextColor(entryColor(pal, node.Kind)).
							Shrink(0)
						ui.Text(c, node.Name).
							FontSize(12.5).
							TextColor(pal.TextPrimary).
							SingleLine().
							TruncateMiddle().
							Grow(1).
							MinWidth(0)
						if node.IsDir {
							ui.Icon(c, icons.Get(icons.ChevronRight)).
								FontSize(12).
								TextColor(pal.TextMuted).
								Shrink(0)
						}
					})

					// 修改日期
					ui.Text(c, node.ModTimeText).
						FontSize(11.5).
						TextColor(pal.TextSecondary).
						FontFeatures("tnum").
						Width(archiveModalModColWidth).
						SingleLine().
						Shrink(0)

					// 大小
					ui.Text(c, node.SizeText).
						FontSize(11.5).
						TextColor(pal.TextSecondary).
						FontFeatures("tnum").
						Width(archiveModalSizeWidth).
						TextAlign(ui.End).
						SingleLine().
						Shrink(0)
				})

				if mainBtn.Clicked() {
					if node.IsDir {
						enterDir = node.Path
					} else {
						togglePath = node.Path
					}
				}
			})
		}).Grow(1).MinHeight(0).FillWidth()
	})
	if extractSinglePath != "" {
		v.state.ExtractSingleArchiveEntry(extractSinglePath)
		return
	}
	if togglePath != "" {
		v.state.ArchiveToggleSelect(togglePath)
	}
	if enterDir != "" {
		v.state.ArchiveNavigateDir(enterDir)
	}
}

// archiveCheckButton 渲染压缩包列表专用的轻量勾选框（TabStop=false，避免抢走弹窗空格关闭快捷键）。
func archiveCheckButton(c *ui.Context, pal *theme.Palette, key, label string, checked bool) bool {
	btn := ui.ButtonBase(c.Key(key)).
		TabStop(false).
		Width(archiveModalCheckColW).
		Height(archiveModalCheckColW).
		Radius(5).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Cursor(ui.CursorPointer).
		Label(label)

	hovered := btn.Hovered()
	btn.Children(func() {
		box := ui.Box(c).
			Width(15).
			Height(15).
			Radius(4).
			AlignItems(ui.Center).
			Justify(ui.Center)
		if checked {
			box.Background(pal.Accent).Border(1, pal.Accent)
			box.Children(func() {
				ui.Text(c, "✓").
					FontSize(10.5).
					FontWeight(700).
					TextColor(pal.AccentText).
					SingleLine()
			})
		} else {
			border := pal.BorderStrong
			if hovered {
				border = pal.Accent
			}
			box.Background(pal.CanvasBg).Border(1, border)
		}
	})
	return btn.Clicked()
}

func (v *AppView) renderArchiveNotices(c *ui.Context, pal *theme.Palette, lang i18n.Lang, sess *core.ArchivePreviewSession) {
	if sess.Loading || sess.Index == nil {
		return
	}
	if sess.Index.Encrypted {
		ui.Row(c).
			Padding(7, 14).
			Gap(6).
			AlignItems(ui.Center).
			Background(pal.DangerSoft).
			BorderWidth(1, 0, 0, 0).
			BorderColor(pal.Border).
			Shrink(0).
			Children(func() {
				ui.Icon(c, icons.Get(icons.InfoCircle)).FontSize(13).TextColor(pal.Danger).Shrink(0)
				ui.Text(c, i18n.T(lang, i18n.ArchiveEncryptedNotice)).
					FontSize(11.5).
					TextColor(pal.Danger).
					SingleLine()
			})
	}
	if sess.Index.Truncated {
		msg := fmt.Sprintf(i18n.T(lang, i18n.ArchiveTruncatedNotice), fsops.ArchiveMaxPreviewEntries)
		ui.Row(c).
			Padding(6, 14).
			Gap(6).
			AlignItems(ui.Center).
			Background(pal.SurfaceBg).
			BorderWidth(1, 0, 0, 0).
			BorderColor(pal.Border).
			Shrink(0).
			Children(func() {
				ui.Icon(c, icons.Get(icons.InfoCircle)).FontSize(12).TextColor(pal.TextMuted).Shrink(0)
				ui.Text(c, msg).
					FontSize(11).
					TextColor(pal.TextSecondary).
					SingleLine()
			})
	}
}

func (v *AppView) renderArchiveFooter(c *ui.Context, pal *theme.Palette, lang i18n.Lang, sess *core.ArchivePreviewSession, av *archiveModalViewState) {
	canExtract := sess.CanExtract()
	selCount := sess.SelectedCount()

	hereLabel := i18n.T(lang, i18n.ArchiveExtractHere)
	folderLabel := i18n.T(lang, i18n.ArchiveExtractToFolder)
	if selCount > 0 {
		hereLabel = fmt.Sprintf(i18n.T(lang, i18n.ArchiveExtractSelectedHere), selCount)
		folderLabel = fmt.Sprintf(i18n.T(lang, i18n.ArchiveExtractSelectedFolder), selCount)
	}

	ui.Row(c).
		Padding(10, 14).
		Gap(8).
		AlignItems(ui.Center).
		Justify(ui.SpaceBetween).
		BorderWidth(1, 0, 0, 0).
		BorderColor(pal.Border).
		Shrink(0).
		Children(func() {
			// 左侧提示：废纸篓限制 > 已勾选计数+清空 > 当前目录项数
			ui.Row(c).Gap(6).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
				switch {
				case sess.InTrash:
					ui.Text(c, i18n.T(lang, i18n.ArchiveTrashNotice)).
						FontSize(11.5).
						TextColor(pal.TextMuted).
						SingleLine()
				case selCount > 0:
					ui.Text(c, fmt.Sprintf(i18n.T(lang, i18n.ArchiveSelectedCount), selCount)).
						FontSize(11.5).
						FontWeight(500).
						TextColor(pal.Accent).
						FontFeatures("tnum").
						SingleLine().
						Shrink(0)
					clearBtn := ui.ButtonBase(c.Key("archive-clear-selection")).
						TabStop(false).
						Height(22).
						Padding(0, 6).
						Radius(5).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Cursor(ui.CursorPointer).
						Shrink(0).
						Label(i18n.T(lang, i18n.ArchiveClearSelection))
					clearFg := pal.TextSecondary
					if clearBtn.Hovered() {
						clearBtn.Background(pal.SurfaceHover)
						clearFg = pal.TextPrimary
					}
					clearBtn.Children(func() {
						ui.Text(c, i18n.T(lang, i18n.ArchiveClearSelection)).
							FontSize(11).
							TextColor(clearFg).
							SingleLine()
					})
					if clearBtn.Clicked() {
						v.state.ArchiveClearSelection()
					}
				default:
					ui.Text(c, av.cachedCount).
						FontSize(11.5).
						TextColor(pal.TextMuted).
						FontFeatures("tnum").
						SingleLine()
				}
			})

			// 右侧操作按钮：未勾选时整包解压，有勾选项时自动切换为提取选中项
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				if archiveActionButton(c, pal, "archive-extract-here", hereLabel, false, canExtract) {
					v.state.ExtractSelectedArchive(false)
				}
				if archiveActionButton(c, pal, "archive-extract-folder", folderLabel, true, canExtract) {
					v.state.ExtractSelectedArchive(true)
				}
			})
		})
}

func archiveActionButton(c *ui.Context, pal *theme.Palette, key, label string, primary, enabled bool) bool {
	btn := ui.ButtonBase(c.Key(key)).
		TabStop(false).
		Height(30).
		Padding(0, 13).
		Radius(7).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Label(label)

	fg := pal.TextPrimary
	if primary {
		fg = pal.AccentText
		btn.Background(pal.Accent)
	} else {
		btn.Background(pal.SurfaceBg).Border(1, pal.BorderStrong)
	}

	if enabled {
		btn.Cursor(ui.CursorPointer)
		if btn.Hovered() {
			if primary {
				btn.Opacity(0.92)
			} else {
				btn.Background(pal.SurfaceHover)
			}
		}
	} else {
		btn.Opacity(0.45)
	}

	btn.Children(func() {
		t := ui.Text(c, label).
			FontSize(12).
			TextColor(fg).
			SingleLine()
		if primary {
			t.FontWeight(500)
		}
	})
	return enabled && btn.Clicked()
}
