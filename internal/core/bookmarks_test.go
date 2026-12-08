package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// TestBookmarkAddRules 覆盖收藏的准入规则：快速访问去重、重复收藏、非法路径与数量上限。
func TestBookmarkAddRules(t *testing.T) {
	root := t.TempDir()
	s := NewAppStateWithPath(root)
	s.WaitAllAsync()

	quick := filepath.Join(root, "quick")
	if err := os.Mkdir(quick, 0o755); err != nil {
		t.Fatal(err)
	}
	// 用受控条目替换平台探测出的快速访问，避免依赖当前机器的真实用户目录
	s.QuickAccess = []SidebarEntry{{ID: "quick", Path: quick}}

	if _, err := s.addBookmark(quick); !errors.Is(err, ErrBookmarkQuickAccess) {
		t.Fatalf("expected quick access rejection, got %v", err)
	}
	if _, err := s.addBookmark(filepath.Join(root, "relative", "..", "x")); err != nil {
		// 不存在但合法的绝对路径允许收藏（不做阻塞 stat，失效由后台探测标记）
		t.Fatalf("expected nonexistent absolute path to be accepted, got %v", err)
	}
	if _, err := s.addBookmark("relative/path"); !errors.Is(err, ErrBookmarkInvalidPath) {
		t.Fatalf("expected invalid path rejection for relative path, got %v", err)
	}
	if _, err := s.addBookmark(platform.VirtualTrashPath); !errors.Is(err, ErrBookmarkInvalidPath) {
		t.Fatalf("expected invalid path rejection for virtual trash, got %v", err)
	}

	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	bm, ok := s.AddBookmark(target)
	if !ok {
		t.Fatalf("expected add to succeed")
	}
	if bm.ID == "" || bm.Path != target || bm.Label != "" || bm.Color != BookmarkColorGray {
		t.Fatalf("unexpected bookmark: %+v", bm)
	}
	if got := bm.DisplayLabel(); got != "target" {
		t.Fatalf("expected folder name fallback, got %q", got)
	}
	toasts := s.DrainToasts()
	if len(toasts) != 1 || toasts[0].IsError || toasts[0].Title != i18n.T(i18n.LangZH, i18n.BookmarkAdded) {
		t.Fatalf("expected success toast, got %+v", toasts)
	}

	if _, err := s.addBookmark(target); !errors.Is(err, ErrBookmarkDuplicate) {
		t.Fatalf("expected duplicate rejection, got %v", err)
	}
	// 同一路径的冗余格式（多余分隔符）也必须被视为重复
	if _, err := s.addBookmark(filepath.Join(root, ".", "target")); !errors.Is(err, ErrBookmarkDuplicate) {
		t.Fatalf("expected cleaned duplicate rejection, got %v", err)
	}

	// 填满上限后再收藏必须失败，并给出可读的错误提示
	for len(s.Bookmarks) < MaxBookmarks {
		dir := filepath.Join(root, fmt.Sprintf("dir-%02d", len(s.Bookmarks)))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, ok := s.AddBookmark(dir); !ok {
			t.Fatalf("expected add %q to succeed", dir)
		}
	}
	s.DrainToasts()

	overflow := filepath.Join(root, "overflow")
	if err := os.Mkdir(overflow, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.AddBookmark(overflow); ok {
		t.Fatalf("expected add beyond limit to fail")
	}
	toasts = s.DrainToasts()
	if len(toasts) != 1 || !toasts[0].IsError {
		t.Fatalf("expected one error toast at limit, got %+v", toasts)
	}
	if toasts[0].Title != i18n.T(i18n.LangZH, i18n.BookmarkLimitReached) {
		t.Fatalf("unexpected limit toast: %+v", toasts[0])
	}
	if !strings.Contains(toasts[0].Desc, fmt.Sprintf("%d", MaxBookmarks)) {
		t.Fatalf("expected limit description to mention %d, got %q", MaxBookmarks, toasts[0].Desc)
	}
}

// TestBookmarkRenameColorRemoveAndReorder 覆盖别名清洗、颜色设置、移除与拖拽排序。
func TestBookmarkRenameColorRemoveAndReorder(t *testing.T) {
	root := t.TempDir()
	s := NewAppStateWithPath(root)
	s.WaitAllAsync()

	var ids []string
	for _, name := range []string{"a", "b", "c"} {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		bm, ok := s.AddBookmark(dir)
		if !ok {
			t.Fatalf("add %q failed", name)
		}
		ids = append(ids, bm.ID)
	}
	s.DrainToasts()

	// 别名清洗：折叠空白、首尾裁剪
	if !s.RenameBookmark(ids[0], "  设计   素材 ") {
		t.Fatalf("expected rename to change label")
	}
	if got := s.Bookmarks[0].Label; got != "设计 素材" {
		t.Fatalf("expected trimmed label, got %q", got)
	}
	// 与真实目录名一致时存空，后续目录改名可自动跟随
	if !s.RenameBookmark(ids[0], "a") {
		t.Fatalf("expected rename to reset label")
	}
	if s.Bookmarks[0].Label != "" {
		t.Fatalf("expected empty label when it matches folder name, got %q", s.Bookmarks[0].Label)
	}
	// 超长别名按字符截断
	long := strings.Repeat("字", MaxBookmarkLabelRunes+20)
	s.RenameBookmark(ids[0], long)
	if got := len([]rune(s.Bookmarks[0].Label)); got != MaxBookmarkLabelRunes {
		t.Fatalf("expected label truncated to %d runes, got %d", MaxBookmarkLabelRunes, got)
	}

	// 颜色：可设置、幂等、非法枚举拒绝；「无颜色」统一归为默认灰
	if !s.SetBookmarkColor(ids[1], BookmarkColorPurple) {
		t.Fatalf("expected color change")
	}
	if s.SetBookmarkColor(ids[1], BookmarkColorPurple) {
		t.Fatalf("expected idempotent color change to be reported as no-op")
	}
	if s.SetBookmarkColor(ids[1], BookmarkColor(99)) {
		t.Fatalf("expected invalid color to be rejected")
	}
	if got := s.Bookmarks[1].Color.Label(i18n.LangZH); got != "紫色" {
		t.Fatalf("unexpected color label %q", got)
	}
	s.SetBookmarkColor(ids[1], BookmarkColorNone)
	if got := s.Bookmarks[1].Color; got != BookmarkColorGray {
		t.Fatalf("expected no-color to normalize to default gray, got %v", got)
	}
	s.SetBookmarkColor(ids[1], BookmarkColorPurple)

	// 拖拽排序：把第 0 项放到第 2 项的位置 → [b, c, a]
	if !s.MoveBookmark(0, 2) {
		t.Fatalf("expected reorder")
	}
	if s.Bookmarks[0].ID != ids[1] || s.Bookmarks[1].ID != ids[2] || s.Bookmarks[2].ID != ids[0] {
		t.Fatalf("unexpected order after move: %+v", s.Bookmarks)
	}
	if s.MoveBookmark(1, 1) || s.MoveBookmark(-1, 2) || s.MoveBookmark(0, 9) {
		t.Fatalf("expected invalid reorder requests to be rejected")
	}

	// 快照与内部切片隔离
	snap := s.BookmarkSnapshot()
	snap[0].Label = "hacked"
	if s.Bookmarks[0].Label == "hacked" {
		t.Fatalf("snapshot must not alias internal bookmarks")
	}

	// 带 Toast 的移除
	if !s.RemoveBookmarkWithToast(ids[2]) {
		t.Fatalf("expected remove to succeed")
	}
	if s.BookmarkIndexByID(ids[2]) >= 0 {
		t.Fatalf("expected bookmark removed")
	}
	toasts := s.DrainToasts()
	if len(toasts) != 1 || toasts[0].IsError {
		t.Fatalf("unexpected remove toast: %+v", toasts)
	}
}

// TestBookmarkSetBookmarksSanitizes 覆盖磁盘载入时的清洗：去重、丢弃非法路径、上限与 ID 补齐。
func TestBookmarkSetBookmarksSanitizes(t *testing.T) {
	root := t.TempDir()
	s := NewAppStateWithPath(root)
	s.WaitAllAsync()

	items := []Bookmark{
		{ID: "bm-7", Path: filepath.Join(root, "one"), Label: " One ", Color: BookmarkColorRed},
		{ID: "bm-8", Path: filepath.Join(root, "one")}, // 重复路径
		{ID: "bm-9", Path: "relative/path"},            // 非法
		{ID: "bm-10", Path: platform.VirtualTrashPath}, // 非法
		{Path: filepath.Join(root, "two")},             // 缺 ID
	}
	s.SetBookmarks(items)

	if len(s.Bookmarks) != 2 {
		t.Fatalf("expected 2 valid bookmarks, got %+v", s.Bookmarks)
	}
	if s.Bookmarks[0].Label != "One" {
		t.Fatalf("expected trimmed label, got %q", s.Bookmarks[0].Label)
	}
	if s.Bookmarks[0].ID != "bm-7" {
		t.Fatalf("expected existing ID kept, got %q", s.Bookmarks[0].ID)
	}
	if s.Bookmarks[1].ID == "" || s.Bookmarks[1].ID == "bm-7" {
		t.Fatalf("expected generated unique ID, got %q", s.Bookmarks[1].ID)
	}
	if !strings.HasPrefix(s.Bookmarks[1].ID, "bm-") {
		t.Fatalf("expected generated ID to keep the bm- prefix, got %q", s.Bookmarks[1].ID)
	}
	// 旧数据里缺少颜色时统一迁移为默认灰，确保每行都有颜色标记
	if s.Bookmarks[1].Color != BookmarkColorGray {
		t.Fatalf("expected legacy bookmark to migrate to gray, got %v", s.Bookmarks[1].Color)
	}
	if s.Bookmarks[0].Color != BookmarkColorRed {
		t.Fatalf("expected explicit color to be kept, got %v", s.Bookmarks[0].Color)
	}
}

// TestBookmarkAvailabilityAndHighlight 覆盖失效目录探测（只标记不删除）与侧边栏高亮。
func TestBookmarkAvailabilityAndHighlight(t *testing.T) {
	root := t.TempDir()
	s := NewAppStateWithPath(root)
	s.WaitAllAsync()

	dir := filepath.Join(root, "gone")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s.SetBookmarks([]Bookmark{{ID: "bm-1", Path: dir}})
	s.RefreshBookmarkAvailabilityAsync()
	s.WaitAllAsync()
	if s.Bookmarks[0].Missing {
		t.Fatalf("expected existing folder to be available")
	}

	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	s.RefreshBookmarkAvailabilityAsync()
	s.WaitAllAsync()
	if !s.Bookmarks[0].Missing {
		t.Fatalf("expected missing folder to be marked")
	}
	if len(s.Bookmarks) != 1 {
		t.Fatalf("missing bookmarks must not be removed automatically")
	}

	// 目录恢复后再次探测应自动清除失效标记
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s.RefreshBookmarkAvailabilityAsync()
	s.WaitAllAsync()
	if s.Bookmarks[0].Missing {
		t.Fatalf("expected restored folder to clear missing flag")
	}

	// 高亮：导航到收藏目录后侧边栏选中收藏项
	s.NavigateCurrent(dir)
	s.WaitAllAsync()
	if s.SidebarSelected != "bm-1" {
		t.Fatalf("expected bookmark highlight, got %q", s.SidebarSelected)
	}

	// 失效收藏点击只提示、不切换目录
	other := filepath.Join(root, "other")
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	s.NavigateCurrent(other)
	s.WaitAllAsync()
	s.Bookmarks[0].Missing = true
	s.SelectBookmark(s.Bookmarks[0])
	s.WaitAllAsync()
	if got := s.ActivePane().Path; got != other {
		t.Fatalf("missing bookmark must not navigate, got %q", got)
	}
	toasts := s.DrainToasts()
	if len(toasts) != 1 || !toasts[0].IsError || toasts[0].Title != i18n.T(i18n.LangZH, i18n.BookmarkMissing) {
		t.Fatalf("unexpected missing toast: %+v", toasts)
	}
}

// TestToggleCurrentDirBookmark 覆盖 Cmd/Ctrl+D 的收藏/取消收藏语义。
func TestToggleCurrentDirBookmark(t *testing.T) {
	root := t.TempDir()
	s := NewAppStateWithPath(root)
	s.WaitAllAsync()

	s.ToggleCurrentDirBookmark()
	if !s.IsBookmarked(root) {
		t.Fatalf("expected root to be bookmarked")
	}
	if got, want := s.SidebarSelected, s.Bookmarks[0].ID; got != want {
		t.Fatalf("expected sidebar highlight %q, got %q", want, got)
	}
	s.DrainToasts()
	s.ToggleCurrentDirBookmark()
	if s.IsBookmarked(root) {
		t.Fatalf("expected bookmark to be removed")
	}
	if s.SidebarSelected != "" {
		t.Fatalf("removing the highlighted bookmark must clear sidebar highlight, got %q", s.SidebarSelected)
	}
	toasts := s.DrainToasts()
	wantTitle := outcomeTitle(i18n.LangZH, i18n.BookmarkRemoved, formatToastName(bookmarkPathName(root)))
	if len(toasts) != 1 || toasts[0].Title != wantTitle {
		t.Fatalf("unexpected removal toast: %+v", toasts)
	}
	// 单行提示：Description 必须为空，避免 MyGo 排成两行
	if toasts[0].Desc != "" {
		t.Fatalf("removal toast must stay single line, got desc %q", toasts[0].Desc)
	}

	// 快速访问中的目录不再重复收藏，只提示
	s.QuickAccess = []SidebarEntry{{ID: "quick", Path: root}}
	s.ToggleCurrentDirBookmark()
	if s.IsBookmarked(root) {
		t.Fatalf("quick access path must not be bookmarked")
	}
	toasts = s.DrainToasts()
	if len(toasts) != 1 || toasts[0].Title != i18n.T(i18n.LangZH, i18n.BookmarkInQuickAccess) {
		t.Fatalf("unexpected quick access toast: %+v", toasts)
	}
}

// TestBookmarkRemoveToastSingleLine 验证移除收藏的结果提示为单行「名称 已移除」，
// 超长名称在中间省略且保留首尾，Description 为空（不排第二行）。
func TestBookmarkRemoveToastSingleLine(t *testing.T) {
	root := t.TempDir()
	s := NewAppStateWithPath(root)
	s.WaitAllAsync()

	longName := "2026-annual-design-assets-final-version-very-long-folder-name"
	dir := filepath.Join(root, longName)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	bm, ok := s.AddBookmark(dir)
	if !ok {
		t.Fatalf("add bookmark failed")
	}
	s.DrainToasts()

	if !s.RemoveBookmarkWithToast(bm.ID) {
		t.Fatalf("expected remove to succeed")
	}
	toasts := s.DrainToasts()
	if len(toasts) != 1 {
		t.Fatalf("expected one toast, got %+v", toasts)
	}
	got := toasts[0]
	if got.IsError {
		t.Fatalf("removal toast must not be an error: %+v", got)
	}
	if got.Desc != "" {
		t.Fatalf("removal toast must stay single line, got desc %q", got.Desc)
	}
	if !strings.HasSuffix(got.Title, " 已移除") {
		t.Fatalf("unexpected removal toast title %q", got.Title)
	}
	if !strings.Contains(got.Title, "…") {
		t.Fatalf("expected middle ellipsis for long name, got %q", got.Title)
	}
	if !strings.HasPrefix(got.Title, "2026-annual") {
		t.Fatalf("expected name head preserved, got %q", got.Title)
	}
}
