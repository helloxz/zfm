package zfmui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/internal/applog"
	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// TestLogsModalFiltersAndClears 覆盖日志弹窗的核心流程：
// 打开即展示内存快照、按「错误」筛选、清除后回到空态，且不产生任何磁盘读取。
func TestLogsModalFiltersAndClears(t *testing.T) {
	applog.Clear()
	defer applog.Clear()

	state := core.NewAppStateWithPath(t.TempDir())
	state.WaitAllAsync()
	// 目录扫描不会写日志；这里再清一次，确保仅剩下面两条人工记录。
	applog.Clear()

	applog.Op(applog.KindCopy, 3, 3, "/Users/xiao/Desktop", "/Users/xiao/Downloads",
		[]string{"a.txt", "b.png", "c.txt"}, nil)
	applog.Error("操作失败", "permission denied")

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})

	state.ToggleLogs()
	tt.Frame()
	saveSnapshot(t, tt, "logs_modal_zh.png")

	lang := i18n.LangZH
	if !tt.HasText(i18n.T(lang, i18n.Logs)) {
		t.Fatalf("expected logs modal title, got %v", tt.Texts())
	}
	opTitle := "复制 3 个项目 → /Users/xiao/Downloads"
	if !tt.HasText(opTitle) {
		t.Fatalf("expected op row %q, got %v", opTitle, tt.Texts())
	}
	if !tt.HasText("错误 · 操作失败") {
		t.Fatalf("expected error row, got %v", tt.Texts())
	}

	// 多条目操作在第二行常驻展示记录的代表文件名（2 个 + 剩余数量）。
	if !tt.HasText("a.txt, b.png (+1)") {
		t.Fatalf("expected names summary line, got %v", tt.Texts())
	}

	// 点击整行复制该条完整文本（含来源 → 目标与代表条目）。
	var copied string
	platform.SetClipboardTextHandler(func(text string) error {
		copied = text
		return nil
	})
	defer platform.SetClipboardTextHandler(nil)

	if err := tt.Click(opTitle); err != nil {
		t.Fatalf("click op row: %v", err)
	}
	tt.Frame()
	if !strings.Contains(copied, "/Users/xiao/Desktop → /Users/xiao/Downloads") {
		t.Fatalf("expected source/dest in copied text, got %q", copied)
	}
	if !strings.Contains(copied, "a.txt, b.png (+1)") {
		t.Fatalf("expected names in copied text, got %q", copied)
	}
	if !strings.Contains(copied, "完成") {
		t.Fatalf("expected status in copied text, got %q", copied)
	}

	// 切到「错误」：操作类条目应被过滤掉。
	if err := tt.Click(i18n.T(lang, i18n.LogsFilterErrors)); err != nil {
		t.Fatalf("click errors filter: %v", err)
	}
	tt.Frame()
	if tt.HasText(opTitle) {
		t.Fatalf("expected op row hidden by error filter, got %v", tt.Texts())
	}
	if !tt.HasText("错误 · 操作失败") {
		t.Fatalf("expected error row still visible, got %v", tt.Texts())
	}

	// 清除日志采用行内二次确认：第一次点击只进入确认态，不删除任何记录。
	clearLabel := i18n.T(lang, i18n.LogsClear)
	if err := tt.Click(clearLabel); err != nil {
		t.Fatalf("click clear logs: %v", err)
	}
	tt.Frame()
	if !v.logs.clearArmed {
		t.Fatal("expected clear armed after first click")
	}
	if !tt.HasText(i18n.T(lang, i18n.LogsClearConfirm)) {
		t.Fatalf("expected confirm label, got %v", tt.Texts())
	}
	if tt.HasText(i18n.T(lang, i18n.LogsEmpty)) {
		t.Fatal("expected logs kept after first click")
	}
	if len(applog.Recent(10)) == 0 {
		t.Fatal("expected entries still in memory after first click")
	}

	// 窗口期内第二次点击才真正清空，弹窗保持打开并展示空态。
	if err := tt.Click(i18n.T(lang, i18n.LogsClearConfirm)); err != nil {
		t.Fatalf("click clear confirm: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if !state.LogsOpen {
		t.Fatal("expected logs modal to stay open after clearing")
	}
	if !tt.HasText(i18n.T(lang, i18n.LogsEmpty)) {
		t.Fatalf("expected empty state, got %v", tt.Texts())
	}
}

