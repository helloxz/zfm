package zfmui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/applog"
	"zfm/internal/i18n"
	"zfm/internal/platform"
	"zfm/internal/theme"
)

// 日志弹窗的固定尺寸与上限：单次只渲染最近的有限条目，避免长期运行后逐帧构建上千节点。
const (
	logsModalWidth  = 560
	logsModalHeight = 520
	logsRowLimit    = 200
	// logsRefreshInterval 是弹窗打开期间的重绘间隔，用于感知后台操作产生的新日志。
	logsRefreshInterval = time.Second
	// logsClearArmWindow 是「再次点击清除」的确认窗口：超时自动还原，避免长期处于可误点状态。
	logsClearArmWindow = 3 * time.Second
)

// logsFilter 是日志弹窗的筛选维度。
type logsFilter uint8

const (
	logsFilterAll logsFilter = iota
	logsFilterOps
	logsFilterErrors
)

// logsViewState 保存日志弹窗的纯界面态：快照、筛选、预格式化行文案与滚动位置。
// 快照与行文案只在 applog 版本号、语言或筛选变化时重建，渲染帧内不做文件 I/O 与重复格式化。
type logsViewState struct {
	revision uint64
	lang     i18n.Lang
	langSet  bool
	entries  []applog.Entry
	visible  []applog.Entry
	titles   []string
	statuses []string
	tones    []uint8
	filter   logsFilter
	// clearArmed 表示「清除日志」已进入二次确认态：只有窗口期内再次点击才会真正删除。
	clearArmed   bool
	clearArmedAt time.Time
	scroll       ui.ScrollState
}

// 状态文案的色调：操作成功用次要色，部分完成/取消用强调色，失败用危险色。
const (
	logsToneMuted uint8 = iota
	logsToneAccent
	logsToneDanger
)

// openLogs 从菜单入口打开日志弹窗，并直接定位到指定筛选（默认「操作」）。
func (v *AppView) openLogs(filter logsFilter) {
	v.logs.filter = filter
	// 强制下一次刷新重建快照与筛选结果，避免沿用上一次打开时的缓存。
	v.logs.langSet = false
	v.state.OpenLogs()
}

// renderLogsModal 渲染本地日志弹窗：错误与复制/移动/删除的操作概要。
// 数据来自 applog 的内存环形缓冲（启动时已预热历史记录），因此打开即读、零磁盘 I/O。
func (v *AppView) renderLogsModal(c *ui.Context, pal *theme.Palette) {
	lang := v.state.Lang

	if v.state.LogsOpen {
		v.refreshLogsSnapshot(lang)
		// 弹窗打开期间每秒唤醒一次，让后台操作产生的新日志能自动出现。
		c.After(logsRefreshInterval)
	} else if v.logs.revision != 0 {
		// 关闭后丢弃快照，避免长期占用内存；下次打开重新读取。
		v.resetLogsView()
	}

	ui.Modal(c, &v.state.LogsOpen, func() {
		ui.Column(c).
			Width(logsModalWidth).
			Height(logsModalHeight).
			Gap(12).
			AlignItems(ui.Stretch).
			Children(func() {
				// 标题栏：标题 + 关闭（与下方筛选区之间留出间距，避免边框与分割线重合）
				ui.Row(c).
					AlignItems(ui.Center).
					Justify(ui.SpaceBetween).
					BorderWidth(0, 0, 1, 0).
					BorderColor(pal.Border).
					Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, icons.Get(icons.FileText)).FontSize(14).TextColor(pal.TextSecondary)
							ui.Text(c, i18n.T(lang, i18n.Logs)).
								FontSize(14).
								Bold().
								TextColor(pal.TextPrimary).
								SingleLine()
						})
						if iconButton(c.Key("logs-close"), pal, icons.Close, i18n.T(lang, i18n.Close), 26, false) {
							v.state.CloseLogs()
						}
					})

				// 筛选：全部 / 操作 / 错误
				ui.Row(c).
					Padding(3).
					Gap(3).
					Radius(8).
					Background(pal.SurfaceBg).
					Border(1, pal.Border).
					Shrink(0).
					Children(func() {
						v.renderLogsFilter(c, pal, i18n.LogsFilterAll, logsFilterAll)
						v.renderLogsFilter(c, pal, i18n.LogsFilterOps, logsFilterOps)
						v.renderLogsFilter(c, pal, i18n.LogsFilterErrors, logsFilterErrors)
					})

				v.renderLogsList(c, pal, lang)

				// 底栏：动作统一靠右，与列表之间保留间距。
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Grow(1)
					if logsTextButton(c, pal, "logs-open-dir", i18n.T(lang, i18n.LogsOpenDir), false) {
						v.disarmLogsClear()
						if dir := applog.Dir(); dir != "" {
							v.state.OpenIn(platform.OpenTargetFileManager, dir)
						}
					}
					v.renderLogsClearButton(c, pal, lang)
				})
			})
	})
}

