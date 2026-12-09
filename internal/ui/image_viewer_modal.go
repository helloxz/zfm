package zfmui

import (
	"fmt"
	"strings"
	"time"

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
	viewerFooterHeight  float32 = 30
	viewerSidebarWidth  float32 = 128
	viewerInfoWidth     float32 = 276
	viewerStagePadding  float32 = 28
	viewerStageNavSize  float32 = 36
	viewerHeaderBtnSize float32 = 28
	viewerHeaderIconPx  float32 = 15
	viewerThumbBoxW     float32 = 96
	viewerThumbBoxH     float32 = 60
	viewerThumbRowH     float32 = 92
	viewerMinModalW     float32 = 560
	viewerMaxModalW     float32 = 1240
	viewerMinModalH     float32 = 400
	viewerMaxModalH     float32 = 860
	viewerMinStageSide  float32 = 120
	viewerMaxStageImage float32 = 2048
	viewerOCRPanelH     float32 = 210

	// 主画布滚轮/触控板切图参数：
	// - 实体鼠标滚轮（Precise=false）：拨一格即切换，仅做短冷却防驱动拆包连跳；
	// - 触控板高精度滚动（Precise=true）：需累计足够滑动距离并配合较长冷却，且丢弃 Momentum 惯性尾波。
	viewerWheelCooldown     = 90 * time.Millisecond
	viewerTrackpadCooldown  = 220 * time.Millisecond
	viewerScrollIdleReset   = 260 * time.Millisecond
	viewerTrackpadThreshold = float32(36)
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
	ocrScroll    ui.ScrollState

	// 预格式化状态栏文本缓存，避免每帧 fmt.Sprintf / strings.Join 分配。
	cachedIndex     int
	cachedTotal     int
	cachedCounter   string
	cachedMetaVer   uint64
	cachedMetaIdx   int
	cachedStatusRHS string

	// 主画布滚轮/触控板切图节流状态（区分有档位滚轮与触控板连续滑动，防止惯性连跳）。
	stageScrollAccum  float32
	stageLastScrollAt time.Time
	stageLastStepAt   time.Time

	// focusInit 标记打开后是否已把键盘焦点交给弹窗面板：
	// 弹窗需要自己的焦点持有者，否则焦点仍留在底层文件列表，空格会被列表翻页消费。
	focusInit bool
}

func (iv *imageViewerViewState) reset() {
	iv.bmp = nil
	iv.imageVersion = 0
	iv.lastIndex = -1
	iv.listState = ui.ListState{}
	iv.infoScroll = ui.ScrollState{}
	iv.ocrScroll = ui.ScrollState{}
	iv.cachedIndex = -1
	iv.cachedTotal = -1
	iv.cachedCounter = ""
	iv.cachedMetaVer = 0
	iv.cachedMetaIdx = -1
	iv.cachedStatusRHS = ""
	iv.stageScrollAccum = 0
	iv.stageLastScrollAt = time.Time{}
	iv.stageLastStepAt = time.Time{}
	iv.focusInit = false
}

// consumeStageScroll 将主画布的滚轮或触控板滑动事件收敛为切图步进（-1 上一张、+1 下一张、0 暂不切换）。
func (iv *imageViewerViewState) consumeStageScroll(ev ui.InputEvent) int {
	// 忽略触控板松手后的惯性尾波，避免轻轻一划连续跳过多张照片；
	// 同时放过按住 Cmd/Ctrl 的滚轮，避免误触未来可能扩展的缩放手势。
	if ev.Momentum || ev.Mods&(ui.Ctrl|ui.Super) != 0 {
		return 0
	}

	// 兼容垂直滚轮（DY）与触控板双指左右轻扫（DX），取幅值更大的主导轴。
	delta := ev.DY
	if absFloat32(ev.DX) > absFloat32(ev.DY) {
		delta = ev.DX
	}
	if delta == 0 {
		return 0
	}

	now := ev.Time
	if now.IsZero() {
		now = time.Now()
	}

	if !ev.Precise {
		// 有档位实体鼠标滚轮：单格即时响应，短冷却防连发。
		iv.stageScrollAccum = 0
		if !iv.stageLastStepAt.IsZero() && now.Sub(iv.stageLastStepAt) < viewerWheelCooldown {
			return 0
		}
		iv.stageLastStepAt = now
		if delta > 0 {
			return 1
		}
		return -1
	}

	// 高精度触控板滚动：静默超时或反方向滑动立即重置累计，冷却期内吞掉余量防一次轻扫切两张。
	if !iv.stageLastScrollAt.IsZero() && now.Sub(iv.stageLastScrollAt) > viewerScrollIdleReset {
		iv.stageScrollAccum = 0
	}
	iv.stageLastScrollAt = now
	if (iv.stageScrollAccum > 0 && delta < 0) || (iv.stageScrollAccum < 0 && delta > 0) {
		iv.stageScrollAccum = 0
	}
	if !iv.stageLastStepAt.IsZero() && now.Sub(iv.stageLastStepAt) < viewerTrackpadCooldown {
		iv.stageScrollAccum = 0
		return 0
	}

	iv.stageScrollAccum += delta
	if iv.stageScrollAccum >= viewerTrackpadThreshold {
		iv.stageScrollAccum = 0
		iv.stageLastStepAt = now
		return 1
	}
	if iv.stageScrollAccum <= -viewerTrackpadThreshold {
		iv.stageScrollAccum = 0
		iv.stageLastStepAt = now
		return -1
	}
	return 0
}

