package zfmui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
	"zfm/internal/theme"
)

const (
	viewerHeaderHeight  float32 = 44
	viewerSidebarWidth  float32 = 128
	viewerInfoWidth     float32 = 268
	viewerStagePadding  float32 = 24
	viewerThumbBoxW     float32 = 96
	viewerThumbBoxH     float32 = 60
	viewerThumbRowH     float32 = 92
	viewerMinModalW     float32 = 560
	viewerMaxModalW     float32 = 1240
	viewerMinModalH     float32 = 400
	viewerMaxModalH     float32 = 860
	viewerMinStageSide  float32 = 120
	viewerMaxStageImage float32 = 2048
)

var (
	viewerStageBgLight = ui.RGBA(241, 243, 246, 1)
	viewerStageBgDark  = ui.RGBA(14, 17, 23, 1)
)

// imageViewerViewState 保存内置图片查看器在 UI 层的瞬态渲染状态与当前单张位图句柄。
// 切换图片时立即替换旧位图；关闭弹窗时调用 reset() 立即清空所有位图与控件状态以释放内存。
type imageViewerViewState struct {
	bmp          *ui.Bitmap
	imageVersion uint64
	lastIndex    int
	listState    ui.ListState
	infoScroll   ui.ScrollState

	// 预格式化计数文本缓存，避免每帧 fmt.Sprintf 分配。
	cachedIndex   int
	cachedTotal   int
	cachedCounter string
}

func (iv *imageViewerViewState) reset() {
	iv.bmp = nil
	iv.imageVersion = 0
	iv.lastIndex = -1
	iv.listState = ui.ListState{}
	iv.infoScroll = ui.ScrollState{}
	iv.cachedIndex = -1
	iv.cachedTotal = -1
	iv.cachedCounter = ""
}

func (iv *imageViewerViewState) counterText(index, total int) string {
	if total <= 0 {
		return ""
	}
	if iv.cachedIndex == index && iv.cachedTotal == total && iv.cachedCounter != "" {
		return iv.cachedCounter
	}
	iv.cachedIndex = index
	iv.cachedTotal = total
	iv.cachedCounter = fmt.Sprintf("%d / %d", index+1, total)
	return iv.cachedCounter
}

// closeImageViewer 同步关闭 core 会话并立即释放 UI 层主图位图与列表状态，确保零大对象残留。
func (v *AppView) closeImageViewer() {
	v.state.CloseImageViewer()
	v.imageViewerView.reset()
}

