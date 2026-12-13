package zfmui

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

// transferShowGraceDelay 同卷移动或小文件复制通常数十毫秒即结束，
// 在此宽限期内不在状态栏显现进度胶囊，避免瞬时闪现干扰视线。
const transferShowGraceDelay = 150 * time.Millisecond

// visibleTransferTasks 过滤出已超过延迟显现宽限期的进行中传输任务；
// 若仍有任务处于宽限期内，返回距离最早到期项的剩余时间以调度一次定时重绘。
func (v *AppView) visibleTransferTasks(now time.Time) (visible []core.TransferTask, nextWake time.Duration) {
	all := v.state.Transfers
	if len(all) == 0 {
		return nil, 0
	}

	allVisible := true
	for i := range all {
		started := all[i].StartedAt
		if started.IsZero() {
			continue
		}
		if elapsed := now.Sub(started); elapsed < transferShowGraceDelay {
			allVisible = false
			rem := transferShowGraceDelay - elapsed
			if nextWake == 0 || rem < nextWake {
				nextWake = rem
			}
		}
	}
	if allVisible {
		return all, 0
	}

	v.visibleTransfersBuf = v.visibleTransfersBuf[:0]
	for i := range all {
		started := all[i].StartedAt
		if started.IsZero() || now.Sub(started) >= transferShowGraceDelay {
			v.visibleTransfersBuf = append(v.visibleTransfersBuf, all[i])
		}
	}
	return v.visibleTransfersBuf, nextWake
}

func transferTaskTitle(lang i18n.Lang, t core.TransferTask) string {
	if t.Extract {
		name := t.Title
		if name == "" {
			name = t.CurrentName
		}
		return fmt.Sprintf(i18n.T(lang, i18n.TransferExtractingSingle), name)
	}
	if t.ItemCount > 1 {
		if t.Move {
			return fmt.Sprintf(i18n.T(lang, i18n.TransferMovingMulti), t.ItemCount)
		}
		return fmt.Sprintf(i18n.T(lang, i18n.TransferCopyingMulti), t.ItemCount)
	}
	name := t.Title
	if name == "" {
		name = t.CurrentName
	}
	if t.Move {
		return fmt.Sprintf(i18n.T(lang, i18n.TransferMovingSingle), name)
	}
	return fmt.Sprintf(i18n.T(lang, i18n.TransferCopyingSingle), name)
}

func formatTransferPercent(p float64) string {
	if p < 0 {
		return ""
	}
	pct := int(math.Round(p * 100))
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return strconv.Itoa(pct) + "%"
}