func absFloat32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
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

func (iv *imageViewerViewState) footerSummaryText(sess *core.ImageViewerSession) string {
	if iv.cachedMetaVer == sess.ImageVersion && iv.cachedMetaIdx == sess.Index {
		return iv.cachedStatusRHS
	}
	iv.cachedMetaVer = sess.ImageVersion
	iv.cachedMetaIdx = sess.Index

	var parts [3]string
	n := 0
	if sess.Meta.DimensionsText != "" {
		parts[n] = sess.Meta.DimensionsText
		n++
	}
	if sess.Meta.FileSizeText != "" {
		parts[n] = sess.Meta.FileSizeText
		n++
	}
	if sess.Meta.Format != "" {
		parts[n] = sess.Meta.Format
		n++
	}
	iv.cachedStatusRHS = strings.Join(parts[:n], "  ·  ")
	return iv.cachedStatusRHS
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
	// OCR 抽屉以绝对定位浮层覆盖在内容区之上，不参与流式布局，图片区域始终保持完整尺寸
	stageHeight := max(modalH-viewerHeaderHeight-viewerFooterHeight, viewerMinStageSide)
	stageMaxW := clampFloat32(modalW-sidebarW-infoW-viewerStagePadding*2, viewerMinStageSide, viewerMaxStageImage)
	stageMaxH := clampFloat32(stageHeight-viewerStagePadding*2, viewerMinStageSide, viewerMaxStageImage)

	ui.Overlay(c, func() {
		back := ui.Box(c.Key("image-viewer-backdrop")).
			Absolute().
			Left(0).Top(0).Right(0).Bottom(0).
			Center().
			Background(ui.RGBA(0, 0, 0, 0.56)).
			Modal()

		// 弹窗级快捷键：Esc 优先关闭 OCR 抽屉，再关闭查看器；Cmd+W 始终关闭查看器
		if back.OverlayShortcut(ui.Cmd, ui.KeyW) {
			v.closeImageViewer()
			return
		}
		// 空格再次按下关闭查看器（与访达 Quick Look 一致）；OCR 抽屉打开时不拦截，
		// 避免与抽屉内文本选择等操作抢键。
		if !sess.OCROpen && back.OverlayShortcut(0, ui.KeySpace) {
			v.closeImageViewer()
			return
		}
		if back.OverlayShortcut(0, ui.KeyEscape) {
			if sess.OCROpen {
				v.state.CloseImageViewerOCR()
			} else {
				v.closeImageViewer()
			}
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
		// 移入回收站快捷键：macOS Cmd+Backspace / Windows Delete，与文件列表保持一致
		if tMod, tKey := trashShortcut(); back.OverlayShortcut(tMod, tKey) {
			v.state.TrashCurrentImageViewerImage()
		}

		var panel ui.Element
		back.Children(func() {
			panel = ui.Column(c.Key("image-viewer-panel")).
				TabStop(false).
				// 面板只用来承接键盘焦点（让空格等按键落到弹窗快捷键上），不显示焦点环
				FocusRing(false).
				Width(modalW).
				Height(modalH).
				Radius(10).
				Background(pal.CanvasBg).
				Border(1, pal.BorderStrong).
				Shadow(0, 18, 44, 0, ui.RGBA(0, 0, 0, 0.42)).
				Clip().
				AlignItems(ui.Stretch).
				Children(func() {
					v.renderImageViewerHeader(c, pal, sess, showSidebar)

					ui.Row(c).
						Grow(1).
						MinHeight(0).
						AlignItems(ui.Stretch).
						Children(func() {
							if showSidebar {
								v.renderImageViewerSidebar(c, pal, sess, iv)
							}
							v.renderImageViewerStage(c, pal, sess, iv, stageHeight, stageMaxW, stageMaxH)
							if sess.ShowInfo {
								v.renderImageViewerInfoPanel(c, pal, sess, iv)
							}
							// OCR 浮层必须最后构建，确保绘制在图片与左右面板之上
							if sess.OCROpen {
								v.renderImageViewerOCRPanel(c, pal, sess, iv)
							}
						})

					v.renderImageViewerFooter(c, pal, sess, iv)
				})
		})

		// 打开后把键盘焦点交给弹窗面板：避免焦点留在底层文件列表，否则空格
		// 会被列表翻页消费，无法落到弹窗自身的快捷键上。
		if !iv.focusInit {
			iv.focusInit = true
			panel.Focus(ui.FocusOptions{PreventScroll: true})
		}
	})
}

// renderImageViewerHeader 渲染顶部工具栏：左侧仅保留折叠图标与纯净文件名（杜绝字号混排错位），右侧为统一扁平图标组。
func (v *AppView) renderImageViewerHeader(c *ui.Context, pal *theme.Palette, sess *core.ImageViewerSession, showSidebar bool) {
	lang := v.state.Lang
	title := sess.Meta.Name
	if title == "" {
		title = sess.Current.Name
	}

	ui.Row(c).
		Height(viewerHeaderHeight).
		Padding(0, 12, 0, 10).
		Gap(10).
		AlignItems(ui.Center).
		Justify(ui.SpaceBetween).
		Background(pal.ShellBg).
		BorderWidth(0, 0, 1, 0).
		BorderColor(pal.Border).
		Shrink(0).
		Children(func() {
			// 左侧：扁平缩略图栏开关（无默认/悬停背景框）+ 纯净文件名
			ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Clip().Children(func() {
				if len(sess.Items) > 1 {
					if viewerHeaderIconButton(c.Key("img-toggle-sidebar"), pal, icons.LayoutSidebar, i18n.T(lang, i18n.ImgViewerToggleThumbs), false, showSidebar, false) {
						v.state.ToggleImageViewerSidebar()
					}
				}

				ui.Text(c, title).
					FontSize(13).
					FontWeight(500).
					TextColor(pal.TextPrimary).
					SingleLine().
					TruncateMiddle().
					Grow(1).
					MinWidth(0)
			})

			// 右侧：统一 28×28 扁平图标按钮组（上一张/下一张 | 打开方式 | Info | 关闭）
			ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
				if len(sess.Items) > 1 {
					if viewerHeaderIconButton(c.Key("img-prev-btn"), pal, icons.ChevronLeft, i18n.T(lang, i18n.ImgViewerPrev), !sess.CanPrev(), false, true) {
						v.state.ImageViewerPrev()
					}
					if viewerHeaderIconButton(c.Key("img-next-btn"), pal, icons.ChevronRight, i18n.T(lang, i18n.ImgViewerNext), !sess.CanNext(), false, true) {
						v.state.ImageViewerNext()
					}
					verticalDivider(c, pal, 14)
				}

				// 「打开方式」纯图标按钮，与左右其他图标尺寸完全一致
				openWithLabel := i18n.T(lang, i18n.MenuOpenWith)
				openBtn := ui.ButtonBase(c.Key("img-open-with-btn")).
					Width(viewerHeaderBtnSize).
					Height(viewerHeaderBtnSize).
					Radius(6).
					Center().
					Shrink(0).
					Cursor(ui.CursorPointer).
					Label(openWithLabel).
					Tooltip(openWithLabel)
				openFg := pal.TextSecondary
				if openBtn.Pressed() {
					openBtn.Background(pal.SurfaceActive)
					openFg = pal.TextPrimary
				} else if openBtn.Hovered() {
					openBtn.Background(pal.SurfaceHover)
					openFg = pal.TextPrimary
				}
				openBtn.Children(func() {
					ui.Icon(c, icons.Get(icons.ExternalLink)).FontSize(viewerHeaderIconPx).TextColor(openFg)
				})
				openBtn.PopoverMenuButton(func(m *ui.Menu) {
					v.buildImageViewerOpenWithMenu(m, sess.Current)
				}, ui.PopoverMenuButtonOptions{
					At:   ui.AnchorBottomEnd,
					Self: ui.AnchorTopEnd,
				})

				// 系统 OCR 仅 macOS 提供（Windows / Linux 编译期剔除，按钮不渲染）
				if platform.SupportsTextRecognition() {
					if viewerHeaderIconButton(c.Key("img-ocr-btn"), pal, icons.TextRecognition, i18n.T(lang, i18n.ImgViewerOCR), false, sess.OCROpen, true) {
						v.state.ToggleImageViewerOCR()
					}
				}

				if viewerHeaderIconButton(c.Key("img-info-btn"), pal, icons.InfoCircle, i18n.T(lang, i18n.ImgViewerInfo), false, sess.ShowInfo, true) {
					v.state.ToggleImageViewerInfo()
				}

				// 删除仅在可回收目录提供；废纸篓/回收站内隐藏（禁止对回收站内条目再次移入回收站）
				if pane := v.state.ActivePane(); pane == nil || !pane.IsTrash() {
					if viewerHeaderIconButton(c.Key("img-trash-btn"), pal, icons.Trash, i18n.T(lang, i18n.MenuMoveToTrash), sess.TrashingPath != "", false, true) {
						v.state.TrashCurrentImageViewerImage()
					}
				}

				if viewerHeaderIconButton(c.Key("img-close-btn"), pal, icons.Close, i18n.T(lang, i18n.Close), false, false, true) {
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

// renderImageViewerStage 渲染中央主图画布：严格按 stageMaxW×stageMaxH 限幅并支持加载态、超限提示态与悬停垂直居中切图箭头。
func (v *AppView) renderImageViewerStage(c *ui.Context, pal *theme.Palette, sess *core.ImageViewerSession, iv *imageViewerViewState, stageHeight, stageMaxW, stageMaxH float32) {
	lang := v.state.Lang
	stageBg := viewerStageBgLight
	if pal.Dark {
		stageBg = viewerStageBgDark
	}

	stage := ui.Box(c.Key("img-viewer-stage")).
		Grow(1).
		MinWidth(0).
		MinHeight(0).
		Background(stageBg).
		Center().
		Clip().
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind != ui.InputScroll {
				return false
			}
			if len(sess.Items) > 1 {
				switch iv.consumeStageScroll(ev) {
				case 1:
					v.state.ImageViewerNext()
				case -1:
					v.state.ImageViewerPrev()
				}
			}
			// 消费主画布滚轮事件，避免滚动穿透到底层文件列表
			return true
		})

	// 仅在鼠标悬停于画布区域内时显示左右垂直居中的悬浮切图按钮，平时保持画布完全干净无遮挡
	showStageNav := len(sess.Items) > 1 && stage.Hovered()
	navTop := max((stageHeight-viewerStageNavSize)/2, 16)

	stage.Children(func() {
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
			ui.Box(c).
				Width(dw).
				Height(dh).
				Radius(4).
				Border(1, pal.Border).
				Clip().
				Center().
				Children(func() {
					ui.Image(c.Key("img-viewer-main-bitmap"), iv.bmp).
						Size(dw, dh).
						Fit(ui.Contain)
				})

		default:
			v.renderImageViewerNotice(c, pal, sess)
		}

		if showStageNav {
			if sess.CanPrev() {
				v.renderStageNavButton(c, pal, true, navTop, i18n.T(lang, i18n.ImgViewerPrev))
			}
			if sess.CanNext() {
				v.renderStageNavButton(c, pal, false, navTop, i18n.T(lang, i18n.ImgViewerNext))
			}
		}
	})
}

func (v *AppView) renderStageNavButton(c *ui.Context, pal *theme.Palette, isPrev bool, topY float32, label string) {
	key := "img-stage-next"
	icon := icons.ChevronRight
	if isPrev {
		key = "img-stage-prev"
		icon = icons.ChevronLeft
	}

	btn := ui.ButtonBase(c.Key(key)).
		Absolute().
		Top(topY).
		Width(viewerStageNavSize).
		Height(viewerStageNavSize).
		Radius(viewerStageNavSize/2).
		Center().
		Cursor(ui.CursorPointer).
		Background(pal.ShellBg.Alpha(0.88)).
		Border(1, pal.BorderStrong).
		Shadow(0, 2, 10, 0, ui.RGBA(0, 0, 0, 0.14)).
		Label(label).
		Tooltip(label)
	if isPrev {
		btn.Left(18)
	} else {
		btn.Right(18)
	}
	if btn.Pressed() {
		btn.Background(pal.SurfaceActive)
	} else if btn.Hovered() {
		btn.Background(pal.ShellBg)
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

// renderImageViewerFooter 渲染底部极简状态条：统一 11px 字号水平对齐，承载序号计数与分辨率/大小/格式摘要。
func (v *AppView) renderImageViewerFooter(c *ui.Context, pal *theme.Palette, sess *core.ImageViewerSession, iv *imageViewerViewState) {
	counter := ""
	if len(sess.Items) > 1 {
		counter = iv.counterText(sess.Index, len(sess.Items))
	}
	summary := iv.footerSummaryText(sess)

	ui.Row(c).
		Height(viewerFooterHeight).
		Padding(0, 14).
		Gap(12).
		AlignItems(ui.Center).
		Justify(ui.SpaceBetween).
		Background(pal.ShellBg).
		BorderWidth(1, 0, 0, 0).
		BorderColor(pal.Border).
		Shrink(0).
		Children(func() {
			ui.Text(c, counter).
				FontSize(11).
				TextColor(pal.TextSecondary).
				SingleLine().
				Shrink(0)

			ui.Text(c, summary).
				FontSize(11).
				TextColor(pal.TextMuted).
				SingleLine().
				TruncateMiddle().
				MinWidth(0)
		})
}

// renderImageViewerOCRPanel 渲染系统 OCR 浮动卡片：覆盖在查看器内容区上方，不参与流式布局，
// 避免撑开图片区域。卡片内部包含加载态、空结果、失败重试与可选中复制的识别文本。
func (v *AppView) renderImageViewerOCRPanel(c *ui.Context, pal *theme.Palette, sess *core.ImageViewerSession, iv *imageViewerViewState) {
	lang := v.state.Lang
	text := strings.TrimSpace(sess.OCRText)

	ui.Column(c.Key("img-viewer-ocr-panel")).
		Absolute().
		Left(12).
		Right(12).
		Bottom(12).
		Height(viewerOCRPanelH).
		Radius(10).
		Background(pal.ShellBg).
		Border(1, pal.BorderStrong).
		Shadow(0, 4, 22, 0, ui.RGBA(0, 0, 0, 0.22)).
		Clip().
		AlignItems(ui.Stretch).
		Children(func() {
			// 标题栏：图标 + 标题 + 复制/关闭操作
			ui.Row(c).
				Height(34).
				Padding(0, 12).
				Gap(8).
				AlignItems(ui.Center).
				Justify(ui.SpaceBetween).
				Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
						ui.Icon(c, icons.Get(icons.TextRecognition)).
							FontSize(14).
							TextColor(pal.TextSecondary)
						ui.Text(c, i18n.T(lang, i18n.ImgViewerOCRTitle)).
							FontSize(12).
							FontWeight(600).
							TextColor(pal.TextPrimary).
							SingleLine()
					})

					ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
						if text != "" && !sess.OCRLoading {
							if viewerHeaderIconButton(c.Key("img-ocr-copy"), pal, icons.Copy, i18n.T(lang, i18n.ImgViewerOCRCopy), false, false, true) {
								v.state.CopyImageViewerOCRText()
							}
						}
						if viewerHeaderIconButton(c.Key("img-ocr-close"), pal, icons.Close, i18n.T(lang, i18n.Close), false, false, true) {
							v.state.CloseImageViewerOCR()
						}
					})
				})

			ui.Scroll(c.Key("img-ocr-scroll")).
				Grow(1).
				MinHeight(0).
				TrackScroll(&iv.ocrScroll).
				Children(func() {
					switch {
					case sess.OCRLoading:
						ui.Row(c).FillWidth().Padding(16, 16).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Spinner(c).FontSize(13).TextColor(pal.TextSecondary)
							ui.Text(c, i18n.T(lang, i18n.ImgViewerOCRLoading)).
								FontSize(12).
								TextColor(pal.TextSecondary).
								SingleLine()
						})

					case sess.OCRErrMsg != "":
						ui.Column(c).FillWidth().Padding(14, 14).Gap(8).AlignItems(ui.Stretch).Children(func() {
							ui.Text(c, i18n.T(lang, i18n.ImgViewerOCRFailed)).
								FontSize(12).
								FontWeight(600).
								TextColor(pal.Danger).
								SingleLine()
							ui.Text(c, sess.OCRErrMsg).
								FontSize(11).
								TextColor(pal.TextMuted).
								FillWidth().
								MinWidth(0)

							retryLabel := i18n.T(lang, i18n.Retry)
							retryBtn := ui.ButtonBase(c.Key("img-ocr-retry")).
								Height(26).
								Padding(0, 10).
								Radius(6).
								Center().
								Cursor(ui.CursorPointer).
								Background(pal.SurfaceBg).
								Border(1, pal.Border).
								Label(retryLabel)
							if retryBtn.Hovered() {
								retryBtn.Background(pal.SurfaceHover)
							}
							retryBtn.Children(func() {
								ui.Text(c, retryLabel).FontSize(12).TextColor(pal.TextPrimary).SingleLine()
							})
							if retryBtn.Clicked() {
								v.state.StartImageViewerOCR()
							}
						})

					case text == "":
						ui.Column(c).FillWidth().Padding(16, 16).Center().Children(func() {
							ui.Text(c, i18n.T(lang, i18n.ImgViewerOCREmpty)).
								FontSize(12).
								TextColor(pal.TextMuted)
						})

					default:
						// Selectable 支持拖选、双击选词、Cmd+C 与右键 Copy/Select All
						ui.Column(c).
							FillWidth().
							Padding(10, 14).
							AlignItems(ui.Stretch).
							Selectable().
							Children(func() {
								ui.Text(c, sess.OCRText).
									FontSize(12).
									TextColor(pal.TextPrimary).
									FillWidth().
									MinWidth(0)
							})
					}
				})
		})
}

