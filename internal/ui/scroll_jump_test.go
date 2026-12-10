package zfmui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/i18n"
)

func makeScrollJumpDir(t *testing.T, count int) string {
	t.Helper()
	dir := t.TempDir()
	for i := range count {
		name := fmt.Sprintf("entry-%03d.txt", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte("data"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return dir
}

func newScrollJumpTester(t *testing.T, dir string, mode core.ViewMode, w, h int) (*core.AppState, *AppView, *ui.Tester) {
	t.Helper()
	state := core.NewAppStateWithPath(dir)
	state.WaitAllAsync()
	state.SetViewMode(mode)

	v := NewAppView(state, nil)
	v.disableNativeDrag = true
	tt := ui.NewTester(v.View, w, h)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()
	tt.Frame()
	return state, v, tt
}

func TestScrollJumpExtent(t *testing.T) {
	// 列表：总数 500、可见 100..119 共 20 行；剩余 = 500-1-119。
	scrolled, remaining, viewport, ok := scrollJumpExtent(core.ViewList, 100, 119, 500, 0, 0, 0)
	if !ok || scrolled != 100 || remaining != 380 || viewport != 20 {
		t.Fatalf("list extent = (%v, %v, %v, %v), want (100, 380, 20, true)", scrolled, remaining, viewport, ok)
	}

	// 内容不足一屏：不可滚动。
	if _, _, _, ok := scrollJumpExtent(core.ViewList, 0, 4, 5, 0, 0, 0); ok {
		t.Fatalf("short list should not be scrollable")
	}
	// 切目录首帧仍带旧目录行号：越界时视为不可滚动。
	if _, _, _, ok := scrollJumpExtent(core.ViewList, 0, 399, 100, 0, 0, 0); ok {
		t.Fatalf("stale row range should not be scrollable")
	}

	// 网格：按像素计算已滚过与剩余距离。
	scrolled, remaining, viewport, ok = scrollJumpExtent(core.ViewGrid, 0, 0, 300, 2400, 5000, 600)
	if !ok || scrolled != 2400 || remaining != 2600 || viewport != 600 {
		t.Fatalf("grid extent = (%v, %v, %v, %v), want (2400, 2600, 600, true)", scrolled, remaining, viewport, ok)
	}
	if _, _, _, ok := scrollJumpExtent(core.ViewGrid, 0, 0, 300, 0, 0, 600); ok {
		t.Fatalf("grid without max scroll should not be scrollable")
	}
}

func TestScrollJumpFlags(t *testing.T) {
	cases := []struct {
		name                string
		scrolled, remaining float32
		viewport            float32
		prevTop, prevBottom bool
		wantTop, wantBottom bool
	}{
		{"顶部一屏内不出现", 0, 600, 100, false, false, false, false},
		{"差一点不到一屏不出现", 99, 501, 100, false, false, false, false},
		{"刚好滚过一屏两个都出现", 100, 500, 100, false, false, true, true},
		{"回滚到滞回区间仍保持", 85, 515, 100, true, true, true, true},
		{"回滚越过滞回线整体隐藏", 80, 520, 100, true, true, false, false},
		{"接近末尾只剩回顶", 900, 30, 100, false, false, true, false},
		{"末尾滞回区间仍保持回顶", 900, 85, 100, true, true, true, true},
		{"末尾滞回线内下箭头消失", 900, 80, 100, true, true, true, false},
		{"无可见行时不出现", 100, 100, 0, false, false, false, false},
	}
	for _, tc := range cases {
		top, bottom := scrollJumpFlags(tc.scrolled, tc.remaining, tc.viewport, tc.prevTop, tc.prevBottom)
		if top != tc.wantTop || bottom != tc.wantBottom {
			t.Fatalf("%s: flags = (%v, %v), want (%v, %v)", tc.name, top, bottom, tc.wantTop, tc.wantBottom)
		}
	}
}

func TestScrollJumpListShowAndClick(t *testing.T) {
	dir := makeScrollJumpDir(t, 300)
	state, v, tt := newScrollJumpTester(t, dir, core.ViewList, 1180, 760)
	pane := state.ActivePane()
	pv := v.paneViewFor(pane)

	topLabel := i18n.T(state.Lang, i18n.ScrollToTop)
	bottomLabel := i18n.T(state.Lang, i18n.ScrollToBottom)

	// 顶部一屏内不出现任何控件。
	if pv.jumpTopShown || pv.jumpBottomShown {
		t.Fatalf("expected no jump control at the top, got top=%v bottom=%v", pv.jumpTopShown, pv.jumpBottomShown)
	}
	if _, ok := tt.Find(topLabel); ok {
		t.Fatalf("expected no %q button at the top", topLabel)
	}

	// 滚到中部：两个方向都可用。
	pane.SelectedRow = 42
	pv.table.ScrollTo(120, ui.Start)
	tt.Frame()
	tt.Frame()
	if !pv.jumpTopShown || !pv.jumpBottomShown {
		t.Fatalf("expected both directions mid-list, got top=%v bottom=%v", pv.jumpTopShown, pv.jumpBottomShown)
	}
	if _, ok := tt.Find(topLabel); !ok {
		t.Fatalf("expected %q button after scrolling", topLabel)
	}

	if err := tt.Click(topLabel); err != nil {
		t.Fatalf("click %q: %v", topLabel, err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	first, _ := pv.table.Visible()
	if first != 0 {
		t.Fatalf("expected list back at first row, got first=%d", first)
	}
	if pane.SelectedRow != 42 {
		t.Fatalf("expected selection preserved after scroll to top, got %d", pane.SelectedRow)
	}
	if pv.jumpTopShown || pv.jumpBottomShown {
		t.Fatalf("expected jump control hidden at the top, got top=%v bottom=%v", pv.jumpTopShown, pv.jumpBottomShown)
	}

	// 点击后键盘焦点必须回到列表，方向键才能继续移动选中项。
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if pane.SelectedRow != 43 {
		t.Fatalf("expected keyboard focus back on the list after jump, selected row = %d", pane.SelectedRow)
	}

	// 再次滚到中部后跳到底部。
	pv.table.ScrollTo(120, ui.Start)
	tt.Frame()
	tt.Frame()
	if err := tt.Click(bottomLabel); err != nil {
		t.Fatalf("click %q: %v", bottomLabel, err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	_, last := pv.table.Visible()
	if last != len(pane.Visible)-1 {
		t.Fatalf("expected list at the last row, got last=%d of %d", last, len(pane.Visible))
	}
	if pane.SelectedRow != 43 {
		t.Fatalf("expected selection preserved after scroll to bottom, got %d", pane.SelectedRow)
	}
	if !pv.jumpTopShown || pv.jumpBottomShown {
		t.Fatalf("expected only top direction at the end, got top=%v bottom=%v", pv.jumpTopShown, pv.jumpBottomShown)
	}
}

func TestScrollJumpGridShowAndClick(t *testing.T) {
	dir := makeScrollJumpDir(t, 300)
	state, v, tt := newScrollJumpTester(t, dir, core.ViewGrid, 1180, 760)
	pane := state.ActivePane()
	pv := v.paneViewFor(pane)

	if pv.gridScroll.MaxY <= 0 {
		t.Fatalf("expected scrollable grid, got MaxY=%v", pv.gridScroll.MaxY)
	}
	topLabel := i18n.T(state.Lang, i18n.ScrollToTop)
	bottomLabel := i18n.T(state.Lang, i18n.ScrollToBottom)

	pane.SelectedRow = 7
	pv.gridScroll.Y = pv.gridScroll.MaxY / 2
	tt.Frame()
	tt.Frame()
	if !pv.jumpTopShown || !pv.jumpBottomShown {
		t.Fatalf("expected both directions mid-grid, got top=%v bottom=%v", pv.jumpTopShown, pv.jumpBottomShown)
	}

	if err := tt.Click(topLabel); err != nil {
		t.Fatalf("click %q: %v", topLabel, err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if pv.gridScroll.Y > 0.5 {
		t.Fatalf("expected grid back at the top, got Y=%v", pv.gridScroll.Y)
	}
	if pane.SelectedRow != 7 {
		t.Fatalf("expected selection preserved after grid jump, got %d", pane.SelectedRow)
	}

	pv.gridScroll.Y = pv.gridScroll.MaxY / 2
	tt.Frame()
	tt.Frame()
	if err := tt.Click(bottomLabel); err != nil {
		t.Fatalf("click %q: %v", bottomLabel, err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if pv.gridScroll.MaxY-pv.gridScroll.Y > 1 {
		t.Fatalf("expected grid at the end, got Y=%v MaxY=%v", pv.gridScroll.Y, pv.gridScroll.MaxY)
	}
	if pane.SelectedRow != 7 {
		t.Fatalf("expected selection preserved after grid jump to end, got %d", pane.SelectedRow)
	}
}

func TestScrollJumpHiddenForShortDir(t *testing.T) {
	dir := makeScrollJumpDir(t, 6)
	state, v, tt := newScrollJumpTester(t, dir, core.ViewList, 1180, 760)
	pv := v.paneViewFor(state.ActivePane())

	tt.Frame()
	tt.Frame()
	if pv.jumpTopShown || pv.jumpBottomShown {
		t.Fatalf("expected no jump control for a short folder, got top=%v bottom=%v", pv.jumpTopShown, pv.jumpBottomShown)
	}
	if _, ok := tt.Find(i18n.T(state.Lang, i18n.ScrollToTop)); ok {
		t.Fatalf("expected no jump button for a short folder")
	}
}
