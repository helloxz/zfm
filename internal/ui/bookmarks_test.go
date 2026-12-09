package zfmui

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/i18n"
)

// newBookmarkTestView 构建一个侧边栏快速访问被替换为受控条目的测试视图，
// 避免测试结果依赖运行机器的真实主目录与系统目录。
func newBookmarkTestView(t *testing.T, root string) (*core.AppState, *AppView, *ui.Tester) {
	t.Helper()
	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()
	state.QuickAccess = []core.SidebarEntry{
		{ID: "home", Path: root, LabelKey: i18n.Home, Icon: icons.Home, Group: core.GroupQuickAccess},
	}
	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()
	return state, v, tt
}

// TestBookmarkAddViaMenuAndNavigate 覆盖完整主线：
// 右键文件夹添加收藏 → 侧边栏出现分组 → 点击导航 / 中键新标签 → 折叠 → 右键移除。
func TestBookmarkAddViaMenuAndNavigate(t *testing.T) {
	root, sub := makeSampleDir(t)
	state, _, tt := newBookmarkTestView(t, root)

	// 1. 文件列表里右键文件夹 → 添加到个人收藏
	if err := tt.RightClick("internal"); err != nil {
		t.Fatalf("right click folder: %v", err)
	}
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.MenuAddBookmark)); err != nil {
		t.Fatalf("choose add bookmark: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if !state.IsBookmarked(sub) {
		t.Fatalf("expected %q bookmarked, got %+v", sub, state.Bookmarks)
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.Favorites)) {
		t.Fatalf("expected favorites section rendered, texts=%v", tt.Texts())
	}

	// 用一个唯一别名，避免与文件列表里的同名目录混淆
	bm := state.Bookmarks[0]
	if !state.RenameBookmark(bm.ID, "我的内部目录") {
		t.Fatalf("rename bookmark failed")
	}
	tt.Frame()
	if !tt.HasText("我的内部目录") {
		t.Fatalf("expected bookmark label rendered")
	}

	// 2. 左键点击侧边栏收藏 → 当前标签页导航过去
	rect, ok := tt.Find("我的内部目录")
	if !ok {
		t.Fatalf("find bookmark row")
	}
	tt.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	state.WaitAllAsync()
	tt.Frame()
	if got := state.ActivePane().Path; got != sub {
		t.Fatalf("expected navigation to %q, got %q", sub, got)
	}
	if state.SidebarSelected != bm.ID {
		t.Fatalf("expected bookmark highlighted, got %q", state.SidebarSelected)
	}

	// 3. 中键 → 新标签页
	rect, ok = tt.Find("我的内部目录")
	if !ok {
		t.Fatalf("find bookmark row again")
	}
	tt.PressButton(2, rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.ReleaseButton(2, rect.X+rect.W/2, rect.Y+rect.H/2)
	state.WaitAllAsync()
	tt.Frame()
	if len(state.Tabs) != 2 {
		t.Fatalf("middle click should open a new tab, got %d", len(state.Tabs))
	}

	// 4. 折叠分组：标题可点击，折叠后条目消失、展开后恢复
	header := i18n.T(i18n.LangZH, i18n.Favorites)
	if err := tt.Click(header); err != nil {
		t.Fatalf("click favorites header: %v", err)
	}
	if !state.BookmarksCollapsed {
		t.Fatalf("expected favorites collapsed")
	}
	tt.Frame()
	if tt.HasText("我的内部目录") {
		t.Fatalf("collapsed favorites must hide its rows")
	}
	if err := tt.Click(header); err != nil {
		t.Fatalf("click favorites header to expand: %v", err)
	}
	if state.BookmarksCollapsed {
		t.Fatalf("expected favorites expanded")
	}
	tt.Frame()

	// 5. 右键收藏项 → 从个人收藏中移除
	if err := tt.RightClick("我的内部目录"); err != nil {
		t.Fatalf("right click bookmark: %v", err)
	}
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.MenuRemoveBookmark)); err != nil {
		t.Fatalf("choose remove bookmark: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if state.IsBookmarked(sub) {
		t.Fatalf("expected bookmark removed")
	}
	// Toast 会展示被移除的别名与「个人收藏」字样，先等提示自然消失再断言侧边栏不再出现该条目。
	tt.Advance(5 * time.Second)
	tt.Frame()
	if tt.HasText("我的内部目录") {
		t.Fatalf("removed bookmark must disappear from sidebar")
	}
}

