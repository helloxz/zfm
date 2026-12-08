package zfmui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/i18n"
)

// TestSidebarMenuAndAboutModal 覆盖侧栏「更多」汉堡菜单与关于弹窗：
// 菜单包含设置/检查更新/关于，设置弹窗底部不再出现关于与版本号，
// 关于弹窗展示应用图标、版本号、资源与联系作者链接，并保留原有 Esc / Cmd+W 关闭行为。
func TestSidebarMenuAndAboutModal(t *testing.T) {
	state := core.NewAppStateWithPath(t.TempDir())
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	v.AppVersion = "0.1.0"
	checkCalls := 0
	v.OnCheckUpdates = func() { checkCalls++ }

	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	moreLabel := i18n.T(i18n.LangZH, i18n.More)
	settingsLabel := i18n.T(i18n.LangZH, i18n.Settings)
	checkLabel := i18n.T(i18n.LangZH, i18n.CheckForUpdates)
	aboutLabel := i18n.T(i18n.LangZH, i18n.About)

	// 1. 汉堡菜单包含三个入口，检查更新触发入口层注入的回调
	if err := tt.Click(moreLabel); err != nil {
		t.Fatalf("click more menu: %v", err)
	}
	menu := tt.Menu()
	for _, want := range []string{settingsLabel, checkLabel, aboutLabel} {
		if !menuHasLabel(menu, want) {
			t.Fatalf("expected menu item %q, got %v", want, menu)
		}
	}
	saveSnapshot(t, tt, "sidebar_more_menu_zh.png")
	if err := tt.ChooseMenuItem(checkLabel); err != nil {
		t.Fatalf("choose check updates: %v", err)
	}
	if checkCalls != 1 {
		t.Fatalf("check updates callback called %d times, want 1", checkCalls)
	}
	tt.Frame()

	// 2. 菜单打开设置；底部关于入口与版本号已移除
	if err := tt.Click(moreLabel); err != nil {
		t.Fatalf("click more menu: %v", err)
	}
	if err := tt.ChooseMenuItem(settingsLabel); err != nil {
		t.Fatalf("choose settings: %v", err)
	}
	tt.Frame()
	if !state.SettingsOpen {
		t.Fatal("expected settings open from sidebar menu")
	}
	if tt.HasText(aboutLabel) || tt.HasText("v0.1.0") {
		t.Fatalf("expected no about entry or version in settings, got %v", tt.Texts())
	}
	saveSnapshot(t, tt, "settings_without_about_zh.png")
	state.ToggleSettings()
	tt.Frame()

	// 3. 菜单打开关于：图标（位图不可见文本）、名称、版本号与全部链接
	if err := tt.Click(moreLabel); err != nil {
		t.Fatalf("click more menu: %v", err)
	}
	if err := tt.ChooseMenuItem(aboutLabel); err != nil {
		t.Fatalf("choose about: %v", err)
	}
	tt.Frame()
	if !state.AboutOpen {
		t.Fatalf("expected AboutOpen=true, got %v", tt.Texts())
	}
	saveSnapshot(t, tt, "about_zh.png")
	for _, want := range []string{
		aboutLabel,
		i18n.T(i18n.LangZH, i18n.AboutIntro),
		"ZFM",
		"v0.1.0",
		i18n.T(i18n.LangZH, i18n.AboutWebsite),
		i18n.T(i18n.LangZH, i18n.AboutGitHub),
		i18n.T(i18n.LangZH, i18n.AboutPrivacyZH),
		i18n.T(i18n.LangZH, i18n.AboutFeedback),
		i18n.T(i18n.LangZH, i18n.AboutContact),
		i18n.T(i18n.LangZH, i18n.AboutBlog),
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected about modal text %q, got %v", want, tt.Texts())
		}
	}
	// 中文界面只展示中文隐私政策，不出现英文链接（链接以文本展示，不再展示裸地址）
	if tt.HasText(i18n.T(i18n.LangZH, i18n.AboutPrivacyEN)) {
		t.Fatalf("expected only Chinese privacy link in zh UI, got %v", tt.Texts())
	}

	// 关于页提供检查更新按钮，点击同样触发入口层回调
	if err := tt.Click(checkLabel); err != nil {
		t.Fatalf("click check updates in about: %v", err)
	}
	if checkCalls != 2 {
		t.Fatalf("check updates callback called %d times, want 2", checkCalls)
	}

	// Esc 关闭关于弹窗
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if state.AboutOpen {
		t.Fatalf("expected Esc to close about modal")
	}

	// Cmd+W 对应的关闭命令优先关闭关于弹窗
	state.OpenAbout()
	tt.Frame()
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
	if !tt.HasText("About ZFM") || !tt.HasText("Version v0.1.0") ||
		!tt.HasText(i18n.T(i18n.LangEN, i18n.AboutPrivacyEN)) || !tt.HasText("Website") {
		t.Fatalf("expected English about texts, got %v", tt.Texts())
	}
	// 英文界面只展示英文隐私政策
	if tt.HasText(i18n.T(i18n.LangEN, i18n.AboutPrivacyZH)) {
		t.Fatalf("expected only English privacy link in en UI, got %v", tt.Texts())
	}

	// 开发版无版本号时回退为 dev
	v.AppVersion = ""
	if got := v.versionText(); got != "dev" {
		t.Fatalf("versionText() = %q, want dev", got)
	}

	// 4. 没有更新回调（开发版）时菜单不展示「检查更新」
	v.OnCheckUpdates = nil
	state.AboutOpen = false
	state.SetLang(i18n.LangZH)
	tt.Frame()
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.More)); err != nil {
		t.Fatalf("click more menu: %v", err)
	}
	if menuHasLabel(tt.Menu(), i18n.T(i18n.LangZH, i18n.CheckForUpdates)) {
		t.Fatalf("expected no check updates item without callback, got %v", tt.Menu())
	}
}