// refreshLogsSnapshot 在日志版本号 / 语言变化时重建快照，筛选变化时重建可见集。
func (v *AppView) refreshLogsSnapshot(lang i18n.Lang) {
	rev := applog.Revision()
	dirty := rev != v.logs.revision || !v.logs.langSet || v.logs.lang != lang
	if dirty {
		v.logs.revision = rev
		v.logs.lang = lang
		v.logs.langSet = true
		v.logs.entries = applog.Recent(logsRowLimit)
	}
	if dirty {
		v.rebuildLogsVisible()
	}
}

// rebuildLogsVisible 按当前筛选重建可见条目与预格式化文案（最多 200 条）。
func (v *AppView) rebuildLogsVisible() {
	lang := v.logs.lang
	v.logs.visible = v.logs.visible[:0]
	v.logs.titles = v.logs.titles[:0]
	v.logs.statuses = v.logs.statuses[:0]
	v.logs.tones = v.logs.tones[:0]
	for _, e := range v.logs.entries {
		if !v.logs.filter.matches(e) {
			continue
		}
		v.logs.visible = append(v.logs.visible, e)
		v.logs.titles = append(v.logs.titles, logEntryTitle(lang, e))
		v.logs.statuses = append(v.logs.statuses, logEntryStatus(lang, e))
		v.logs.tones = append(v.logs.tones, logEntryTone(e))
	}
}

// resetLogsView 释放快照与筛选缓存。
func (v *AppView) resetLogsView() {
	v.logs.revision = 0
	v.logs.langSet = false
	v.logs.entries = nil
	v.logs.visible = nil
	v.logs.titles = nil
	v.logs.statuses = nil
	v.logs.tones = nil
	v.disarmLogsClear()
}

// disarmLogsClear 取消「清除日志」的二次确认态。
func (v *AppView) disarmLogsClear() {
	v.logs.clearArmed = false
	v.logs.clearArmedAt = time.Time{}
}

// renderLogsClearButton 渲染「清除日志」：第一次点击进入 3 秒确认窗口，
// 窗口内再次点击才真正删除；超时或点击其它动作自动还原。
func (v *AppView) renderLogsClearButton(c *ui.Context, pal *theme.Palette, lang i18n.Lang) {
	if v.logs.clearArmed {
		if remaining := logsClearArmWindow - time.Since(v.logs.clearArmedAt); remaining > 0 {
			// 到期后自动重绘一次，让按钮在没有鼠标移动时也能还原。
			c.After(remaining)
		} else {
			v.disarmLogsClear()
		}
	}

	armed := v.logs.clearArmed
	label := i18n.T(lang, i18n.LogsClear)
	if armed {
		label = i18n.T(lang, i18n.LogsClearConfirm)
	}
	if !logsTextButton(c, pal, "logs-clear", label, armed) {
		return
	}
	if !armed {
		v.logs.clearArmed = true
		v.logs.clearArmedAt = time.Now()
		return
	}
	v.disarmLogsClear()
	// 后台删除文件，界面帧内不做磁盘 I/O。
	v.state.ClearLogs()
}

// logsTextButton 是日志弹窗内部使用的轻量文字按钮，支持危险态（清除确认）。
func logsTextButton(c *ui.Context, pal *theme.Palette, key, label string, danger bool) bool {
	btn := ui.ButtonBase(c.Key(key)).
		Height(26).
		Padding(0, 10).
		Radius(6).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Cursor(ui.CursorPointer).
		Label(label)

	fg := pal.TextSecondary
	if danger {
		fg = pal.Danger
		btn.Background(pal.DangerSoft)
		if btn.Hovered() {
			btn.Opacity(0.9)
		}
	} else if btn.Hovered() {
		btn.Background(pal.SurfaceHover)
		fg = pal.TextPrimary
	}

	btn.Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(fg).SingleLine()
	})
	return btn.Clicked()
}

func (f logsFilter) matches(e applog.Entry) bool {
	switch f {
	case logsFilterOps:
		return e.Kind == applog.KindCopy || e.Kind == applog.KindMove || e.Kind == applog.KindPaste ||
			e.Kind == applog.KindTrash || e.Kind == applog.KindDelete || e.Kind == applog.KindUpload ||
			e.Kind == applog.KindExtract
	case logsFilterErrors:
		// 失败的操作同样属于用户关心的错误，因此按「出错」而非「操作类型」归类。
		return e.Level == applog.LevelError || e.Level == applog.LevelWarn
	default:
		return true
	}
}

