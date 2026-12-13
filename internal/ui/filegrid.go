package zfmui

import (
	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/theme"
)

const (
	gridMinCardWidth float32 = 136
	// gridCardHeight 固定卡片高度：内部高度全部由下面的固定行高与预览槽推导，
	// 不再依赖系统字体的 ascent/descent，避免 Linux 回退字体行高偏大时
	// 两行文件名把底部「大小」文字挤出卡片而被 Clip 裁掉。
	// 预算（含 GridView 单元格上下各 2px 点击态边框）：
	// 4 + 8 + 64 + 4 + 32 + 4 + 14 + 6 = 136，取 138 留 2px 取整余量。
	gridCardHeight    float32 = 138
	gridPreviewHeight float32 = 64
	// gridNameLineHeight / gridNameSlotHeight 固定文件名行高与两行槽：
	// 单行名字不再让整块内容在卡片内居中上移，所有卡片的图标行、名字起点
	// 与底部「大小」基线才能严格对齐，重命名时内容也不会跳动。
	gridNameLineHeight float32 = 16
	gridNameSlotHeight float32 = 32
	gridMetaLineHeight float32 = 14
	// 卡片内边距与纵向间距：与固定行高一起构成上面的高度预算。
	gridCardPadTop    float32 = 8
	gridCardPadBottom float32 = 6
	gridCardGap       float32 = 4
	gridThumbMaxWidth float32 = 88
	gridIconBoxSize   float32 = 56
)

// gridCardContentHeight 返回卡片内容（不含 GridView 单元格 2px 点击态边框）所需高度，
// nameLines 为文件名最大行数；渲染层据此设定 gridCardHeight，测试据此守住预算，
// 防止以后调整内边距或间距后底部元信息被裁掉。
func gridCardContentHeight(nameLines float32) float32 {
	return gridCardPadTop + gridPreviewHeight + gridCardGap +
		nameLines*gridNameLineHeight + gridCardGap + gridMetaLineHeight + gridCardPadBottom
}

func gridSlotKey(slotIdx int) string {
	if slotIdx == 1 {
		return "workspace-grid-1"
	}
	return "workspace-grid"
}