// renderImageViewerModal 渲染内置图片查看器居中大弹窗：
// 顶部工具栏（缩略图切换、文件名/序号、上下切换、打开方式、Info、关闭）+
// 左侧虚拟化按需缩略图栏 + 中央限幅主图画布 + 右侧轻量 EXIF/元数据抽屉。
func (v *AppView) renderImageViewerModal(c *ui.Context, pal *theme.Palette) {
	sess := &v.state.ImageViewer
	iv := &v.imageViewerView
	if !sess.Open {
		if iv.bmp != nil || iv.imageVersion != 0 || iv.lastIndex != -1 {
			iv.reset()
		}
		return
	}

	// 1. 消费后台解码完成的主图（或超限/错误态）：立即释放前一张位图引用，仅常驻当前一张
	if sess.ImageVersion != iv.imageVersion {
		ver, img := v.state.ConsumeImageViewerLoaded()
		iv.bmp = nil
		if img != nil {
			iv.bmp = ui.NewBitmap(img)
		}
		iv.imageVersion = ver
	}

	// 2. 当前索引变化时，自动将左侧缩略图条滚动到当前选中项
	if iv.lastIndex != sess.Index {
		iv.lastIndex = sess.Index
		if sess.Index >= 0 && sess.Index < len(sess.Items) {
			iv.listState.ScrollIntoView(sess.Index)
		}
	}

	// 3. 动态限制弹窗最大宽高，避免超大窗口或超大图导致布局与渲染爆炸
	winW, winH := c.Size()
	modalW := clampFloat32(winW*0.90, viewerMinModalW, viewerMaxModalW)
	modalH := clampFloat32(winH*0.88, viewerMinModalH, viewerMaxModalH)
	if winW > 24 && modalW > winW-24 {
		modalW = winW - 24
	}
	if winH > 24 && modalH > winH-24 {
		modalH = winH - 24
	}

	showSidebar := sess.ShowSidebar && len(sess.Items) > 1
	var sidebarW, infoW float32
	if showSidebar {
		sidebarW = viewerSidebarWidth
	}
	if sess.ShowInfo {
		infoW = viewerInfoWidth
	}
	stageMaxW := clampFloat32(modalW-sidebarW-infoW-viewerStagePadding*2, viewerMinStageSide, viewerMaxStageImage)
	stageMaxH := clampFloat32(modalH-viewerHeaderHeight-viewerStagePadding*2, viewerMinStageSide, viewerMaxStageImage)

	ui.Overlay(c, func() {
		back := ui.Box(c.Key("image-viewer-backdrop")).
			Absolute().
			Left(0).Top(0).Right(0).Bottom(0).
			Center().
			Background(ui.RGBA(0, 0, 0, 0.56)).
			Modal()

		// 弹窗级快捷键：Esc / Cmd+W 关闭，左右方向键切换，I 切换信息面板
		if back.OverlayShortcut(0, ui.KeyEscape) || back.OverlayShortcut(ui.Cmd, ui.KeyW) {
			v.closeImageViewer()
			return
		}
		if back.OverlayShortcut(0, ui.KeyLeft) {
			v.state.ImageViewerPrev()
		}
		if back.OverlayShortcut(0, ui.KeyRight) {
			v.state.ImageViewerNext()
		}
		if back.OverlayShortcut(0, ui.KeyHome) && len(sess.Items) > 0 {
			v.state.ImageViewerSelect(0)
		}
		if back.OverlayShortcut(0, ui.KeyEnd) && len(sess.Items) > 0 {
			v.state.ImageViewerSelect(len(sess.Items) - 1)
		}
		if back.OverlayShortcut(0, ui.KeyI) {
			v.state.ToggleImageViewerInfo()
		}

		back.Children(func() {
			ui.Column(c.Key("image-viewer-panel")).
				Width(modalW).
				Height(modalH).
				Radius(10).
				Background(pal.CanvasBg).
				Border(1, pal.BorderStrong).
				Shadow(0, 18, 44, 0, ui.RGBA(0, 0, 0, 0.42)).
				Clip().
				AlignItems(ui.Stretch).
				Children(func() {
					v.renderImageViewerHeader(c, pal, sess, iv, showSidebar)

					ui.Row(c).
						Grow(1).
						MinHeight(0).
						AlignItems(ui.Stretch).
						Children(func() {
							if showSidebar {
								v.renderImageViewerSidebar(c, pal, sess, iv)
							}
							v.renderImageViewerStage(c, pal, sess, iv, stageMaxW, stageMaxH)
							if sess.ShowInfo {
								v.renderImageViewerInfoPanel(c, pal, sess, iv)
							}
						})
				})
		})
	})
}

