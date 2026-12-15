package zfmui

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/fsops"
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

// renderEmptyTrashConfirmModal 渲染「清空废纸篓/回收站」二次确认弹窗：
// 与单项永久删除确认弹窗分开，明确展示将永久删除的项目数量与不可恢复提示。
func (v *AppView) renderEmptyTrashConfirmModal(c *ui.Context, pal *theme.Palette) {
	lang := v.state.Lang
	count := v.state.EmptyTrashConfirmCount

	ui.Modal(c, &v.state.EmptyTrashConfirmOpen, func() {
		desc := i18n.T(lang, i18n.EmptyTrashConfirmOne)
		if count != 1 {
			desc = fmt.Sprintf(i18n.T(lang, i18n.EmptyTrashConfirmMany), count)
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

					ui.Text(c, i18n.T(lang, i18n.EmptyTrashConfirmTitle)).
						FontSize(14).
						Bold().
						TextColor(pal.TextPrimary).
						SingleLine()
				})

				ui.Text(c, desc).
					FontSize(12).
					TextColor(pal.TextSecondary)

				ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Padding(4, 0, 0, 0).Children(func() {
					if ui.Button(c.Key("empty-trash-cancel"), i18n.T(lang, i18n.Cancel)).Clicked() {
						v.state.CancelEmptyTrash()
					}

					okLabel := i18n.T(lang, i18n.EmptyTrashConfirmOK)
					okBtn := ui.ButtonBase(c.Key("empty-trash-confirm")).
						Height(30).
						Padding(0, 14).
						Radius(7).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Cursor(ui.CursorPointer).
						Background(pal.Danger).
						Label(okLabel)
					if okBtn.Hovered() {
						okBtn.Opacity(0.9)
					}
					okBtn.Children(func() {
						ui.Text(c, okLabel).
							FontSize(12).
							FontWeight(500).
							TextColor(pal.AccentText).
							SingleLine()
					})
					if okBtn.Clicked() {
						v.state.ConfirmEmptyTrash()
					}
				})
			})
	})

	// 通过 Esc、遮罩或取消按钮关闭后，立即清理确认计数等会话状态。
	if !v.state.EmptyTrashConfirmOpen && v.state.EmptyTrashConfirmCount != 0 {
		v.state.CancelEmptyTrash()
	}
}

// renderRunConfirmModal 渲染「设为可执行并运行」的二次确认弹窗：
// Linux 白名单内的可执行包（.appimage/.run/.bin）缺少执行位时，必须先明确告知会改动文件权限，
// 用户确认后才补齐执行位并运行，避免静默修改用户文件。
func (v *AppView) renderRunConfirmModal(c *ui.Context, pal *theme.Palette) {
	lang := v.state.Lang

	ui.Modal(c, &v.state.RunConfirmOpen, func() {
		name := v.state.RunConfirmName
		if name == "" && v.state.RunConfirmPath != "" {
			name = filepath.Base(v.state.RunConfirmPath)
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
						Background(pal.AccentSoft).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Shrink(0).
						Children(func() {
							ui.Icon(c, icons.Get(icons.Executable)).FontSize(16).TextColor(pal.Accent)
						})

					ui.Text(c, i18n.T(lang, i18n.ConfirmRunTitle)).
						FontSize(14).
						Bold().
						TextColor(pal.TextPrimary).
						SingleLine()
				})

				ui.Text(c, fmt.Sprintf(i18n.T(lang, i18n.ConfirmRunDesc), name)).
					FontSize(12).
					TextColor(pal.TextSecondary)

				ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Padding(4, 0, 0, 0).Children(func() {
					if ui.Button(c.Key("confirm-run-cancel"), i18n.T(lang, i18n.Cancel)).Clicked() {
						v.state.CancelRunExecutable()
					}

					okLabel := i18n.T(lang, i18n.ConfirmRunOK)
					okBtn := ui.ButtonBase(c.Key("confirm-run-ok")).
						Height(30).
						Padding(0, 14).
						Radius(7).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Cursor(ui.CursorPointer).
						Background(pal.Accent).
						Label(okLabel)
					if okBtn.Hovered() {
						okBtn.Opacity(0.9)
					}
					okBtn.Children(func() {
						ui.Text(c, okLabel).
							FontSize(12).
							FontWeight(500).
							TextColor(pal.AccentText).
							SingleLine()
					})
					if okBtn.Clicked() {
						v.state.ConfirmRunExecutable()
					}
				})
			})
	})

	// 弹窗通过 Esc、遮罩或取消按钮关闭后，立即释放会话数据
	if !v.state.RunConfirmOpen {
		v.state.CancelRunExecutable()
	}
}

