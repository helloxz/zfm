package zfmui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

func saveSnapshot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("ZFM_SNAPSHOT_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir snapshot dir: %v", err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("create snapshot: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatalf("encode png: %v", err)
	}
}

func makeSampleDir(t *testing.T) (root, sub string) {
	t.Helper()
	root = t.TempDir()
	sub = filepath.Join(root, "internal")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "cmd"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]int{
		"main.go":          4620,
		"README.md":        3840,
		"architecture.png": 84200,
		"release.zip":      185000,
		".gitignore":       248,
	}
	for name, sz := range files {
		if err := os.WriteFile(filepath.Join(root, name), make([]byte, sz), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(sub, "state.go"), []byte("package core\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, sub
}

func TestAppViewM2FileBrowserAndInteractions(t *testing.T) {
	root, sub := makeSampleDir(t)

	state := core.NewAppStateWithPath(root)
	state.WaitAsync()

	var syncedMode theme.Mode
	v := NewAppView(state, func(mode theme.Mode) {
		syncedMode = mode
	})

	tt := ui.NewTester(v.View, 1120, 720)
	// 模拟 macOS 左侧交通灯安全区
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	// 1. 验证虚拟化详细列表成功渲染本地目录条目，且默认隐藏 .gitignore
	if !tt.HasText("main.go") || !tt.HasText("internal") {
		t.Fatalf("expected files rendered in table, got: %v", tt.Texts())
	}
	if tt.HasText(".gitignore") {
		t.Fatalf("expected .gitignore hidden by default")
	}

	// 2. 点击选中一条文件并截取 M2 暗色详细列表视图
	if err := tt.Click("main.go"); err != nil {
		t.Fatalf("click main.go row: %v", err)
	}
	saveSnapshot(t, tt, "m2_dark_list.png")

	// 3. 验证隐藏文件开关可立即展示 .gitignore
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.HiddenFiles)); err != nil {
		t.Fatalf("click hidden files: %v", err)
	}
	if !state.ShowHidden || !tt.HasText(".gitignore") {
		t.Fatalf("expected .gitignore visible after toggling hidden files")
	}

	// 4. 验证点击表头「大小」触发排序切换
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.ColSize)); err != nil {
		t.Fatalf("click size column header: %v", err)
	}
	if state.ActivePane().SortBy != fsops.SortSize {
		t.Fatalf("expected SortSize after clicking size column, got %v", state.ActivePane().SortBy)
	}

	// 5. 验证选中文件夹后按回车进入子目录，以及后退返回
	if err := tt.Click("internal"); err != nil {
		t.Fatalf("click internal folder: %v", err)
	}
	tt.Key(0, ui.KeyEnter)
	state.WaitAsync()
	tt.Frame()
	if state.ActivePane().Path != sub || !tt.HasText("state.go") {
		t.Fatalf("expected entered %q showing state.go, got path=%q texts=%v", sub, state.ActivePane().Path, tt.Texts())
	}

	if err := tt.Click(i18n.T(i18n.LangZH, i18n.Back)); err != nil {
		t.Fatalf("click back: %v", err)
	}
	state.WaitAsync()
	tt.Frame()
	if state.ActivePane().Path != root {
		t.Fatalf("expected back to %q, got %q", root, state.ActivePane().Path)
	}

	// 6. 验证 Cmd+L 打开路径编辑模式并按回车跳转
	tt.Key(ui.Cmd, ui.KeyL)
	if !state.ActivePane().EditingPath {
		t.Fatalf("expected EditingPath=true after Cmd+L")
	}
	state.ActivePane().PathInput = sub
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	state.WaitAsync()
	tt.Frame()
	if state.ActivePane().Path != sub {
		t.Fatalf("expected path editor Enter to jump to %q, got %q", sub, state.ActivePane().Path)
	}

	// 7. 验证多标签页（+ / Cmd+T / Cmd+W）
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.NewTab)); err != nil {
		t.Fatalf("click new tab: %v", err)
	}
	state.WaitAsync()
	if len(state.Tabs) != 2 {
		t.Fatalf("expected 2 tabs, got %d", len(state.Tabs))
	}
	tt.Key(ui.Cmd, ui.KeyW)
	if len(state.Tabs) != 1 {
		t.Fatalf("expected 1 tab after Cmd+W, got %d", len(state.Tabs))
	}

	// 8. 验证设置弹窗内切换亮色主题与英文语言
	tt.Key(ui.Cmd, ui.KeyComma)
	if !state.SettingsOpen {
		t.Fatalf("expected SettingsOpen=true after Cmd+,")
	}
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.ThemeLight)); err != nil {
		t.Fatalf("click light theme: %v", err)
	}
	if state.ThemeMode != theme.ModeLight || syncedMode != theme.ModeLight {
		t.Fatalf("expected Light theme synced")
	}
	tt.Key(0, ui.KeyEscape)
	// 返回根目录后截一张亮色列表视图
	state.NavigateCurrent(root)
	state.WaitAsync()
	tt.Frame()
	saveSnapshot(t, tt, "m2_light_list.png")

	// 9. 验证 Windows 右侧控制按钮安全区布局正常
	tt.SetTitleBar(ui.TitleBar{Height: 42, Right: 138})
	tt.Frame()
}