// TestLogsMenuOpensOpsFilter 校验菜单入口直接定位到「操作」筛选：
// 打开弹窗后只显示复制/移动/删除类记录，错误记录被过滤掉。
func TestLogsMenuOpensOpsFilter(t *testing.T) {
	applog.Clear()
	defer applog.Clear()

	state := core.NewAppStateWithPath(t.TempDir())
	state.WaitAllAsync()
	applog.Clear()

	applog.Op(applog.KindMove, 2, 2, "/Users/xiao/Desktop", "/Users/xiao/Documents",
		[]string{"a.txt", "b.txt"}, nil)
	applog.Error("操作失败", "permission denied")

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})

	v.openLogs(logsFilterOps)
	if !state.LogsOpen || state.SettingsOpen || state.AboutOpen {
		t.Fatalf("expected logs open and other modals closed, got logs=%v settings=%v about=%v",
			state.LogsOpen, state.SettingsOpen, state.AboutOpen)
	}
	tt.Frame()

	if !tt.HasText("移动 2 个项目 → /Users/xiao/Documents") {
		t.Fatalf("expected move row, got %v", tt.Texts())
	}
	if tt.HasText("错误 · 操作失败") {
		t.Fatalf("expected error row filtered out by ops filter, got %v", tt.Texts())
	}
}

// TestAppMenuOpensActionLog 校验左下角「更多」菜单里的「操作日志」入口：
// 菜单项可见，点击后打开日志弹窗并停在「操作」筛选。
func TestAppMenuOpensActionLog(t *testing.T) {
	applog.Clear()
	defer applog.Clear()

	state := core.NewAppStateWithPath(t.TempDir())
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})

	if err := tt.Click(i18n.T(i18n.LangZH, i18n.More)); err != nil {
		t.Fatalf("click app menu: %v", err)
	}
	tt.Frame()
	saveSnapshot(t, tt, "app_menu_zh.png")
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.LogsActionTitle)) {
		t.Fatalf("expected action log menu item, got %v", tt.Texts())
	}

	if err := tt.Click(i18n.T(i18n.LangZH, i18n.LogsActionTitle)); err != nil {
		t.Fatalf("click action log: %v", err)
	}
	tt.Frame()
	if !state.LogsOpen || v.logs.filter != logsFilterOps {
		t.Fatalf("expected logs open on ops filter, got open=%v filter=%d", state.LogsOpen, v.logs.filter)
	}
}

// TestLogsWarnRowShowsWarningStatus 校验 warning 记录即使不是操作类型也会入库，
// 并以「警告」状态 + 强调色展示。
func TestLogsWarnRowShowsWarningStatus(t *testing.T) {
	applog.Clear()
	defer applog.Clear()

	state := core.NewAppStateWithPath(t.TempDir())
	state.WaitAllAsync()
	applog.Clear()

	applog.Warn("directory watch unavailable")

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})

	state.ToggleLogs()
	tt.Frame()
	saveSnapshot(t, tt, "logs_modal_warn_zh.png")

	if !tt.HasText("系统 · directory watch unavailable") {
		t.Fatalf("expected warning row, got %v", tt.Texts())
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.LogsStatusWarn)) {
		t.Fatalf("expected warning status, got %v", tt.Texts())
	}
}

// TestLogsClearArmDisarms 校验「清除日志」的确认态会在点击其它动作或超时后自动还原，
// 避免用户三秒前的一次点击在之后随手一点时误删日志。
func TestLogsClearArmDisarms(t *testing.T) {
	applog.Clear()
	defer applog.Clear()

	state := core.NewAppStateWithPath(t.TempDir())
	state.WaitAllAsync()
	applog.Clear()

	applog.Op(applog.KindCopy, 1, 1, "/s", "/d", []string{"a.txt"}, nil)

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})

	state.ToggleLogs()
	tt.Frame()

	clearLabel := i18n.T(i18n.LangZH, i18n.LogsClear)

	if err := tt.Click(clearLabel); err != nil {
		t.Fatalf("arm clear: %v", err)
	}
	tt.Frame()
	if !v.logs.clearArmed {
		t.Fatal("expected armed")
	}
	saveSnapshot(t, tt, "logs_modal_clear_armed_zh.png")

	// 点击日志行（复制）应取消确认态。
	if err := tt.Click("复制 a.txt → /d"); err != nil {
		t.Fatalf("click log row: %v", err)
	}
	tt.Frame()
	if v.logs.clearArmed {
		t.Fatal("expected clear disarmed after clicking a row")
	}
	if !tt.HasText(clearLabel) {
		t.Fatalf("expected plain clear label, got %v", tt.Texts())
	}

	// 重新武装后超过窗口期，下一帧应自动还原。
	if err := tt.Click(clearLabel); err != nil {
		t.Fatalf("re-arm clear: %v", err)
	}
	v.logs.clearArmedAt = time.Now().Add(-logsClearArmWindow - time.Second)
	tt.Frame()
	if v.logs.clearArmed {
		t.Fatal("expected clear disarmed after window expiry")
	}
	if !tt.HasText(clearLabel) {
		t.Fatalf("expected plain clear label after expiry, got %v", tt.Texts())
	}
}