// renderImageViewerHeader 渲染顶部工具栏：缩略图切换、文件名/计数、上下张、打开方式、Info、关闭。
func (v *AppView) renderImageViewerHeader(c *ui.Context, pal *theme.Palette, sess *core.ImageViewerSession, iv *imageViewerViewState, showSidebar bool) {
	lang := v.state.Lang
	title := sess.Meta.Name
	if title == "" {
		title = sess.Current.Name
	}

	ui.Row(c).
		Height(viewerHeaderHeight).
		Padding(0, 12, 0, 12).
		Gap(10).
		AlignItems(ui.Center).
		Justify(ui.SpaceBetween).
		Background(pal.ShellBg).
		BorderWidth(0, 0, 1, 0).
		BorderColor(pal.Border).
		Shrink(0).
		Children(func() {
			// 左侧：缩略图栏开关 + 图片图标 + 文件名 + 序号/原始尺寸轻量胶囊
			ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Clip().Children(func() {
				if len(sess.Items) > 1 {
					if viewerToggleIconButton(c.Key("img-toggle-sidebar"), pal, icons.LayoutSidebar, i18n.T(lang, i18n.ImgViewerToggleThumbs), showSidebar) {
						v.state.ToggleImageViewerSidebar()
					}
				}

				ui.Icon(c, icons.Get(icons.Image)).FontSize(14).TextColor(pal.Accent).Shrink(0)

				ui.Text(c, title).
					FontSize(13).
					FontWeight(500).
					TextColor(pal.TextPrimary).
					SingleLine().
					TruncateMiddle().
					MinWidth(0)

				if len(sess.Items) > 1 {
					ui.Box(c).
						Padding(2, 7).
						Radius(10).
						Background(pal.SurfaceBg).
						Border(1, pal.Border).
						Shrink(0).
						Children(func() {
							ui.Text(c, iv.counterText(sess.Index, len(sess.Items))).
								FontSize(11).
								TextColor(pal.TextSecondary).
								SingleLine()
						})
				}

				if sess.Meta.Width > 0 && sess.Meta.Height > 0 && sess.Meta.DimensionsText != "" {
					ui.Text(c, sess.Meta.DimensionsText).
						FontSize(11).
						TextColor(pal.TextMuted).
						SingleLine().
						Shrink(0)
				}
			})

			// 右侧：上一张/下一张 + 打开方式下拉菜单 + Info 开关 + 关闭按钮
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
				if len(sess.Items) > 1 {
					if iconButton(c.Key("img-prev-btn"), pal, icons.ChevronLeft, i18n.T(lang, i18n.ImgViewerPrev), 28, !sess.CanPrev()) {
						v.state.ImageViewerPrev()
					}
					if iconButton(c.Key("img-next-btn"), pal, icons.ChevronRight, i18n.T(lang, i18n.ImgViewerNext), 28, !sess.CanNext()) {
						v.state.ImageViewerNext()
					}
					verticalDivider(c, pal, 16)
				}

				// 「打开方式」下拉按钮：支持系统默认图片查看器 + 本机推荐应用 + 选择其他应用
				openWithLabel := i18n.T(lang, i18n.MenuOpenWith)
				openBtn := ui.ButtonBase(c.Key("img-open-with-btn")).
					Height(28).
					Padding(0, 8).
					Gap(5).
					Radius(6).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Shrink(0).
					Cursor(ui.CursorPointer).
					Background(pal.SurfaceBg).
					Border(1, pal.Border).
					Label(openWithLabel).
					Tooltip(openWithLabel)
				if openBtn.Pressed() {
					openBtn.Background(pal.SurfaceActive)
				} else if openBtn.Hovered() {
					openBtn.Background(pal.SurfaceHover)
				}
				openBtn.Children(func() {
					ui.Icon(c, icons.Get(icons.ExternalLink)).FontSize(13).TextColor(pal.TextSecondary).Shrink(0)
					ui.Text(c, openWithLabel).FontSize(12).TextColor(pal.TextPrimary).SingleLine()
					ui.Icon(c, icons.Get(icons.ChevronDown)).FontSize(10).TextColor(pal.TextMuted).Shrink(0)
				})
				openBtn.PopoverMenuButton(func(m *ui.Menu) {
					v.buildImageViewerOpenWithMenu(m, sess.Current)
				}, ui.PopoverMenuButtonOptions{
					At:   ui.AnchorBottomEnd,
					Self: ui.AnchorTopEnd,
				})

				if viewerToggleIconButton(c.Key("img-info-btn"), pal, icons.InfoCircle, i18n.T(lang, i18n.ImgViewerInfo), sess.ShowInfo) {
					v.state.ToggleImageViewerInfo()
				}

				if iconButton(c.Key("img-close-btn"), pal, icons.Close, i18n.T(lang, i18n.Close), 28, false) {
					v.closeImageViewer()
				}
			})
		})
}

// buildImageViewerOpenWithMenu 构建图片查看器的「打开方式」菜单：顶部为系统默认程序，下方复用跨平台打开方式列表。
func (v *AppView) buildImageViewerOpenWithMenu(m *ui.Menu, entry fsops.Entry) {
	lang := v.state.Lang
	if m.Item(i18n.T(lang, i18n.ImgViewerOpenDefault)).Chosen() {
		v.state.OpenImageViewerDefault()
	}
	if entry.Path == "" {
		return
	}
	m.Separator()
	if platform.SupportsSystemOpenWithDialog() {
		if m.Item(i18n.T(lang, i18n.MenuOpenWithOther)).Chosen() {
			v.state.OpenWithSystemDialog(entry.Path)
		}
		return
	}
	v.buildOpenWithMenu(m, entry)
}