type infoKV struct {
	label string
	value string
}

// renderInfoSkeletonBar 渲染与 11px 文本等高（13px 行盒）的静态圆角骨架条，零动画开销且亮暗主题自适应。
func renderInfoSkeletonBar(c *ui.Context, pal *theme.Palette, w float32) {
	ui.Box(c).
		Height(13).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Children(func() {
			ui.Box(c).
				Width(w).
				Height(9).
				Radius(4).
				Background(pal.SurfaceActive)
		})
}

// renderImageViewerInfoPanel 渲染原生 Inspector 风格的右侧图片详细信息抽屉：
// 核心三要素指标卡 + 左右键值分组卡（基本信息 / 路径一键复制 / EXIF 拍摄参数）；
// 文件名已在顶部标题栏完整展示，此处不再重复占位；切图加载期间用静态骨架条锁死各区块高度，防止布局跳动。
func (v *AppView) renderImageViewerInfoPanel(c *ui.Context, pal *theme.Palette, sess *core.ImageViewerSession, iv *imageViewerViewState) {
	lang := v.state.Lang
	meta := sess.Meta
	exif := meta.Exif
	loading := sess.Loading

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
							// 1. 顶部核心三要素摘要卡（格式 / 分辨率 / 大小）：加载期间始终保持三格占位，避免宽度与高度塌陷
							if loading || meta.Format != "" || meta.ShortDimsText != "" || meta.FileSizeText != "" {
								ui.Row(c).Gap(6).FillWidth().AlignItems(ui.Stretch).Children(func() {
									if loading || meta.Format != "" {
										renderInfoMetricTile(c, pal, i18n.T(lang, i18n.ImgViewerFieldFormat), meta.Format, 56, loading && meta.Format == "", 30)
									}
									if loading || meta.ShortDimsText != "" {
										renderInfoMetricTile(c, pal, i18n.T(lang, i18n.ImgViewerFieldDimensions), meta.ShortDimsText, 0, loading && meta.ShortDimsText == "", 68)
									}
									if loading || meta.FileSizeText != "" {
										renderInfoMetricTile(c, pal, i18n.T(lang, i18n.ImgViewerFieldSize), meta.FileSizeText, 68, loading && meta.FileSizeText == "", 44)
									}
								})
							}

							// 2. 基本信息左右键值卡片：加载期间固定 5 行骨架，使下方「所在路径」位置纹丝不动
							basicRows := []infoKV{
								{i18n.T(lang, i18n.ImgViewerFieldMIME), meta.MIMEType},
								{i18n.T(lang, i18n.ImgViewerFieldDimensions), meta.DimensionsText},
								{i18n.T(lang, i18n.ImgViewerFieldAspect), meta.AspectRatioText},
								{i18n.T(lang, i18n.ImgViewerFieldColor), meta.ColorModel},
								{i18n.T(lang, i18n.ImgViewerFieldModified), meta.ModTimeText},
							}
							var basicSkels []float32
							if loading {
								basicSkels = []float32{74, 108, 44, 64, 92}
							}
							ui.Column(c).Gap(6).AlignItems(ui.Stretch).Children(func() {
								renderInfoSectionTitle(c, pal, i18n.T(lang, i18n.ImgViewerInfoBasic))
								renderInfoKVCardWithSkeleton(c, pal, basicRows, basicSkels)
							})

							// 4. 所在路径卡片 + 一键复制按钮
							if meta.Path != "" {
								ui.Column(c).Gap(6).AlignItems(ui.Stretch).Children(func() {
									ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
										renderInfoSectionTitle(c, pal, i18n.T(lang, i18n.ImgViewerFieldPath))

										copyLabel := i18n.T(lang, i18n.MenuCopyPath)
										copyBtn := ui.ButtonBase(c.Key("img-info-copy-path")).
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
											v.state.CopyPathText([]string{meta.Path})
											c.AddToast(ui.Toast{Title: i18n.T(lang, i18n.ToastPathCopied), Type: "success"})
										}
									})

									ui.Box(c).
										FillWidth().
										Padding(8, 10).
										Radius(8).
										Background(pal.SurfaceBg).
										Border(1, pal.Border).
										Children(func() {
											ui.Text(c, meta.Path).
												FontSize(11).
												TextColor(pal.TextSecondary).
												FillWidth().
												MinWidth(0)
										})
								})
							}

							// 4. EXIF 拍摄信息卡片：加载中以轻量三行骨架占位，不提前误闪「无 EXIF 信息」
							ui.Column(c).Gap(6).AlignItems(ui.Stretch).Children(func() {
								renderInfoSectionTitle(c, pal, i18n.T(lang, i18n.ImgViewerInfoExif))
								if loading && !exif.HasDetails() {
									renderInfoExifSkeletonCard(c, pal)
									return
								}
								if !exif.HasDetails() {
									ui.Box(c).
										FillWidth().
										Padding(12, 10).
										Radius(8).
										Background(pal.SurfaceBg).
										Border(1, pal.Border).
										Center().
										Children(func() {
											ui.Text(c, i18n.T(lang, i18n.ImgViewerInfoNoExif)).
												FontSize(11).
												TextColor(pal.TextMuted)
										})
									return
								}

								// 拍摄核心四要素紧凑条（焦距 · 光圈 · 快门 · ISO）
								telemetry := buildExifTelemetry(exif)
								if telemetry != "" {
									ui.Box(c).
										FillWidth().
										Padding(8, 10).
										Radius(8).
										Background(pal.SurfaceBg).
										Border(1, pal.Border).
										Center().
										Children(func() {
											ui.Text(c, telemetry).
												FontSize(11).
												FontWeight(600).
												TextColor(pal.TextPrimary).
												SingleLine().
												TruncateMiddle()
										})
								}

								camera := formatCameraName(exif.Make, exif.Model)
								orientText := formatOrientationLabel(lang, exif.Orientation)
								exifRows := []infoKV{
									{label: i18n.T(lang, i18n.ImgViewerFieldTakenAt), value: exif.DateTimeOriginal},
									{label: i18n.T(lang, i18n.ImgViewerFieldCamera), value: camera},
									{label: i18n.T(lang, i18n.ImgViewerFieldLens), value: exif.LensModel},
									{label: i18n.T(lang, i18n.ImgViewerFieldOrientation), value: orientText},
									{label: i18n.T(lang, i18n.ImgViewerFieldSoftware), value: exif.Software},
									{label: i18n.T(lang, i18n.ImgViewerFieldGPS), value: exif.GPSCoords},
								}
								if telemetry == "" {
									exifRows = append(exifRows,
										infoKV{label: i18n.T(lang, i18n.ImgViewerFieldFocal), value: exif.FocalLength},
										infoKV{label: i18n.T(lang, i18n.ImgViewerFieldAperture), value: exif.FNumber},
										infoKV{label: i18n.T(lang, i18n.ImgViewerFieldShutter), value: exif.ExposureTime},
										infoKV{label: i18n.T(lang, i18n.ImgViewerFieldISO), value: exif.ISO},
									)
								}
								renderInfoKVCard(c, pal, exifRows)
							})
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