// renderStatusTransferProgress 在底部状态栏渲染紧凑传输进度胶囊，并挂载向上弹出的轻量详情 Popover。
// 返回 true 表示当前帧渲染了进度胶囊，供状态栏决定是否绘制相邻分隔线。
func (v *AppView) renderStatusTransferProgress(c *ui.Context, pal *theme.Palette) bool {
	tasks, nextWake := v.visibleTransferTasks(time.Now())
	if nextWake > 0 {
		c.After(nextWake)
	}
	if len(tasks) == 0 {
		v.transferPopoverOpen = false
		return false
	}

	lang := v.state.Lang
	aggProgress := core.AggregateTransferProgress(tasks)
	pctText := formatTransferPercent(aggProgress)

	var summaryLabel string
	singleCanceling := len(tasks) == 1 && tasks[0].Canceling
	switch {
	case len(tasks) > 1:
		summaryLabel = fmt.Sprintf(i18n.T(lang, i18n.TransferMultiSummary), len(tasks))
	case singleCanceling:
		summaryLabel = i18n.T(lang, i18n.TransferCanceling)
	default:
		summaryLabel = transferTaskTitle(lang, tasks[0])
	}

	borderColor := pal.Border
	if v.transferPopoverOpen {
		borderColor = pal.AccentBorder
	}

	var cancelID uint64
	pill := ui.Row(c.Key("status-transfer-pill")).
		Height(24).
		Radius(6).
		AlignItems(ui.Center).
		Background(pal.SurfaceBg).
		Border(1, borderColor).
		MinWidth(0).
		Shrink(1)
	if len(tasks) == 1 && !singleCanceling {
		pill.Padding(0, 3, 0, 0)
	}

	pill.Children(func() {
		toggleBtn := ui.ButtonBase(c.Key("status-transfer-toggle")).
			Height(22).
			Padding(0, 8).
			Gap(7).
			Radius(5).
			AlignItems(ui.Center).
			Cursor(ui.CursorPointer).
			MinWidth(0).
			Label(summaryLabel)
		if toggleBtn.Pressed() {
			toggleBtn.Background(pal.SurfaceActive)
		} else if toggleBtn.Hovered() {
			toggleBtn.Background(pal.SurfaceHover)
		}
		toggleBtn.Children(func() {
			ui.Progress(c.Key("status-transfer-bar"), aggProgress).
				Width(46).
				Height(4).
				Radius(2).
				TextColor(pal.Accent).
				Background(pal.BorderStrong).
				Shrink(0)

			ui.Text(c, summaryLabel).
				FontSize(12).
				TextColor(pal.TextPrimary).
				SingleLine().
				TruncateMiddle().
				MaxWidth(168).
				MinWidth(0)

			if !singleCanceling {
				if pctText != "" {
					// 固定百分比槽宽 + 等宽数字（tnum）右对齐，避免 1% -> 23% -> 100% 变化时
					// 导致整个胶囊与文件名来回左右跳动闪烁。
					ui.Text(c, pctText).
						FontSize(12).
						FontWeight(500).
						TextColor(pal.Accent).
						FontFeatures("tnum").
						Width(36).
						TextAlign(ui.End).
						SingleLine().
						Shrink(0)
				} else {
					ui.Text(c, i18n.T(lang, i18n.TransferPreparing)).
						FontSize(11).
						TextColor(pal.TextMuted).
						SingleLine().
						Shrink(0)
				}
			}
		})
		if toggleBtn.Clicked() {
			v.transferPopoverOpen = !v.transferPopoverOpen
		}

		// 单任务时在胶囊右侧提供快捷取消按钮；多任务时避免误取消全部，引导在 Popover 内按项取消
		if len(tasks) == 1 && !singleCanceling {
			cancelBtn := ui.ButtonBase(c.Key("status-transfer-cancel")).
				Width(18).
				Height(18).
				Radius(4).
				AlignItems(ui.Center).
				Justify(ui.Center).
				Shrink(0).
				Cursor(ui.CursorPointer).
				Label(i18n.T(lang, i18n.TransferCancel)).
				Tooltip(i18n.T(lang, i18n.TransferCancel))
			iconColor := pal.TextMuted
			if cancelBtn.Pressed() {
				cancelBtn.Background(pal.DangerSoft)
				iconColor = pal.Danger
			} else if cancelBtn.Hovered() {
				cancelBtn.Background(pal.SurfaceActive)
				iconColor = pal.Danger
			}
			cancelBtn.Children(func() {
				ui.Icon(c, icons.Get(icons.Close)).FontSize(10).TextColor(iconColor)
			})
			if cancelBtn.Clicked() {
				cancelID = tasks[0].ID
			}
		}
	})

	// 向上弹出轻量任务详情 Popover（零历史记录、零暂停复杂度，全部任务结束后自动收起）
	ui.PopoverBase(c.Key("transfer-popover"), pill, &v.transferPopoverOpen, func(panel ui.Element) {
		shadowAlpha := float32(0.18)
		if pal.Dark {
			shadowAlpha = 0.38
		}
		headerTitle := i18n.T(lang, i18n.TransferPopoverTitle)
		if len(tasks) > 1 {
			headerTitle = fmt.Sprintf("%s (%d)", headerTitle, len(tasks))
		}

		panel.AttachTo(pill, ui.AnchorTopEnd, ui.AnchorBottomEnd).
			MarginBottom(8).
			Width(328).
			Radius(10).
			Background(pal.CanvasBg).
			Border(1, pal.BorderStrong).
			Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, shadowAlpha)).
			Children(func() {
				ui.Column(c).FillWidth().AlignItems(ui.Stretch).Children(func() {
					// 顶部标题栏（收起浮层直接点击底栏胶囊、点击外部空白或按 Esc，不放关闭 × 避免与下方取消传输 × 混淆）
					ui.Row(c).
						Padding(9, 12, 8, 12).
						AlignItems(ui.Center).
						BorderWidth(0, 0, 1, 0).
						BorderColor(pal.Border).
						Children(func() {
							ui.Text(c, headerTitle).
								FontSize(12).
								FontWeight(600).
								TextColor(pal.TextPrimary).
								SingleLine()
						})

					// 任务列表（最多 260px 高，超出可顺滑滚动）
					ui.Scroll(c.Key("transfer-popover-scroll")).
						MaxHeight(260).
						TrackScroll(&v.transferPopoverScroll).
						Children(func() {
							ui.Column(c).
								FillWidth().
								Padding(10, 12).
								Gap(12).
								AlignItems(ui.Stretch).
								Children(func() {
									for _, task := range tasks {
										if v.renderTransferPopoverItem(c, pal, lang, task) {
											cancelID = task.ID
										}
									}
								})
						})
				})
			})
	})

	if cancelID != 0 {
		v.state.CancelTransfer(cancelID)
	}
	return true
}

