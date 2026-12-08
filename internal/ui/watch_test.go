package zfmui

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
)

func TestWindowFocusSilentRefreshUpdatesViewAndPrunesDeletedSelection(t *testing.T) {
	dir := t.TempDir()
	keepPath := filepath.Join(dir, "keep.txt")
	gonePath := filepath.Join(dir, "gone.txt")
	if err := os.WriteFile(keepPath, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gonePath, []byte("gone"), 0o644); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(dir)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetWindowActive(true)
	tt.Frame()

	if !tt.HasText("keep.txt") || !tt.HasText("gone.txt") {
		t.Fatalf("expected initial files rendered, got: %v", tt.Texts())
	}

	// 同时选中 keep.txt 与 gone.txt
	pv := v.paneViewFor(state.ActivePane())
	pv.selection.Clear()
	pv.selection.Add(keepPath)
	pv.selection.Add(gonePath)
	tt.Frame()

	// 窗口切到后台，外部工具删掉 gone.txt 并新增 added.txt
	tt.SetWindowActive(false)
	tt.Frame()

	if err := os.Remove(gonePath); err != nil {
		t.Fatal(err)
	}
	addedPath := filepath.Join(dir, "added.txt")
	if err := os.WriteFile(addedPath, []byte("added"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 跨过默认 1s 切回冷却后激活窗口：应自动触发静默刷新并更新视图与多选集
	time.Sleep(1050 * time.Millisecond)
	tt.SetWindowActive(true)
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()

	if !tt.HasText("added.txt") || !tt.HasText("keep.txt") {
		t.Fatalf("expected added.txt and keep.txt rendered after focus refresh, got: %v", tt.Texts())
	}
	if tt.HasText("gone.txt") {
		t.Fatalf("expected deleted gone.txt removed after focus refresh")
	}
	if !pv.selection.Has(keepPath) {
		t.Fatalf("expected surviving selected item keep.txt to remain selected")
	}
	if pv.selection.Has(gonePath) {
		t.Fatalf("expected deleted item gone.txt to be pruned from selection")
	}
	if pv.selection.Len() != 1 {
		t.Fatalf("expected selection len=1 after pruning deleted item, got %d", pv.selection.Len())
	}
}

func TestLiveDirWatchUpdatesUIAutomatically(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("OS directory watcher only active on darwin/windows")
	}

	dir := t.TempDir()
	state := core.NewAppStateWithPath(dir)
	state.WaitAllAsync()
	if err := state.StartDirWatch(); err != nil {
		t.Fatalf("StartDirWatch: %v", err)
	}
	defer state.Close()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetWindowActive(true)
	tt.Frame()

	// 等待底层目录监听挂载完成
	time.Sleep(50 * time.Millisecond)

	liveFile := filepath.Join(dir, "live_external.md")
	if err := os.WriteFile(liveFile, []byte("# live"), 0o644); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasText("live_external.md") {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !tt.HasText("live_external.md") {
		t.Fatalf("expected live_external.md to appear automatically via OS watcher, got: %v", tt.Texts())
	}
}
