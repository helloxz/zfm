package zfmui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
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

func TestAppViewShellInteractionsAndIME(t *testing.T) {
	state := core.NewAppState()
	var syncedMode theme.Mode
	v := NewAppView(state, func(mode theme.Mode) {
		syncedMode = mode
	})

	tt := ui.NewTester(v.View, 1120, 720)
	// 模拟 macOS 左侧交通灯安全区
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	// 1. 验证初始中文文案正常渲染
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.M1BannerTitle)) {
		t.Fatalf("expected M1 Chinese banner text, got: %v", tt.Texts())
	}

	// 2. 验证新建标签页按钮与快捷键（Cmd+T / Cmd+W）
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.NewTab)); err != nil {
		t.Fatalf("click new tab: %v", err)
	}
	if len(state.Tabs) != 2 {
		t.Fatalf("expected 2 tabs after clicking '+', got %d", len(state.Tabs))
	}
	tt.Key(ui.Cmd, ui.KeyT)
	if len(state.Tabs) != 3 {
		t.Fatalf("expected 3 tabs after Cmd+T, got %d", len(state.Tabs))
	}
	tt.Key(ui.Cmd, ui.KeyW)
	if len(state.Tabs) != 2 {
		t.Fatalf("expected 2 tabs after Cmd+W, got %d", len(state.Tabs))
	}

	// 3. 验证中文输入框（IME 文本输入与中文标点预览）
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.M1IMEPlaceholder)); err != nil {
		t.Fatalf("focus IME verify input: %v", err)
	}
	sample := "原生文件管理器，测试！"
	tt.Type(sample)
	if state.IMETestText != sample {
		t.Fatalf("expected IME test input %q, got %q", sample, state.IMETestText)
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.M1IMEPreviewPrefix) + sample) {
		t.Fatalf("expected live IME preview text to render")
	}
	saveSnapshot(t, tt, "m1_v2_dark_zh.png")

	// 4. 验证通过左下角设置入口打开设置弹窗，并切换暗色 -> 亮色主题
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.Settings)); err != nil {
		t.Fatalf("click open settings: %v", err)
	}
	if !state.SettingsOpen {
		t.Fatalf("expected SettingsOpen=true after clicking settings button")
	}
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.ThemeLight)); err != nil {
		t.Fatalf("click light theme in settings: %v", err)
	}
	if state.ThemeMode != theme.ModeLight || syncedMode != theme.ModeLight {
		t.Fatalf("expected theme switched to Light, got state=%v synced=%v", state.ThemeMode, syncedMode)
	}
	saveSnapshot(t, tt, "m1_v2_light_settings.png")

	// 5. 在设置弹窗内验证中英文双语实时切换，并关闭弹窗
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.LangENName)); err != nil {
		t.Fatalf("click English in settings: %v", err)
	}
	if state.Lang != i18n.LangEN {
		t.Fatalf("expected LangEN after language switch")
	}
	if err := tt.Click(i18n.T(i18n.LangEN, i18n.Close)); err != nil {
		t.Fatalf("click close settings: %v", err)
	}
	if state.SettingsOpen {
		t.Fatalf("expected SettingsOpen=false after closing settings")
	}
	if !tt.HasText(i18n.T(i18n.LangEN, i18n.M1BannerTitle)) {
		t.Fatalf("expected English banner after language switch, got: %v", tt.Texts())
	}

	// 6. 验证 Cmd+, 快捷键可再次打开设置弹窗，按 Esc 关闭
	tt.Key(ui.Cmd, ui.KeyComma)
	if !state.SettingsOpen {
		t.Fatalf("expected SettingsOpen=true after Cmd+,")
	}
	tt.Key(0, ui.KeyEscape)
	if state.SettingsOpen {
		t.Fatalf("expected SettingsOpen=false after Escape")
	}
	saveSnapshot(t, tt, "m1_v2_light_en.png")

	// 7. 验证视图模式切换与隐藏文件开关
	if err := tt.Click(i18n.T(i18n.LangEN, i18n.GridView)); err != nil {
		t.Fatalf("click grid view: %v", err)
	}
	if state.ViewMode != core.ViewGrid {
		t.Fatalf("expected ViewGrid")
	}
	if err := tt.Click(i18n.T(i18n.LangEN, i18n.HiddenFiles)); err != nil {
		t.Fatalf("click hidden files: %v", err)
	}
	if !state.ShowHidden {
		t.Fatalf("expected ShowHidden=true")
	}

	// 8. 模拟 Windows 右侧窗口控制按钮安全区，验证无布局崩溃
	tt.SetTitleBar(ui.TitleBar{Height: 42, Right: 138})
	tt.Frame()
}