// renderConflictModal 渲染跨目录复制/移动遇到同名项目时的汇总确认弹窗：
// 单文件提供「取消 / 保留两者 / 替换」，多文件批量操作额外提供「跳过冲突」与「全部替换」。
func (v *AppView) renderConflictModal(c *ui.Context, pal *theme.Palette) {
	lang := v.state.Lang
	sess := &v.state.TransferConflict
	wasOpen := sess.Open

	ui.Modal(c, &sess.Open, func() {
		conflicts := sess.Conflicts
		if len(conflicts) == 0 {
			return
		}
		var desc string
		if len(conflicts) == 1 {
			desc = fmt.Sprintf(i18n.T(lang, i18n.ConflictDescSingle), conflicts[0])
		} else {
			desc = fmt.Sprintf(i18n.T(lang, i18n.ConflictDescMulti), len(conflicts), conflicts[0])
		}
		multiSource := len(sess.Sources) > 1
		replaceKey := i18n.ConflictReplace
		if len(conflicts) > 1 {
			replaceKey = i18n.ConflictReplaceAll
		}

		ui.Column(c).
			Width(420).
			Gap(14).
			AlignItems(ui.Stretch).
			Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Box(c).
						Width(32).
						Height(32).
						Radius(8).
						Background(pal.AccentSoft).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Shrink(0).
						Children(func() {
							ui.Icon(c, icons.Get(icons.Copy)).FontSize(16).TextColor(pal.Accent)
						})

					ui.Text(c, i18n.T(lang, i18n.ConflictTitle)).
						FontSize(14).
						Bold().
						TextColor(pal.TextPrimary).
						SingleLine()
				})

				ui.Text(c, desc).
					FontSize(12).
					TextColor(pal.TextSecondary)

				ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Padding(4, 0, 0, 0).Children(func() {
					if ui.Button(c.Key("conflict-cancel"), i18n.T(lang, i18n.Cancel)).Clicked() {
						v.state.CancelTransferConflict()
					}
					if multiSource {
						if ui.Button(c.Key("conflict-skip"), i18n.T(lang, i18n.ConflictSkip)).Clicked() {
							v.state.ResolveTransferConflict(fsops.ConflictSkip)
						}
					}
					if ui.Button(c.Key("conflict-keep-both"), i18n.T(lang, i18n.ConflictKeepBoth)).Clicked() {
						v.state.ResolveTransferConflict(fsops.ConflictKeepBoth)
					}

					repLabel := i18n.T(lang, replaceKey)
					repBtn := ui.ButtonBase(c.Key("conflict-replace")).
						Height(30).
						Padding(0, 14).
						Radius(7).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Cursor(ui.CursorPointer).
						Background(pal.Danger).
						Label(repLabel)
					if repBtn.Hovered() {
						repBtn.Opacity(0.9)
					}
					repBtn.Children(func() {
						ui.Text(c, repLabel).
							FontSize(12).
							FontWeight(500).
							TextColor(pal.AccentText).
							SingleLine()
					})
					if repBtn.Clicked() {
						v.state.ResolveTransferConflict(fsops.ConflictReplace)
					}
				})
			})
	})

	// 若用户通过 Esc 或点击遮罩关闭了弹窗，顺手释放会话切片引用
	if wasOpen && !sess.Open {
		v.state.CancelTransferConflict()
	}
}
