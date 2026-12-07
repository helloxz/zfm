package zfmui

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

// renderDeleteConfirmModal 渲染“永久删除”的二次确认弹窗，防止用户误删不可恢复文件。
func (v *AppView) renderDeleteConfirmModal(c *ui.Context, pal *theme.Palette) {
	lang := v.state.Lang
	targets := v.state.DeleteConfirmPaths
	names := v.state.DeleteConfirmNames

	ui.Modal(c, &v.state.DeleteConfirmOpen, func() {
		var desc string
		if len(targets) == 1 {
			displayName := filepath.Base(targets[0])
			if len(names) == 1 && names[0] != "" {
				displayName = names[0]
			}
			desc = fmt.Sprintf("“%s” %s", displayName, i18n.T(lang, i18n.ConfirmDeleteSingle))
		} else {
			desc = fmt.Sprintf("%d %s", len(targets), i18n.T(lang, i18n.ConfirmDeleteMulti))
		}

		ui.Column(c).
			Width(360).
			Gap(14).
			AlignItems(ui.Stretch).
			Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Box(c).
						Width(32).
						Height(32).
						Radius(8).
						Background(pal.DangerSoft).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Shrink(0).
						Children(func() {
							ui.Icon(c, icons.Get(icons.Trash)).FontSize(16).TextColor(pal.Danger)
						})

					ui.Text(c, i18n.T(lang, i18n.ConfirmDeleteTitle)).
						FontSize(14).
						Bold().
						TextColor(pal.TextPrimary).
						SingleLine()
				})

				ui.Text(c, desc).
					FontSize(12).
					TextColor(pal.TextSecondary)

				ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Padding(4, 0, 0, 0).Children(func() {
					if ui.Button(c.Key("confirm-delete-cancel"), i18n.T(lang, i18n.Cancel)).Clicked() {
						v.state.CancelPermanentDelete()
					}

					delBtn := ui.ButtonBase(c.Key("confirm-delete-ok")).
						Height(30).
						Padding(0, 14).
						Radius(7).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Cursor(ui.CursorPointer).
						Background(pal.Danger).
						Label(i18n.T(lang, i18n.DeletePermanently))
					if delBtn.Hovered() {
						delBtn.Opacity(0.9)
					}
					delBtn.Children(func() {
						ui.Text(c, i18n.T(lang, i18n.DeletePermanently)).
							FontSize(12).
							FontWeight(500).
							TextColor(pal.AccentText).
							SingleLine()
					})
					if delBtn.Clicked() {
						v.state.ConfirmPermanentDelete()
					}
				})
			})
	})
}
