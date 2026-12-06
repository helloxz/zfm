package zfmui

import (
	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/theme"
)

const (
	gridMinCardWidth float32 = 128
	gridCardHeight   float32 = 116
)

// renderFileGrid 基于 MyGo 原生虚拟化 ui.GridView 渲染方案 A 的网格视图：
// 按窗口宽度自动计算列数、仅构建可视区卡片，并与详细列表视图共享选中态（SelectedRow / selection）。
func (v *AppView) renderFileGrid(c *ui.Context, pal *theme.Palette, pane *core.PaneState, pv *paneViewState) {
	lang := v.state.Lang
	entries := pane.Visible

	pv.grid.Selected = &pane.SelectedRow
	pv.grid.Selection = &pv.selection
	pv.grid.Key = func(i int) any { return entries[i].Path }
	pv.grid.Label = func(i int) string { return entries[i].Name }

	grid := ui.GridView(c.Key(pane.ID), &pv.grid, len(entries), gridMinCardWidth, gridCardHeight, func(i int) {
		entry := entries[i]
		card := ui.Column(c).
			Fill().
			MinWidth(0).
			Clip().
			Padding(10, 8, 8, 8).
			Gap(6).
			AlignItems(ui.Center).
			Justify(ui.Center).
			ContextMenu(func(m *ui.Menu) {
				if !pv.selection.Has(entry.Path) {
					pv.selection.Clear()
					pv.selection.Add(entry.Path)
					pane.SelectedRow = i
				}
				v.buildEntryMenu(m, pane, pv, i)
			})
		if v.state.IsCutPath(entry.Path) {
			card.Opacity(0.48)
		} else if entry.Hidden {
			card.Opacity(0.62)
		}

		card.Children(func() {
			// 大号语义图标容器（44x44 圆角轻底板）
			ui.Box(c).
				Width(44).
				Height(44).
				Radius(10).
				Background(pal.SurfaceBg).
				AlignItems(ui.Center).
				Justify(ui.Center).
				Shrink(0).
				Children(func() {
					ui.Icon(c, icons.Get(entryIcon(entry.Kind))).
						FontSize(24).
						TextColor(entryColor(pal, entry.Kind))
				})

			// 文件名或行内重命名输入框（FillWidth + MinWidth(0) + Clip 防止超长无空格英文/数字溢出卡片）
			if pane.RenamingPath == entry.Path {
				ui.Row(c).FillWidth().MinWidth(0).Children(func() {
					v.renderRenameInput(c, pal, pane, pv, true)
				})
			} else {
				nameTxt := ui.Text(c, entry.Name).
					FillWidth().
					MinWidth(0).
					FontSize(12).
					TextColor(pal.TextPrimary).
					TextAlign(ui.Center).
					MaxLines(2).
					TruncateMiddle()
				if entry.IsDir {
					nameTxt.FontWeight(500)
				}
			}

			// 轻量元信息：文件夹显示类型，文件显示预格式化大小
			meta := entry.SizeText
			if entry.IsDir {
				meta = entryKindLabel(lang, entry.Kind)
			}
			ui.Text(c, meta).
				FillWidth().
				MinWidth(0).
				FontSize(11).
				TextColor(pal.TextMuted).
				TextAlign(ui.Center).
				SingleLine()
		})
	}).Padding(10, 14).Grow(1).MinHeight(0).TrackScroll(&pv.gridScroll).ContextMenu(v.buildBackgroundMenu)

	// 双击或按回车打开当前卡片（行内重命名中不触发打开）
	if pane.RenamingPath == "" && grid.Submitted() && pane.SelectedRow >= 0 && pane.SelectedRow < len(entries) {
		_ = v.state.OpenEntry(entries[pane.SelectedRow])
	}
}