// renderImageViewerSidebar 使用 MyGo 原生虚拟化 ui.List 渲染左侧按需缩略图条：
// 仅对当前滚动视口内可见条目调用 v.thumbs.Get，确保上千张图片目录依旧流畅低内存。
func (v *AppView) renderImageViewerSidebar(c *ui.Context, pal *theme.Palette, sess *core.ImageViewerSession, iv *imageViewerViewState) {
	items := sess.Items
	iv.listState.Key = func(row int) any { return items[row].Path }

	ui.Column(c.Key("img-viewer-sidebar")).
		Width(viewerSidebarWidth).
		Background(pal.SidebarBg).
		BorderWidth(0, 1, 0, 0).
		BorderColor(pal.Border).
		Shrink(0).
		AlignItems(ui.Stretch).
		Children(func() {
			ui.List(c.Key("img-viewer-thumb-list"), &iv.listState, len(items), func(i int) {
				item := items[i]
				active := i == sess.Index

				rowBtn := ui.ButtonBase(c.Key(item.Path)).
					FillWidth().
					Height(viewerThumbRowH).
					Padding(5, 8).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Cursor(ui.CursorPointer).
					Label(item.Name)

				if active {
					rowBtn.Background(pal.AccentSoft)
				} else if rowBtn.Hovered() {
					rowBtn.Background(pal.SurfaceHover)
				}

				rowBtn.Children(func() {
					ui.Column(c).
						FillWidth().
						Gap(4).
						AlignItems(ui.Center).
						Children(func() {
							// 固定 96×60 圆角缩略图画框，避免未加载与已加载间发生高度跳动
							borderColor := pal.Border
							var borderW float32 = 1
							if active {
								borderColor = pal.Accent
								borderW = 2
							}
							ui.Box(c).
								Width(viewerThumbBoxW).
								Height(viewerThumbBoxH).
								Radius(6).
								Background(pal.SurfaceBg).
								Border(borderW, borderColor).
								Clip().
								Center().
								Shrink(0).
								Children(func() {
									if thumb := v.thumbs.Get(item); thumb != nil {
										w, h := fitWithin(thumb, viewerThumbBoxW-4, viewerThumbBoxH-4)
										ui.Image(c, thumb).Size(w, h).Fit(ui.Contain)
									} else {
										ui.Icon(c, icons.Get(icons.Image)).
											FontSize(20).
											TextColor(pal.TextMuted)
									}
								})

							nameColor := pal.TextMuted
							if active {
								nameColor = pal.TextPrimary
							}
							txt := ui.Text(c, item.Name).
								FillWidth().
								MinWidth(0).
								FontSize(10).
								TextColor(nameColor).
								TextAlign(ui.Center).
								SingleLine().
								TruncateMiddle()
							if active {
								txt.FontWeight(500)
							}
						})
				})

				if rowBtn.Clicked() {
					v.state.ImageViewerSelect(i)
				}
			}).Grow(1).MinHeight(0).Padding(6, 0)
		})
}

// renderImageViewerStage 渲染中央主图画布：严格按 stageMaxW×stageMaxH 限幅并支持加载态与超限提示态。
func (v *AppView) renderImageViewerStage(c *ui.Context, pal *theme.Palette, sess *core.ImageViewerSession, iv *imageViewerViewState, stageMaxW, stageMaxH float32) {
	lang := v.state.Lang
	stageBg := viewerStageBgLight
	if pal.Dark {
		stageBg = viewerStageBgDark
	}

	ui.Box(c.Key("img-viewer-stage")).
		Grow(1).
		MinWidth(0).
		MinHeight(0).
		Background(stageBg).
		Center().
		Clip().
		Children(func() {
			switch {
			case sess.Loading:
				ui.Column(c).Center().Gap(10).Children(func() {
					ui.Icon(c, icons.Get(icons.Image)).FontSize(28).TextColor(pal.TextMuted)
					ui.Text(c, i18n.T(lang, i18n.ImgViewerLoading)).
						FontSize(13).
						TextColor(pal.TextSecondary)
				})

			case sess.BlockReason != core.ImageBlockNone:
				v.renderImageViewerNotice(c, pal, sess)

			case iv.bmp != nil:
				dw, dh := fitViewerBitmap(iv.bmp, stageMaxW, stageMaxH)
				ui.Image(c.Key("img-viewer-main-bitmap"), iv.bmp).
					Size(dw, dh).
					Fit(ui.Contain)

			default:
				v.renderImageViewerNotice(c, pal, sess)
			}

			// 多图时在画布左右边缘提供轻量悬浮切换按钮
			if len(sess.Items) > 1 {
				if sess.CanPrev() {
					v.renderStageNavButton(c, pal, true, i18n.T(lang, i18n.ImgViewerPrev))
				}
				if sess.CanNext() {
					v.renderStageNavButton(c, pal, false, i18n.T(lang, i18n.ImgViewerNext))
				}
			}
		})
}

