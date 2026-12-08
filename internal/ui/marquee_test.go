package zfmui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
)

func makeMarqueeDir(t *testing.T, count int) string {
	t.Helper()
	dir := t.TempDir()
	for i := range count {
		name := fmt.Sprintf("item-%02d.txt", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte("data"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return dir
}

func newMarqueeTester(t *testing.T, dir string, mode core.ViewMode, w, h int) (*core.AppState, *AppView, *ui.Tester) {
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

func TestGridMarqueeSelectClickClearAndModifiers(t *testing.T) {
	dir := makeMarqueeDir(t, 6)
	state, v, tt := newMarqueeTester(t, dir, core.ViewGrid, 1180, 760)
	pane := state.ActivePane()
	pv := v.paneViewFor(pane)

	if len(pv.gridCardHits) < 4 {
		t.Fatalf("expected visible grid card hits, got %d", len(pv.gridCardHits))
	}

	c0 := pv.gridCardHits[0].rect
	c1 := pv.gridCardHits[1].rect
	c2 := pv.gridCardHits[2].rect

	// 1. 从卡片下方空白区按住左键向上拉框，同时覆盖第 0、1 张卡片，不触及第 2 张卡片
	startX := c0.X + 12
	startY := c0.Y + c0.H + 80
	endX := c1.X + c1.W/2
	endY := c1.Y + c1.H/2

	tt.Press(startX, startY)
	tt.Frame()
	if !pv.marquee.pressed || pv.marquee.dragging {
		t.Fatalf("expected marquee pressed without dragging before threshold, got %+v", pv.marquee)
	}
	tt.Move(endX, endY)
	tt.Frame()
	if !pv.marquee.dragging {
		t.Fatalf("expected marquee dragging after moving past threshold")
	}
	tt.Release(endX, endY)
	tt.Frame()

	if pv.marquee.active() {
		t.Fatalf("expected marquee state cleared after pointer release")
	}
	if pv.selection.Len() != 2 ||
		!pv.selection.Has(pane.Visible[0].Path) ||
		!pv.selection.Has(pane.Visible[1].Path) ||
		pv.selection.Has(pane.Visible[2].Path) {
		t.Fatalf("expected items 0 and 1 selected, got count=%d has0=%v has1=%v has2=%v",
			pv.selection.Len(),
			pv.selection.Has(pane.Visible[0].Path),
			pv.selection.Has(pane.Visible[1].Path),
			pv.selection.Has(pane.Visible[2].Path))
	}

	// 2. 按住 Cmd(macOS)/Ctrl 拉框覆盖第 1、2 张卡片：应反选取消第 1 项、追加选中第 2 项，保留第 0 项
	tt.HoldModifiers(ui.Cmd)
	tt.Press(c1.X+10, c1.Y+c1.H+80)
	tt.Frame()
	tt.Move(c2.X+c2.W/2, c2.Y+c2.H/2)
	tt.Frame()
	tt.Release(c2.X+c2.W/2, c2.Y+c2.H/2)
	tt.HoldModifiers(0)
	tt.Frame()

	if pv.selection.Len() != 2 ||
		!pv.selection.Has(pane.Visible[0].Path) ||
		pv.selection.Has(pane.Visible[1].Path) ||
		!pv.selection.Has(pane.Visible[2].Path) {
		t.Fatalf("expected Cmd toggle marquee -> {0,2}, got count=%d has0=%v has1=%v has2=%v",
			pv.selection.Len(),
			pv.selection.Has(pane.Visible[0].Path),
			pv.selection.Has(pane.Visible[1].Path),
			pv.selection.Has(pane.Visible[2].Path))
	}

	// 3. 按住 Shift 拉框覆盖第 1 项：应并集追加，得到 {0,1,2}
	tt.HoldModifiers(ui.Shift)
	tt.Press(c1.X+10, c1.Y+c1.H+80)
	tt.Frame()
	tt.Move(c1.X+c1.W/2, c1.Y+c1.H/2)
	tt.Frame()
	tt.Release(c1.X+c1.W/2, c1.Y+c1.H/2)
	tt.HoldModifiers(0)
	tt.Frame()

	if pv.selection.Len() != 3 {
		t.Fatalf("expected Shift union marquee -> 3 selected, got %d", pv.selection.Len())
	}

	// 4. 在空白区单击（未超过死区阈值）应清空当前选中集合
	tt.Press(startX, startY)
	tt.Frame()
	tt.Move(startX+1, startY+1)
	tt.Frame()
	tt.Release(startX+1, startY+1)
	tt.Frame()

	if pv.selection.Len() != 0 || pane.SelectedRow != -1 {
		t.Fatalf("expected blank click to clear selection, got len=%d row=%d", pv.selection.Len(), pane.SelectedRow)
	}

	// 5. 直接在卡片内按下拖动应保持原有拖拽路径，不触发空白区框选
	tt.Press(c0.X+c0.W/2, c0.Y+c0.H/2)
	tt.Frame()
	tt.Move(c0.X+c0.W/2+20, c0.Y+c0.H/2+20)
	tt.Frame()
	if pv.marquee.active() {
		t.Fatalf("expected pressing inside card not to start marquee")
	}
	tt.Release(c0.X+c0.W/2+20, c0.Y+c0.H/2+20)
	tt.Frame()
}

func TestGridMarqueeAutoScrollAcrossViewport(t *testing.T) {
	dir := makeMarqueeDir(t, 48)
	state, v, tt := newMarqueeTester(t, dir, core.ViewGrid, 1080, 560)
	pane := state.ActivePane()
	pv := v.paneViewFor(pane)

	if pv.gridScroll.MaxY <= 0 {
		t.Fatalf("expected scrollable grid with MaxY > 0, got MaxY=%v", pv.gridScroll.MaxY)
	}

	// 从网格左侧留白（Padding X=14 内）顶部起拉，向右下方拖出视口底边，触发边缘平滑自动滚动
	startX := pv.gridRect.X + 4
	startY := pv.gridRect.Y + 4
	edgeX := pv.gridRect.X + pv.gridRect.W - 24
	edgeY := pv.gridRect.Y + pv.gridRect.H + 24

	tt.Press(startX, startY)
	tt.Frame()
	tt.Move(edgeX, edgeY)
	tt.Frame()

	// 推进模拟时钟让自动滚动持续运行多帧
	for range 12 {
		tt.Advance(32 * time.Millisecond)
		tt.Frame()
	}

	scrolledY := pv.gridScroll.Y
	tt.Release(edgeX, edgeY)
	tt.Frame()

	if scrolledY <= 0 {
		t.Fatalf("expected grid auto-scroll to advance scrollY > 0, got %v", scrolledY)
	}
	if !pv.selection.Has(pane.Visible[0].Path) {
		t.Fatalf("expected top item 0 to remain selected after scrolling down during marquee")
	}
	// 验证滚出初始视口下方的较后条目也被跨屏选中
	if pv.selection.Len() < 12 {
		t.Fatalf("expected cross-viewport marquee to select many items, got %d", pv.selection.Len())
	}
}

func TestGridMarqueeCancelPressResetsState(t *testing.T) {
	dir := makeMarqueeDir(t, 6)
	state, v, tt := newMarqueeTester(t, dir, core.ViewGrid, 1180, 760)
	pane := state.ActivePane()
	pv := v.paneViewFor(pane)

	c0 := pv.gridCardHits[0].rect
	tt.Press(c0.X+10, c0.Y+c0.H+80)
	tt.Frame()
	tt.Move(c0.X+c0.W/2, c0.Y+c0.H/2)
	tt.Frame()
	if !pv.marquee.dragging {
		t.Fatalf("expected dragging before cancel")
	}

	tt.CancelPress()
	tt.Frame()
	if pv.marquee.active() {
		t.Fatalf("expected marquee state cleared after CancelPress")
	}
}

func TestListMarqueeBottomBlankSelectClearAndHeaderSafety(t *testing.T) {
	dir := makeMarqueeDir(t, 5)
	state, v, tt := newMarqueeTester(t, dir, core.ViewList, 1180, 760)
	pane := state.ActivePane()
	pv := v.paneViewFor(pane)

	if !pv.listHasRowBounds {
		t.Fatalf("expected list row bounds recorded")
	}
	if pv.listLastRowBottom >= pv.listRect.Y+pv.listRect.H-40 {
		t.Fatalf("expected bottom blank space below 5 rows, lastBottom=%v tableBottom=%v",
			pv.listLastRowBottom, pv.listRect.Y+pv.listRect.H)
	}

	// 1. 从最后一行下方空白区向上拉框，覆盖第 2、3、4 行（后 3 项）
	startX := pv.listRect.X + 40
	startY := pv.listLastRowBottom + 60
	row2MidY := pv.listFirstRowTop + 2*listRowHeight + listRowHeight/2

	tt.Press(startX, startY)
	tt.Frame()
	if !pv.marquee.pressed || pv.marquee.kind != marqueeViewList {
		t.Fatalf("expected list marquee pressed in bottom blank area, got %+v", pv.marquee)
	}
	tt.Move(startX+180, row2MidY)
	tt.Frame()
	if !pv.marquee.dragging {
		t.Fatalf("expected list marquee dragging")
	}
	tt.Release(startX+180, row2MidY)
	tt.Frame()

	if pv.selection.Len() != 3 ||
		pv.selection.Has(pane.Visible[0].Path) ||
		pv.selection.Has(pane.Visible[1].Path) ||
		!pv.selection.Has(pane.Visible[2].Path) ||
		!pv.selection.Has(pane.Visible[3].Path) ||
		!pv.selection.Has(pane.Visible[4].Path) {
		t.Fatalf("expected list rows 2..4 selected, got len=%d [0:%v 1:%v 2:%v 3:%v 4:%v]",
			pv.selection.Len(),
			pv.selection.Has(pane.Visible[0].Path),
			pv.selection.Has(pane.Visible[1].Path),
			pv.selection.Has(pane.Visible[2].Path),
			pv.selection.Has(pane.Visible[3].Path),
			pv.selection.Has(pane.Visible[4].Path))
	}

	// 2. 按住 Cmd 从底部空白区拉框覆盖第 4 行：应反选取消第 4 行，剩下第 2、3 行
	row4MidY := pv.listFirstRowTop + 4*listRowHeight + listRowHeight/2
	tt.HoldModifiers(ui.Cmd)
	tt.Press(startX, startY)
	tt.Frame()
	tt.Move(startX+120, row4MidY)
	tt.Frame()
	tt.Release(startX+120, row4MidY)
	tt.HoldModifiers(0)
	tt.Frame()

	if pv.selection.Len() != 2 ||
		!pv.selection.Has(pane.Visible[2].Path) ||
		!pv.selection.Has(pane.Visible[3].Path) ||
		pv.selection.Has(pane.Visible[4].Path) {
		t.Fatalf("expected Cmd toggle on row 4 -> rows 2..3, got len=%d", pv.selection.Len())
	}

	// 3. 底部空白区单击（未拖动）应清空选区
	tt.Press(startX, startY)
	tt.Frame()
	tt.Release(startX, startY)
	tt.Frame()
	if pv.selection.Len() != 0 || pane.SelectedRow != -1 {
		t.Fatalf("expected list bottom blank click to clear selection, got len=%d row=%d", pv.selection.Len(), pane.SelectedRow)
	}

	// 4. 点击表头「名称」应正常切换排序方向，不被框选拦截
	beforeAsc := pane.SortAsc
	headerRect, ok := tt.Find("名称")
	if !ok {
		t.Fatalf("expected list header '名称' found")
	}
	tt.Press(headerRect.X+headerRect.W/2, headerRect.Y+headerRect.H/2)
	tt.Frame()
	if pv.marquee.active() {
		t.Fatalf("pressing table header must not activate marquee")
	}
	tt.Release(headerRect.X+headerRect.W/2, headerRect.Y+headerRect.H/2)
	tt.Frame()
	if pane.SortAsc == beforeAsc {
		t.Fatalf("expected clicking '名称' header to toggle sort order")
	}
}

func TestSplitPaneInactiveGridMarqueeActivatesPane(t *testing.T) {
	leftDir := makeMarqueeDir(t, 4)
	rightDir := makeMarqueeDir(t, 4)

	state := core.NewAppStateWithPath(leftDir)
	state.WaitAllAsync()
	state.SetViewMode(core.ViewGrid)
	state.ToggleSplit()
	state.NavigateCurrent(rightDir)
	state.WaitAllAsync()
	// 激活左栏，保持右栏为非激活态
	state.SetActivePane(0)

	v := NewAppView(state, nil)
	v.disableNativeDrag = true
	tt := ui.NewTester(v.View, 1280, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()
	tt.Frame()

	tb := state.ActiveTab()
	rightPane := tb.Panes[1]
	rightPV := v.paneViewForSlot(rightPane, 1)
	if len(rightPV.gridCardHits) < 2 {
		t.Fatalf("expected right pane grid hits, got %d", len(rightPV.gridCardHits))
	}

	rc0 := rightPV.gridCardHits[0].rect
	lastRC := rightPV.gridCardHits[len(rightPV.gridCardHits)-1].rect
	tt.Press(rc0.X+8, lastRC.Y+lastRC.H+60)
	tt.Frame()
	if !rightPV.marquee.pressed {
		t.Fatalf("expected marquee pressed in right pane blank area")
	}
	tt.Move(rc0.X+rc0.W/2, rc0.Y+rc0.H/2)
	tt.Frame()
	if !rightPV.marquee.dragging {
		t.Fatalf("expected marquee dragging in right pane")
	}
	tt.Release(rc0.X+rc0.W/2, rc0.Y+rc0.H/2)
	tt.Frame()

	if tb.ActivePane != 1 {
		t.Fatalf("expected marquee in right pane to activate right pane, got ActivePane=%d", tb.ActivePane)
	}
	if !rightPV.selection.Has(rightPane.Visible[0].Path) {
		t.Fatalf("expected right pane item 0 selected, got len=%d", rightPV.selection.Len())
	}
}
