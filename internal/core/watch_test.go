package core

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"zfm/internal/fsops"
	"zfm/internal/platform"
)

func fastWatchPolicy() watchPolicy {
	return watchPolicy{
		largeDirThreshold: 5000,
		debounceFocused:   30 * time.Millisecond,
		throttleFocused:   120 * time.Millisecond,
		debounceUnfocused: 60 * time.Millisecond,
		throttleUnfocused: 180 * time.Millisecond,
		debounceLarge:     80 * time.Millisecond,
		throttleLarge:     250 * time.Millisecond,
		debounceRemoved:   20 * time.Millisecond,
		focusCooldown:     0,
	}
}

func waitUntil(t *testing.T, timeout time.Duration, s *AppState, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s.DrainAsync()
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	s.WaitAllAsync()
	if cond() {
		return
	}
	t.Fatalf("timed out waiting for: %s", desc)
}

func TestSilentRefreshNoOpSkipsVersionBump(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(dir)
	s.watchPolicy = fastWatchPolicy()
	s.WaitAllAsync()

	p := s.ActivePane()
	verBefore := p.Version

	s.RefreshVisibleSilent()
	s.WaitAllAsync()

	if p.Version != verBefore {
		t.Fatalf("expected unchanged silent refresh to skip Version bump, before=%d after=%d", verBefore, p.Version)
	}
	if p.Loading {
		t.Fatalf("silent refresh must never leave Loading=true")
	}
}