func (v *AppView) renderStageNavButton(c *ui.Context, pal *theme.Palette, isPrev bool, label string) {
	key := "img-stage-next"
	icon := icons.ChevronRight
	if isPrev {
		key = "img-stage-prev"
		icon = icons.ChevronLeft
	}

	btn := ui.ButtonBase(c.Key(key)).
		Absolute().
		Width(34).
		Height(34).
		Radius(17).
		Center().
		Cursor(ui.CursorPointer).
		Background(pal.ShellBg.Alpha(0.84)).
		Border(1, pal.BorderStrong).
		Label(label).
		Tooltip(label)
	if isPrev {
		btn.Left(14)
	} else {
		btn.Right(14)
	}
	if btn.Pressed() {
		btn.Background(pal.SurfaceActive)
	} else if btn.Hovered() {
		btn.Background(pal.SurfaceHover)
	}
	btn.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(16).TextColor(pal.TextPrimary)
	})
	if btn.Clicked() {
		if isPrev {
			v.state.ImageViewerPrev()
		} else {
			v.state.ImageViewerNext()
		}
	}
}

// renderImageViewerNotice 渲染超限（>15MB / 大像素）、不支持格式或解码失败的友好提示卡片及外部打开按钮。
func (v *AppView) renderImageViewerNotice(c *ui.Context, pal *theme.Palette, sess *core.ImageViewerSession) {
	lang := v.state.Lang
	var title, desc string
	switch sess.BlockReason {
	case core.ImageBlockTooLarge:
		title = i18n.T(lang, i18n.ImgViewerTooLargeTitle)
		desc = i18n.T(lang, i18n.ImgViewerTooLargeDesc)
	case core.ImageBlockTooManyPixels:
		title = i18n.T(lang, i18n.ImgViewerTooManyPixelsTitle)
		desc = i18n.T(lang, i18n.ImgViewerTooManyPixelsDesc)
	case core.ImageBlockUnsupported:
		title = i18n.T(lang, i18n.ImgViewerUnsupportedTitle)
	default:
		title = i18n.T(lang, i18n.ImgViewerLoadFailedTitle)
		desc = sess.ErrMsg
	}

	ui.Column(c).
		Width(360).
		Padding(24, 24).
		Gap(12).
		Radius(10).
		Background(pal.ShellBg).
		Border(1, pal.Border).
		AlignItems(ui.Center).
		Children(func() {
			ui.Box(c).
				Width(48).
				Height(48).
				Radius(12).
				Background(pal.SurfaceBg).
				Center().
				Children(func() {
					ui.Icon(c, icons.Get(icons.Image)).FontSize(24).TextColor(pal.TextSecondary)
				})

			ui.Text(c, title).
				FontSize(14).
				FontWeight(600).
				TextColor(pal.TextPrimary).
				TextAlign(ui.Center)

			// 展示已从文件头无损读取到的体积与分辨率参考信息
			if sess.Meta.FileSizeText != "" || sess.Meta.DimensionsText != "" {
				summary := sess.Meta.FileSizeText
				if sess.Meta.DimensionsText != "" {
					if summary != "" {
						summary += "  ·  " + sess.Meta.DimensionsText
					} else {
						summary = sess.Meta.DimensionsText
					}
				}
				ui.Text(c, summary).
					FontSize(12).
					TextColor(pal.Accent).
					TextAlign(ui.Center).
					SingleLine()
			}

			if desc != "" {
				ui.Text(c, desc).
					FontSize(12).
					TextColor(pal.TextSecondary).
					TextAlign(ui.Center)
			}

			ui.Row(c).Gap(8).Padding(4, 0, 0, 0).AlignItems(ui.Center).Children(func() {
				openDefaultBtn := ui.ButtonBase(c.Key("img-notice-open-default")).
					Height(30).
					Padding(0, 12).
					Gap(6).
					Radius(6).
					Center().
					Cursor(ui.CursorPointer).
					Background(pal.Accent).
					Label(i18n.T(lang, i18n.ImgViewerOpenDefault))
				if openDefaultBtn.Hovered() {
					openDefaultBtn.Background(pal.AccentHover)
				}
				openDefaultBtn.Children(func() {
					ui.Icon(c, icons.Get(icons.ExternalLink)).FontSize(13).TextColor(pal.AccentText)
					ui.Text(c, i18n.T(lang, i18n.ImgViewerOpenDefault)).
						FontSize(12).
						FontWeight(500).
						TextColor(pal.AccentText).
						SingleLine()
				})
				if openDefaultBtn.Clicked() {
					v.state.OpenImageViewerDefault()
				}

				otherLabel := i18n.T(lang, i18n.MenuOpenWithOther)
				otherBtn := ui.ButtonBase(c.Key("img-notice-open-other")).
					Height(30).
					Padding(0, 10).
					Radius(6).
					Center().
					Cursor(ui.CursorPointer).
					Background(pal.SurfaceBg).
					Border(1, pal.Border).
					Label(otherLabel)
				if otherBtn.Hovered() {
					otherBtn.Background(pal.SurfaceHover)
				}
				otherBtn.Children(func() {
					ui.Text(c, otherLabel).FontSize(12).TextColor(pal.TextPrimary).SingleLine()
				})
				if otherBtn.Clicked() {
					if platform.SupportsSystemOpenWithDialog() {
						v.state.OpenWithSystemDialog(sess.Current.Path)
					} else {
						v.state.OpenWithOther(sess.Current.Path)
					}
				}
			})
		})
}