// renderFileGrid 基于 MyGo 原生虚拟化 ui.GridView 渲染方案 A 的网格视图：
// 按窗口宽度自动计算列数、仅构建可视区卡片，并与详细列表视图共享选中态（SelectedRow / selection）。
func (v *AppView) renderFileGrid(c *ui.Context, pal *theme.Palette, pane *core.PaneState, pv *paneViewState, slotIdx int, isSplit, isActive bool) {
	lang := v.state.Lang
	entries := pane.Visible

	pv.grid.Selected = &pane.SelectedRow
	pv.grid.Selection = &pv.selection
	pv.grid.Key = func(i int) any { return entries[i].Path }
	pv.grid.Label = func(i int) string { return entries[i].Name }

	// 与 MyGo GridView 内部保持一致的卡片间距，用于内容坐标下的框选命中反推与边缘自动滚动。
	gridGap := c.Theme().Space(2)
	stepGridMarqueeAutoScroll(c, pane, pv, gridGap)

	pv.gridCardHits = pv.gridCardHits[:0]

	// 仅在无头测试（disableNativeDrag）时预收集多选拖拽路径；生产环境改由 DragDataFrom 起拖瞬间惰性收集，避免大目录每帧 O(N) 扫描。
	var multiDragPaths []string
	if v.disableNativeDrag && !pane.IsVirtualTrash() && pane.RenamingPath == "" && pv.selection.Len() > 1 {
		pv.dragPathsBuf = pv.dragPathsBuf[:0]
		for i := range entries {
			if pv.selection.Has(entries[i].Path) {
				pv.dragPathsBuf = append(pv.dragPathsBuf, entries[i].Path)
			}
		}
		if len(pv.dragPathsBuf) > 1 {
			multiDragPaths = pv.dragPathsBuf
		}
	}

	grid := ui.GridView(c.Key(gridSlotKey(slotIdx)), pv.grid, len(entries), gridMinCardWidth, gridCardHeight, func(i int) {
		entry := entries[i]
		card := ui.Column(c).
			Fill().
			MinWidth(0).
			Clip().
			Padding(gridCardPadTop, 8, gridCardPadBottom, 8).
			Gap(gridCardGap).
			AlignItems(ui.Center).
			Justify(ui.Center).
			ContextMenu(func(m *ui.Menu) {
				v.activatePane(slotIdx)
				if !pv.selection.Has(entry.Path) {
					pv.selection.Clear()
					pv.selection.Add(entry.Path)
					pv.markSelectionDirty()
					pane.SelectedRow = i
				}
				v.buildEntryMenu(m, pane, pv, i)
			})
		if !pane.IsVirtualTrash() && pane.RenamingPath == "" {
			v.attachFileDragSource(card, pane, pv, entry.Path, multiDragPaths, false)
			// card 启用拖拽后会承接按下事件，统一转发左键点选、多选、双击与右键选中，
			// 同时保持「拖动不触发点击」的原生语义与 GridView 键盘导航焦点。
			v.bindEntryPointerInteractions(c, card, pane, pv, slotIdx, i, entry, isSplit, isActive, false)
		}
		if entry.IsDir && !pane.IsVirtual() {
			if v.bindDirDropTarget(c, card, pane, 0, entry.Path, entry.Name) {
				card.Background(pal.AccentSoft).Border(1, pal.AccentBorder).Radius(8)
			}
		}
		if pane.IsRecent() && entry.Location != "" {
			card.Tooltip(entry.Location)
		}
		if r := card.Bounds(); r.W > 0 && r.H > 0 {
			pv.gridCardHits = append(pv.gridCardHits, gridCardHit{index: i, path: entry.Path, rect: r})
		}
		if v.state.IsCutPath(entry.Path) {
			card.Opacity(0.48)
		} else if entry.Hidden {
			card.Opacity(0.62)
		}

		card.Children(func() {
			// 统一 64px 高预览槽：保证图片缩略图、.app/.exe 原生图标与普通文件图标下方的文件名基线齐平
			ui.Box(c).
				FillWidth().
				Height(gridPreviewHeight).
				AlignItems(ui.Center).
				Justify(ui.Center).
				Shrink(0).
				Children(func() {
					v.renderGridCardPreview(c, pal, entry)
				})

			// 文件名固定占两行槽（16×2）：单行名字不会让内容块在卡片内居中上移，
			// 保证所有卡片的预览图标、文件名起点与底部「大小」基线严格对齐；
			// 行高固定后也不再受平台字体度量影响。超长无空格英文/数字由
			// FillWidth + MinWidth(0) + 卡片 Clip 限制在卡片内。
			if pane.RenamingPath == entry.Path {
				ui.Box(c).
					FillWidth().
					Height(gridNameSlotHeight).
					MinWidth(0).
					Shrink(0).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Children(func() {
						ui.Row(c).FillWidth().MinWidth(0).Children(func() {
							v.renderRenameInput(c, pal, pane, pv, true)
						})
					})
			} else {
				ui.Box(c).
					FillWidth().
					Height(gridNameSlotHeight).
					MinWidth(0).
					Shrink(0).
					AlignItems(ui.Center).
					Justify(ui.Start).
					Children(func() {
						nameTxt := ui.Text(c, entry.Name).
							FillWidth().
							MinWidth(0).
							FontSize(12).
							FixedLineHeight(gridNameLineHeight).
							TextColor(pal.TextPrimary).
							TextAlign(ui.Center).
							MaxLines(2).
							TruncateMiddle()
						if entry.IsDir {
							nameTxt.FontWeight(500)
						}
					})
			}

			// 轻量元信息：文件夹与应用显示类型，普通文件显示预格式化大小；
			// 系统盘根目录下的关键目录额外用用途文案替代「文件夹」，便于识别。
			meta := entry.SizeText
			if entry.IsDir || entry.Kind == fsops.KindApp {
				meta = entryKindLabel(lang, entry.Kind)
				if role := rootEntryRoleLabel(lang, pane, entry); role != "" {
					meta = role
				}
			}
			ui.Text(c, meta).
				FillWidth().
				MinWidth(0).
				FontSize(11).
				FixedLineHeight(gridMetaLineHeight).
				TextColor(pal.TextMuted).
				TextAlign(ui.Center).
				SingleLine()
		})
	}).Padding(marqueeGridPadY, marqueeGridPadX).Grow(1).MinHeight(0).TrackScroll(pv.gridScroll).
		// 外层网格容器统一承接：
		//  1. 空白区左键按下 -> 捕获指针并驱动拉框多选 / 单击空白取消选中（命中卡片时返回 false 交由卡片点击与拖拽处理）；
		//  2. 右键按下 -> 在弹出原生菜单前激活该栏并将未选中的目标卡片切为当前选中态（已在多选集中则保持多选）。
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown && isSplit && !isActive {
				v.activatePane(slotIdx)
			}
			switch ev.Kind {
			case ui.InputPointerDown:
				if ev.Button == 0 {
					if pane.RenamingPath != "" || len(entries) == 0 || v.hasModalOpen() || pv.gridRect.W <= 0 {
						return false
					}
					wx := pv.gridRect.X + ev.X
					wy := pv.gridRect.Y + ev.Y
					if _, onCard := hitGridCardRect(pv.gridCardHits, wx, wy); onCard {
						return false
					}
					v.focusWorkspace = true
					pv.marquee.begin(marqueeViewGrid, ev.X, ev.Y+pv.gridScroll.Y, ev.Y, ev.Mods, &pv.selection)
					return true
				}
				if ev.Button == 1 {
					if pv.marquee.active() {
						pv.marquee.reset()
					}
					wx := pv.gridRect.X + ev.X
					wy := pv.gridRect.Y + ev.Y
					if hit, ok := hitGridCardRect(pv.gridCardHits, wx, wy); ok {
						if !pv.selection.Has(hit.path) {
							pv.selection.Clear()
							pv.selection.Add(hit.path)
							pv.markSelectionDirty()
							if hit.index >= 0 && hit.index < len(pane.Visible) && pane.Visible[hit.index].Path == hit.path {
								pane.SelectedRow = hit.index
							}
							v.focusWorkspace = true
						}
					}
				}
			case ui.InputPointerMove:
				if pv.marquee.pressed && pv.marquee.kind == marqueeViewGrid {
					pv.marquee.curX = ev.X
					pv.marquee.curY = ev.Y
					if pv.marquee.updateDragThreshold(ev.Y + pv.gridScroll.Y) {
						pv.marquee.lastScrollY = pv.gridScroll.Y
						applyGridMarqueeSelection(pane, pv, gridGap)
					}
					return true
				}
			case ui.InputPointerUp:
				if pv.marquee.pressed && pv.marquee.kind == marqueeViewGrid && ev.Button == 0 {
					wasDragging := pv.marquee.dragging
					combine := pv.marquee.combine
					if !ev.Canceled {
						pv.marquee.curX = ev.X
						pv.marquee.curY = ev.Y
						if wasDragging {
							applyGridMarqueeSelection(pane, pv, gridGap)
						} else if combine == marqueeReplace {
							pv.selection.Clear()
							pv.markSelectionDirty()
							pane.SelectedRow = -1
							v.focusWorkspace = true
						}
					}
					pv.marquee.reset()
					return true
				}
			}
			return false
		}).ContextMenu(func(m *ui.Menu) {
		v.activatePane(slotIdx)
		v.buildBackgroundMenu(m)
	})
	pv.gridRect = grid.Bounds()
	if grid.Changed() {
		pv.markSelectionDirty()
	}

	// 双击或按回车打开当前卡片（行内重命名中不触发打开）
	if pane.RenamingPath == "" && grid.Submitted() && pane.SelectedRow >= 0 && pane.SelectedRow < len(entries) {
		_ = v.state.OpenEntryInPane(slotIdx, entries[pane.SelectedRow])
	}
}

