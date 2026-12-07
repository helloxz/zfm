package core

import (
	"os"
	"path/filepath"
	"testing"
)

// TestExternalOpenDirectoryNewTab 覆盖「其他应用打开文件夹」：新建标签页并浏览该目录。
func TestExternalOpenDirectoryNewTab(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(root)
	s.WaitAllAsync()

	s.EnqueueExternalOpen(sub)
	s.WaitAllAsync()

	if len(s.Tabs) != 2 {
		t.Fatalf("expected 2 tabs, got %d", len(s.Tabs))
	}
	pane := s.ActivePane()
	if pane == nil || pane.Path != sub {
		t.Fatalf("expected active pane at %q, got %+v", sub, pane)
	}
}

// TestExternalOpenFileSelectsInParent 覆盖 Reveal 语义：送来的是文件时打开父目录并选中该文件。
func TestExternalOpenFileSelectsInParent(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "note.md")
	if err := os.WriteFile(target, []byte("# hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "other.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(t.TempDir())
	s.WaitAllAsync()

	s.EnqueueExternalOpen(target)
	s.WaitAllAsync()

	pane := s.ActivePane()
	if pane == nil || pane.Path != root {
		t.Fatalf("expected pane at %q, got %+v", root, pane)
	}
	if pane.SelectedRow < 0 || pane.SelectedRow >= len(pane.Visible) {
		t.Fatalf("expected selection, got row %d of %d", pane.SelectedRow, len(pane.Visible))
	}
	if got := pane.Visible[pane.SelectedRow].Path; got != target {
		t.Fatalf("expected %q selected, got %q", target, got)
	}
}

// TestExternalOpenBatchMergesSameDirectory 覆盖多选 Reveal：同一目录的多条请求只开一个标签页。
func TestExternalOpenBatchMergesSameDirectory(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "a.txt")
	second := filepath.Join(root, "b.txt")
	for _, p := range []string{first, second} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	s := NewAppStateWithPath(t.TempDir())
	s.WaitAllAsync()

	s.EnqueueExternalOpen(first)
	s.EnqueueExternalOpen(second)
	s.WaitAllAsync()

	if len(s.Tabs) != 2 {
		t.Fatalf("expected one extra tab, got %d tabs", len(s.Tabs))
	}
	pane := s.ActivePane()
	if pane == nil || pane.Path != root {
		t.Fatalf("expected pane at %q, got %+v", root, pane)
	}
	if pane.SelectedRow < 0 || pane.Visible[pane.SelectedRow].Path != second {
		t.Fatalf("expected last revealed file selected, got row %d", pane.SelectedRow)
	}
}

// TestExternalOpenAtLaunchReusesInitialTab 覆盖冷启动：复用初始标签页，不额外留下首页空白标签。
func TestExternalOpenAtLaunchReusesInitialTab(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "docs")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(t.TempDir())
	s.WaitAllAsync()

	s.OpenExternalPathsAtLaunch([]string{sub})
	s.WaitAllAsync()

	if len(s.Tabs) != 1 {
		t.Fatalf("expected single reused tab, got %d", len(s.Tabs))
	}
	pane := s.ActivePane()
	if pane == nil || pane.Path != sub {
		t.Fatalf("expected initial tab at %q, got %+v", sub, pane)
	}
}

// TestExternalOpenMissingPathToasts 覆盖不存在的路径：不建标签页，仅给出失败提示。
func TestExternalOpenMissingPathToasts(t *testing.T) {
	s := NewAppStateWithPath(t.TempDir())
	s.WaitAllAsync()
	tabs := len(s.Tabs)

	s.EnqueueExternalOpen(filepath.Join(t.TempDir(), "missing"))
	s.WaitAllAsync()

	if len(s.Tabs) != tabs {
		t.Fatalf("expected no new tab, got %d tabs", len(s.Tabs))
	}
	toasts := s.DrainToasts()
	if len(toasts) != 1 || !toasts[0].IsError {
		t.Fatalf("expected one error toast, got %+v", toasts)
	}
}
