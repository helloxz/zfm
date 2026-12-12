package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"zfm/internal/core"
)

func TestSessionLoadSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "session.json")

	// 文件不存在时静默返回空会话，不报错。
	got, err := LoadSession(path)
	if err != nil {
		t.Fatalf("LoadSession missing file returned err: %v", err)
	}
	if len(got.Tabs) != 0 {
		t.Fatalf("expected empty session, got %+v", got)
	}

	want := core.TabSession{
		ActiveTab: 1,
		Tabs: []core.SessionTab{
			{Panes: []string{"/tmp/one"}, ActivePane: 0},
			{Panes: []string{"/tmp/left", "/tmp/right"}, ActivePane: 1},
		},
	}
	if err := SaveSession(path, want); err != nil {
		t.Fatalf("SaveSession failed: %v", err)
	}

	loaded, err := LoadSession(path)
	if err != nil {
		t.Fatalf("LoadSession failed: %v", err)
	}
	if loaded.ActiveTab != want.ActiveTab || len(loaded.Tabs) != len(want.Tabs) {
		t.Fatalf("round-trip mismatch: got %+v, want %+v", loaded, want)
	}
	for i := range want.Tabs {
		if loaded.Tabs[i].ActivePane != want.Tabs[i].ActivePane || !slices.Equal(loaded.Tabs[i].Panes, want.Tabs[i].Panes) {
			t.Fatalf("tab %d mismatch: got %+v, want %+v", i, loaded.Tabs[i], want.Tabs[i])
		}
	}

	// 保存空会话时自动移除旧文件。
	if err := SaveSession(path, core.TabSession{}); err != nil {
		t.Fatalf("SaveSession empty failed: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected empty session save to remove file, stat err=%v", err)
	}
}

func TestSessionSanitizeAndCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")

	// 损坏 JSON 返回错误，供入口层记日志后回退默认单标签。
	if err := os.WriteFile(path, []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSession(path); err == nil {
		t.Fatal("expected error for corrupt session.json")
	}

	// 验证过滤空标签/空路径、每标签最多 2 栏、ActiveTab 随过滤同步重映射、ActivePane 越界钳制。
	raw := `{
  "version": 1,
  "active_tab": 2,
  "tabs": [
    {"panes": ["", "   "], "active_pane": 0},
    {"panes": ["/a", "/b", "/c"], "active_pane": 5},
    {"panes": ["", "/d"], "active_pane": 1}
  ]
}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadSession(path)
	if err != nil {
		t.Fatalf("LoadSession failed: %v", err)
	}
	if len(got.Tabs) != 2 {
		t.Fatalf("expected 2 valid tabs, got %+v", got)
	}
	if got.ActiveTab != 1 {
		t.Fatalf("ActiveTab = %d, want 1 (remapped after dropping empty tab 0)", got.ActiveTab)
	}
	if !slices.Equal(got.Tabs[0].Panes, []string{"/a", "/b"}) || got.Tabs[0].ActivePane != 0 {
		t.Fatalf("unexpected tab 0: %+v", got.Tabs[0])
	}
	if !slices.Equal(got.Tabs[1].Panes, []string{"/d"}) || got.Tabs[1].ActivePane != 0 {
		t.Fatalf("unexpected tab 1: %+v", got.Tabs[1])
	}

	// 验证最大标签数上限。
	over := core.TabSession{ActiveTab: core.MaxSessionTabs + 5}
	for i := 0; i < core.MaxSessionTabs+10; i++ {
		over.Tabs = append(over.Tabs, core.SessionTab{Panes: []string{fmt.Sprintf("/dir/%d", i)}})
	}
	if err := SaveSession(path, over); err != nil {
		t.Fatalf("SaveSession over limit failed: %v", err)
	}
	got, err = LoadSession(path)
	if err != nil {
		t.Fatalf("LoadSession over limit failed: %v", err)
	}
	if len(got.Tabs) != core.MaxSessionTabs || got.ActiveTab != 0 {
		t.Fatalf("expected clamped %d tabs and active 0, got len=%d active=%d", core.MaxSessionTabs, len(got.Tabs), got.ActiveTab)
	}

	// RemoveSession 幂等，多次调用不报错。
	if err := RemoveSession(path); err != nil {
		t.Fatalf("RemoveSession failed: %v", err)
	}
	if err := RemoveSession(path); err != nil {
		t.Fatalf("second RemoveSession failed: %v", err)
	}
}
