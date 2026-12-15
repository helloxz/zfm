package zfmui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// TestSettingsFinderTakeOverFlow 覆盖设置弹窗中「接管访达打开」入口的渲染与二次确认流程。
func TestSettingsFinderTakeOverFlow(t *testing.T) {
	state := core.NewAppStateWithPath(t.TempDir())
	state.WaitAllAsync()
	state.FinderTakeOverSupported = true

	var applied []bool
	platform.SetSystemFileViewerHandlers(
		func() bool { return true },
		func(enable bool) error {
			applied = append(applied, enable)
			return nil
		},
		func() (bool, error) { return false, nil },
	)
	defer platform.SetSystemFileViewerHandlers(nil, nil, nil)

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})

	state.ToggleSettings()
	tt.Frame()
	saveSnapshot(t, tt, "settings_finder_takeover_zh.png")

	if !tt.HasText(i18n.T(i18n.LangZH, i18n.SettingsSystem)) {
		t.Fatalf("expected system integration section, got %v", tt.Texts())
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.SettingsTakeOverFinder)) {
		t.Fatalf("expected takeover row, got %v", tt.Texts())
	}

	// 首次开启需二次确认：展开确认区后点击确认按钮（系统集成分区在快速访问入口列表下方，先滚动到底部）
	v.takeOverConfirm = true
	tt.Frame()
	scrollSettingsToBottom(v, tt)
	saveSnapshot(t, tt, "settings_finder_takeover_confirm_zh.png")
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.TakeOverEnable)); err != nil {
		t.Fatalf("click takeover confirm: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()

	if len(applied) != 1 || !applied[0] {
		t.Fatalf("expected takeover call with true, got %v", applied)
	}
	if !state.FinderTakeOver || v.takeOverConfirm {
		t.Fatalf("expected takeover on and confirm collapsed, got on=%v confirm=%v", state.FinderTakeOver, v.takeOverConfirm)
	}

	// 关闭接管：立即还原，不再二次确认
	state.SetSystemFileViewerTakeOver(false)
	state.WaitAllAsync()
	if len(applied) != 2 || applied[1] {
		t.Fatalf("expected restore call with false, got %v", applied)
	}
	if state.FinderTakeOver {
		t.Fatal("expected takeover off after restore")
	}
}