// renderInfoMetricTile 渲染顶部核心指标摘要格（fixedWidth > 0 时定宽，否则自适应平分剩余空间）。
// skeleton 为 true 时在数值位绘制静态等高骨架条，保持切图过渡期三格尺寸零抖动。
func renderInfoMetricTile(c *ui.Context, pal *theme.Palette, label, value string, fixedWidth float32, skeleton bool, skelW float32) {
	tile := ui.Column(c).
		Padding(7, 6).
		Gap(2).
		Radius(8).
		Background(pal.SurfaceBg).
		Border(1, pal.Border).
		AlignItems(ui.Center).
		Justify(ui.Center)
	if fixedWidth > 0 {
		tile.Width(fixedWidth).Shrink(0)
	} else {
		tile.Grow(1).MinWidth(0)
	}
	tile.Children(func() {
		ui.Text(c, label).
			FontSize(10).
			TextColor(pal.TextMuted).
			SingleLine()
		if skeleton {
			renderInfoSkeletonBar(c, pal, skelW)
			return
		}
		ui.Text(c, value).
			FontSize(11).
			FontWeight(600).
			TextColor(pal.TextPrimary).
			SingleLine().
			TruncateMiddle()
	})
}

// renderInfoKVCard 渲染圆角浅底分组卡片内的左标签右数值键值行（供图片信息与属性弹窗共用）。
func renderInfoKVCard(c *ui.Context, pal *theme.Palette, rows []infoKV) {
	renderInfoKVCardWithSkeleton(c, pal, rows, nil)
}

