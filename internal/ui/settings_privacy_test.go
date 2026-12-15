package zfmui

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/i18n"
)

// TestSettingsAnonymousStatsToggle 验证隐私分区可渲染，且开关默认开启、点击可关闭。
func TestSettingsAnonymousStatsToggle(t *testing.T) {
	state := core.NewAppStateWithPath(t.TempDir())
	state.WaitAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 800)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})

	state.SettingsOpen = true
	tt.Frame()

	label := i18n.T(i18n.LangZH, i18n.SettingsAnonymousStats)
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.SettingsPrivacy)) {
		t.Fatal("settings modal should show the privacy section")
	}
	if !tt.HasText(label) {
		t.Fatalf("settings modal should show %q", label)
	}
	if !state.AnonymousStats {
		t.Fatal("anonymous stats should default to on")
	}
	saveSnapshot(t, tt, "settings_privacy.png")

	// 设置内容区可滚动，隐私分区位于快速访问入口列表下方，先滚动到底部再点击开关。
	scrollSettingsToBottom(v, tt)
	// 开关文案与行标题相同，取最靠右的那个可访问节点（开关位于行尾）。
	clickRightmostNamed(t, tt, label)
	if state.AnonymousStats {
		t.Fatal("clicking the switch should turn anonymous stats off")
	}
	// 再次点击恢复开启。
	tt.Frame()
	clickRightmostNamed(t, tt, label)
	if !state.AnonymousStats {
		t.Fatal("clicking the switch again should turn anonymous stats on")
	}
}

// TestSettingsRestoreTabsToggle 验证设置弹窗中「启动 → 恢复上次打开的标签页」默认关闭、点击可切换且双语文案完整。
func TestSettingsRestoreTabsToggle(t *testing.T) {
	state := core.NewAppStateWithPath(t.TempDir())
	state.WaitAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 800)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})

	state.SettingsOpen = true
	tt.Frame()

	label := i18n.T(i18n.LangZH, i18n.SettingsRestoreTabs)
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.SettingsStartup)) {
		t.Fatal("settings modal should show the startup section")
	}
	if !tt.HasText(label) {
		t.Fatalf("settings modal should show %q", label)
	}
	if state.RestoreTabs {
		t.Fatal("restore tabs should default to off")
	}

	clickRightmostNamed(t, tt, label)
	if !state.RestoreTabs {
		t.Fatal("clicking the switch should turn restore tabs on")
	}

	// 切换英文后文案同样可见，再次点击恢复关闭。
	state.SetLang(i18n.LangEN)
	tt.Frame()
	enLabel := i18n.T(i18n.LangEN, i18n.SettingsRestoreTabs)
	if !tt.HasText(i18n.T(i18n.LangEN, i18n.SettingsStartup)) || !tt.HasText(enLabel) {
		t.Fatalf("english settings modal missing startup restore tabs copy: %v", tt.Texts())
	}
	clickRightmostNamed(t, tt, enLabel)
	if state.RestoreTabs {
		t.Fatal("clicking the switch again should turn restore tabs off")
	}
}

// scrollSettingsToBottom 将设置弹窗内容区滚到末尾（测试中直接设置 ScrollState 并重绘）。
func scrollSettingsToBottom(v *AppView, tt *ui.Tester) {
	v.settingsScroll.Y = math.MaxFloat32
	tt.Frame()
}

// clickRightmostNamed 点击同名可访问节点中最靠右的一个，用于定位与标题同名的开关。
func clickRightmostNamed(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	var best ui.AccessInfo
	found := false
	for _, a := range tt.AccessAll() {
		if a.Name != name || a.Bounds.W <= 0 || a.Bounds.H <= 0 {
			continue
		}
		if !found || a.Bounds.X > best.Bounds.X {
			best, found = a, true
		}
	}
	if !found {
		t.Fatalf("no visible accessible node named %q", name)
	}
	tt.ClickAt(best.Bounds.X+best.Bounds.W/2, best.Bounds.Y+best.Bounds.H/2)
}
