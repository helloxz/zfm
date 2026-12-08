package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zfm/internal/core"
)

func TestBookmarksSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config", "bookmarks.json")
	items := []core.Bookmark{
		{ID: "bm-1", Path: "/tmp/a", Label: "设计素材", Color: core.BookmarkColorRed},
		{ID: "bm-2", Path: "/tmp/b"},
	}
	if err := SaveBookmarks(path, items); err != nil {
		t.Fatalf("save bookmarks: %v", err)
	}

	// 磁盘结构稳定：带版本号、按数组顺序保存、不写入运行时状态
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Version int `json:"version"`
		Items   []struct {
			ID    string `json:"id"`
			Path  string `json:"path"`
			Label string `json:"label"`
			Color string `json:"color"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("parse saved bookmarks: %v", err)
	}
	if file.Version != BookmarksVersion {
		t.Fatalf("unexpected version %d", file.Version)
	}
	if len(file.Items) != 2 || file.Items[0].Color != "red" || file.Items[1].Color != "" {
		t.Fatalf("unexpected items on disk: %+v", file.Items)
	}
	if strings.Contains(string(raw), "Missing") || strings.Contains(string(raw), "missing") {
		t.Fatalf("runtime state must not be persisted: %s", raw)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("atomic write must not leave a temp file behind")
	}

	loaded, err := LoadBookmarks(path)
	if err != nil {
		t.Fatalf("load bookmarks: %v", err)
	}
	if len(loaded) != 2 {
		t.Fatalf("expected 2 bookmarks, got %+v", loaded)
	}
	if loaded[0].ID != "bm-1" || loaded[0].Label != "设计素材" || loaded[0].Color != core.BookmarkColorRed {
		t.Fatalf("unexpected first bookmark: %+v", loaded[0])
	}
	if loaded[1].Path != "/tmp/b" || loaded[1].Color != core.BookmarkColorNone {
		t.Fatalf("unexpected second bookmark: %+v", loaded[1])
	}
}

func TestBookmarksMissingFileAndUnknownColor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bookmarks.json")
	items, err := LoadBookmarks(path)
	if err != nil || len(items) != 0 {
		t.Fatalf("missing file must load as empty, got %v (err=%v)", items, err)
	}

	// 未知颜色按「无颜色」处理，保证向前兼容（新版本写入的颜色不会让旧版本报错）
	raw := `{"version":1,"items":[{"id":"bm-1","path":"/tmp/a","color":"chartreuse"}]}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	items, err = LoadBookmarks(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(items) != 1 || items[0].Color != core.BookmarkColorNone {
		t.Fatalf("unknown color must fall back to none, got %+v", items)
	}

	// 空路径条目属于损坏数据，保存时应被丢弃
	if err := SaveBookmarks(path, []core.Bookmark{{ID: "bm-1", Path: ""}, {ID: "bm-2", Path: "/tmp/b"}}); err != nil {
		t.Fatalf("save: %v", err)
	}
	items, err = LoadBookmarks(path)
	if err != nil || len(items) != 1 || items[0].Path != "/tmp/b" {
		t.Fatalf("expected only valid path persisted, got %+v (err=%v)", items, err)
	}
}

func TestBookmarksCorruptFileQuarantine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bookmarks.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"items":[`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadBookmarks(path); err == nil {
		t.Fatalf("expected corrupt json to return an error")
	}
	if err := QuarantineBookmarks(path); err != nil {
		t.Fatalf("quarantine: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("corrupt file should be moved away")
	}
	if _, err := os.Stat(path + ".bad"); err != nil {
		t.Fatalf("corrupt file should be preserved as .bad, got %v", err)
	}
}

func TestResolvePathsIncludesBookmarks(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ZFM_DATA_DIR", root)
	paths, err := ResolvePaths()
	if err != nil {
		t.Fatalf("resolve paths: %v", err)
	}
	if paths.BookmarksPath != filepath.Join(root, "config", "bookmarks.json") {
		t.Fatalf("unexpected bookmarks path %q", paths.BookmarksPath)
	}
}