// renderInfoKVCardWithSkeleton 支持在加载态对空值行保留标签并用对应宽度的静态骨架条占位，锁死卡片高度。
func renderInfoKVCardWithSkeleton(c *ui.Context, pal *theme.Palette, rows []infoKV, skelWidths []float32) {
	skelWidthAt := func(i int) float32 {
		if i < len(skelWidths) {
			return skelWidths[i]
		}
		return 0
	}
	hasAny := false
	for i, r := range rows {
		if r.value != "" || skelWidthAt(i) > 0 {
			hasAny = true
			break
		}
	}
	if !hasAny {
		return
	}

	ui.Column(c).
		FillWidth().
		Radius(8).
		Background(pal.SurfaceBg).
		Border(1, pal.Border).
		Clip().
		AlignItems(ui.Stretch).
		Children(func() {
			rendered := 0
			for i, r := range rows {
				sw := skelWidthAt(i)
				showSkeleton := r.value == "" && sw > 0
				if r.value == "" && !showSkeleton {
					continue
				}
				if rendered > 0 {
					ui.Box(c).FillWidth().Height(1).Background(pal.Border)
				}
				ui.Row(c).
					FillWidth().
					Padding(7, 10).
					Gap(10).
					AlignItems(ui.Center).
					Justify(ui.SpaceBetween).
					Children(func() {
						ui.Text(c, r.label).
							FontSize(11).
							TextColor(pal.TextSecondary).
							SingleLine().
							Shrink(0)
						if showSkeleton {
							renderInfoSkeletonBar(c, pal, sw)
							return
						}
						ui.Text(c, r.value).
							FontSize(11).
							FontWeight(500).
							TextColor(pal.TextPrimary).
							TextAlign(ui.End).
							SingleLine().
							TruncateMiddle().
							Grow(1).
							MinWidth(0)
					})
				rendered++
			}
		})
}

