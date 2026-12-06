package config

import (
	"os"
	"path/filepath"
	"testing"

	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

func TestPrefsLoadSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zfm", "prefs.json")

	// 文件不存在时回退默认值
	got := LoadFrom(path)
	if got != DefaultPrefs() {
		t.Fatalf("expected defaults, got %+v", got)
	}

	want := Prefs{
		Theme:      "dark",
		Lang:       "en",
		ViewMode:   "grid",
		ShowHidden: true,
	}
	if err := SaveTo(path, want); err != nil {
		t.Fatalf("SaveTo failed: %v", err)
	}

	loaded := LoadFrom(path)
	if loaded != want {
		t.Fatalf("round-trip mismatch: got %+v, want %+v", loaded, want)
	}

	// 验证 Apply 与 Snapshot 双向映射无损
	st := core.NewAppStateWithPath(t.TempDir())
	st.WaitAllAsync()
	Apply(st, loaded)
	if st.ThemeMode != theme.ModeDark || st.Lang != i18n.LangEN || st.ViewMode != core.ViewGrid || !st.ShowHidden {
		t.Fatalf("Apply state mismatch: %+v", st)
	}
	if snap := Snapshot(st); snap != want {
		t.Fatalf("Snapshot mismatch: got %+v, want %+v", snap, want)
	}

	// 验证损坏 JSON 优雅回退默认值
	if err := os.WriteFile(path, []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if fallback := LoadFrom(path); fallback != DefaultPrefs() {
		t.Fatalf("expected fallback to defaults on corrupt JSON, got %+v", fallback)
	}
}
