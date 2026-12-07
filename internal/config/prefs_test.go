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
		Theme:        "dark",
		Lang:         "en",
		ViewMode:     "grid",
		ShowHidden:   true,
		FoldersFirst: true,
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
	if st.ThemeMode != theme.ModeDark || st.Lang != i18n.LangEN || st.ViewMode != core.ViewGrid || !st.ShowHidden || !st.FoldersFirst {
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

func TestResolvePathsDevProdAndOverride(t *testing.T) {
	// 1. 生产模式：未设置 MYGO_DEV / MYGO_ENV / ZFM_DATA_DIR 时使用系统标准目录
	t.Run("production", func(t *testing.T) {
		t.Setenv("MYGO_DEV", "")
		t.Setenv("MYGO_ENV", "")
		t.Setenv("ZFM_DATA_DIR", "")

		p, err := ResolvePaths()
		if err != nil {
			t.Fatalf("ResolvePaths prod failed: %v", err)
		}
		if p.IsDev {
			t.Fatalf("expected IsDev=false in production")
		}
		cfgBase, err := os.UserConfigDir()
		if err != nil {
			t.Fatalf("UserConfigDir: %v", err)
		}
		wantCfg := filepath.Join(cfgBase, "zfm")
		if p.ConfigDir != wantCfg {
			t.Fatalf("expected ConfigDir=%q, got %q", wantCfg, p.ConfigDir)
		}
		if p.PrefsPath != filepath.Join(wantCfg, "prefs.json") {
			t.Fatalf("unexpected PrefsPath=%q", p.PrefsPath)
		}
		if p.CacheDir == "" || p.DataDir == "" {
			t.Fatalf("expected non-empty DataDir and CacheDir, got %+v", p)
		}
	})

	// 2. 开发模式：MYGO_DEV=1 自动隔离到项目根目录的 data/{config,data,cache}
	t.Run("dev-mode", func(t *testing.T) {
		t.Setenv("MYGO_DEV", "1")
		t.Setenv("MYGO_ENV", "development")
		t.Setenv("ZFM_DATA_DIR", "")

		p, err := ResolvePaths()
		if err != nil {
			t.Fatalf("ResolvePaths dev failed: %v", err)
		}
		if !p.IsDev {
			t.Fatalf("expected IsDev=true in dev mode")
		}
		projRoot := findProjectRoot()
		if projRoot == "" {
			t.Fatalf("expected non-empty project root containing go.mod")
		}
		wantRoot := filepath.Join(projRoot, "data")
		if p.ConfigDir != filepath.Join(wantRoot, "config") ||
			p.DataDir != filepath.Join(wantRoot, "data") ||
			p.CacheDir != filepath.Join(wantRoot, "cache") ||
			p.PrefsPath != filepath.Join(wantRoot, "config", "prefs.json") {
			t.Fatalf("unexpected dev paths: %+v (want under %q)", p, wantRoot)
		}
	})

	// 3. 显式环境变量 ZFM_DATA_DIR 拥有最高优先级
	t.Run("env-override", func(t *testing.T) {
		custom := filepath.Join(t.TempDir(), "portable-zfm")
		t.Setenv("MYGO_DEV", "1")
		t.Setenv("ZFM_DATA_DIR", custom)

		p, err := ResolvePaths()
		if err != nil {
			t.Fatalf("ResolvePaths override failed: %v", err)
		}
		if p.ConfigDir != filepath.Join(custom, "config") ||
			p.DataDir != filepath.Join(custom, "data") ||
			p.CacheDir != filepath.Join(custom, "cache") ||
			p.PrefsPath != filepath.Join(custom, "config", "prefs.json") {
			t.Fatalf("unexpected override paths: %+v", p)
		}
	})
}
