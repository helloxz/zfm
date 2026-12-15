package zfmui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
)

// TestMouseSideButtonsNavigateHistory 覆盖鼠标侧键映射的无修饰键 KeyBack / KeyForward：
// 在激活面板的历史栈中后退/前进，且模态弹窗打开时不触发后台面板导航。
func TestMouseSideButtonsNavigateHistory(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "a")
	b := filepath.Join(a, "b")
	for _, dir := range []string{a, b} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()
	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	// 构造 root -> a -> b 的历史栈，并回到 b 当前目录。
	state.NavigateCurrent(a)
	state.WaitAllAsync()
	state.NavigateCurrent(b)
	state.WaitAllAsync()
	tt.Frame()
	if got := state.ActivePane().Path; got != b {
		t.Fatalf("initial path = %q, want %q", got, b)
	}

	// 侧键后退：b -> a。
	tt.Key(0, ui.KeyBack)
	state.WaitAllAsync()
	tt.Frame()
	if got := state.ActivePane().Path; got != a {
		t.Fatalf("after KeyBack path = %q, want %q", got, a)
	}

	// 侧键前进：a -> b。
	tt.Key(0, ui.KeyForward)
	state.WaitAllAsync()
	tt.Frame()
	if got := state.ActivePane().Path; got != b {
		t.Fatalf("after KeyForward path = %q, want %q", got, b)
	}

	// 模态弹窗打开时，侧键不应操作底层面板历史。
	state.ToggleSettings()
	tt.Frame()
	tt.Key(0, ui.KeyBack)
	state.WaitAllAsync()
	tt.Frame()
	if !state.SettingsOpen {
		t.Fatalf("expected settings modal to stay open")
	}
	if got := state.ActivePane().Path; got != b {
		t.Fatalf("KeyBack with modal open changed path to %q, want %q", got, b)
	}
	state.ToggleSettings()
	tt.Frame()

	// 无可后退历史时静默无动作。
	for state.ActivePane().CanBack() {
		state.BackCurrent()
		state.WaitAllAsync()
	}
	tt.Frame()
	atRoot := state.ActivePane().Path
	tt.Key(0, ui.KeyBack)
	state.WaitAllAsync()
	tt.Frame()
	if got := state.ActivePane().Path; got != atRoot {
		t.Fatalf("KeyBack at earliest history = %q, want %q", got, atRoot)
	}
}
