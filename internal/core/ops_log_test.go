package core

import (
	"os"
	"path/filepath"
	"testing"

	"zfm/internal/applog"
	"zfm/internal/platform"
)

// findLogKind 返回第一条指定类型的日志；找不到时直接失败，并打印全部记录便于排错。
func findLogKind(t *testing.T, kind string) applog.Entry {
	t.Helper()
	all := applog.Recent(50)
	for _, e := range all {
		if e.Kind == kind {
			return e
		}
	}
	t.Fatalf("expected a %q log entry, got %+v", kind, all)
	return applog.Entry{}
}

// TestTrashPathsWritesLogSummary 校验移入回收站只落一条概要日志：总数、成功数与代表条目。
func TestTrashPathsWritesLogSummary(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.txt")
	b := filepath.Join(dir, "b.txt")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	platform.SetTrashHandler(func(string) error { return nil })
	defer platform.SetTrashHandler(nil)

	s := NewAppStateWithPath(dir)
	s.WaitAllAsync()
	applog.Clear()

	s.TrashPaths([]string{a, b})
	s.WaitAllAsync()

	e := findLogKind(t, applog.KindTrash)
	if e.Total != 2 || e.Done != 2 {
		t.Fatalf("expected 2/2 trashed, got %+v", e)
	}
	if len(e.Names) != 2 || e.Names[0] != "a.txt" || e.Names[1] != "b.txt" {
		t.Fatalf("unexpected names: %v", e.Names)
	}
	if e.Src != dir || e.Err != "" {
		t.Fatalf("unexpected source/err: %+v", e)
	}

	// 只记一条：避免批量操作把日志刷爆。
	count := 0
	for _, x := range applog.Recent(50) {
		if x.Kind == applog.KindTrash {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected exactly 1 trash entry, got %d", count)
	}
}

// TestPermanentDeleteWritesLogSummary 校验永久删除记录成功数与代表条目。
func TestPermanentDeleteWritesLogSummary(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "gone.txt")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewAppStateWithPath(dir)
	s.WaitAllAsync()
	applog.Clear()

	s.RequestPermanentDelete([]string{target})
	s.ConfirmPermanentDelete()
	s.WaitAllAsync()

	e := findLogKind(t, applog.KindDelete)
	if e.Total != 1 || e.Done != 1 || e.Err != "" {
		t.Fatalf("unexpected delete entry: %+v", e)
	}
	if len(e.Names) != 1 || e.Names[0] != "gone.txt" {
		t.Fatalf("unexpected names: %v", e.Names)
	}
}

// TestPasteWritesLogSummary 校验应用内粘贴（复制语义）在后台收尾时写入操作概要。
func TestPasteWritesLogSummary(t *testing.T) {
	src := t.TempDir()
	note := filepath.Join(src, "note.txt")
	if err := os.WriteFile(note, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	s := NewAppStateWithPath(dst)
	s.WaitAllAsync()
	applog.Clear()

	s.CopyPaths([]string{note})
	s.PasteIntoCurrent()
	s.WaitAllAsync()

	e := findLogKind(t, applog.KindPaste)
	if e.Total != 1 || e.Done != 1 {
		t.Fatalf("expected 1/1 pasted, got %+v", e)
	}
	if e.Dest != dst {
		t.Fatalf("expected dest %q, got %q", dst, e.Dest)
	}
	if len(e.Names) != 1 || e.Names[0] != "note.txt" {
		t.Fatalf("unexpected names: %v", e.Names)
	}
}

// TestPushToastWritesErrorLog 校验所有用户可见错误都经由 pushToast 单点落日志。
func TestPushToastWritesErrorLog(t *testing.T) {
	s := NewAppStateWithPath(t.TempDir())
	s.WaitAllAsync()
	applog.Clear()

	s.pushToast("操作失败", "permission denied", true)
	// 普通提示不应污染错误日志。
	s.pushToast("已复制", "", false)

	all := applog.Recent(10)
	if len(all) != 1 {
		t.Fatalf("expected exactly 1 error entry, got %+v", all)
	}
	if all[0].Kind != applog.KindError || all[0].Level != applog.LevelError ||
		all[0].Note != "操作失败" || all[0].Err != "permission denied" {
		t.Fatalf("unexpected error entry: %+v", all[0])
	}
}