func TestSilentRefreshPreservesSelectionAndDefersDuringRename(t *testing.T) {
	dir := t.TempDir()
	pathB := filepath.Join(dir, "b.txt")
	pathC := filepath.Join(dir, "c.txt")
	if err := os.WriteFile(pathB, []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pathC, []byte("c"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(dir)
	s.watchPolicy = fastWatchPolicy()
	s.SetSort(fsops.SortName, true)
	s.WaitAllAsync()

	p := s.ActivePane()
	// 初始顺序：[b.txt, c.txt]，选中 c.txt（索引 1）
	if len(p.Visible) != 2 || p.Visible[1].Path != pathC {
		t.Fatalf("unexpected initial visible: %+v", p.Visible)
	}
	p.SelectedRow = 1

	// 外部在上方插入 a.txt：静默刷新后 c.txt 应移至索引 2，SelectedRow 自动跟随到 2
	pathA := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(pathA, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.RefreshVisibleSilent()
	s.WaitAllAsync()

	if len(p.Visible) != 3 || p.SelectedRow != 2 || p.Visible[p.SelectedRow].Path != pathC {
		t.Fatalf("expected SelectedRow to track c.txt at index 2, got row=%d visible=%+v", p.SelectedRow, p.Visible)
	}

	// 开启行内重命名时，外部新增 d.txt 不应立刻打断重命名或修改 Visible；取消重命名后立即落地
	s.StartRename(pathB, "b.txt")
	verDuringRename := p.Version
	pathD := filepath.Join(dir, "d.txt")
	if err := os.WriteFile(pathD, []byte("d"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.RefreshVisibleSilent()
	s.WaitAllAsync()

	if p.RenamingPath != pathB {
		t.Fatalf("expected RenamingPath to stay active during silent refresh")
	}
	if p.Version != verDuringRename || len(p.Visible) != 3 {
		t.Fatalf("expected silent snapshot deferred during rename, ver=%d (want %d) len=%d", p.Version, verDuringRename, len(p.Visible))
	}

	s.CancelRename()
	if len(p.Visible) != 4 || p.Visible[3].Path != pathD {
		t.Fatalf("expected deferred silent snapshot applied after CancelRename, got %+v", p.Visible)
	}
}

func TestSwitchTabTriggersSilentRefreshWithCooldown(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	if err := os.WriteFile(filepath.Join(dirA, "init.txt"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(dirA)
	s.watchPolicy = fastWatchPolicy()
	s.WaitAllAsync()
	tabA := s.ActiveTab().ID

	s.NewTab(dirB)
	s.WaitAllAsync()

	// Tab A 在后台期间，外部往 dirA 写入新文件
	newFile := filepath.Join(dirA, "from_outside.txt")
	if err := os.WriteFile(newFile, []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 切回 Tab A 应自动静默刷新并展示新文件
	s.SwitchTab(tabA)
	s.WaitAllAsync()

	p := s.ActivePane()
	if indexOfEntryPath(p.Visible, newFile) < 0 {
		t.Fatalf("expected SwitchTab silent refresh to detect %q, got %+v", newFile, p.Visible)
	}

	// 开启冷却时，短时间再次切回不重复读盘（不会增加额外扫描）
	s.watchPolicy.focusCooldown = time.Hour
	tabB := s.Tabs[1].ID
	s.SwitchTab(tabB)
	s.WaitAllAsync()
	extraFile := filepath.Join(dirA, "within_cooldown.txt")
	if err := os.WriteFile(extraFile, []byte("3"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.SwitchTab(tabA)
	s.WaitAllAsync()
	if indexOfEntryPath(s.ActivePane().Visible, extraFile) >= 0 {
		t.Fatalf("expected cooldown to skip immediate redundant refresh")
	}
}

func TestDirWatchAutoRefreshSingleSplitAndDeletedFallback(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("OS directory watcher only active on darwin/windows")
	}

	root := t.TempDir()
	sub := filepath.Join(root, "watched_sub")
	other := filepath.Join(root, "right_pane")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(sub)
	s.watchPolicy = fastWatchPolicy()
	s.WaitAllAsync()

	if err := s.StartDirWatch(); err != nil {
		t.Fatalf("StartDirWatch: %v", err)
	}
	defer s.Close()

	// 等待底层 kqueue/ReadDirectoryChanges 完成初始目录挂载
	time.Sleep(50 * time.Millisecond)

	// 1. 单栏实时感知外部新增与删除
	extFile := filepath.Join(sub, "external.txt")
	if err := os.WriteFile(extFile, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 3*time.Second, s, func() bool {
		return indexOfEntryPath(s.ActivePane().Visible, extFile) >= 0
	}, "external file creation reflected in active pane")

	if err := os.Remove(extFile); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 3*time.Second, s, func() bool {
		return indexOfEntryPath(s.ActivePane().Visible, extFile) < 0
	}, "external file deletion reflected in active pane")

	// 2. 开启左右双栏后，两栏目录均应独立实时刷新（包括突发写入合并）
	s.OpenInOtherPane(other)
	s.WaitAllAsync()
	time.Sleep(50 * time.Millisecond)

	// 突发写入 15 个文件到右栏，应合并防抖后全部可见
	for i := range 15 {
		p := filepath.Join(other, fmt.Sprintf("burst_%02d.txt", i))
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	waitUntil(t, 3*time.Second, s, func() bool {
		return len(s.ActiveTab().Pane(1).Visible) == 15
	}, "right split pane reflects burst creations")

	// 同时往左栏写入 1 个文件，非激活左栏（依然可见）也应自动同步
	leftFile := filepath.Join(sub, "left_side.txt")
	if err := os.WriteFile(leftFile, []byte("l"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 3*time.Second, s, func() bool {
		return indexOfEntryPath(s.ActiveTab().Pane(0).Visible, leftFile) >= 0
	}, "left split pane reflects external creation")

	// 3. 关闭右栏回到单栏 sub，然后外部删除 sub 目录：应自动回退到父目录 root 并产生提示
	s.ClosePane(1)
	s.WaitAllAsync()
	time.Sleep(50 * time.Millisecond)
	_ = s.DrainToasts()

	if err := os.RemoveAll(sub); err != nil {
		t.Fatalf("remove watched dir: %v", err)
	}
	waitUntil(t, 3*time.Second, s, func() bool {
		return s.ActivePane().Path == root
	}, "deleted active dir falls back to parent root")

	toasts := s.DrainToasts()
	if len(toasts) == 0 {
		t.Fatalf("expected fallback toast when active directory is deleted externally")
	}
}

// TestWatchTimersCleanedOnNavigateAndSkippedWhileHeld 验证离开目录时旧防抖定时器被清理，
// 且永久删除持有目录期间普通写入事件不再创建无意义的防抖定时器。
func TestWatchTimersCleanedOnNavigateAndSkippedWhileHeld(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()

	s := NewAppStateWithPath(dirA)
	s.watchPolicy = watchPolicy{
		largeDirThreshold: 5000,
		debounceFocused:   time.Hour,
		throttleFocused:   time.Hour,
		debounceUnfocused: time.Hour,
		throttleUnfocused: time.Hour,
		debounceLarge:     time.Hour,
		throttleLarge:     time.Hour,
		debounceRemoved:   time.Hour,
	}
	s.WaitAllAsync()

	if err := s.StartDirWatch(); err != nil {
		t.Fatalf("StartDirWatch: %v", err)
	}
	defer s.Close()

	// 1. 持有目录期间普通写入事件不创建定时器
	s.holdWatchDir(dirA)
	s.handleDirWatchEvent(platform.DirWatchEvent{Dir: dirA, Removed: false})
	s.watchMu.Lock()
	heldTimers := len(s.watchTimers)
	s.watchMu.Unlock()
	if heldTimers != 0 {
		t.Fatalf("expected no watch timer created while dir held, got %d", heldTimers)
	}
	s.releaseWatchDir(dirA)

	// 2. 释放持有后产生待触发定时器，导航离开 dirA 时应立即停止并从 watchTimers 清理
	s.handleDirWatchEvent(platform.DirWatchEvent{Dir: dirA, Removed: false})
	s.watchMu.Lock()
	beforeNav := len(s.watchTimers)
	s.watchMu.Unlock()
	if beforeNav != 1 {
		t.Fatalf("expected 1 pending watch timer before navigation, got %d", beforeNav)
	}

	s.NavigateCurrent(dirB)
	s.WaitAllAsync()
	s.watchMu.Lock()
	afterNav := len(s.watchTimers)
	s.watchMu.Unlock()
	if afterNav != 0 {
		t.Fatalf("expected stale watch timers cleared after navigating away, got %d", afterNav)
	}
}
