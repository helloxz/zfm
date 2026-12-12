package core

import (
	"os"
	"path/filepath"
	"testing"

	"zfm/internal/platform"
)

func TestSessionSnapshotAndRestoreWithSplitAndLazyLoad(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "alpha")
	dirB := filepath.Join(root, "beta")
	dirC := filepath.Join(root, "gamma")
	for _, d := range []string{dirA, dirB, dirC} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dirA, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirB, "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirC, "c.txt"), []byte("c"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 构造两个标签页：Tab 0 为单栏 dirA，Tab 1 为双栏 dirB | dirC 且激活右栏。
	src := NewAppStateWithPath(dirA)
	src.WaitAllAsync()
	src.NewTab(dirB)
	src.OpenInOtherPane(dirC)
	src.WaitAllAsync()

	snap := src.SessionSnapshot()
	if snap.ActiveTab != 1 || len(snap.Tabs) != 2 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if len(snap.Tabs[1].Panes) != 2 || snap.Tabs[1].ActivePane != 1 {
		t.Fatalf("expected split tab with right pane active, got %+v", snap.Tabs[1])
	}

	// 新会话恢复：验证仅激活标签页立即加载，后台标签页延迟到切换时再加载。
	dst := NewAppStateWithPath(root)
	sessionNotifications := 0
	dst.SetOnSessionChange(func() { sessionNotifications++ })

	if !dst.RestoreSession(snap) {
		t.Fatal("RestoreSession should return true")
	}
	if sessionNotifications != 0 {
		t.Fatalf("RestoreSession must not trigger onSessionChange, got %d", sessionNotifications)
	}
	dst.WaitAllAsync()

	if len(dst.Tabs) != 2 {
		t.Fatalf("expected 2 restored tabs, got %d", len(dst.Tabs))
	}
	activeTab := dst.ActiveTab()
	if activeTab == nil || !activeTab.IsSplit() || activeTab.ActivePane != 1 {
		t.Fatalf("unexpected active tab: %+v", activeTab)
	}
	if activeTab.Panes[0].Path != platform.CleanPath(dirB) || activeTab.Panes[1].Path != platform.CleanPath(dirC) {
		t.Fatalf("unexpected split pane paths: %q | %q", activeTab.Panes[0].Path, activeTab.Panes[1].Path)
	}
	if len(activeTab.Panes[0].Entries) != 1 || len(activeTab.Panes[1].Entries) != 1 {
		t.Fatalf("active tab panes should be loaded immediately, got %d / %d", len(activeTab.Panes[0].Entries), len(activeTab.Panes[1].Entries))
	}

	// 后台标签页此时尚未扫描磁盘，切换到该标签页后才触发首次加载。
	bgTab := dst.Tabs[0]
	if len(bgTab.Panes[0].Entries) != 0 || !bgTab.Panes[0].deferredLoad {
		t.Fatalf("background tab should be deferred before first activation: entries=%d deferred=%v", len(bgTab.Panes[0].Entries), bgTab.Panes[0].deferredLoad)
	}

	dst.SwitchTab(bgTab.ID)
	dst.WaitAllAsync()
	if bgTab.Panes[0].deferredLoad || len(bgTab.Panes[0].Entries) != 1 {
		t.Fatalf("switching to deferred tab should load entries: deferred=%v entries=%d", bgTab.Panes[0].deferredLoad, len(bgTab.Panes[0].Entries))
	}
	if sessionNotifications == 0 {
		t.Fatal("SwitchTab should notify session change")
	}
}

func TestRestoreSessionMissingDirFallsBackToAncestor(t *testing.T) {
	parent := t.TempDir()
	if err := os.WriteFile(filepath.Join(parent, "keep.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(parent, "deleted-sub", "nested")

	s := NewAppStateWithPath(parent)
	s.WaitAllAsync()

	ok := s.RestoreSession(TabSession{
		ActiveTab: 0,
		Tabs: []SessionTab{
			{Panes: []string{gone}, ActivePane: 0},
		},
	})
	if !ok {
		t.Fatal("RestoreSession should succeed even before async stat")
	}
	// 第一轮加载发现目录不存在并调度回退加载，第二轮加载完成父目录内容。
	s.WaitAllAsync()
	s.WaitAllAsync()

	pane := s.ActivePane()
	if pane == nil {
		t.Fatal("expected active pane")
	}
	if pane.Path != platform.CleanPath(parent) {
		t.Fatalf("expected fallback to ancestor %q, got %q", platform.CleanPath(parent), pane.Path)
	}
	if pane.ErrMsg != "" {
		t.Fatalf("expected clean fallback without error, got %q", pane.ErrMsg)
	}
	if len(pane.History) != 1 || pane.History[0] != platform.CleanPath(parent) {
		t.Fatalf("expected dead path scrubbed from history, got %v", pane.History)
	}
	if len(pane.Entries) != 1 {
		t.Fatalf("expected parent entries loaded, got %d", len(pane.Entries))
	}
}

func TestRestoreSessionWithExternalOpenAtLaunchAppendsTab(t *testing.T) {
	root := t.TempDir()
	savedDir := filepath.Join(root, "saved")
	extDir := filepath.Join(root, "external")
	for _, d := range []string{savedDir, extDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	s := NewAppStateWithPath(root)
	if !s.RestoreSession(TabSession{
		ActiveTab: 0,
		Tabs:      []SessionTab{{Panes: []string{savedDir}}},
	}) {
		t.Fatal("expected RestoreSession to succeed")
	}
	s.OpenExternalPathsAtLaunch([]string{extDir})
	s.WaitAllAsync()

	if len(s.Tabs) != 2 {
		t.Fatalf("expected external launch path to append without overwriting restored tab, got %d tabs", len(s.Tabs))
	}
	if s.Tabs[0].Active().Path != platform.CleanPath(savedDir) {
		t.Fatalf("restored tab 0 lost: got %q, want %q", s.Tabs[0].Active().Path, platform.CleanPath(savedDir))
	}
	if s.ActivePane().Path != platform.CleanPath(extDir) {
		t.Fatalf("expected external tab to be active: got %q, want %q", s.ActivePane().Path, platform.CleanPath(extDir))
	}
}

func TestSessionChangeNotifications(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(root)
	s.WaitAllAsync()

	calls := 0
	s.SetOnSessionChange(func() { calls++ })

	expectBump := func(name string, fn func()) {
		t.Helper()
		before := calls
		fn()
		if calls <= before {
			t.Fatalf("%s did not trigger onSessionChange", name)
		}
	}

	var tab2 *Tab
	expectBump("NewTab", func() { tab2 = s.NewTab(sub) })
	expectBump("DuplicateTab", func() { s.DuplicateTab(tab2.ID) })
	expectBump("SwitchTab", func() { s.SwitchTab(s.Tabs[0].ID) })
	expectBump("NavigateCurrent", func() { s.NavigateCurrent(sub) })
	expectBump("BackCurrent", func() { s.BackCurrent() })
	expectBump("ForwardCurrent", func() { s.ForwardCurrent() })
	expectBump("ToggleSplit(on)", func() { s.ToggleSplit() })
	expectBump("SetActivePane", func() { s.SetActivePane(0) })
	expectBump("ToggleSplit(off)", func() { s.ToggleSplit() })
	expectBump("CloseTabsRightOf", func() { s.CloseTabsRightOf(s.Tabs[0].ID) })

	s.WaitAllAsync()
}
