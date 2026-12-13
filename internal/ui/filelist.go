package zfmui

import (
	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

const (
	colIDName     = "name"
	colIDModified = "modified"
	colIDKind     = "kind"
	colIDLocation = "location"
	colIDSize     = "size"

	// listRowHeight 是详细列表每一行的固定高度（DIP），供 Table 配置与底部空白区框选行号反推共用。
	listRowHeight float32 = 36

	// listIconSlot 是详细列表第一列前导槽的边长：缩略图、原生图标与语义图标共用同一占位宽度，
	// 保证缩略图异步加载前后文件名的起始位置不横向跳动。
	listIconSlot float32 = 26
	// listThumbSize 是缩略图在槽内的实际绘制边长：与语义/原生图标同高，
	// 既保持图片可辨认，又避免色块比普通图标“抢眼”而破坏列表整体视觉比例。
	listThumbSize float32 = 18
	// listIconSize 是语义图标与原生图标的统一绘制边长：与 18px 缩略图同高，
	// 让整列前导图标在体积与视觉重量上保持一致，避免默认文件图标偏小。
	listIconSize float32 = 18
)

func tableSlotKey(slotIdx int) string {
	if slotIdx == 1 {
		return "workspace-table-1"
	}
	return "workspace-table"
}

// renderFileList 基于 MyGo 原生虚拟化 ui.Table 渲染方案 A 的详细列表视图：
// 仅构建当前视口可见行，支持点击表头排序、拖拽调整列宽、单/多选、键盘上下选择与回车/双击打开。
func (v *AppView) renderFileList(c *ui.Context, pal *theme.Palette, pane *core.PaneState, pv *paneViewState, slotIdx int, isSplit, isActive bool) {
	lang := v.state.Lang
	entries := pane.Visible

	// 将 core 排序状态同步到表格排序描述符，并配置虚拟化表格句柄
	pv.sort = ui.SortOrder{
		Column:     colIDFromSortField(pane.SortBy),
		Descending: !pane.SortAsc,
	}
	prevSort := pv.sort

	pv.table.RowHeight = listRowHeight
	pv.listHasRowBounds = false
	pv.listFirstRowIdx = 0
	pv.listFirstRowTop = 0
	pv.listLastRowBottom = 0
	if isActive {
		pv.table.SelectionColor = pal.AccentSoft
	} else {
		// 非激活栏使用柔和中性灰高亮选中行（与原生 Finder 失焦窗口一致），一眼区分当前操作焦点
		pv.table.SelectionColor = pal.SurfaceHover
	}
	pv.table.SelectionTextColor = pal.TextPrimary
	pv.table.KeepAccent = true
	pv.table.Selected = &pane.SelectedRow
	pv.table.Selection = &pv.selection
	pv.table.Sort = &pv.sort
	pv.table.Key = func(row int) any { return entries[row].Path }
	pv.table.Label = func(row int) string { return entries[row].Name }
	// 列表行统一通过单元格挂接系统原生 DragDataFrom（ListState.DragRows 仅限窗口内拖拽），
	// 因此显式清空 DragRows/DragLabel，避免复用槽位句柄残留旧回调。
	pv.table.DragRows = nil
	pv.table.DragLabel = nil
	pv.table.CellMenu = func(m *ui.Menu, row, col int) {
		v.activatePane(slotIdx)
		if row >= 0 && row < len(entries) && !pv.selection.Has(entries[row].Path) {
			pv.selection.Clear()
			pv.selection.Add(entries[row].Path)
			pv.markSelectionDirty()
			pane.SelectedRow = row
		}
		v.buildEntryMenu(m, pane, pv, row)
	}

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

	isRecent := pane.IsRecent()
	timeTitle := i18n.T(lang, i18n.ColModified)
	if isRecent {
		timeTitle = i18n.T(lang, i18n.ColOpenedAt)
	}

	var cols []ui.TableColumn
	if isSplit {
		// 左右双栏下横向空间减半，收起低优先级「类型 / 位置」列，为文件名与日期保留充裕展示宽度
		cols = []ui.TableColumn{
			{ID: colIDName, Title: i18n.T(lang, i18n.ColName), MinWidth: 140, Sortable: true},
			{ID: colIDModified, Title: timeTitle, Width: 124, MinWidth: 96, Sortable: true},
			{ID: colIDSize, Title: i18n.T(lang, i18n.ColSize), Width: 86, MinWidth: 68, Align: ui.End, Sortable: true},
		}
	} else if isRecent {
		// 「最近打开」聚合跨目录文件，用「位置」列替代「类型」列，一眼辨认同名文件所属目录。
		cols = []ui.TableColumn{
			{ID: colIDName, Title: i18n.T(lang, i18n.ColName), MinWidth: 200, Sortable: true},
			{ID: colIDModified, Title: timeTitle, Width: 148, MinWidth: 120, Sortable: true},
			{ID: colIDLocation, Title: i18n.T(lang, i18n.ColLocation), Width: 184, MinWidth: 110, Sortable: false},
			{ID: colIDSize, Title: i18n.T(lang, i18n.ColSize), Width: 108, MinWidth: 84, Align: ui.End, Sortable: true},
		}
	} else {
		cols = []ui.TableColumn{
			{ID: colIDName, Title: i18n.T(lang, i18n.ColName), MinWidth: 200, Sortable: true},
			{ID: colIDModified, Title: timeTitle, Width: 152, MinWidth: 120, Sortable: true},
			{ID: colIDKind, Title: i18n.T(lang, i18n.ColKind), Width: 108, MinWidth: 80, Sortable: true},
			{ID: colIDSize, Title: i18n.T(lang, i18n.ColSize), Width: 112, MinWidth: 84, Align: ui.End, Sortable: true},
		}
	}
	lastCol := len(cols) - 1
	// 为最末列（大小）的表头增加右侧留白，与下方单元格右对齐且避开滚动条
	pv.table.HeaderCell = func(_ ui.Element, col int) {
		if col == lastCol {
			ui.Box(c).Width(12).Shrink(0)
		}
	}

	nextOtherColHoverFolder := ""
	tbl := ui.Table(c.Key(tableSlotKey(slotIdx)), pv.table, cols, len(entries), func(row, col int) {
		entry := entries[row]
		isCut := v.state.IsCutPath(entry.Path)
		canFolderDrop := entry.IsDir && !pane.IsVirtual()
		var cellEl ui.Element

		switch cols[col].ID {
		case colIDName:
			rowBox := ui.Row(c).Gap(8).AlignItems(ui.Center).Fill().MinWidth(0).Clip()
			if isCut {
				rowBox.Opacity(0.48)
			} else if entry.Hidden {
				rowBox.Opacity(0.62)
			}
			rowBox.Children(func() {
				// 固定 26×26 前导槽 + 18×18 缩略图：缩略图仅在槽内居中绘制，
				// 既与 15px 语义图标保持相近视觉体积，也避免行宽随加载状态变化。
				iconSlot := ui.Box(c).
					Width(listIconSlot).
					Height(listIconSlot).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Shrink(0)
				iconSlot.Children(func() {
					if entry.Kind == fsops.KindImage {
						if thumb := v.thumbs.Get(entry); thumb != nil {
							ui.Box(c).
								Width(listThumbSize).
								Height(listThumbSize).
								Radius(3).
								Border(1, pal.Border).
								Background(pal.SurfaceBg).
								Clip().
								Children(func() {
									ui.Image(c, thumb).
										Size(listThumbSize, listThumbSize).
										Fit(ui.Cover)
								})
							return
						}
					}
					if bmp := v.nativeIcons.Get(entry); bmp != nil {
						ui.Image(c, bmp).Size(listIconSize, listIconSize).Fit(ui.Contain).Shrink(0)
						return
					}
					ui.Icon(c, icons.Get(entryIcon(entry.Kind))).
						FontSize(listIconSize).
						TextColor(entryColor(pal, entry.Kind)).
						Shrink(0)
				})
				if pane.RenamingPath == entry.Path {
					v.renderRenameInput(c, pal, pane, pv, false)
				} else {
					nameTxt := ui.Text(c, entry.Name).
						FontSize(13).
						TextColor(pal.TextPrimary).
						SingleLine().
						TruncateMiddle().
						Grow(1).
						MinWidth(0)
					if entry.IsDir {
						nameTxt.FontWeight(500)
					}
				}
			})
			cellEl = rowBox
			if r := rowBox.Bounds(); r.H > 0 {
				if !pv.listHasRowBounds || row < pv.listFirstRowIdx {
					pv.listFirstRowIdx = row
					pv.listFirstRowTop = r.Y
				}
				if !pv.listHasRowBounds || r.Y+r.H > pv.listLastRowBottom {
					pv.listLastRowBottom = r.Y + r.H
				}
				pv.listHasRowBounds = true
			}
		case colIDModified:
			cellEl = ui.Row(c).Fill().AlignItems(ui.Center).Children(func() {
				txt := ui.Text(c, entry.ModTimeText).
					FontSize(12).
					TextColor(pal.TextSecondary).
					SingleLine()
				if isCut {
					txt.Opacity(0.48)
				}
			})
		case colIDKind:
			cellEl = ui.Row(c).Fill().AlignItems(ui.Center).Children(func() {
				kindLabel := entryKindLabel(lang, entry.Kind)
				if role := rootEntryRoleLabel(lang, pane, entry); role != "" {
					kindLabel = role
				}
				txt := ui.Text(c, kindLabel).
					FontSize(12).
					TextColor(pal.TextMuted).
					SingleLine()
				if isCut {
					txt.Opacity(0.48)
				}
			})
		case colIDLocation:
			cellEl = ui.Row(c).Fill().AlignItems(ui.Center).MinWidth(0).Clip().Children(func() {
				txt := ui.Text(c, entry.Location).
					FontSize(12).
					TextColor(pal.TextMuted).
					SingleLine().
					TruncateMiddle().
					Grow(1).
					MinWidth(0)
				if isCut {
					txt.Opacity(0.48)
				}
			})
		case colIDSize:
			cellEl = ui.Row(c).Fill().AlignItems(ui.Center).Justify(ui.End).Children(func() {
				txt := ui.Text(c, entry.SizeText).
					FontSize(12).
					TextColor(pal.TextSecondary).
					SingleLine()
				if isCut {
					txt.Opacity(0.48)
				}
				// 与表头保持一致的右侧留白，避免滚动条出现时紧贴文件大小文字
				ui.Box(c).Width(12).Shrink(0)
			})
		}

		// 非回收站且非重命名态：每个单元格挂接原生跨应用拖出与点选/多选/双击交互；
		// 文件名列直接复用元素快照作为拖拽预览，其余元信息列使用缓存的文件卡片图标避免只截出日期或大小文字。
		if !pane.IsVirtualTrash() && pane.RenamingPath == "" {
			v.attachFileDragSource(cellEl, pane, pv, entry.Path, multiDragPaths, cols[col].ID != colIDName)
			v.bindEntryPointerInteractions(c, cellEl, pane, pv, slotIdx, row, entry, isSplit, isActive, true)
		}

		// 文件夹行支持作为拖拽落点（含应用内跨栏/子目录与外部应用拖入）：悬停高亮该行并在底栏提示动作
		var cellDragOver bool
		if canFolderDrop {
			cellDragOver = v.bindDirDropTarget(c, cellEl, pane, 0, entry.Path, entry.Name)
			if cellDragOver && cols[col].ID != colIDName {
				nextOtherColHoverFolder = entry.Path
			}
		}
		// 文件名列当帧直接应用高亮，避免松手/移出后滞后一帧；非文件名列悬停则通过 dragHoverFolderPath 联动高亮并在变化时触发重绘。
		if cols[col].ID == colIDName && canFolderDrop && (cellDragOver || pv.dragHoverFolderPath == entry.Path) {
			cellEl.Background(pal.AccentSoft).Border(1, pal.AccentBorder).Radius(6).Padding(0, 6)
		}
	}).Grow(1).MinHeight(0).
		// 详细列表仅在最后一行下方的底部空白区接管左键框选与空白单击取消选中，
		// 绝不干扰表头排序/调列宽以及整行文件拖拽。
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown && isSplit && !isActive {
				v.activatePane(slotIdx)
			}
			switch ev.Kind {
			case ui.InputPointerDown:
				if ev.Button == 0 {
					if pane.RenamingPath != "" || len(entries) == 0 || v.hasModalOpen() || !pv.listHasRowBounds || pv.listRect.W <= 0 {
						return false
					}
					_, lastVis := pv.table.Visible()
					if lastVis < len(entries)-1 {
						return false
					}
					wy := pv.listRect.Y + ev.Y
					if wy < pv.listLastRowBottom {
						return false
					}
					v.focusWorkspace = true
					pv.marquee.begin(marqueeViewList, ev.X, ev.Y, ev.Y, ev.Mods, &pv.selection)
					return true
				}
				if ev.Button == 1 && pv.marquee.active() {
					pv.marquee.reset()
				}
			case ui.InputPointerMove:
				if pv.marquee.pressed && pv.marquee.kind == marqueeViewList {
					pv.marquee.curX = ev.X
					pv.marquee.curY = ev.Y
					if pv.marquee.updateDragThreshold(ev.Y) {
						applyListMarqueeSelection(pane, pv)
					}
					return true
				}
			case ui.InputPointerUp:
				if pv.marquee.pressed && pv.marquee.kind == marqueeViewList && ev.Button == 0 {
					wasDragging := pv.marquee.dragging
					combine := pv.marquee.combine
					if !ev.Canceled {
						pv.marquee.curX = ev.X
						pv.marquee.curY = ev.Y
						if wasDragging {
							applyListMarqueeSelection(pane, pv)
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
	pv.listRect = tbl.Bounds()
	if tbl.Changed() {
		pv.markSelectionDirty()
	}
	if pv.dragHoverFolderPath != nextOtherColHoverFolder {
		pv.dragHoverFolderPath = nextOtherColHoverFolder
		c.Invalidate()
	}

	// 点击表头排序变化时，激活该栏并交回 core 层统一重建排序快照
	if pv.sort != prevSort {
		v.state.SetSortPane(slotIdx, sortFieldFromColID(pv.sort.Column), !pv.sort.Descending)
	}

	// 双击或按回车打开当前行（行内重命名中不触发打开）
	if pane.RenamingPath == "" && tbl.Submitted() && pane.SelectedRow >= 0 && pane.SelectedRow < len(entries) {
		_ = v.state.OpenEntryInPane(slotIdx, entries[pane.SelectedRow])
	}
}

func entryIcon(kind fsops.EntryKind) icons.Name {
	switch kind {
	case fsops.KindFolder:
		return icons.Folder
	case fsops.KindApp:
		return icons.AppWindow
	case fsops.KindPDF:
		return icons.FilePDF
	case fsops.KindDoc:
		return icons.FileDoc
	case fsops.KindSpreadsheet:
		return icons.FileSheet
	case fsops.KindPresentation:
		return icons.Presentation
	case fsops.KindMarkdown:
		return icons.FileMarkdown
	case fsops.KindText:
		return icons.FileText
	case fsops.KindCode:
		return icons.FileCode
	case fsops.KindConfig:
		return icons.FileConfig
	case fsops.KindImage:
		return icons.Image
	case fsops.KindVideo:
		return icons.Film
	case fsops.KindAudio:
		return icons.Music
	case fsops.KindArchive:
		return icons.Archive
	case fsops.KindDiskImage:
		return icons.Disc
	case fsops.KindExecutable:
		return icons.Executable
	default:
		return icons.File
	}
}

func entryColor(pal *theme.Palette, kind fsops.EntryKind) ui.Color {
	switch kind {
	case fsops.KindFolder:
		return pal.FolderColor
	case fsops.KindApp:
		return pal.Accent
	case fsops.KindPDF:
		return pal.PDFColor
	case fsops.KindDoc:
		return pal.DocColor
	case fsops.KindSpreadsheet:
		return pal.SpreadsheetColor
	case fsops.KindPresentation:
		return pal.PresentationColor
	case fsops.KindMarkdown:
		return pal.MarkdownColor
	case fsops.KindText:
		return pal.TextColor
	case fsops.KindCode:
		return pal.CodeColor
	case fsops.KindConfig:
		return pal.ConfigColor
	case fsops.KindImage:
		return pal.ImageColor
	case fsops.KindVideo:
		return pal.VideoColor
	case fsops.KindAudio:
		return pal.AudioColor
	case fsops.KindArchive:
		return pal.ArchiveColor
	case fsops.KindDiskImage:
		return pal.DiskImageColor
	case fsops.KindExecutable:
		return pal.ExecutableColor
	default:
		return pal.TextMuted
	}
}

func entryKindLabel(lang i18n.Lang, kind fsops.EntryKind) string {
	switch kind {
	case fsops.KindFolder:
		return i18n.T(lang, i18n.KindFolder)
	case fsops.KindApp:
		return i18n.T(lang, i18n.KindApp)
	case fsops.KindPDF:
		return i18n.T(lang, i18n.KindPDF)
	case fsops.KindDoc:
		return i18n.T(lang, i18n.KindDoc)
	case fsops.KindSpreadsheet:
		return i18n.T(lang, i18n.KindSpreadsheet)
	case fsops.KindPresentation:
		return i18n.T(lang, i18n.KindPresentation)
	case fsops.KindMarkdown:
		return i18n.T(lang, i18n.KindMarkdown)
	case fsops.KindText:
		return i18n.T(lang, i18n.KindText)
	case fsops.KindCode:
		return i18n.T(lang, i18n.KindCode)
	case fsops.KindConfig:
		return i18n.T(lang, i18n.KindConfig)
	case fsops.KindImage:
		return i18n.T(lang, i18n.KindImage)
	case fsops.KindVideo:
		return i18n.T(lang, i18n.KindVideo)
	case fsops.KindAudio:
		return i18n.T(lang, i18n.KindAudio)
	case fsops.KindArchive:
		return i18n.T(lang, i18n.KindArchive)
	case fsops.KindDiskImage:
		return i18n.T(lang, i18n.KindDiskImage)
	case fsops.KindExecutable:
		return i18n.T(lang, i18n.KindExecutable)
	default:
		return i18n.T(lang, i18n.KindFile)
	}
}

func colIDFromSortField(f fsops.SortField) string {
	switch f {
	case fsops.SortModTime:
		return colIDModified
	case fsops.SortKind:
		return colIDKind
	case fsops.SortSize:
		return colIDSize
	default:
		return colIDName
	}
}

func sortFieldFromColID(id string) fsops.SortField {
	switch id {
	case colIDModified:
		return fsops.SortModTime
	case colIDKind:
		return fsops.SortKind
	case colIDSize:
		return fsops.SortSize
	default:
		return fsops.SortName
	}
}
