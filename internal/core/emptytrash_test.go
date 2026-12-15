package core

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// TestEmptyTrashRequestConfirmAndClear 校验清空回收站的完整业务链路：
// 仅回收站可触发、确认弹窗状态、后台清空真实内容（含隐藏项与子目录）、任务快照与结果 Toast。
func TestEmptyTrashRequestConfirmAndClear(t *testing.T) {
	root := t.TempDir()
	trashDir := filepath.Join(root, ".Trash")
	if err := os.MkdirAll(filepath.Join(trashDir, "folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		filepath.Join(trashDir, "note.txt"),
		filepath.Join(trashDir, ".hidden"),
		filepath.Join(trashDir, "folder", "child.txt"),
	} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	platform.SetTrashDirHandler(func() string { return trashDir })
	defer platform.SetTrashDirHandler(nil)

	s := NewAppStateWithPath(root)
	s.WaitAllAsync()

	// 普通目录不可触发清空。
	if s.CanEmptyTrash() {
		t.Fatalf("expected CanEmptyTrash=false outside trash")
	}
	s.RequestEmptyTrash()
	if s.EmptyTrashConfirmOpen {
		t.Fatalf("expected empty-trash confirm rejected outside trash")
	}

	s.OpenTrash()
	s.WaitAllAsync()
	p := s.ActivePane()
	if p == nil || !p.IsTrash() {
		t.Fatalf("expected active pane in trash, pane=%+v", p)
	}
	wantCount := len(p.Entries)
	if wantCount != 3 {
		t.Fatalf("expected 3 trash entries (including hidden), got %d", wantCount)
	}
	if !s.CanEmptyTrash() {
		t.Fatalf("expected CanEmptyTrash=true in non-empty trash")
	}

	s.RequestEmptyTrash()
	if !s.EmptyTrashConfirmOpen || s.EmptyTrashConfirmCount != wantCount {
		t.Fatalf("expected confirm open with count=%d, open=%v count=%d", wantCount, s.EmptyTrashConfirmOpen, s.EmptyTrashConfirmCount)
	}
	s.CancelEmptyTrash()
	if s.EmptyTrashConfirmOpen || s.EmptyTrashConfirmCount != 0 {
		t.Fatalf("expected confirm state reset after cancel")
	}

	s.DrainToasts()
	s.RequestEmptyTrash()
	s.ConfirmEmptyTrash()
	if s.EmptyTrashConfirmOpen || s.EmptyTrashConfirmCount != 0 {
		t.Fatalf("expected confirm state cleared after confirm")
	}
	if len(s.Deletes) != 1 || s.Deletes[0].Count != wantCount || s.Deletes[0].ID == 0 {
		t.Fatalf("expected in-flight delete task snapshot count=%d, got %+v", wantCount, s.Deletes)
	}
	// 删除进行中禁止再次触发清空。
	if s.CanEmptyTrash() {
		t.Fatalf("expected CanEmptyTrash=false while delete task in flight")
	}
	s.RequestEmptyTrash()
	if s.EmptyTrashConfirmOpen {
		t.Fatalf("expected request rejected while delete task in flight")
	}

	s.WaitAllAsync()

	if len(s.Deletes) != 0 {
		t.Fatalf("expected delete task removed after finish, got %+v", s.Deletes)
	}
	if p.Loading {
		t.Fatalf("expected silent refresh after empty trash without Loading flag")
	}
	if len(p.Visible) != 0 {
		t.Fatalf("expected refreshed trash pane empty, got %+v", p.Visible)
	}
	entries, err := os.ReadDir(trashDir)
	if err != nil {
		t.Fatalf("read trash dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected trash dir emptied, got %d entries", len(entries))
	}
	toasts := s.DrainToasts()
	if len(toasts) != 1 {
		t.Fatalf("expected a single completion toast, got %+v", toasts)
	}
	wantToast := fmt.Sprintf(i18n.T(s.Lang, i18n.ToastDeleted), fmt.Sprintf("%d %s", 3, i18n.T(s.Lang, i18n.ItemsUnit)))
	if toasts[0].Title != wantToast || toasts[0].IsError {
		t.Fatalf("unexpected toast: %+v, want title %q", toasts[0], wantToast)
	}

	// 清空后回收站为空，不再允许重复触发。
	if s.CanEmptyTrash() {
		t.Fatalf("expected CanEmptyTrash=false after trash emptied")
	}
	s.RequestEmptyTrash()
	if s.EmptyTrashConfirmOpen {
		t.Fatalf("expected request rejected when trash empty")
	}
}
