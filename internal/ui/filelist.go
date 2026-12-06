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
	colIDSize     = "size"
)

// renderFileList 基于 MyGo 原生虚拟化 ui.Table 渲染方案 A 的详细列表视图：
// 仅构建当前视口可见行，支持点击表头排序、拖拽调整列宽、单/多选、键盘上下选择与回车/双击打开。
func (v *AppView) renderFileList(c *ui.Context, pal *theme.Palette, pane *core.PaneState, pv *paneViewState) {
	lang := v.state.Lang
	entries := pane.Visible

	// 1. 首次加载中（尚未拿到任何条目时）
	if pane.Loading && len(entries) == 0 {
		ui.Column(c).
			Grow(1).
			MinHeight(0).
			AlignItems(ui.Center).
			Justify(ui.Center).
			Background(pal.CanvasBg).
			Children(func() {
				ui.Text(c, i18n.T(lang, i18n.LoadingDir)).
					FontSize(13).
					TextColor(pal.TextMuted)
			})
		return
	}

	// 2. 目录读取错误状态（如无权限、路径不存在）
	if pane.ErrMsg != "" {
		ui.Column(c).
			Grow(1).
			MinHeight(0).
			Padding(24).
			Gap(12).
			AlignItems(ui.Center).
			Justify(ui.Center).
			Background(pal.CanvasBg).
			Children(func() {
				ui.Text(c, i18n.T(lang, i18n.ReadDirError)).
					FontSize(14).
					Bold().
					TextColor(pal.TextPrimary)
				ui.Text(c, pane.ErrMsg).
					FontSize(12).
					TextColor(pal.TextMuted)
				if ui.Button(c, i18n.T(lang, i18n.Retry)).Clicked() {
					v.state.RefreshCurrent()
				}
			})
		return
	}

	// 3. 空目录或过滤后无匹配结果
	if len(entries) == 0 {
		msgKey := i18n.EmptyDir
		if pane.SearchQuery != "" {
			msgKey = i18n.EmptyFilterDir
		}
		ui.Column(c).
			Grow(1).
			MinHeight(0).
			AlignItems(ui.Center).
			Justify(ui.Center).
			Background(pal.CanvasBg).
			Children(func() {
				ui.Text(c, i18n.T(lang, msgKey)).
					FontSize(13).
					TextColor(pal.TextMuted)
			})
		return
	}

	// 4. 将 core 排序状态同步到表格排序描述符，并配置虚拟化表格句柄
	pv.sort = ui.SortOrder{
		Column:     colIDFromSortField(pane.SortBy),
		Descending: !pane.SortAsc,
	}
	prevSort := pv.sort

	pv.table.RowHeight = 36
	pv.table.SelectionColor = pal.AccentSoft
	pv.table.SelectionTextColor = pal.TextPrimary
	pv.table.KeepAccent = true
	pv.table.Selected = &pane.SelectedRow
	pv.table.Selection = &pv.selection
	pv.table.Sort = &pv.sort
	pv.table.Key = func(row int) any { return entries[row].Path }
	pv.table.Label = func(row int) string { return entries[row].Name }

	cols := []ui.TableColumn{
		{ID: colIDName, Title: i18n.T(lang, i18n.ColName), MinWidth: 200, Sortable: true},
		{ID: colIDModified, Title: i18n.T(lang, i18n.ColModified), Width: 152, MinWidth: 120, Sortable: true},
		{ID: colIDKind, Title: i18n.T(lang, i18n.ColKind), Width: 108, MinWidth: 80, Sortable: true},
		{ID: colIDSize, Title: i18n.T(lang, i18n.ColSize), Width: 96, MinWidth: 72, Align: ui.End, Sortable: true},
	}

	tbl := ui.Table(c.Key(pane.ID), &pv.table, cols, len(entries), func(row, col int) {
		entry := entries[row]
		switch col {
		case 0:
			rowBox := ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0)
			if entry.Hidden {
				rowBox.Opacity(0.62)
			}
			rowBox.Children(func() {
				ui.Icon(c, icons.Get(entryIcon(entry.Kind))).
					FontSize(15).
					TextColor(entryColor(pal, entry.Kind))
				nameTxt := ui.Text(c, entry.Name).
					FontSize(13).
					TextColor(pal.TextPrimary).
					SingleLine().
					Grow(1).
					MinWidth(0)
				if entry.IsDir {
					nameTxt.FontWeight(500)
				}
			})
		case 1:
			ui.Text(c, entry.ModTimeText).
				FontSize(12).
				TextColor(pal.TextSecondary).
				SingleLine()
		case 2:
			ui.Text(c, entryKindLabel(lang, entry.Kind)).
				FontSize(12).
				TextColor(pal.TextMuted).
				SingleLine()
		case 3:
			ui.Text(c, entry.SizeText).
				FontSize(12).
				TextColor(pal.TextSecondary).
				SingleLine()
		}
	}).Grow(1).MinHeight(0)

	// 点击表头排序变化时，交回 core 层统一重建排序快照
	if pv.sort != prevSort {
		v.state.SetSort(sortFieldFromColID(pv.sort.Column), !pv.sort.Descending)
	}

	// 双击或按回车打开当前行（文件夹进入，文件调用系统默认关联程序）
	if tbl.Submitted() && pane.SelectedRow >= 0 && pane.SelectedRow < len(entries) {
		_ = v.state.OpenEntry(entries[pane.SelectedRow])
	}
}

func entryIcon(kind fsops.EntryKind) icons.Name {
	switch kind {
	case fsops.KindFolder:
		return icons.Folder
	case fsops.KindCode:
		return icons.FileCode
	case fsops.KindImage:
		return icons.Image
	case fsops.KindArchive:
		return icons.Archive
	default:
		return icons.File
	}
}

func entryColor(pal *theme.Palette, kind fsops.EntryKind) ui.Color {
	switch kind {
	case fsops.KindFolder:
		return pal.FolderColor
	case fsops.KindCode:
		return pal.CodeColor
	case fsops.KindDoc:
		return pal.DocColor
	case fsops.KindImage:
		return pal.ImageColor
	case fsops.KindArchive:
		return pal.ArchiveColor
	default:
		return pal.TextMuted
	}
}

func entryKindLabel(lang i18n.Lang, kind fsops.EntryKind) string {
	switch kind {
	case fsops.KindFolder:
		return i18n.T(lang, i18n.KindFolder)
	case fsops.KindCode:
		return i18n.T(lang, i18n.KindCode)
	case fsops.KindDoc:
		return i18n.T(lang, i18n.KindDoc)
	case fsops.KindImage:
		return i18n.T(lang, i18n.KindImage)
	case fsops.KindArchive:
		return i18n.T(lang, i18n.KindArchive)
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