// renderInfoExifSkeletonCard 渲染 EXIF 加载中的三行静态骨架卡片，避免切图瞬间先闪现「无 EXIF 信息」。
func renderInfoExifSkeletonCard(c *ui.Context, pal *theme.Palette) {
	pairs := [3][2]float32{
		{46, 98},
		{40, 114},
		{52, 82},
	}
	ui.Column(c).
		FillWidth().
		Radius(8).
		Background(pal.SurfaceBg).
		Border(1, pal.Border).
		Clip().
		AlignItems(ui.Stretch).
		Children(func() {
			for i, pair := range pairs {
				if i > 0 {
					ui.Box(c).FillWidth().Height(1).Background(pal.Border)
				}
				ui.Row(c).
					FillWidth().
					Padding(7, 10).
					Gap(10).
					AlignItems(ui.Center).
					Justify(ui.SpaceBetween).
					Children(func() {
						renderInfoSkeletonBar(c, pal, pair[0])
						renderInfoSkeletonBar(c, pal, pair[1])
					})
			}
		})
}

func buildExifTelemetry(exif fsops.ImageExif) string {
	var parts [4]string
	n := 0
	if exif.FocalLength != "" {
		parts[n] = exif.FocalLength
		n++
	}
	if exif.FNumber != "" {
		parts[n] = exif.FNumber
		n++
	}
	if exif.ExposureTime != "" {
		parts[n] = exif.ExposureTime
		n++
	}
	if exif.ISO != "" {
		parts[n] = "ISO " + exif.ISO
		n++
	}
	if n < 2 {
		return ""
	}
	return strings.Join(parts[:n], "  ·  ")
}

