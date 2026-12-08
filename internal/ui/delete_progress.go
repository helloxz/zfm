package zfmui

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

// deleteShowGraceDelay 与传输胶囊保持一致的延迟显现宽限期：
// 单个小文件通常数十毫秒即删完，无需在状态栏闪现进度，避免干扰视线。
const deleteShowGraceDelay = 150 * time.Millisecond

// visibleDeleteTasks 过滤出已超过延迟显现宽限期的进行中永久删除任务；
// 若仍有任务处于宽限期内，返回距离最早到期项的剩余时间以调度一次定时重绘。
func (v *AppView) visibleDeleteTasks(now time.Time) (visible []core.DeleteTask, nextWake time.Duration) {
	all := v.state.Deletes
	if len(all) == 0 {
		return nil, 0
	}

	allVisible := true
	for i := range all {
		started := all[i].StartedAt
		if started.IsZero() {
			continue
		}
		if elapsed := now.Sub(started); elapsed < deleteShowGraceDelay {
			allVisible = false
			rem := deleteShowGraceDelay - elapsed
			if nextWake == 0 || rem < nextWake {
				nextWake = rem
			}
		}
	}
	if allVisible {
		return all, 0
	}

	v.visibleDeletesBuf = v.visibleDeletesBuf[:0]
	for i := range all {
		started := all[i].StartedAt
		if started.IsZero() || now.Sub(started) >= deleteShowGraceDelay {
			v.visibleDeletesBuf = append(v.visibleDeletesBuf, all[i])
		}
	}
	return v.visibleDeletesBuf, nextWake
}

// renderStatusDeleteProgress 在底部状态栏渲染「正在永久删除」胶囊。
// 一期不提供取消与详情浮层：永久删除一旦开始无法安全中断（os.RemoveAll 内部无检查点），
// 胶囊只负责让用户看到操作仍在进行，避免误以为未生效而重复确认。
// 返回 true 表示当前帧渲染了胶囊，供状态栏决定是否绘制相邻分隔线。
func (v *AppView) renderStatusDeleteProgress(c *ui.Context, pal *theme.Palette) bool {
	tasks, nextWake := v.visibleDeleteTasks(time.Now())
	if nextWake > 0 {
		c.After(nextWake)
	}
	if len(tasks) == 0 {
		return false
	}

	lang := v.state.Lang
	total, done := 0, 0
	current := ""
	for i := range tasks {
		total += tasks[i].Count
		done += tasks[i].Done
		if tasks[i].Current != "" {
			current = tasks[i].Current
		}
	}

	// 单条目删除无法估算内部进度，退化为不确定进度条；批量删除按顶层条目计数展示百分比。
	label := fmt.Sprintf(i18n.T(lang, i18n.DeleteInProgressMulti), total)
	if len(tasks) == 1 && tasks[0].Count <= 1 && current != "" {
		label = fmt.Sprintf(i18n.T(lang, i18n.DeleteInProgressSingle), current)
	}
	pct := -1.0
	if len(tasks) == 1 {
		pct = tasks[0].Progress()
	} else if total > 1 && done > 0 {
		pct = float64(done) / float64(total)
	}

	ui.Row(c.Key("status-delete-pill")).
		Height(24).
		Radius(6).
		AlignItems(ui.Center).
		Background(pal.SurfaceBg).
		Border(1, pal.Border).
		MinWidth(0).
		Shrink(1).
		Children(func() {
			ui.Row(c).
				Height(22).
				Padding(0, 8).
				Gap(7).
				AlignItems(ui.Center).
				MinWidth(0).
				Children(func() {
					ui.Progress(c.Key("status-delete-bar"), pct).
						Width(46).
						Height(4).
						Radius(2).
						TextColor(pal.Accent).
						Background(pal.BorderStrong).
						Shrink(0)

					ui.Text(c, label).
						FontSize(12).
						TextColor(pal.TextPrimary).
						SingleLine().
						TruncateMiddle().
						MaxWidth(168).
						MinWidth(0)

					if total > 1 && done > 0 {
						// 等宽数字 + 固定不换行，避免计数变化导致胶囊宽度左右跳动
						ui.Text(c, fmt.Sprintf("%d/%d", done, total)).
							FontSize(11).
							FontWeight(500).
							TextColor(pal.Accent).
							FontFeatures("tnum").
							Shrink(0)
					}
				})
		})
	return true
}