// renderGridCardPreview 渲染网格卡片顶部的统一预览区：
// 图片命中缩略图时按真实宽高比贴边渲染圆角画框；macOS .app 渲染 56×56 原生图标；其余渲染 56×56 语义图标底板。
func (v *AppView) renderGridCardPreview(c *ui.Context, pal *theme.Palette, entry fsops.Entry) {
	if entry.Kind == fsops.KindImage {
		if thumb := v.thumbs.Get(entry); thumb != nil {
			w, h := fitWithin(thumb, gridThumbMaxWidth, gridPreviewHeight)
			ui.Box(c).
				Width(w).
				Height(h).
				Radius(6).
				Border(1, pal.Border).
				Background(pal.SurfaceBg).
				Clip().
				AlignItems(ui.Center).
				Justify(ui.Center).
				Shrink(0).
				Children(func() {
					ui.Image(c, thumb).Size(w, h).Fit(ui.Cover)
				})
			return
		}
	}

	if nativeBmp := v.nativeIcons.Get(entry); nativeBmp != nil {
		ui.Image(c, nativeBmp).
			Size(gridIconBoxSize, gridIconBoxSize).
			Fit(ui.Contain).
			Shrink(0)
		return
	}

	fg := entryColor(pal, entry.Kind)
	icon := icons.Get(entryIcon(entry.Kind))
	// 原生图标条目（文档类型图标、macOS .app、Windows .exe/.msi）在加载完成前也不叠加扩展名角标，
	// 避免占位图标（22px 图标 + 角标）与加载后的 56px 原生图标之间发生尺寸跳动；
	// 若系统只返回通用空白页、最终回退 Tabler 图标，则恢复角标。
	showBadge := !entry.IsDir && entry.Badge != "" &&
		(!usesNativeIcon(entry) || v.nativeIcons.Unavailable(entry))

	ui.Box(c).
		Width(gridIconBoxSize).
		Height(gridIconBoxSize).
		Radius(12).
		Background(pal.SurfaceBg).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Children(func() {
			if !showBadge {
				ui.Icon(c, icon).
					FontSize(28).
					TextColor(fg)
				return
			}

			// 对普通文件在 56×56 底板内叠加低饱和极简后缀角标，兼顾网格辨识度与方案 A 克制质感。
			badgeFg := fg
			if entry.Kind == fsops.KindFile {
				badgeFg = pal.TextSecondary
			}
			badgeAlpha := float32(0.11)
			if pal.Dark {
				badgeAlpha = 0.16
			}
			ui.Column(c).
				AlignItems(ui.Center).
				Justify(ui.Center).
				Gap(3).
				Children(func() {
					ui.Icon(c, icon).
						FontSize(22).
						TextColor(fg)
					ui.Box(c).
						Radius(4).
						Padding(1, 5).
						Background(badgeFg.Alpha(badgeAlpha)).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Children(func() {
							ui.Text(c, entry.Badge).
								FontSize(9).
								FontWeight(600).
								TextColor(badgeFg).
								SingleLine()
						})
				})
		})
}

// fitWithin 计算图片等比缩放到 maxW×maxH 内的精确 DIP 尺寸（最小保底 20px，避免极端细长图看不见）。
func fitWithin(bmp *ui.Bitmap, maxW, maxH float32) (float32, float32) {
	bw, bh := bmp.Size()
	if bw <= 0 || bh <= 0 {
		return gridIconBoxSize, gridIconBoxSize
	}
	scale := min(maxW/float32(bw), maxH/float32(bh))
	w := max(float32(bw)*scale, 20)
	h := max(float32(bh)*scale, 20)
	return min(w, maxW), min(h, maxH)
}
