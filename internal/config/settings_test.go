package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

func TestSettingsLoadSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zfm", "settings.json")

	// 文件不存在时回退默认值
	got := LoadFrom(path)
	if !reflect.DeepEqual(got, DefaultSettings()) {
		t.Fatalf("expected defaults, got %+v", got)
	}

	want := Settings{
		Theme:          "dark",
		Lang:           "en",
		ViewMode:       "grid",
		ShowHidden:     true,
		FoldersFirst:   true,
		SortBy:         "size",
		SortAsc:        true,
		EditorWordWrap: true,
		// 收藏 / 快速访问 / 位置与设备的折叠状态属于纯界面偏好，与主题、语言一起走 settings.json
		BookmarksCollapsed:   true,
		QuickAccessCollapsed: true,
		QuickAccessHidden:    []string{"movies", "music"},
		LocationsCollapsed:   true,
		// 侧边栏宽度同样持久化，加载后应原样恢复
		SidebarWidth: 288,
		// 音频迷你播放器音量同样跨会话记忆
		AudioVolume: 0.65,
		// 启动恢复上次标签页开关同样持久化
		RestoreTabs: true,
	}
	if err := SaveTo(path, want); err != nil {
		t.Fatalf("SaveTo failed: %v", err)
	}

	loaded := LoadFrom(path)
	if !reflect.DeepEqual(loaded, want) {
		t.Fatalf("round-trip mismatch: got %+v, want %+v", loaded, want)
	}

	// 验证 Apply 与 Snapshot 双向映射无损
	st := core.NewAppStateWithPath(t.TempDir())
	st.WaitAllAsync()
	Apply(st, loaded)
	if st.ThemeMode != theme.ModeDark || st.Lang != i18n.LangEN || st.ViewMode != core.ViewGrid || !st.ShowHidden || !st.FoldersFirst {
		t.Fatalf("Apply state mismatch: %+v", st)
	}
	if st.SortBy != fsops.SortSize || !st.SortAsc {
		t.Fatalf("Apply sort mismatch: by=%v asc=%v", st.SortBy, st.SortAsc)
	}
	if !st.EditorWordWrap {
		t.Fatal("Apply should restore the editor word wrap preference")
	}
	if !st.BookmarksCollapsed {
		t.Fatal("Apply should restore the favorites collapsed preference")
	}
	if !st.QuickAccessCollapsed || !st.LocationsCollapsed {
		t.Fatal("Apply should restore the quick access / locations collapsed preference")
	}
	if hidden := st.QuickAccessHiddenIDs(); !reflect.DeepEqual(hidden, []string{"movies", "music"}) {
		t.Fatalf("Apply should restore quick access hidden IDs, got %v", hidden)
	}
	if st.SidebarWidth != 288 {
		t.Fatalf("Apply should restore the sidebar width, got %v", st.SidebarWidth)
	}
	if v := st.AudioVolumePreference(); v != 0.65 {
		t.Fatalf("Apply should restore the audio volume, got %v", v)
	}
	if !st.RestoreTabs {
		t.Fatal("Apply should restore the restore_tabs preference")
	}
	if pane := st.ActivePane(); pane == nil || pane.SortBy != fsops.SortSize || !pane.SortAsc {
		t.Fatalf("Apply sort not propagated to pane: %+v", pane)
	}
	if snap := Snapshot(st); !reflect.DeepEqual(snap, want) {
		t.Fatalf("Snapshot mismatch: got %+v, want %+v", snap, want)
	}

	// 验证损坏 JSON 优雅回退默认值
	if err := os.WriteFile(path, []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if fallback := LoadFrom(path); !reflect.DeepEqual(fallback, DefaultSettings()) {
		t.Fatalf("expected fallback to defaults on corrupt JSON, got %+v", fallback)
	}
}

func TestSettingsLegacySortMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	// 模拟旧版配置文件：完全没有 sort_by / sort_asc / anonymous_stats 字段
	legacy := `{"theme":"dark","lang":"en","view_mode":"list","show_hidden":false,"folders_first":false}`
	if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	got := LoadFrom(path)
	if got.SortBy != "modified" || got.SortAsc {
		t.Fatalf("expected legacy settings migrated to modified desc, got by=%q asc=%v", got.SortBy, got.SortAsc)
	}
	if got.Theme != "dark" || got.Lang != "en" {
		t.Fatalf("legacy fields should be preserved, got %+v", got)
	}
	if got.EditorWordWrap {
		t.Fatal("missing editor_word_wrap should fall back to false")
	}
	// 老配置缺少 sidebar_width 时必须回退默认宽度，不能出现 0 宽侧边栏。
	if got.SidebarWidth != core.DefaultSidebarWidth {
		t.Fatalf("missing sidebar_width should default to %v, got %v", core.DefaultSidebarWidth, got.SidebarWidth)
	}
	// 老配置缺少 anonymous_stats 时必须按默认（开启）处理，否则老用户会被静默关闭统计。
	if !got.AnonymousStats {
		t.Fatal("missing anonymous_stats should default to true")
	}
	// 老配置缺少 audio_volume 时回退默认音量，而不是静音。
	if got.AudioVolume != core.DefaultAudioVolume {
		t.Fatalf("missing audio_volume should default to %v, got %v", core.DefaultAudioVolume, got.AudioVolume)
	}
	// 老配置缺少 restore_tabs 时保持默认关闭。
	if got.RestoreTabs {
		t.Fatal("missing restore_tabs should default to false")
	}
	// 老配置缺少 quick_access_hidden 时默认全部显示。
	if len(got.QuickAccessHidden) != 0 {
		t.Fatalf("missing quick_access_hidden should show all entries, got %v", got.QuickAccessHidden)
	}

	// 未知排序标识回退名称排序，不 panic
	if f := fsops.ParseSortField("bogus"); f != fsops.SortName {
		t.Fatalf("expected unknown sort field to fall back to name, got %v", f)
	}
}