// renderTransferPopoverItem 渲染 Popover 中的单条传输任务详情，返回 true 表示用户点击了该项取消按钮。
func (v *AppView) renderTransferPopoverItem(c *ui.Context, pal *theme.Palette, lang i18n.Lang, task core.TransferTask) bool {
	canceled := false
	title := transferTaskTitle(lang, task)
	pct := task.Progress()
	pctText := formatTransferPercent(pct)
	if task.Canceling {
		pctText = i18n.T(lang, i18n.TransferCanceling)
	} else if pctText == "" {
		pctText = i18n.T(lang, i18n.TransferPreparing)
	}

	ui.Column(c.Key(fmt.Sprintf("transfer-item-%d", task.ID))).
		FillWidth().
		Gap(5).
		AlignItems(ui.Stretch).
		Children(func() {
			// 第一行：任务标题 + 百分比 + 单项取消按钮
			ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
				ui.Text(c, title).
					FontSize(12).
					FontWeight(500).
					TextColor(pal.TextPrimary).
					SingleLine().
					TruncateMiddle().
					Grow(1).
					MinWidth(0)

				pctColor := pal.TextSecondary
				pctNode := ui.Text(c, pctText).
					FontSize(11).
					FontWeight(500).
					SingleLine().
					Shrink(0)
				if !task.Canceling && pct >= 0 {
					pctColor = pal.Accent
					pctNode.FontFeatures("tnum").Width(34).TextAlign(ui.End)
				}
				pctNode.TextColor(pctColor)

				if !task.Canceling {
					btn := ui.ButtonBase(c.Key(fmt.Sprintf("transfer-item-cancel-%d", task.ID))).
						Width(18).
						Height(18).
						Radius(4).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Shrink(0).
						Cursor(ui.CursorPointer).
						Label(i18n.T(lang, i18n.TransferCancel)).
						Tooltip(i18n.T(lang, i18n.TransferCancel))
					iconColor := pal.TextMuted
					if btn.Pressed() {
						btn.Background(pal.DangerSoft)
						iconColor = pal.Danger
					} else if btn.Hovered() {
						btn.Background(pal.SurfaceHover)
						iconColor = pal.Danger
					}
					btn.Children(func() {
						ui.Icon(c, icons.Get(icons.Close)).FontSize(10).TextColor(iconColor)
					})
					if btn.Clicked() {
						canceled = true
					}
				}
			})

			// 第二行：全宽细进度条
			ui.Progress(c.Key(fmt.Sprintf("transfer-item-bar-%d", task.ID)), pct).
				FillWidth().
				Height(4).
				Radius(2).
				TextColor(pal.Accent).
				Background(pal.BorderStrong)

			// 第三行：左侧已传/总量与速率，右侧目标目录（批量任务时优先展示当前子文件名）
			leftMeta := formatTransferBytesMeta(lang, task)
			rightMeta := formatTransferContextMeta(task)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.SpaceBetween).MinWidth(0).Children(func() {
				if leftMeta != "" {
					ui.Text(c, leftMeta).
						FontSize(11).
						TextColor(pal.TextSecondary).
						FontFeatures("tnum").
						SingleLine().
						Shrink(0)
				}
				if rightMeta != "" {
					ui.Text(c, rightMeta).
						FontSize(11).
						TextColor(pal.TextMuted).
						SingleLine().
						TruncateMiddle().
						MinWidth(0)
				}
			})
		})

	return canceled
}

func formatTransferBytesMeta(lang i18n.Lang, task core.TransferTask) string {
	if task.Canceling {
		return i18n.T(lang, i18n.TransferCanceling)
	}
	if task.Phase == fsops.TransferPhasePreparing {
		if task.TotalItems > 0 {
			return fmt.Sprintf("%s · %d %s", i18n.T(lang, i18n.TransferPreparing), task.TotalItems, i18n.T(lang, i18n.ItemsUnit))
		}
		return i18n.T(lang, i18n.TransferPreparing)
	}

	var base string
	switch {
	case task.TotalBytes > 0:
		base = fsops.FormatSize(task.DoneBytes) + " / " + fsops.FormatSize(task.TotalBytes)
	case task.TotalItems > 0:
		base = fmt.Sprintf("%d / %d %s", task.DoneItems, task.TotalItems, i18n.T(lang, i18n.ItemsUnit))
	}
	if task.BytesPerSec >= 1 {
		speed := fsops.FormatSize(int64(task.BytesPerSec)) + "/s"
		if base != "" {
			return base + " · " + speed
		}
		return speed
	}
	return base
}

func formatTransferContextMeta(task core.TransferTask) string {
	dest := ""
	if task.DestName != "" {
		dest = "→ " + task.DestName
	}
	if task.ItemCount > 1 && task.CurrentName != "" && task.CurrentName != task.Title {
		if dest != "" {
			return task.CurrentName + " · " + dest
		}
		return task.CurrentName
	}
	return dest
}