func (v *AppView) renderLogsFilter(c *ui.Context, pal *theme.Palette, label i18n.Key, f logsFilter) {
	active := v.logs.filter == f
	btn := ui.ButtonBase(c.Key("logs-filter-" + strconv.Itoa(int(f)))).
		Grow(1).
		Height(26).
		Radius(6).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Cursor(ui.CursorPointer).
		Label(i18n.T(v.state.Lang, label))

	fg := pal.TextSecondary
	if active {
		btn.Background(pal.CanvasBg).Border(1, pal.Border)
		fg = pal.TextPrimary
	} else if btn.Hovered() {
		btn.Background(pal.SurfaceHover)
		fg = pal.TextPrimary
	}

	lang := v.state.Lang
	btn.Children(func() {
		txt := ui.Text(c, i18n.T(lang, label)).FontSize(11.5).TextColor(fg).SingleLine()
		if active {
			txt.FontWeight(500)
		}
	})

	if btn.Clicked() && !active {
		v.logs.filter = f
		v.disarmLogsClear()
		// 立即按新筛选重建，避免下一帧出现条目数不符的中间态。
		v.rebuildLogsVisible()
	}
}

func (v *AppView) renderLogsList(c *ui.Context, pal *theme.Palette, lang i18n.Lang) {
	scroll := ui.Scroll(c.Key("logs-scroll")).
		Grow(1).
		MinHeight(0).
		FillWidth().
		TrackScroll(&v.logs.scroll)

	scroll.Children(func() {
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			if len(v.logs.visible) == 0 {
				ui.Column(c).
					Grow(1).
					Padding(24, 0, 24, 0).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Children(func() {
						ui.Text(c, i18n.T(lang, i18n.LogsEmpty)).
							FontSize(12).
							TextColor(pal.TextMuted)
					})
				return
			}
			for i := range v.logs.visible {
				v.renderLogsRow(c, pal, lang, i, v.logs.visible[i], v.logs.titles[i], v.logs.statuses[i], v.logs.tones[i])
			}
		})
	})

}

func (v *AppView) renderLogsRow(c *ui.Context, pal *theme.Palette, lang i18n.Lang, idx int, e applog.Entry, title, status string, tone uint8) {
	row := ui.ButtonBase(c.Key("logs-row-"+strconv.Itoa(idx))).
		FillWidth().
		Padding(5, 6).
		Gap(8).
		Radius(6).
		AlignItems(ui.Start).
		Cursor(ui.CursorPointer).
		Label(title)

	if row.Pressed() {
		row.Background(pal.SurfaceActive)
	} else if row.Hovered() {
		row.Background(pal.SurfaceHover)
	}

	statusColor := pal.TextMuted
	switch tone {
	case logsToneAccent:
		statusColor = pal.Accent
	case logsToneDanger:
		statusColor = pal.Danger
	}

	row.Children(func() {
		ui.Text(c, logEntryTime(e.Time)).
			FontSize(11).
			TextColor(pal.TextMuted).
			Width(72).
			Shrink(0).
			SingleLine()

		ui.Column(c).Grow(1).Gap(2).AlignItems(ui.Stretch).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).
					FontSize(11.5).
					TextColor(pal.TextPrimary).
					Grow(1).
					SingleLine()
				if status != "" {
					ui.Text(c, status).
						FontSize(10.5).
						TextColor(statusColor).
						Shrink(0)
				}
			})

			// 第二行常驻：失败展示错误原因，多条目展示记录的代表文件名，
			// 这样取消展开后仍能一眼看到关键信息。
			if detail, isErr := logEntryDetail(e); detail != "" {
				color := pal.TextSecondary
				if isErr {
					color = pal.Danger
				}
				ui.Text(c, detail).
					FontSize(10.5).
					TextColor(color).
					SingleLine()
			}
		})
	})

	// 点击整行直接复制该条完整文本，方便贴到问题反馈里；同时取消「清除」的确认态。
	if row.Clicked() {
		v.disarmLogsClear()
		v.copyLogEntry(lang, e, title, status)
	}
}

// copyLogEntry 把单条日志拼成纯文本写入系统剪贴板。
// 只做一次剪贴板写入（非磁盘 I/O），可在渲染帧内安全调用。
func (v *AppView) copyLogEntry(lang i18n.Lang, e applog.Entry, title, status string) {
	parts := []string{e.Time.Format("2006-01-02 15:04:05"), title}
	if status != "" {
		parts = append(parts, status)
	}
	if e.Src != "" && e.Dest != "" {
		parts = append(parts, e.Src+" → "+e.Dest)
	}
	if names := logNamesSummary(e); names != "" && e.Total > 1 {
		parts = append(parts, names)
	}
	if e.Err != "" {
		parts = append(parts, e.Err)
	}
	if err := platform.WriteClipboardText(strings.Join(parts, "  ")); err != nil {
		v.state.Notify(i18n.T(lang, i18n.ToastOpFailed), err.Error())
		return
	}
	v.state.Notify(i18n.T(lang, i18n.ToastTextCopied), "")
}