// renderImageViewerInfoPanel 渲染右侧轻量图片详细信息抽屉（基础属性 + MIME/分辨率 + EXIF）。
func (v *AppView) renderImageViewerInfoPanel(c *ui.Context, pal *theme.Palette, sess *core.ImageViewerSession, iv *imageViewerViewState) {
	lang := v.state.Lang
	meta := sess.Meta
	exif := meta.Exif

	ui.Column(c.Key("img-viewer-info-panel")).
		Width(viewerInfoWidth).
		Background(pal.ShellBg).
		BorderWidth(0, 0, 0, 1).
		BorderColor(pal.Border).
		Shrink(0).
		AlignItems(ui.Stretch).
		Children(func() {
			ui.Scroll(c.Key("img-viewer-info-scroll")).
				Grow(1).
				MinHeight(0).
				TrackScroll(&iv.infoScroll).
				Children(func() {
					ui.Column(c).
						FillWidth().
						Padding(14, 14).
						Gap(14).
						AlignItems(ui.Stretch).
						Children(func() {
							// 1. 基本信息分组
							renderInfoSectionTitle(c, pal, i18n.T(lang, i18n.ImgViewerInfoBasic))
							ui.Column(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
								renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldName), meta.Name)
								renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldFormat), meta.Format)
								renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldMIME), meta.MIMEType)
								renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldDimensions), meta.DimensionsText)
								renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldAspect), meta.AspectRatioText)
								renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldColor), meta.ColorModel)
								renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldSize), meta.FileSizeText)
								renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldModified), meta.ModTimeText)
								renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldPath), meta.Path)
							})

							// 分割线
							ui.Box(c).FillWidth().Height(1).Background(pal.Border)

							// 2. EXIF 拍摄信息分组
							renderInfoSectionTitle(c, pal, i18n.T(lang, i18n.ImgViewerInfoExif))
							if !exif.HasDetails() {
								ui.Text(c, i18n.T(lang, i18n.ImgViewerInfoNoExif)).
									FontSize(11).
									TextColor(pal.TextMuted)
							} else {
								camera := formatCameraName(exif.Make, exif.Model)
								orientText := formatOrientationLabel(lang, exif.Orientation)
								ui.Column(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
									renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldTakenAt), exif.DateTimeOriginal)
									renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldCamera), camera)
									renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldLens), exif.LensModel)
									renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldFocal), exif.FocalLength)
									renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldAperture), exif.FNumber)
									renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldShutter), exif.ExposureTime)
									renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldISO), exif.ISO)
									renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldOrientation), orientText)
									renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldSoftware), exif.Software)
									renderInfoRow(c, pal, i18n.T(lang, i18n.ImgViewerFieldGPS), exif.GPSCoords)
								})
							}
						})
				})
		})
}