// viewerHeaderIconButton 渲染图片查看器顶栏统一尺寸（28×28、15px 图标）的极简扁平按钮：
// 无默认边框与常驻底色，激活态仅以图标着色区分；allowHoverBg=false 时彻底关闭悬停灰底（用于左侧折叠按钮）。
func viewerHeaderIconButton(c *ui.Context, pal *theme.Palette, icon icons.Name, label string, disabled, active, allowHoverBg bool) bool {
	btn := ui.ButtonBase(c).
		Width(viewerHeaderBtnSize).
		Height(viewerHeaderBtnSize).
		Radius(6).
		Center().
		Shrink(0).
		Label(label).
		Tooltip(label).
		Disabled(disabled)

	fg := pal.TextSecondary
	if disabled {
		fg = pal.TextMuted
		btn.Opacity(0.38)
	} else {
		btn.Cursor(ui.CursorPointer)
		if active {
			fg = pal.Accent
		}
		if btn.Pressed() {
			if allowHoverBg {
				btn.Background(pal.SurfaceActive)
			}
			if !active {
				fg = pal.TextPrimary
			}
		} else if btn.Hovered() {
			if allowHoverBg {
				btn.Background(pal.SurfaceHover)
			}
			if !active {
				fg = pal.TextPrimary
			}
		}
	}

	btn.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(viewerHeaderIconPx).TextColor(fg)
	})
	return !disabled && btn.Clicked()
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