func logKindKey(kind string) i18n.Key {
	switch kind {
	case applog.KindCopy:
		return i18n.LogsOpCopy
	case applog.KindMove:
		return i18n.LogsOpMove
	case applog.KindPaste:
		return i18n.LogsOpPaste
	case applog.KindTrash:
		return i18n.LogsOpTrash
	case applog.KindDelete:
		return i18n.LogsOpDelete
	case applog.KindUpload:
		return i18n.LogsOpUpload
	case applog.KindExtract:
		return i18n.LogsOpExtract
	case applog.KindPanic:
		return i18n.LogsOpPanic
	case applog.KindSystem:
		return i18n.LogsOpSystem
	default:
		return i18n.LogsOpError
	}
}

// logEntryTitle 生成一行的主文案。操作类只展示数量与目标目录，错误类展示标题。
func logEntryTitle(lang i18n.Lang, e applog.Entry) string {
	action := i18n.T(lang, logKindKey(e.Kind))
	switch e.Kind {
	case applog.KindCopy, applog.KindMove, applog.KindPaste, applog.KindTrash, applog.KindDelete, applog.KindUpload, applog.KindExtract:
		object := fmt.Sprintf("%d %s", e.Total, i18n.T(lang, i18n.ItemsUnit))
		if e.Total == 1 && len(e.Names) > 0 {
			object = e.Names[0]
		}
		if e.Dest != "" {
			return fmt.Sprintf("%s %s → %s", action, object, e.Dest)
		}
		if e.Src != "" {
			return fmt.Sprintf("%s %s · %s", action, object, e.Src)
		}
		return fmt.Sprintf("%s %s", action, object)
	default:
		if e.Note != "" {
			return fmt.Sprintf("%s · %s", action, e.Note)
		}
		return action
	}
}

func logEntryStatus(lang i18n.Lang, e applog.Entry) string {
	switch e.Kind {
	case applog.KindCopy, applog.KindMove, applog.KindPaste, applog.KindTrash, applog.KindDelete, applog.KindUpload, applog.KindExtract:
		switch {
		case e.Canceled:
			return i18n.T(lang, i18n.LogsStatusCanceled)
		case e.Err != "" && e.Done > 0 && e.Done < e.Total:
			return i18n.T(lang, i18n.LogsStatusPartial)
		case e.Err != "":
			return i18n.T(lang, i18n.LogsStatusFailed)
		case e.Total > 0 && e.Done == 0:
			return i18n.T(lang, i18n.LogsStatusSkipped)
		default:
			return i18n.T(lang, i18n.LogsStatusOK)
		}
	case applog.KindPanic, applog.KindError:
		return i18n.T(lang, i18n.LogsStatusFailed)
	default:
		switch e.Level {
		case applog.LevelWarn:
			return i18n.T(lang, i18n.LogsStatusWarn)
		case applog.LevelError:
			return i18n.T(lang, i18n.LogsStatusFailed)
		default:
			return ""
		}
	}
}

// logEntryDetail 生成常驻第二行：失败优先展示错误原因，多条目展示代表文件名。
func logEntryDetail(e applog.Entry) (text string, isErr bool) {
	if e.Err != "" {
		return e.Err, true
	}
	if e.Total > 1 {
		return logNamesSummary(e), false
	}
	return "", false
}

// logNamesSummary 拼接代表条目名（已按日志写入时的上限截断），并补上剩余数量。
func logNamesSummary(e applog.Entry) string {
	if len(e.Names) == 0 {
		return ""
	}
	names := make([]string, len(e.Names))
	for i, n := range e.Names {
		names[i] = applog.ShortName(n, 60)
	}
	out := strings.Join(names, ", ")
	if rest := e.Total - len(e.Names); rest > 0 {
		out += fmt.Sprintf(" (+%d)", rest)
	}
	return out
}

// logEntryTone 返回状态文案的色调。
func logEntryTone(e applog.Entry) uint8 {
	switch {
	case e.Canceled:
		return logsToneAccent
	case e.Err != "" && e.Done > 0 && e.Done < e.Total:
		return logsToneAccent
	case e.Err != "":
		return logsToneDanger
	case e.Kind == applog.KindPanic || e.Kind == applog.KindError:
		return logsToneDanger
	case e.Level == applog.LevelWarn:
		return logsToneAccent
	default:
		return logsToneMuted
	}
}

func logEntryTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04:05")
	}
	return t.Format("01-02 15:04")
}