// TestSidebarWidthPersistedAndClamped 验证侧边栏宽度落盘回读，以及越界/异常值被钳制到合法区间。
func TestSidebarWidthPersistedAndClamped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	cases := []struct {
		raw  string
		want float32
	}{
		{`{"sidebar_width":288}`, 288},
		{`{"sidebar_width":9999}`, core.MaxSidebarWidth},
		{`{"sidebar_width":10}`, core.MinSidebarWidth},
		{`{"sidebar_width":-4}`, core.DefaultSidebarWidth},
		{`{}`, core.DefaultSidebarWidth},
	}
	for _, tc := range cases {
		if err := os.WriteFile(path, []byte(tc.raw), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := LoadFrom(path).SidebarWidth; got != tc.want {
			t.Fatalf("%s: sidebar_width = %v, want %v", tc.raw, got, tc.want)
		}
	}

	// 运行时 setter 同样钳制越界值
	st := core.NewAppStateWithPath(t.TempDir())
	st.WaitAllAsync()
	st.SetSidebarWidth(9999)
	if st.SidebarWidth != core.MaxSidebarWidth {
		t.Fatalf("SetSidebarWidth should clamp to maximum, got %v", st.SidebarWidth)
	}
}

func TestAnonymousStatsExplicitOffIsPreserved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"theme":"dark","anonymous_stats":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := LoadFrom(path); got.AnonymousStats {
		t.Fatal("explicit anonymous_stats=false must be preserved")
	}

	// 显式关闭后应能原样落盘并回读
	def := DefaultSettings()
	def.AnonymousStats = false
	if err := SaveTo(path, def); err != nil {
		t.Fatalf("SaveTo failed: %v", err)
	}
	if got := LoadFrom(path); got.AnonymousStats {
		t.Fatalf("round-trip lost anonymous_stats=false: %+v", got)
	}
}

// TestAnonymousStatsApplySnapshot 验证开关在设置与内存状态之间双向映射无损。
func TestAnonymousStatsApplySnapshot(t *testing.T) {
	st := core.NewAppStateWithPath(t.TempDir())
	st.WaitAllAsync()

	off := DefaultSettings()
	off.AnonymousStats = false
	Apply(st, off)
	if st.AnonymousStats {
		t.Fatal("Apply should restore anonymous_stats=false")
	}
	if snap := Snapshot(st); snap.AnonymousStats {
		t.Fatal("Snapshot should persist anonymous_stats=false")
	}

	on := DefaultSettings()
	Apply(st, on)
	if !st.AnonymousStats {
		t.Fatal("Apply should restore anonymous_stats=true")
	}
	if snap := Snapshot(st); !snap.AnonymousStats {
		t.Fatal("Snapshot should persist anonymous_stats=true")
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
		if p.SettingsPath != filepath.Join(wantCfg, "settings.json") {
			t.Fatalf("unexpected SettingsPath=%q", p.SettingsPath)
		}
		if p.CacheDir == "" || p.DataDir == "" || p.LogDir == "" || p.SessionPath == "" {
			t.Fatalf("expected non-empty DataDir, CacheDir, LogDir and SessionPath, got %+v", p)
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
			p.LogDir != filepath.Join(wantRoot, "data", "logs") ||
			p.SettingsPath != filepath.Join(wantRoot, "config", "settings.json") ||
			p.SessionPath != filepath.Join(wantRoot, "data", "session.json") {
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
			p.LogDir != filepath.Join(custom, "data", "logs") ||
			p.SettingsPath != filepath.Join(custom, "config", "settings.json") ||
			p.SessionPath != filepath.Join(custom, "data", "session.json") {
			t.Fatalf("unexpected override paths: %+v", p)
		}
	})
}

// TestAudioVolumePersistedAndClamped 验证音频音量落盘回读、静音值保留与越界钳制。
func TestAudioVolumePersistedAndClamped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	cases := []struct {
		raw  string
		want float64
	}{
		{`{"audio_volume":0.35}`, 0.35},
		{`{"audio_volume":0}`, 0}, // 显式 0 表示静音，必须保留
		{`{"audio_volume":2}`, 1},
		{`{"audio_volume":-1}`, core.DefaultAudioVolume},
		{`{}`, core.DefaultAudioVolume},
	}
	for _, tc := range cases {
		if err := os.WriteFile(path, []byte(tc.raw), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := LoadFrom(path).AudioVolume; got != tc.want {
			t.Fatalf("%s: audio_volume = %v, want %v", tc.raw, got, tc.want)
		}
	}

	// 运行时 setter 同样钳制越界值，并能被 Snapshot 回读
	st := core.NewAppStateWithPath(t.TempDir())
	st.WaitAllAsync()
	st.SetAudioVolume(2)
	if v := st.AudioVolumePreference(); v != 1 {
		t.Fatalf("SetAudioVolume should clamp to 1, got %v", v)
	}
	if snap := Snapshot(st); snap.AudioVolume != 1 {
		t.Fatalf("Snapshot should carry the clamped audio volume, got %v", snap.AudioVolume)
	}
}
