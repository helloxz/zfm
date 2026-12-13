package config

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"zfm/internal/core"
	"zfm/internal/platform"
)

func TestRecentSaveLoadAndCap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "recent.json")

	// 不存在时返回空且不报错
	got, err := LoadRecent(path)
	if err != nil {
		t.Fatalf("LoadRecent missing file error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty items, got %d", len(got))
	}

	// 构造超出上限的记录 + 掺杂空路径和虚拟路径
	items := make([]core.RecentItem, 0, core.MaxRecentItems+10)
	items = append(items,
		core.RecentItem{Path: "", OpenedAt: 999},
		core.RecentItem{Path: platform.VirtualRecentPath, OpenedAt: 998},
		core.RecentItem{Path: platform.VirtualTrashPath, OpenedAt: 997},
	)
	for i := 0; i < core.MaxRecentItems+5; i++ {
		items = append(items, core.RecentItem{
			Path:     filepath.Join(dir, fmt.Sprintf("file-%03d.txt", i)),
			OpenedAt: int64(1700000000 + i),
		})
	}

	if err := SaveRecent(path, items); err != nil {
		t.Fatalf("SaveRecent error: %v", err)
	}

	loaded, err := LoadRecent(path)
	if err != nil {
		t.Fatalf("LoadRecent error: %v", err)
	}
	if len(loaded) != core.MaxRecentItems {
		t.Fatalf("expected %d items after cap, got %d", core.MaxRecentItems, len(loaded))
	}
	wantFirst := filepath.Join(dir, "file-000.txt")
	if loaded[0].Path != wantFirst || loaded[0].OpenedAt != 1700000000 {
		t.Fatalf("unexpected first loaded item: %+v", loaded[0])
	}
}

func TestRecentQuarantineCorruptFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "recent.json")
	if err := os.WriteFile(path, []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRecent(path); err == nil {
		t.Fatal("expected parse error for corrupt recent.json")
	}
	if err := QuarantineRecent(path); err != nil {
		t.Fatalf("QuarantineRecent error: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected original recent.json removed, got err=%v", err)
	}
	if _, err := os.Stat(path + ".bad"); err != nil {
		t.Fatalf("expected quarantined .bad file, got err=%v", err)
	}
}