func renderInfoSectionTitle(c *ui.Context, pal *theme.Palette, title string) {
	ui.Text(c, title).
		FontSize(11).
		FontWeight(600).
		TextColor(pal.TextMuted).
		SingleLine()
}

func renderInfoRow(c *ui.Context, pal *theme.Palette, label, value string) {
	if value == "" {
		return
	}
	ui.Column(c).Gap(2).FillWidth().MinWidth(0).Children(func() {
		ui.Text(c, label).
			FontSize(11).
			TextColor(pal.TextMuted).
			SingleLine()
		ui.Text(c, value).
			FontSize(12).
			TextColor(pal.TextPrimary).
			FillWidth().
			MinWidth(0)
	})
}

func viewerToggleIconButton(c *ui.Context, pal *theme.Palette, icon icons.Name, label string, active bool) bool {
	btn := ui.ButtonBase(c).
		Width(28).
		Height(28).
		Radius(6).
		Center().
		Shrink(0).
		Cursor(ui.CursorPointer).
		Label(label).
		Tooltip(label)

	fg := pal.TextSecondary
	if active {
		btn.Background(pal.AccentSoft).Border(1, pal.AccentBorder)
		fg = pal.Accent
	} else if btn.Pressed() {
		btn.Background(pal.SurfaceActive)
	} else if btn.Hovered() {
		btn.Background(pal.SurfaceHover)
		fg = pal.TextPrimary
	}

	btn.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(14).TextColor(fg)
	})
	return btn.Clicked()
}

// fitViewerBitmap 计算主图在画布内的受限展示尺寸：
// 大图等比缩放到 maxW×maxH 内防渲染爆炸；小图保持原始像素尺寸不强制拉糊。
func fitViewerBitmap(bmp *ui.Bitmap, maxW, maxH float32) (float32, float32) {
	bw, bh := bmp.Size()
	if bw <= 0 || bh <= 0 || maxW <= 0 || maxH <= 0 {
		return 1, 1
	}
	scale := min(float32(1.0), min(maxW/float32(bw), maxH/float32(bh)))
	dw := max(float32(bw)*scale, 1)
	dh := max(float32(bh)*scale, 1)
	return min(dw, maxW), min(dh, maxH)
}

func formatCameraName(makeName, model string) string {
	makeName = strings.TrimSpace(makeName)
	model = strings.TrimSpace(model)
	if makeName == "" {
		return model
	}
	if model == "" {
		return makeName
	}
	// 许多相机 Model 已自带品牌前缀（如 "Canon EOS R6"），避免重复拼接 "Canon Canon EOS R6"
	if strings.HasPrefix(strings.ToLower(model), strings.ToLower(makeName)) {
		return model
	}
	return makeName + " " + model
}

func formatOrientationLabel(lang i18n.Lang, orient int) string {
	if orient <= 1 || orient > 8 {
		return ""
	}
	if lang == i18n.LangEN {
		switch orient {
		case 2:
			return "Flip Horizontal (2)"
		case 3:
			return "Rotate 180° (3)"
		case 4:
			return "Flip Vertical (4)"
		case 5:
			return "Transpose (5)"
		case 6:
			return "Rotate 90° CW (6)"
		case 7:
			return "Transverse (7)"
		case 8:
			return "Rotate 90° CCW (8)"
		}
		return ""
	}
	switch orient {
	case 2:
		return "水平翻转 (2)"
	case 3:
		return "旋转 180° (3)"
	case 4:
		return "垂直翻转 (4)"
	case 5:
		return "主对角翻转 (5)"
	case 6:
		return "顺时针 90° (6)"
	case 7:
		return "副对角翻转 (7)"
	case 8:
		return "逆时针 90° (8)"
	}
	return ""
}
