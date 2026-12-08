package core

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"zfm/internal/i18n"
)

// TestConfirmPermanentDeleteTracksTaskAndRefreshes 校验永久删除会把任务登记到状态栏快照、
// 结束时自动移除，并通过静默刷新让条目消失且不进入 Loading 态。
func TestConfirmPermanentDeleteTracksTaskAndRefreshes(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "gone.txt")
	keep := filepath.Join(dir, "keep.txt")
	for _, p := range []string{target, keep} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	s := NewAppStateWithPath(dir)
	s.WaitAllAsync()

	s.RequestPermanentDelete([]string{target})
	if !s.DeleteConfirmOpen {
		t.Fatalf("expected delete confirm modal open")
	}
	s.ConfirmPermanentDelete()

	// 任务必须在启动协程前同步登记，保证下一帧就能显示「正在永久删除」胶囊
	if len(s.Deletes) != 1 || s.Deletes[0].Count != 1 || s.Deletes[0].Current != "gone.txt" {
		t.Fatalf("expected in-flight delete task snapshot, got %+v", s.Deletes)
	}
	if s.DeleteConfirmOpen {
		t.Fatalf("expected confirm modal closed after confirm")
	}

	s.WaitAllAsync()

	if len(s.Deletes) != 0 {
		t.Fatalf("expected delete task snapshot removed after finish, got %+v", s.Deletes)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("expected target permanently deleted, err=%v", err)
	}
	p := s.ActivePane()
	if p == nil {
		t.Fatal("expected active pane")
	}
	if p.Loading {
		t.Fatalf("expected silent refresh after delete without Loading flag")
	}
	if len(p.Visible) != 1 || p.Visible[0].Name != "keep.txt" {
		t.Fatalf("expected refreshed pane to keep only keep.txt, got %+v", p.Visible)
	}

	toasts := s.DrainToasts()
	if len(toasts) != 1 {
		t.Fatalf("expected a single completion toast, got %+v", toasts)
	}
	want := fmt.Sprintf(i18n.T(s.Lang, i18n.ToastDeleted), "gone.txt")
	if toasts[0].Title != want || toasts[0].IsError {
		t.Fatalf("unexpected toast: %+v, want title %q", toasts[0], want)
	}
}

// TestConfirmPermanentDeletePartialFailure 校验单项失败不会中断整批删除，
// 且最终提示按「已删除 x 项、y 项失败」汇总。
func TestConfirmPermanentDeletePartialFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 上只读目录仍允许删除子项，无法稳定构造失败场景")
	}
	dir := t.TempDir()
	okFile := filepath.Join(dir, "ok.txt")
	blockedDir := filepath.Join(dir, "blocked")
	if err := os.WriteFile(okFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(blockedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blockedDir, "child.txt"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(blockedDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(blockedDir, 0o755) })

	s := NewAppStateWithPath(dir)
	s.WaitAllAsync()

	s.RequestPermanentDelete([]string{okFile, blockedDir})
	s.ConfirmPermanentDelete()
	if len(s.Deletes) != 1 || s.Deletes[0].Count != 2 {
		t.Fatalf("expected delete task counting both targets, got %+v", s.Deletes)
	}

	s.WaitAllAsync()

	if len(s.Deletes) != 0 {
		t.Fatalf("expected delete task snapshot removed after finish, got %+v", s.Deletes)
	}
	if _, err := os.Stat(okFile); !os.IsNotExist(err) {
		t.Fatalf("expected successful item deleted despite later failure, err=%v", err)
	}
	if _, err := os.Stat(blockedDir); err != nil {
		t.Fatalf("expected blocked dir preserved, err=%v", err)
	}

	toasts := s.DrainToasts()
	if len(toasts) != 1 {
		t.Fatalf("expected a single partial-failure toast, got %+v", toasts)
	}
	want := fmt.Sprintf(i18n.T(s.Lang, i18n.ToastDeletedPartial), 1, 1)
	if toasts[0].Title != want || !toasts[0].IsError || toasts[0].Desc == "" {
		t.Fatalf("unexpected partial toast: %+v, want title %q", toasts[0], want)
	}
}