// TestBookmarkDragReorder 覆盖拖拽排序：拖到目标行即占据该行的位置，并在下一帧落地。
func TestBookmarkDragReorder(t *testing.T) {
	root := t.TempDir()
	state, _, tt := newBookmarkTestView(t, root)

	labels := []string{"甲", "乙", "丙"}
	var ids []string
	for i, label := range labels {
		dir := filepath.Join(root, "d"+string(rune('1'+i)))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		bm, ok := state.AddBookmark(dir)
		if !ok {
			t.Fatalf("add bookmark %d failed", i)
		}
		state.RenameBookmark(bm.ID, label)
		ids = append(ids, bm.ID)
	}
	tt.Frame()

	first, ok := tt.Find(labels[0])
	if !ok {
		t.Fatalf("find first bookmark")
	}
	last, ok := tt.Find(labels[2])
	if !ok {
		t.Fatalf("find last bookmark")
	}
	x1, y1 := first.X+first.W/2, first.Y+first.H/2
	x2, y2 := last.X+last.W/2, last.Y+last.H/2

	tt.Press(x1, y1)
	tt.Frame()
	tt.Move(x1+10, y1+6)
	tt.Frame()
	tt.Move(x2, y2)
	tt.Frame()
	tt.Release(x2, y2)
	tt.Frame()
	tt.Frame()

	if len(state.Bookmarks) != 3 {
		t.Fatalf("expected 3 bookmarks, got %d", len(state.Bookmarks))
	}
	got := []string{state.Bookmarks[0].ID, state.Bookmarks[1].ID, state.Bookmarks[2].ID}
	want := []string{ids[1], ids[2], ids[0]}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("unexpected order after drag: got %v, want %v", got, want)
		}
	}
}

// TestBookmarkKeyboardToggle 覆盖 Cmd/Ctrl+D 的收藏与取消收藏。
func TestBookmarkKeyboardToggle(t *testing.T) {
	root := t.TempDir()
	state, _, tt := newBookmarkTestView(t, root)
	// 让当前目录不在快速访问中，确保 Cmd+D 可以收藏
	state.QuickAccess = nil
	tt.Frame()

	tt.Key(ui.Cmd, ui.KeyD)
	state.WaitAllAsync()
	tt.Frame()
	if !state.IsBookmarked(root) {
		t.Fatalf("expected Cmd+D to bookmark current directory")
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.Favorites)) {
		t.Fatalf("expected favorites section after keyboard add")
	}

	tt.Key(ui.Cmd, ui.KeyD)
	state.WaitAllAsync()
	tt.Frame()
	if state.IsBookmarked(root) {
		t.Fatalf("expected Cmd+D to remove bookmark")
	}
}

// TestBookmarkRenameAndColorMenu 覆盖右键菜单里的行内重命名与颜色设置。
func TestBookmarkRenameAndColorMenu(t *testing.T) {
	root := t.TempDir()
	state, _, tt := newBookmarkTestView(t, root)

	dir := filepath.Join(root, "assets")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	bm, ok := state.AddBookmark(dir)
	if !ok {
		t.Fatalf("add bookmark failed")
	}
	state.RenameBookmark(bm.ID, "素材库")
	tt.Frame()

	// 行内重命名
	if err := tt.RightClick("素材库"); err != nil {
		t.Fatalf("right click bookmark: %v", err)
	}
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.MenuRename)); err != nil {
		t.Fatalf("choose rename: %v", err)
	}
	tt.Frame()
	tt.Type("设计素材")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := state.Bookmarks[0].Label; got != "设计素材" {
		t.Fatalf("expected renamed label, got %q", got)
	}
	if !tt.HasText("设计素材") {
		t.Fatalf("expected renamed label rendered")
	}

	// 颜色子菜单：红色
	if err := tt.RightClick("设计素材"); err != nil {
		t.Fatalf("right click renamed bookmark: %v", err)
	}
	if err := tt.ChooseMenuItem(
		i18n.T(i18n.LangZH, i18n.MenuBookmarkColor),
		i18n.T(i18n.LangZH, i18n.BookmarkColorRed),
	); err != nil {
		t.Fatalf("choose bookmark color: %v", err)
	}
	tt.Frame()
	if got := state.Bookmarks[0].Color; got != core.BookmarkColorRed {
		t.Fatalf("expected red bookmark color, got %v", got)
	}

	// 恢复默认灰：颜色菜单不再提供「无颜色」，灰色即默认态
	if err := tt.RightClick("设计素材"); err != nil {
		t.Fatalf("right click bookmark for default color: %v", err)
	}
	if err := tt.ChooseMenuItem(
		i18n.T(i18n.LangZH, i18n.MenuBookmarkColor),
		i18n.T(i18n.LangZH, i18n.BookmarkColorGrayDefault),
	); err != nil {
		t.Fatalf("choose default gray color: %v", err)
	}
	if got := state.Bookmarks[0].Color; got != core.BookmarkColorGray {
		t.Fatalf("expected default gray color, got %v", got)
	}
}

