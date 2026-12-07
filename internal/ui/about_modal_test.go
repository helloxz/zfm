package zfmui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/i18n"
)

// TestAboutModalContentAndInteractions 覆盖关于弹窗的内容、版本号、
// 设置/关于互斥以及 Esc、Cmd+W 的关闭行为。
func TestAboutModalContentAndInteractions(t *testing.T) {
	state := core.NewAppStateWithPath(t.TempDir())
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	v.AppVersion = "0.1.0"
	checkCalls := 0
	v.OnCheckUpdates = func() { checkCalls++ }

	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	state.OpenAbout()
	tt.Frame()

	if !state.AboutOpen {
		t.Fatalf("expected AboutOpen=true")
	}
	saveSnapshot(t, tt, "about_zh.png")
	for _, want := range []string{
		i18n.T(i18n.LangZH, i18n.About),
		i18n.T(i18n.LangZH, i18n.AboutIntro),
		"ZFM",
		"v0.1.0",
		"GitHub",
		i18n.T(i18n.LangZH, i18n.CheckForUpdates),
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected about modal text %q, got %v", want, tt.Texts())
		}
	}

	// 点击检查更新按钮触发入口层注入的回调
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.CheckForUpdates)); err != nil {
		t.Fatalf("click check for updates: %v", err)
	}
	if checkCalls != 1 {
		t.Fatalf("check updates callback called %d times, want 1", checkCalls)
	}

	// Esc 关闭关于弹窗
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if state.AboutOpen {
		t.Fatalf("expected Esc to close about modal")
	}

	// 设置底部入口打开关于，并自动关闭设置
	state.ToggleSettings()
	tt.Frame()
	saveSnapshot(t, tt, "settings_with_about_entry_zh.png")
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.About)); err != nil {
		t.Fatalf("click about from settings: %v", err)
	}
	tt.Frame()
	if !state.AboutOpen || state.SettingsOpen {
		t.Fatalf("expected settings closed and about open, got settings=%v about=%v", state.SettingsOpen, state.AboutOpen)
	}

	// Cmd+W 对应的关闭命令优先关闭关于弹窗
	v.HandleCloseCommand()
	if state.AboutOpen {
		t.Fatalf("expected close command to close about modal")
	}

	// 打开设置时关闭关于，避免模态叠加
	state.OpenAbout()
	state.ToggleSettings()
	if state.AboutOpen || !state.SettingsOpen {
		t.Fatalf("expected about closed and settings open, got settings=%v about=%v", state.SettingsOpen, state.AboutOpen)
	}

	// 英文文案
	state.SetLang(i18n.LangEN)
	state.OpenAbout()
	tt.SetDark(true)
	tt.Frame()
	saveSnapshot(t, tt, "about_en_dark.png")
	if !tt.HasText("About ZFM") || !tt.HasText("Version v0.1.0") {
		t.Fatalf("expected English about texts, got %v", tt.Texts())
	}

	// 开发版无版本号时回退为 dev
	v.AppVersion = ""
	if got := v.versionText(); got != "dev" {
		t.Fatalf("versionText() = %q, want dev", got)
	}
}
