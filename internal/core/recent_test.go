package core

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"zfm/internal/fsops"
	"zfm/internal/platform"
)

func TestRecentLRUAndFiltering(t *testing.T) {
	root := t.TempDir()
	trashDir := filepath.Join(root, ".Trash")
	if err := os.Mkdir(trashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	platform.SetTrashDirHandler(func() string { return trashDir })
	defer platform.SetTrashDirHandler(nil)

	s := NewAppStateWithPath(root)
	s.WaitAsync()

	now := time.Unix(1700000000, 0)
	s.recentNow = func() time.Time {
		now = now.Add(time.Second)
		return now
	}

	changes := 0
	s.SetOnRecentChange(func() { changes++ })

	// 虚拟路径、相对路径、废纸篓内文件一律不记入
	if s.RecordRecentFile("") ||
		s.RecordRecentFile("relative.txt") ||
		s.RecordRecentFile(platform.VirtualRecentPath) ||
		s.RecordRecentFile(platform.VirtualTrashPath) ||
		s.RecordRecentFile(filepath.Join(trashDir, "deleted.txt")) {
		t.Fatal("invalid paths should not be recorded")
	}
	if changes != 0 {
		t.Fatalf("expected 0 change callbacks, got %d", changes)
	}

	// 写入超过 MaxRecentItems 的记录，验证 LRU 淘汰最旧项
	for i := 0; i < MaxRecentItems+5; i++ {
		p := filepath.Join(root, fmt.Sprintf("f-%03d.txt", i))
		if !s.RecordRecentFile(p) {
			t.Fatalf("failed to record %s", p)
		}
	}
	snap := s.RecentSnapshot()
	if len(snap) != MaxRecentItems {
		t.Fatalf("expected %d items, got %d", MaxRecentItems, len(snap))
	}
	if snap[0].Path != filepath.Join(root, fmt.Sprintf("f-%03d.txt", MaxRecentItems+4)) {
		t.Fatalf("expected newest at index 0, got %s", snap[0].Path)
	}
	// 再次打开已有条目应去重置顶，数量不变
	reopen := filepath.Join(root, "f-010.txt")
	s.RecordRecentFile(reopen)
	snap = s.RecentSnapshot()
	if len(snap) != MaxRecentItems || snap[0].Path != reopen {
		t.Fatalf("expected %s promoted to index 0, got len=%d first=%s", reopen, len(snap), snap[0].Path)
	}
}

func TestRecentViewLoadSortIsolationAndActions(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "docs")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	f1 := filepath.Join(root, "alpha.txt")
	f2 := filepath.Join(sub, "beta.md")
	hidden := filepath.Join(sub, ".env")
	missing := filepath.Join(sub, "gone.txt")
	for _, p := range []string{f1, f2, hidden} {
		if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// 注入打开处理器，不真正启动系统程序
	platform.SetOpenDefaultHandler(func(string) error { return nil })
	defer platform.SetOpenDefaultHandler(nil)

	s := NewAppStateWithPath(root)
	s.HomeDir = root
	s.WaitAsync()

	// 普通目录设为按名称升序，验证最近打开视图排序隔离
	s.SetSort(fsops.SortName, true)

	now := time.Unix(1700001000, 0)
	s.recentNow = func() time.Time {
		now = now.Add(10 * time.Second)
		return now
	}

	// 目录进入不应被记入最近打开
	if err := s.OpenEntry(fsops.Entry{Name: "docs", Path: sub, IsDir: true}); err != nil {
		t.Fatalf("OpenEntry dir error: %v", err)
	}
	s.WaitAsync()
	if s.RecentCount() != 0 {
		t.Fatalf("opening directory should not add recent entry, got %d", s.RecentCount())
	}

	// 依次打开普通文件、隐藏文件，并额外塞一条已不存在的路径
	if err := s.OpenEntry(fsops.Entry{Name: "alpha.txt", Path: f1}); err != nil {
		t.Fatalf("OpenEntry f1 error: %v", err)
	}
	s.RecordRecentFile(missing)
	s.RecordRecentFile(hidden)
	s.OpenTextEditor(fsops.Entry{Name: "beta.md", Path: f2, Size: 5}, false)
	s.WaitAsync()
	s.CloseTextEditor()

	// 进入「最近打开」虚拟视图
	s.NavigateCurrent(platform.VirtualRecentPath)
	s.WaitAsync()

	pane := s.ActivePane()
	if !pane.IsRecent() || !pane.IsVirtual() {
		t.Fatalf("expected active pane in recent view, got %q", pane.Path)
	}
	if pane.SortBy != fsops.SortModTime || pane.SortAsc {
		t.Fatalf("recent view should default to SortModTime desc, got sortBy=%v asc=%v", pane.SortBy, pane.SortAsc)
	}
	// missing 应被过滤；隐藏文件 .env 应保留；顺序按打开时间倒序：beta.md -> .env -> alpha.txt
	if len(pane.Visible) != 3 {
		t.Fatalf("expected 3 visible recent files, got %d: %+v", len(pane.Visible), pane.Visible)
	}
	if pane.Visible[0].Path != f2 || pane.Visible[1].Path != hidden || pane.Visible[2].Path != f1 {
		t.Fatalf("unexpected recent order: %q, %q, %q", pane.Visible[0].Path, pane.Visible[1].Path, pane.Visible[2].Path)
	}
	// 位置列应把 HomeDir 折叠为 "~"
	if pane.Visible[0].Location != filepath.Join("~", "docs") {
		t.Fatalf("expected folded location ~/docs, got %q", pane.Visible[0].Location)
	}
	if pane.Visible[2].Location != "~" {
		t.Fatalf("expected folded location ~, got %q", pane.Visible[2].Location)
	}

	// 在最近打开里临时改排序，不应覆盖全局偏好
	s.SetSort(fsops.SortSize, true)
	if s.SortBy != fsops.SortName || !s.SortAsc {
		t.Fatalf("global sort preference should remain Name asc, got %v %v", s.SortBy, s.SortAsc)
	}

	// 虚拟视图护栏：禁止上级、新建、粘贴、收藏当前视图
	if s.GoUpCurrent() {
		t.Fatal("GoUpCurrent should be disabled in recent view")
	}
	s.CreateNewFolder()
	s.CreateNewFile()
	s.WaitAsync()

	// 重命名联动：改名后最近打开中的路径同步更新
	s.StartRename(f2, "beta.md")
	pane.RenameInput = "beta-renamed.md"
	s.CommitRename()
	s.WaitAsync()
	f2Renamed := filepath.Join(sub, "beta-renamed.md")
	if _, err := os.Stat(f2Renamed); err != nil {
		t.Fatalf("expected renamed file on disk: %v", err)
	}
	foundRenamed := false
	for _, it := range s.RecentSnapshot() {
		if it.Path == f2Renamed {
			foundRenamed = true
		}
		if it.Path == f2 {
			t.Fatalf("old path %s should have been updated in recent list", f2)
		}
	}
	if !foundRenamed {
		t.Fatalf("expected renamed path %s in recent list", f2Renamed)
	}

	// 从最近打开移除单条：磁盘文件仍保留
	if removed := s.RemoveRecentPaths([]string{f1}); removed != 1 {
		t.Fatalf("expected 1 removed, got %d", removed)
	}
	s.WaitAsync()
	if _, err := os.Stat(f1); err != nil {
		t.Fatalf("RemoveRecentPaths must not delete file on disk: %v", err)
	}

	// 「打开所在文件夹」应跳到父目录、恢复全局排序并选中目标文件
	s.RevealInFolder(f2Renamed)
	s.WaitAsync()
	pane = s.ActivePane()
	if pane.Path != sub {
		t.Fatalf("expected RevealInFolder to navigate to %q, got %q", sub, pane.Path)
	}
	if pane.SortBy != fsops.SortName || !pane.SortAsc {
		t.Fatalf("leaving recent view should restore global sort, got %v %v", pane.SortBy, pane.SortAsc)
	}
	if pane.SelectedRow < 0 || pane.SelectedRow >= len(pane.Visible) || pane.Visible[pane.SelectedRow].Path != f2Renamed {
		t.Fatalf("expected %q selected after RevealInFolder, row=%d", f2Renamed, pane.SelectedRow)
	}

	// 在普通目录将文件移入回收站后，应同步从最近打开记录中清理
	platform.SetTrashHandler(func(p string) error {
		return os.Rename(p, filepath.Join(root, ".trash-"+filepath.Base(p)))
	})
	defer platform.SetTrashHandler(nil)
	s.TrashPaths([]string{f2Renamed})
	s.WaitAsync()
	for _, it := range s.RecentSnapshot() {
		if it.Path == f2Renamed {
			t.Fatalf("trashed file %s should be removed from recent list", f2Renamed)
		}
	}

	// 清空最近打开
	s.NavigateCurrent(platform.VirtualRecentPath)
	s.WaitAsync()
	s.ClearRecent()
	s.WaitAsync()
	if s.RecentCount() != 0 || len(s.ActivePane().Visible) != 0 {
		t.Fatalf("expected empty recent view after ClearRecent, count=%d visible=%d", s.RecentCount(), len(s.ActivePane().Visible))
	}
}