// TestBookmarkDotMenuIconPNG 验证颜色子菜单的圆点图标是可解码的 32×32 PNG，
// 保证原生菜单在 2x 屏上拿到的是有效位图而不是空数据。
func TestBookmarkDotMenuIconPNG(t *testing.T) {
	for c := core.BookmarkColorRed; c <= core.BookmarkColorGray; c++ {
		data := bookmarkDotPNG(c)
		if len(data) == 0 {
			t.Fatalf("color %v produced empty png", c)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("color %v png decode: %v", c, err)
		}
		b := img.Bounds()
		if b.Dx() != 32 || b.Dy() != 32 {
			t.Fatalf("color %v unexpected size %dx%d", c, b.Dx(), b.Dy())
		}
		// 圆心必须完全不透明，边缘允许抗锯齿半透明
		_, _, _, a := img.At(16, 16).RGBA()
		if a != 0xffff {
			t.Fatalf("color %v center alpha = %d, want opaque", c, a)
		}
	}
}

// TestBookmarkDragAutoscroll 验证收藏较多时拖到侧边栏上下边缘会自动滚动，
// 否则 20 条收藏需要滚动才能跨屏拖动，排序体验会明显受限。
func TestBookmarkDragAutoscroll(t *testing.T) {
	root := t.TempDir()
	state, v, tt := newBookmarkTestView(t, root)
	for i := 0; i < core.MaxBookmarks; i++ {
		dir := filepath.Join(root, fmt.Sprintf("scroll-%02d", i))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		bm, ok := state.AddBookmark(dir)
		if !ok {
			t.Fatalf("add bookmark %d failed", i)
		}
		state.RenameBookmark(bm.ID, fmt.Sprintf("条目%02d", i))
	}
	tt.Frame()

	first, ok := tt.Find("条目00")
	if !ok {
		t.Fatalf("find first bookmark")
	}
	tt.Press(first.X+first.W/2, first.Y+first.H/2)
	tt.Frame()
	tt.Move(first.X+first.W/2+10, first.Y+first.H/2+6)
	tt.Frame()

	// 指针停在侧边栏底部热区，连续渲染应触发自动滚动
	tt.Move(100, 690)
	for i := 0; i < 16; i++ {
		tt.Frame()
	}
	if v.sidebarScroll.Y <= 0 {
		t.Fatalf("expected sidebar autoscroll while dragging near the bottom edge")
	}
	tt.Release(100, 690)
	tt.Frame()
	tt.Frame()
	if len(state.Bookmarks) != core.MaxBookmarks {
		t.Fatalf("reorder must not lose bookmarks, got %d", len(state.Bookmarks))
	}
}

// TestBookmarkColorMenuChoices 验证颜色子菜单固定为 7 项、不再提供「无颜色」，且默认灰排在最后。
func TestBookmarkColorMenuChoices(t *testing.T) {
	want := []core.BookmarkColor{
		core.BookmarkColorRed,
		core.BookmarkColorOrange,
		core.BookmarkColorYellow,
		core.BookmarkColorGreen,
		core.BookmarkColorBlue,
		core.BookmarkColorPurple,
		core.BookmarkColorGray,
	}
	choices := bookmarkColorChoices()
	if len(choices) != len(want) {
		t.Fatalf("expected %d color choices, got %d", len(want), len(choices))
	}
	for i := range want {
		if choices[i] != want[i] {
			t.Fatalf("color choice %d = %v, want %v", i, choices[i], want[i])
		}
		if choices[i] == core.BookmarkColorNone {
			t.Fatalf("color menu must not offer no-color")
		}
	}
	if choices[len(choices)-1] != core.BookmarkColorGray {
		t.Fatalf("default gray must be the last choice")
	}
}

// TestBookmarkTooltipPathOnRight 验证收藏行的 tooltip 出现在侧边栏右侧且只显示完整路径，
// 不再重复行内已可见的别名与颜色名。
func TestBookmarkTooltipPathOnRight(t *testing.T) {
	root := t.TempDir()
	state, _, tt := newBookmarkTestView(t, root)

	dir := filepath.Join(root, "assets")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	bm, ok := state.AddBookmark(dir)
	if !ok {
		t.Fatalf("add bookmark failed")
	}
	state.RenameBookmark(bm.ID, "素材库")
	state.SetBookmarkColor(bm.ID, core.BookmarkColorPurple)
	tt.Frame()

	r, ok := tt.Find("素材库")
	if !ok {
		t.Fatalf("find bookmark row")
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	tt.Advance(800 * time.Millisecond)
	tt.Frame()

	tipRect, ok := tt.Find(dir)
	if !ok {
		t.Fatalf("expected tooltip with full path, texts=%v", tt.Texts())
	}
	if tipRect.X <= core.MinSidebarWidth {
		t.Fatalf("tooltip should appear right of the sidebar, got x=%.1f", tipRect.X)
	}
	// 气泡里只应有路径，不应重复别名或颜色名
	if tt.HasText("素材库 · ") || tt.HasText("紫色 · ") {
		t.Fatalf("tooltip must not repeat label or color, texts=%v", tt.Texts())
	}
}
