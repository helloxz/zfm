package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"zfm/assets/icons"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
	"zfm/internal/theme"
)

func TestAsyncNavigationHistoryAndFilters(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".secret"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "note.md"), []byte("# hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(root)
	s.WaitAsync()

	p := s.ActivePane()
	if p == nil || p.ErrMsg != "" {
		t.Fatalf("expected clean initial load, pane=%+v", p)
	}
	// 默认不含隐藏文件：sub + a.go
	if len(p.Visible) != 2 {
		t.Fatalf("expected 2 visible items, got %d", len(p.Visible))
	}
	// 默认排序：修改时间降序，文件夹与文件混排
	if p.SortBy != fsops.SortModTime || p.SortAsc {
		t.Fatalf("expected default sort modified desc, got by=%v asc=%v", p.SortBy, p.SortAsc)
	}

	// 开启隐藏文件：sub + a.go + .secret
	s.ToggleHidden()
	if len(p.Visible) != 3 {
		t.Fatalf("expected 3 visible items with hidden shown, got %d", len(p.Visible))
	}

	// 关键字过滤
	s.SetSearchQuery("sec")
	if len(p.Visible) != 1 || p.Visible[0].Name != ".secret" {
		t.Fatalf("expected .secret after filter, got %+v", p.Visible)
	}

	// 导航进入子目录并测试前进/后退/返回上级
	s.NavigateCurrent(sub)
	s.WaitAsync()
	if p.Path != sub || len(p.Visible) != 1 || p.Visible[0].Name != "note.md" {
		t.Fatalf("expected sub loaded with note.md, got path=%q visible=%+v", p.Path, p.Visible)
	}

	if !s.BackCurrent() {
		t.Fatalf("expected BackCurrent to succeed")
	}
	s.WaitAsync()
	if p.Path != root {
		t.Fatalf("expected back to root %q, got %q", root, p.Path)
	}

	if !s.ForwardCurrent() {
		t.Fatalf("expected ForwardCurrent to succeed")
	}
	s.WaitAsync()
	if p.Path != sub {
		t.Fatalf("expected forward to sub %q, got %q", sub, p.Path)
	}

	if !s.GoUpCurrent() {
		t.Fatalf("expected GoUpCurrent to succeed")
	}
	s.WaitAsync()
	if p.Path != root {
		t.Fatalf("expected GoUp to root %q, got %q", root, p.Path)
	}

	// 验证手动编辑路径提交
	s.StartEditPath()
	p.PathInput = sub
	s.CommitEditPath()
	s.WaitAsync()
	if p.Path != sub {
		t.Fatalf("expected CommitEditPath to navigate to %q, got %q", sub, p.Path)
	}

	// 验证排序切换
	s.SetSort(fsops.SortSize, false)
	if p.SortBy != fsops.SortSize || p.SortAsc {
		t.Fatalf("expected SortSize desc")
	}
}

// TestRefreshCurrentEmitsResultToast 验证手动刷新（工具栏 / 右键 / Cmd+R 共用入口）
// 在扫描完成后给出「刷新完成」提示；扫描失败时给出错误提示，避免用户无法判断结果。
func TestRefreshCurrentEmitsResultToast(t *testing.T) {
	root := t.TempDir()
	lang := i18n.LangZH

	s := NewAppStateWithPath(root)
	s.WaitAllAsync()
	_ = s.DrainToasts()

	s.RefreshCurrent()
	s.WaitAllAsync()
	toasts := s.DrainToasts()
	if len(toasts) != 1 || toasts[0].IsError {
		t.Fatalf("expected one success toast after manual refresh, got %+v", toasts)
	}
	if toasts[0].Title != i18n.T(lang, i18n.ToastDirRefreshed) {
		t.Fatalf("unexpected refresh toast title %q", toasts[0].Title)
	}

	// 目录在刷新前被外部删除：错误提示随结果一同弹出
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	s.RefreshCurrent()
	s.WaitAllAsync()
	toasts = s.DrainToasts()
	if len(toasts) != 1 || !toasts[0].IsError {
		t.Fatalf("expected one error toast when refresh fails, got %+v", toasts)
	}
	if toasts[0].Title != i18n.T(lang, i18n.ToastRefreshFailed) {
		t.Fatalf("unexpected refresh failure toast title %q", toasts[0].Title)
	}
}

// TestOpenSidebarInNewTab 验证侧边栏「中键 / Cmd(Ctrl)+点击」的核心动作：
// 新标签页立即激活并落在目标目录，原标签页留在原目录，侧边栏高亮按路径同步。
func TestOpenSidebarInNewTab(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(root)
	entry := SidebarEntry{ID: "sub", Path: sub, LabelKey: i18n.Home, Group: GroupQuickAccess}
	s.QuickAccess = append(s.QuickAccess, entry)
	s.WaitAllAsync()

	s.OpenSidebarInNewTab(entry)
	s.WaitAllAsync()

	if len(s.Tabs) != 2 {
		t.Fatalf("expected 2 tabs after opening sidebar entry in new tab, got %d", len(s.Tabs))
	}
	if s.ActiveTabID != s.Tabs[1].ID {
		t.Fatalf("expected the new tab to be active")
	}
	if got := s.ActiveTab().Active().Path; got != sub {
		t.Fatalf("expected new tab at %q, got %q", sub, got)
	}
	if got := s.Tabs[0].Active().Path; got != root {
		t.Fatalf("expected the original tab to stay at %q, got %q", root, got)
	}
	if s.SidebarSelected != "sub" {
		t.Fatalf("expected sidebar highlight %q, got %q", "sub", s.SidebarSelected)
	}

	// 空路径条目必须忽略，避免 NewTab("") 退回当前目录误开标签页
	s.OpenSidebarInNewTab(SidebarEntry{ID: "empty"})
	if len(s.Tabs) != 2 {
		t.Fatalf("empty path should not open a tab, got %d tabs", len(s.Tabs))
	}
}

func TestAppStateTabsAndToggles(t *testing.T) {
	root := t.TempDir()
	s := NewAppStateWithPath(root)
	s.WaitAsync()
	if len(s.Tabs) != 1 {
		t.Fatalf("expected 1 initial tab, got %d", len(s.Tabs))
	}

	// 至少保留 1 个标签页
	if s.CloseTab(s.Tabs[0].ID) {
		t.Fatalf("closing the last tab should fail")
	}

	tb2 := s.NewTab(root)
	s.WaitAsync()
	if len(s.Tabs) != 2 || s.ActiveTabID != tb2.ID {
		t.Fatalf("expected 2 tabs with second active")
	}

	if !s.CloseTab(tb2.ID) || len(s.Tabs) != 1 {
		t.Fatalf("expected closing second tab to succeed")
	}

	// 验证双语、视图模式、主题与设置开关
	s.ToggleLang()
	if s.Lang != i18n.LangEN {
		t.Fatalf("expected LangEN after ToggleLang")
	}
	s.SetViewMode(ViewGrid)
	if s.ViewMode != ViewGrid {
		t.Fatalf("expected ViewGrid")
	}
	s.SetThemeMode(theme.ModeLight)
	if s.ThemeMode != theme.ModeLight {
		t.Fatalf("expected ModeLight")
	}
	s.ToggleSettings()
	if !s.SettingsOpen {
		t.Fatalf("expected SettingsOpen=true")
	}
}

func TestCloseTabsLeftRight(t *testing.T) {
	root := t.TempDir()
	dirs := make([]string, 0, 3)
	for _, name := range []string{"alpha", "beta", "gamma"} {
		d := filepath.Join(root, name)
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, d)
	}

	s := NewAppStateWithPath(dirs[0])
	s.WaitAllAsync()
	tb2 := s.NewTab(dirs[1])
	s.WaitAllAsync()
	tb3 := s.NewTab(dirs[2])
	s.WaitAllAsync()

	if got := s.TabIndex(tb2.ID); got != 1 {
		t.Fatalf("TabIndex(tb2) = %d, want 1", got)
	}
	if got := s.TabIndex(-1); got != -1 {
		t.Fatalf("TabIndex(-1) = %d, want -1", got)
	}

	// 激活的是最右 Tab，关闭其左侧应保留 anchor 并将激活权回退到 anchor
	closedPane := tb3.Panes[0]
	if got := s.CloseTabsLeftOf(tb3.ID); got != 2 {
		t.Fatalf("CloseTabsLeftOf closed %d tabs, want 2", got)
	}
	if len(s.Tabs) != 1 || s.Tabs[0].ID != tb3.ID {
		t.Fatalf("expected only anchor tab %d, got %+v", tb3.ID, s.Tabs)
	}
	if s.ActiveTabID != tb3.ID {
		t.Fatalf("expected active tab to fall back to anchor %d, got %d", tb3.ID, s.ActiveTabID)
	}
	if closedPane.Entries != nil || closedPane.Visible != nil {
		t.Fatalf("expected closed pane buffers released")
	}

	// 边界侧无标签可关时返回 0；最后一个标签页始终不可关闭
	if got := s.CloseTabsLeftOf(tb3.ID); got != 0 {
		t.Fatalf("CloseTabsLeftOf at left edge = %d, want 0", got)
	}
	if got := s.CloseTabsRightOf(tb3.ID); got != 0 {
		t.Fatalf("CloseTabsRightOf at right edge = %d, want 0", got)
	}
	if got := s.CloseTabsLeftOf(99999); got != 0 {
		t.Fatalf("CloseTabsLeftOf unknown id = %d, want 0", got)
	}
	if s.CloseTab(tb3.ID) {
		t.Fatalf("closing the last tab should fail")
	}
}

func TestMoveTabReorder(t *testing.T) {
	root := t.TempDir()
	dirs := make([]string, 0, 4)
	for _, name := range []string{"alpha", "beta", "gamma", "delta"} {
		d := filepath.Join(root, name)
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, d)
	}

	s := NewAppStateWithPath(dirs[0])
	s.WaitAllAsync()
	ids := []int{s.ActiveTab().ID}
	for _, dir := range dirs[1:] {
		ids = append(ids, s.NewTab(dir).ID)
		s.WaitAllAsync()
	}
	activeBefore := s.ActiveTabID
	changed := 0
	s.SetOnSessionChange(func() { changed++ })

	// 向左拖：把末位标签放到第 2 位（[alpha beta gamma delta] -> [alpha delta beta gamma]）
	if !s.MoveTab(3, 1) {
		t.Fatalf("MoveTab(3, 1) should report a change")
	}
	want := []int{ids[0], ids[3], ids[1], ids[2]}
	for i, id := range want {
		if s.Tabs[i].ID != id {
			t.Fatalf("after MoveTab(3,1) order = %v, want %v", tabIDs(s.Tabs), want)
		}
	}
	if s.ActiveTabID != activeBefore {
		t.Fatalf("MoveTab must not change active tab: got %d, want %d", s.ActiveTabID, activeBefore)
	}
	if changed != 1 {
		t.Fatalf("MoveTab should notify session change once, got %d", changed)
	}
	// 会话快照按新顺序保存路径，开启恢复上次会话时保持拖拽后的顺序
	snap := s.SessionSnapshot()
	if len(snap.Tabs) != 4 || snap.Tabs[1].Panes[0] != dirs[3] || snap.Tabs[2].Panes[0] != dirs[1] {
		t.Fatalf("unexpected session snapshot order after MoveTab: %+v", snap.Tabs)
	}

	// 向右拖：把首位标签放到末位（[alpha delta beta gamma] -> [delta beta gamma alpha]）
	if !s.MoveTab(0, 3) {
		t.Fatalf("MoveTab(0, 3) should report a change")
	}
	want = []int{ids[3], ids[1], ids[2], ids[0]}
	for i, id := range want {
		if s.Tabs[i].ID != id {
			t.Fatalf("after MoveTab(0,3) order = %v, want %v", tabIDs(s.Tabs), want)
		}
	}

	// 非法下标与同位置移动均为无操作，且不触发会话落盘
	for _, tc := range [][2]int{{0, 0}, {-1, 2}, {0, 4}, {4, 0}} {
		if s.MoveTab(tc[0], tc[1]) {
			t.Fatalf("MoveTab(%d, %d) should be a no-op", tc[0], tc[1])
		}
	}
	if changed != 2 {
		t.Fatalf("no-op MoveTab must not notify session change, got %d", changed)
	}
	for i, id := range want {
		if s.Tabs[i].ID != id {
			t.Fatalf("no-op MoveTab changed order: got %v, want %v", tabIDs(s.Tabs), want)
		}
	}
}

func tabIDs(tabs []*Tab) []int {
	out := make([]int, len(tabs))
	for i, tb := range tabs {
		out[i] = tb.ID
	}
	return out
}

func TestDuplicateTabCopiesSingleAndSplit(t *testing.T) {
	root := t.TempDir()
	dirs := make([]string, 0, 3)
	for _, name := range []string{"alpha", "beta", "gamma"} {
		d := filepath.Join(root, name)
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, d)
	}

	s := NewAppStateWithPath(dirs[0])
	s.WaitAllAsync()
	src := s.ActiveTab()

	// 1. 单栏标签复制：插入源标签右侧、继承路径并激活
	dup := s.DuplicateTab(src.ID)
	if dup == nil {
		t.Fatalf("DuplicateTab returned nil")
	}
	if s.ActiveTabID != dup.ID {
		t.Fatalf("expected duplicated tab active, got %d", s.ActiveTabID)
	}
	if got, want := s.TabIndex(dup.ID), s.TabIndex(src.ID)+1; got != want {
		t.Fatalf("duplicated tab index = %d, want %d", got, want)
	}
	if len(dup.Panes) != 1 || dup.Panes[0].Path != dirs[0] {
		t.Fatalf("duplicated panes = %+v, want single pane at %q", dup.Panes, dirs[0])
	}
	if dup.Panes[0].ID == src.Panes[0].ID {
		t.Fatalf("duplicated tab must own fresh PaneState")
	}
	s.WaitAllAsync()

	// 2. 双栏标签复制：保留左右路径与激活栏位置
	if !s.ToggleSplit() {
		t.Fatalf("expected ToggleSplit to open right pane")
	}
	s.NavigatePane(1, dirs[2])
	s.WaitAllAsync()
	split := s.ActiveTab()
	if !split.IsSplit() || split.ActivePane != 1 {
		t.Fatalf("expected split tab with right pane active, got %+v", split)
	}

	dupSplit := s.DuplicateTab(split.ID)
	if dupSplit == nil {
		t.Fatalf("DuplicateTab on split tab returned nil")
	}
	if len(dupSplit.Panes) != 2 || dupSplit.ActivePane != 1 {
		t.Fatalf("duplicated split = %d panes active %d, want 2/1", len(dupSplit.Panes), dupSplit.ActivePane)
	}
	if got := dupSplit.Panes[0].Path; got != dirs[0] {
		t.Fatalf("left pane path = %q, want %q", got, dirs[0])
	}
	if got := dupSplit.Panes[1].Path; got != dirs[2] {
		t.Fatalf("right pane path = %q, want %q", got, dirs[2])
	}
	if dupSplit.Panes[0].ID == split.Panes[0].ID || dupSplit.Panes[1].ID == split.Panes[1].ID {
		t.Fatalf("duplicated split must own fresh PaneStates")
	}
	if s.Tabs[s.TabIndex(split.ID)+1].ID != dupSplit.ID {
		t.Fatalf("duplicated split should sit right after its source")
	}
	if s.ActiveTabID != dupSplit.ID {
		t.Fatalf("expected duplicated split active, got %d", s.ActiveTabID)
	}
	s.WaitAllAsync()

	// 不存在的标签页不做任何事
	if got := s.DuplicateTab(99999); got != nil {
		t.Fatalf("DuplicateTab unknown id returned %+v", got)
	}
}

func TestSilentCopyCutPasteAndVolumeEject(t *testing.T) {
	root := t.TempDir()
	srcFile := filepath.Join(root, "alpha.txt")
	if err := os.WriteFile(srcFile, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "dest")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(root)
	s.WaitAllAsync()

	// 1. 复制静默，粘贴成功后弹出轻量提示并落盘
	s.CopyPaths([]string{srcFile})
	if toasts := s.DrainToasts(); len(toasts) != 0 {
		t.Fatalf("expected no toast on copy, got %+v", toasts)
	}
	s.NavigateCurrent(sub)
	s.WaitAllAsync()
	s.PasteIntoCurrent()
	s.WaitAllAsync()
	if toasts := s.DrainToasts(); len(toasts) != 1 || toasts[0].IsError || toasts[0].Desc != "" || toasts[0].Title != fmt.Sprintf(i18n.T(s.Lang, i18n.ToastPasted), "alpha.txt") {
		t.Fatalf("expected paste success toast, got %+v", toasts)
	}
	if _, err := os.Stat(filepath.Join(sub, "alpha.txt")); err != nil {
		t.Fatalf("expected pasted file in dest: %v", err)
	}

	// 2. 剪切静默且 IsCutPath 返回 true；跨目录遇到同名文件时弹出冲突确认，选择保留两者后自动清空剪切态
	s.NavigateCurrent(root)
	s.WaitAllAsync()
	s.CutPaths([]string{srcFile})
	if toasts := s.DrainToasts(); len(toasts) != 0 {
		t.Fatalf("expected no toast on cut, got %+v", toasts)
	}
	if !s.IsCutPath(srcFile) {
		t.Fatalf("expected IsCutPath=true after cut")
	}
	s.NavigateCurrent(sub)
	s.WaitAllAsync()
	s.PasteIntoCurrent()
	s.WaitAllAsync()
	if !s.TransferConflict.Open {
		t.Fatalf("expected conflict modal when cutting into dir with existing alpha.txt")
	}
	s.ResolveTransferConflict(fsops.ConflictKeepBoth)
	s.WaitAllAsync()
	_ = s.DrainToasts()
	if s.IsCutPath(srcFile) {
		t.Fatalf("expected IsCutPath cleared after cut-paste")
	}

	// 3. 弹出卷：停留在卷内部时先自动退回主目录，成功后静默移除，失败时弹错误 Toast
	dmgDir := filepath.Join(root, "MockDMG")
	if err := os.Mkdir(dmgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mounted := true
	platform.SetVolumesHandler(func() []platform.Volume {
		vols := []platform.Volume{{ID: "vol-root", Name: "Macintosh HD", Path: "/", Ejectable: false}}
		if mounted {
			vols = append(vols, platform.Volume{ID: "vol-dmg", Name: "MockDMG", Path: dmgDir, Ejectable: true})
		}
		return vols
	})
	defer platform.SetVolumesHandler(nil)

	var ejected string
	var ejectErr error
	platform.SetEjectHandler(func(p string) error {
		ejected = p
		if ejectErr != nil {
			return ejectErr
		}
		mounted = false
		return nil
	})
	defer platform.SetEjectHandler(nil)

	s.RefreshVolumes()
	if len(s.Locations) != 2 || !s.Locations[1].Ejectable {
		t.Fatalf("expected ejectable MockDMG in Locations, got %+v", s.Locations)
	}

	// 先进入 DMG 目录，再执行弹出：应自动切回主目录并从侧边栏移除
	s.HomeDir = root
	s.NavigateCurrent(dmgDir)
	s.WaitAllAsync()
	s.EjectVolume(dmgDir)
	s.WaitAllAsync()

	if ejected != dmgDir {
		t.Fatalf("expected EjectHandler called with %q, got %q", dmgDir, ejected)
	}
	if s.ActivePane().Path != root {
		t.Fatalf("expected pane evacuated to HomeDir %q, got %q", root, s.ActivePane().Path)
	}
	if len(s.Locations) != 1 {
		t.Fatalf("expected MockDMG removed from Locations after eject, got %+v", s.Locations)
	}
	if toasts := s.DrainToasts(); len(toasts) != 0 {
		t.Fatalf("expected no toast on eject success, got %+v", toasts)
	}

	// 模拟卷占用导致弹出失败：应发出 Error Toast
	mounted = true
	ejectErr = errors.New("Volume is busy")
	s.RefreshVolumes()
	s.EjectVolume(dmgDir)
	s.WaitAllAsync()
	toasts := s.DrainToasts()
	if len(toasts) != 1 || !toasts[0].IsError {
		t.Fatalf("expected 1 error toast on eject failure, got %+v", toasts)
	}
}

// TestVolumesCarryCapacityIntoLocations 校验平台卷容量透传到侧边栏条目：
// 本地卷带上总量与可用空间，未知容量的卷（网络卷/光驱）保持 0，由 UI 决定不显示。
func TestVolumesCarryCapacityIntoLocations(t *testing.T) {
	root := t.TempDir()
	netPath := filepath.Join(root, "net")
	if err := os.Mkdir(netPath, 0o755); err != nil {
		t.Fatal(err)
	}
	platform.SetVolumesHandler(func() []platform.Volume {
		return []platform.Volume{
			{ID: "vol-cap", Name: "Local Disk", Path: root, TotalBytes: 512 << 30, FreeBytes: 128 << 30},
			{ID: "vol-net", Name: "Share", Path: netPath},
		}
	})
	defer platform.SetVolumesHandler(nil)

	s := NewAppStateWithPath(root)
	s.WaitAllAsync()
	defer s.WaitAllAsync()

	if len(s.Locations) != 2 {
		t.Fatalf("Locations = %+v, want 2 entries", s.Locations)
	}
	if s.Locations[0].TotalBytes != 512<<30 || s.Locations[0].FreeBytes != 128<<30 {
		t.Fatalf("capacity not propagated: %+v", s.Locations[0])
	}
	if s.Locations[1].TotalBytes != 0 || s.Locations[1].FreeBytes != 0 {
		t.Fatalf("volume without capacity must stay zero: %+v", s.Locations[1])
	}
}

func TestSortRememberedAndInheritedByNewTabs(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(root)
	s.WaitAsync()

	var changes int
	s.SetOnPrefsChange(func() { changes++ })

	// 变更排序应记住为全局最近排序，并触发一次持久化回调
	s.SetSort(fsops.SortSize, true)
	if s.SortBy != fsops.SortSize || !s.SortAsc {
		t.Fatalf("expected global sort remembered as size asc, got by=%v asc=%v", s.SortBy, s.SortAsc)
	}
	if changes != 1 {
		t.Fatalf("expected 1 prefs change notification, got %d", changes)
	}
	// 重复设置相同排序不应重复触发落盘
	s.SetSort(fsops.SortSize, true)
	if changes != 1 {
		t.Fatalf("expected no extra notification for unchanged sort, got %d", changes)
	}

	// 新 Tab（不同目录）应继承最近排序，而不是回到硬编码默认值
	tb := s.NewTab(sub)
	s.WaitAsync()
	pane := tb.Active()
	if pane.SortBy != fsops.SortSize || !pane.SortAsc {
		t.Fatalf("expected new tab inherited size asc, got by=%v asc=%v", pane.SortBy, pane.SortAsc)
	}
}

// TestDefaultFavoritesUsesKnownFolders 验证个人收藏由平台已知文件夹驱动：
// 主目录置顶、顺序与映射表一致、未返回的目录不出现。
func TestDefaultFavoritesUsesKnownFolders(t *testing.T) {
	root := t.TempDir()
	desktop := filepath.Join(root, "Desktop")
	pictures := filepath.Join(root, "Pictures")
	for _, dir := range []string{desktop, pictures} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	platform.SetKnownFoldersHandler(func() []platform.KnownFolder {
		return []platform.KnownFolder{
			{ID: platform.KnownFolderDesktop, Path: desktop},
			{ID: platform.KnownFolderPictures, Path: pictures},
		}
	})
	defer platform.SetKnownFoldersHandler(nil)
	platform.SetOneDriveRootsHandler(func() []platform.OneDriveRoot { return nil })
	defer platform.SetOneDriveRootsHandler(nil)

	s := NewAppStateWithPath(root)
	if len(s.QuickAccess) != 4 {
		t.Fatalf("expected recent + home + 2 known folders, got %+v", s.QuickAccess)
	}
	if s.QuickAccess[0].ID != "recent" || s.QuickAccess[0].Path != platform.VirtualRecentPath {
		t.Fatalf("expected recent entry first, got %+v", s.QuickAccess[0])
	}
	if s.QuickAccess[1].ID != "home" || s.QuickAccess[1].Path != platform.HomeDir() {
		t.Fatalf("expected home entry second, got %+v", s.QuickAccess[1])
	}
	if s.QuickAccess[2].ID != string(platform.KnownFolderDesktop) || s.QuickAccess[2].Path != desktop {
		t.Fatalf("unexpected desktop entry: %+v", s.QuickAccess[2])
	}
	if s.QuickAccess[3].ID != string(platform.KnownFolderPictures) || s.QuickAccess[3].Path != pictures {
		t.Fatalf("unexpected pictures entry: %+v", s.QuickAccess[3])
	}
	if s.QuickAccess[3].Label(i18n.LangZH) != "图片" {
		t.Fatalf("unexpected pictures label: %q", s.QuickAccess[3].Label(i18n.LangZH))
	}
}

// TestOneDriveQuickAccessEntries 验证 OneDrive 同步根作为系统快速访问入口：
// 位于主目录之后、已知文件夹之前；默认目录使用内置 OneDrive 文案与云图标；
// 商业版等非默认目录名直接作为展示名；多账户 ID 唯一、可高亮、不可重复收藏。
func TestOneDriveQuickAccessEntries(t *testing.T) {
	root := t.TempDir()
	primary := filepath.Join(root, "OneDrive")
	business := filepath.Join(root, "OneDrive - 公司")
	desktop := filepath.Join(root, "Desktop")
	for _, dir := range []string{primary, business, desktop} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	platform.SetKnownFoldersHandler(func() []platform.KnownFolder {
		return []platform.KnownFolder{{ID: platform.KnownFolderDesktop, Path: desktop}}
	})
	defer platform.SetKnownFoldersHandler(nil)
	platform.SetOneDriveRootsHandler(func() []platform.OneDriveRoot {
		return []platform.OneDriveRoot{{Path: primary}, {Path: business}, {Path: primary}}
	})
	defer platform.SetOneDriveRootsHandler(nil)

	s := NewAppStateWithPath(root)
	if len(s.QuickAccess) != 5 {
		t.Fatalf("expected recent + home + 2 OneDrive + desktop, got %+v", s.QuickAccess)
	}
	if s.QuickAccess[0].ID != "recent" || s.QuickAccess[1].ID != "home" {
		t.Fatalf("unexpected leading entries: %+v", s.QuickAccess[:2])
	}

	primaryEntry := s.QuickAccess[2]
	if primaryEntry.Path != primary || primaryEntry.CustomLabel != "" {
		t.Fatalf("unexpected primary OneDrive entry: %+v", primaryEntry)
	}
	if primaryEntry.Label(i18n.LangZH) != "OneDrive" || primaryEntry.Label(i18n.LangEN) != "OneDrive" {
		t.Fatalf("unexpected primary OneDrive label: zh=%q en=%q", primaryEntry.Label(i18n.LangZH), primaryEntry.Label(i18n.LangEN))
	}
	if primaryEntry.Icon != icons.Cloud || primaryEntry.Group != GroupQuickAccess {
		t.Fatalf("unexpected primary OneDrive icon/group: %+v", primaryEntry)
	}

	businessEntry := s.QuickAccess[3]
	if businessEntry.Path != business || businessEntry.CustomLabel != "OneDrive - 公司" {
		t.Fatalf("unexpected business OneDrive entry: %+v", businessEntry)
	}
	if businessEntry.Label(i18n.LangZH) != "OneDrive - 公司" || businessEntry.Label(i18n.LangEN) != "OneDrive - 公司" {
		t.Fatalf("business OneDrive label should use dynamic folder name")
	}
	if primaryEntry.ID == businessEntry.ID {
		t.Fatalf("OneDrive entries must have unique IDs, both got %q", primaryEntry.ID)
	}
	if s.QuickAccess[4].ID != string(platform.KnownFolderDesktop) {
		t.Fatalf("expected desktop after OneDrive entries, got %+v", s.QuickAccess[4])
	}

	// OneDrive 同步根属于快速访问系统条目，不重复收藏。
	if _, err := s.addBookmark(primary); !errors.Is(err, ErrBookmarkQuickAccess) {
		t.Fatalf("addBookmark(OneDrive root) = %v, want ErrBookmarkQuickAccess", err)
	}
	// 进入 OneDrive 目录应同步侧边栏高亮到对应账户条目。
	s.NavigateCurrent(business)
	s.WaitAsync()
	if s.SidebarSelected != businessEntry.ID {
		t.Fatalf("SidebarSelected = %q, want %q", s.SidebarSelected, businessEntry.ID)
	}
}

// TestQuickAccessVisibilityOptions 验证快速访问入口开关的完整状态机：
// 选项由平台实际探测到的入口生成（OneDrive 多账户合并、未知 ID 忽略）；
// 隐藏/显示只重建可见列表与高亮并通过偏好回调落盘；全部隐藏后保持选项供重新开启。
func TestQuickAccessVisibilityOptions(t *testing.T) {
	root := t.TempDir()
	primary := filepath.Join(root, "OneDrive")
	business := filepath.Join(root, "OneDrive - 公司")
	desktop := filepath.Join(root, "Desktop")
	pictures := filepath.Join(root, "Pictures")
	for _, dir := range []string{primary, business, desktop, pictures} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	platform.SetKnownFoldersHandler(func() []platform.KnownFolder {
		return []platform.KnownFolder{
			{ID: platform.KnownFolderDesktop, Path: desktop},
			{ID: platform.KnownFolderPictures, Path: pictures},
		}
	})
	defer platform.SetKnownFoldersHandler(nil)
	platform.SetOneDriveRootsHandler(func() []platform.OneDriveRoot {
		return []platform.OneDriveRoot{{Path: primary}, {Path: business}}
	})
	defer platform.SetOneDriveRootsHandler(nil)

	s := NewAppStateWithPath(root)
	prefs := 0
	s.SetOnPrefsChange(func() { prefs++ })

	options := s.QuickAccessOptions()
	wantIDs := []string{"recent", "home", "onedrive", "desktop", "pictures"}
	if len(options) != len(wantIDs) {
		t.Fatalf("QuickAccessOptions = %+v, want IDs %v", options, wantIDs)
	}
	for i, wantID := range wantIDs {
		if options[i].ID != wantID || !options[i].Visible {
			t.Fatalf("option[%d] = %+v, want ID %q visible", i, options[i], wantID)
		}
	}
	if options[2].Label(i18n.LangZH) != "OneDrive" || options[2].Icon != icons.Cloud {
		t.Fatalf("unexpected OneDrive option: %+v", options[2])
	}

	// 关闭 OneDrive 开关：隐藏全部关联账户入口，并触发一次偏好落盘回调。
	if !s.SetQuickAccessVisible("onedrive", false) {
		t.Fatal("expected hiding onedrive option to succeed")
	}
	if prefs != 1 {
		t.Fatalf("prefs callbacks = %d, want 1", prefs)
	}
	for _, e := range s.QuickAccess {
		if e.ID == "onedrive:"+bookmarkPathKey(primary) || e.ID == "onedrive:"+bookmarkPathKey(business) {
			t.Fatalf("hidden OneDrive entry still visible: %+v", e)
		}
	}
	// 重复设置同一状态应为 no-op，不重复通知落盘。
	if s.SetQuickAccessVisible("onedrive", false) || prefs != 1 {
		t.Fatalf("duplicate hide should be a no-op, prefs=%d", prefs)
	}

	// 关闭图片入口：当前正位于图片目录时高亮清除；隐藏后仍视为系统快速访问路径，不允许重复收藏。
	s.NavigateCurrent(pictures)
	s.WaitAsync()
	if !s.SetQuickAccessVisible("pictures", false) {
		t.Fatal("expected hiding pictures option to succeed")
	}
	if s.SidebarSelected != "" {
		t.Fatalf("hidden entry should not keep sidebar highlight, got %q", s.SidebarSelected)
	}
	if !s.IsQuickAccessPath(pictures) {
		t.Fatal("hidden system entry should remain a quick access path")
	}
	if _, err := s.addBookmark(pictures); !errors.Is(err, ErrBookmarkQuickAccess) {
		t.Fatalf("addBookmark(hidden quick access) = %v, want ErrBookmarkQuickAccess", err)
	}
	if got := s.QuickAccessHiddenIDs(); len(got) != 2 || got[0] != "onedrive" || got[1] != "pictures" {
		t.Fatalf("QuickAccessHiddenIDs = %v, want [onedrive pictures]", got)
	}

	// 未知选项 ID 不允许切换；显式应用隐藏集合应保留未知 ID（兼容账户暂时离线）。
	if s.SetQuickAccessVisible("does-not-exist", false) {
		t.Fatal("unknown option ID must be ignored")
	}
	s.ApplyQuickAccessHidden([]string{" pictures ", "onedrive", "", "future-option"})
	if got := s.QuickAccessHiddenIDs(); len(got) != 3 || got[0] != "future-option" || got[1] != "onedrive" || got[2] != "pictures" {
		t.Fatalf("ApplyQuickAccessHidden IDs = %v", got)
	}

	// 全部隐藏后 QuickAccess 为空但选项目录仍完整，可逐个重新开启。
	for _, opt := range s.QuickAccessOptions() {
		s.SetQuickAccessVisible(opt.ID, false)
	}
	if len(s.QuickAccess) != 0 {
		t.Fatalf("expected no visible quick access entries, got %+v", s.QuickAccess)
	}
	s.ApplyQuickAccessHidden(nil)
	// 完整目录：最近打开 + 主目录 + 2 个 OneDrive 账户 + 桌面 + 图片，共 6 条。
	if len(s.QuickAccess) != 6 {
		t.Fatalf("ApplyQuickAccessHidden(nil) should restore all 6 entries, got %+v", s.QuickAccess)
	}
}

// TestQuickAccessOptionsReflectPlatformEntries 验证设置选项严格跟随平台实际探测结果：
// 没有 OneDrive 时不出现 onedrive 选项，未探测到的已知文件夹也不出现。
func TestQuickAccessOptionsReflectPlatformEntries(t *testing.T) {
	root := t.TempDir()
	downloads := filepath.Join(root, "Downloads")
	if err := os.MkdirAll(downloads, 0o755); err != nil {
		t.Fatal(err)
	}
	platform.SetKnownFoldersHandler(func() []platform.KnownFolder {
		return []platform.KnownFolder{{ID: platform.KnownFolderDownloads, Path: downloads}}
	})
	defer platform.SetKnownFoldersHandler(nil)
	platform.SetOneDriveRootsHandler(func() []platform.OneDriveRoot { return nil })
	defer platform.SetOneDriveRootsHandler(nil)

	s := NewAppStateWithPath(root)
	options := s.QuickAccessOptions()
	wantIDs := []string{"recent", "home", "downloads"}
	if len(options) != len(wantIDs) {
		t.Fatalf("QuickAccessOptions = %+v, want IDs %v", options, wantIDs)
	}
	for i, id := range wantIDs {
		if options[i].ID != id {
			t.Fatalf("option[%d].ID = %q, want %q", i, options[i].ID, id)
		}
	}
}

func TestSplitPaneLifecycleFocusAndTransfer(t *testing.T) {
	root := t.TempDir()
	subA := filepath.Join(root, "alpha")
	subB := filepath.Join(root, "beta")
	if err := os.Mkdir(subA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(subB, 0o755); err != nil {
		t.Fatal(err)
	}
	srcFile := filepath.Join(subA, "note.txt")
	if err := os.WriteFile(srcFile, []byte("hello dual pane"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(subA)
	s.WaitAllAsync()

	// 1. 开启左右分栏：复制当前目录到右栏并聚焦右栏
	if !s.ToggleSplit() || !s.IsSplit() {
		t.Fatalf("expected split view enabled")
	}
	tb := s.ActiveTab()
	if len(tb.Panes) != 2 || tb.ActivePane != 1 {
		t.Fatalf("expected 2 panes with active=1, got len=%d active=%d", len(tb.Panes), tb.ActivePane)
	}
	s.WaitAllAsync()

	// 2. 右栏独立导航到 subB，左栏保持在 subA
	s.NavigateCurrent(subB)
	s.WaitAllAsync()
	if tb.Panes[0].Path != subA || tb.Panes[1].Path != subB {
		t.Fatalf("unexpected pane paths: left=%q right=%q", tb.Panes[0].Path, tb.Panes[1].Path)
	}

	// 3. 切焦点时清理原激活栏瞬态编辑状态
	s.StartEditPath()
	if !tb.Panes[1].EditingPath {
		t.Fatalf("expected right pane EditingPath=true")
	}
	if !s.SwitchActivePane() || tb.ActivePane != 0 {
		t.Fatalf("expected active pane switched to 0, got %d", tb.ActivePane)
	}
	if tb.Panes[1].EditingPath {
		t.Fatalf("expected previous pane EditingPath cleared on focus switch")
	}

	// 4. 跨栏复制与移动到对侧栏（左 subA -> 右 subB）
	s.TransferToOtherPane([]string{srcFile}, false)
	s.WaitAllAsync()
	copied := filepath.Join(subB, "note.txt")
	if _, err := os.Stat(copied); err != nil {
		t.Fatalf("expected copied file in right pane: %v", err)
	}
	if _, err := os.Stat(srcFile); err != nil {
		t.Fatalf("expected source file preserved after copy: %v", err)
	}

	// 移动一个新文件到右栏，源目录与目标目录应双双刷新
	moveSrc := filepath.Join(subA, "move_me.txt")
	if err := os.WriteFile(moveSrc, []byte("move"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.RefreshCurrent()
	s.WaitAllAsync()
	s.TransferToOtherPane([]string{moveSrc}, true)
	s.WaitAllAsync()
	if _, err := os.Stat(moveSrc); !os.IsNotExist(err) {
		t.Fatalf("expected source file removed after move, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(subB, "move_me.txt")); err != nil {
		t.Fatalf("expected moved file in right pane: %v", err)
	}

	// 5. 关闭左栏：保留右栏并晋升为单栏，同时释放被关闭面板的条目切片引用
	removedLeft := tb.Panes[0]
	if !s.ClosePane(0) || s.IsSplit() {
		t.Fatalf("expected ClosePane(0) to exit split mode")
	}
	if tb.ActivePane != 0 || tb.Active().Path != subB {
		t.Fatalf("expected right pane promoted to single pane at %q, got %q", subB, tb.Active().Path)
	}
	if removedLeft.Entries != nil || removedLeft.Visible != nil {
		t.Fatalf("expected closed pane slices released")
	}

	// 6. 单栏下调用 OpenInOtherPane 自动开启分栏并在右栏打开目标目录
	s.OpenInOtherPane(subA)
	s.WaitAllAsync()
	if !s.IsSplit() || tb.ActivePane != 1 || tb.Active().Path != subA || tb.Panes[0].Path != subB {
		t.Fatalf("unexpected OpenInOtherPane result: split=%v active=%d left=%q right=%q",
			s.IsSplit(), tb.ActivePane, tb.Panes[0].Path, tb.Panes[1].Path)
	}

	// 7. 双栏下再次 ToggleSplit 保留当前激活栏（右栏 subA），释放左栏
	if s.ToggleSplit() || s.IsSplit() {
		t.Fatalf("expected ToggleSplit to close split view")
	}
	if tb.Active().Path != subA {
		t.Fatalf("expected active pane (%q) preserved when toggling split off, got %q", subA, tb.Active().Path)
	}
}

func TestPasteConflictSummaryAndAutoSelectToast(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "A")
	dirB := filepath.Join(root, "B")
	if err := os.Mkdir(dirA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dirB, 0o755); err != nil {
		t.Fatal(err)
	}
	fileA := filepath.Join(dirA, "report.txt")
	if err := os.WriteFile(fileA, []byte("from-A"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(dirA)
	s.WaitAllAsync()

	// 1. 同目录原地复制粘贴：不弹冲突框，自动建副本、发粘贴完成 Toast 并下发自动选中信号
	s.CopyPaths([]string{fileA})
	_ = s.DrainToasts()
	s.PasteIntoCurrent()
	s.WaitAllAsync()

	if s.TransferConflict.Open {
		t.Fatalf("same-dir paste should not open conflict modal")
	}
	dupPath := filepath.Join(dirA, "report 2.txt")
	if _, err := os.Stat(dupPath); err != nil {
		t.Fatalf("expected duplicate file %q, err=%v", dupPath, err)
	}
	if len(s.ActivePane().SelectSyncPaths) != 1 || s.ActivePane().SelectSyncPaths[0] != dupPath {
		t.Fatalf("expected SelectSyncPaths=[%q], got %v", dupPath, s.ActivePane().SelectSyncPaths)
	}
	toasts := s.DrainToasts()
	if len(toasts) != 1 || toasts[0].IsError || toasts[0].Desc != "" || toasts[0].Title != fmt.Sprintf(i18n.T(s.Lang, i18n.ToastPasted), "report 2.txt") {
		t.Fatalf("expected paste success toast, got %+v", toasts)
	}

	// 2. 跨目录粘贴到已有同名文件的目录 B：弹出一次汇总冲突确认框
	fileB := filepath.Join(dirB, "report.txt")
	if err := os.WriteFile(fileB, []byte("old-B"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.NavigateCurrent(dirB)
	s.WaitAllAsync()

	s.CopyPaths([]string{fileA})
	_ = s.DrainToasts()
	s.PasteIntoCurrent()
	s.WaitAllAsync()

	if !s.TransferConflict.Open || len(s.TransferConflict.Conflicts) != 1 || s.TransferConflict.Conflicts[0] != "report.txt" {
		t.Fatalf("expected conflict modal for report.txt, got %+v", s.TransferConflict)
	}

	// 3. 选择「替换」：覆盖旧文件、关闭弹窗、发出 Toast 并选中目标文件
	s.ResolveTransferConflict(fsops.ConflictReplace)
	s.WaitAllAsync()
	if s.TransferConflict.Open {
		t.Fatalf("expected conflict modal closed after resolve")
	}
	if data, _ := os.ReadFile(fileB); string(data) != "from-A" {
		t.Fatalf("expected fileB replaced with from-A, got %q", string(data))
	}
	if len(s.ActivePane().SelectSyncPaths) != 1 || s.ActivePane().SelectSyncPaths[0] != fileB {
		t.Fatalf("expected SelectSyncPaths=[%q], got %v", fileB, s.ActivePane().SelectSyncPaths)
	}
	toasts = s.DrainToasts()
	if len(toasts) != 1 || toasts[0].IsError || toasts[0].Desc != "" || toasts[0].Title != fmt.Sprintf(i18n.T(s.Lang, i18n.ToastPasted), "report.txt") {
		t.Fatalf("expected paste toast after replace, got %+v", toasts)
	}

	// 4. 全部跳过：给出「已跳过同名项目」提示且保持原文件不动
	_ = os.WriteFile(fileB, []byte("keep-me"), 0o644)
	s.PasteIntoCurrent()
	s.WaitAllAsync()
	if !s.TransferConflict.Open {
		t.Fatalf("expected conflict modal reopened")
	}
	s.ResolveTransferConflict(fsops.ConflictSkip)
	s.WaitAllAsync()
	if data, _ := os.ReadFile(fileB); string(data) != "keep-me" {
		t.Fatalf("expected fileB untouched after skip, got %q", string(data))
	}
	toasts = s.DrainToasts()
	if len(toasts) != 1 || toasts[0].Title != i18n.T(s.Lang, i18n.ToastSkipped) {
		t.Fatalf("expected skipped toast, got %+v", toasts)
	}
}

// TestDisplayNameUsesVolumeNameForRoot 验证根路径的展示名来自卷名，
// 普通目录仍取末级目录名（修复 Windows 多盘都显示成 "\"、macOS 根显示 "/" 的问题）。
func TestDisplayNameUsesVolumeNameForRoot(t *testing.T) {
	root := platform.RootDir()
	platform.SetVolumesHandler(func() []platform.Volume {
		return []platform.Volume{{ID: "vol-root", Name: "TestDisk", Path: root}}
	})
	defer platform.SetVolumesHandler(nil)
	platform.Volumes()

	if got := NewPaneState(1, root).DisplayName(); got != "TestDisk" {
		t.Fatalf("root DisplayName = %q, want TestDisk", got)
	}
	// 带尾分隔符的手输路径同样命中卷名
	if got := NewPaneState(2, root+string(filepath.Separator)).DisplayName(); got != "TestDisk" {
		t.Fatalf("root with trailing separator DisplayName = %q, want TestDisk", got)
	}
	if got := NewPaneState(3, filepath.Join(root, "Users")).DisplayName(); got != "Users" {
		t.Fatalf("nested DisplayName = %q, want Users", got)
	}
}

// TestNavigateCancelsDebouncedFilterAndClearsSubdirs 验证在大目录输入防抖过滤后立即切目录时，
// 过期防抖定时器会被取消且不会覆盖新目录的可视列表，同时旧 Subdirs 也被清空。
func TestNavigateCancelsDebouncedFilterAndClearsSubdirs(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	if err := os.WriteFile(filepath.Join(dirB, "fresh.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(dirA)
	s.WaitAllAsync()

	pane := s.ActivePane()
	// 注入 >2000 个合成条目以触发 SetSearchQuery 的 80ms 后台防抖路径
	const n = 2100
	entries := make([]fsops.Entry, n)
	for i := range n {
		name := fmt.Sprintf("old_%04d.txt", i)
		entries[i] = fsops.Entry{
			Name:      name,
			NameLower: name,
			Path:      filepath.Join(dirA, name),
			Kind:      fsops.KindText,
		}
	}
	pane.Entries = entries
	pane.Visible = entries
	pane.Subdirs = []fsops.Subdir{{Name: "stale_sub", NameLower: "stale_sub"}}

	s.SetSearchQuery("old_0001")
	if pane.filterTimer == nil {
		t.Fatalf("expected debounced filterTimer scheduled for >2000 entries")
	}

	// 立即切到 dirB：应停掉 filterTimer、清空 Subdirs，且 120ms 后不会被旧防抖结果覆盖
	s.NavigateCurrent(dirB)
	if pane.filterTimer != nil {
		t.Fatalf("expected filterTimer canceled on navigation")
	}
	if pane.Subdirs != nil {
		t.Fatalf("expected stale Subdirs cleared on navigation")
	}
	s.WaitAllAsync()
	time.Sleep(120 * time.Millisecond)
	s.DrainAsync()

	if len(pane.Visible) != 1 || pane.Visible[0].Name != "fresh.txt" {
		t.Fatalf("expected new directory Visible intact after stale filter window, got %+v", pane.Visible)
	}
}

func TestNavigateMissingPathKeepsHistoryClean(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(root)
	s.HomeDir = root
	s.WaitAllAsync()

	missing := filepath.Join(root, "definitely-missing")
	s.NavigateCurrent(missing)
	s.WaitAllAsync()

	p := s.ActivePane()
	if p.Path != platform.CleanPath(missing) {
		t.Fatalf("expected pane at missing path, got %q", p.Path)
	}
	if p.ErrMsg == "" || !p.ErrNotExist {
		t.Fatalf("expected ErrNotExist classification, got msg=%q notExist=%v", p.ErrMsg, p.ErrNotExist)
	}
	// 失败导航不回滚前路径之外的任何内容：历史里只应留下 root
	if len(p.History) != 1 || p.History[0] != platform.CleanPath(root) || p.HistoryIdx != 0 {
		t.Fatalf("expected history rolled back to [root], got %v idx=%d", p.History, p.HistoryIdx)
	}
	if p.LastGoodPath != platform.CleanPath(root) {
		t.Fatalf("expected LastGoodPath=root, got %q", p.LastGoodPath)
	}

	// 错误态按后退：直接回到上一位置（不会越过它）
	if !s.BackCurrent() {
		t.Fatal("expected BackCurrent to recover from error state")
	}
	s.WaitAllAsync()
	if p.Path != platform.CleanPath(root) || p.ErrMsg != "" {
		t.Fatalf("expected back to root, got path=%q err=%q", p.Path, p.ErrMsg)
	}
	if p.CanForward() {
		t.Fatal("expected no forward entry into the dead path")
	}

	// 错误态导航到正常目录：历史不残留死路径，后退回到 root，前进回到 sub
	s.NavigateCurrent(missing)
	s.WaitAllAsync()
	s.NavigateCurrent(sub)
	s.WaitAllAsync()
	for _, h := range p.History {
		if platform.CleanPath(h) == platform.CleanPath(missing) {
			t.Fatalf("dead path leaked into history: %v", p.History)
		}
	}
	if !s.BackCurrent() {
		t.Fatal("expected back from sub")
	}
	s.WaitAllAsync()
	if p.Path != platform.CleanPath(root) {
		t.Fatalf("expected back to root, got %q", p.Path)
	}
	if !s.ForwardCurrent() {
		t.Fatal("expected forward to sub")
	}
	s.WaitAllAsync()
	if p.Path != platform.CleanPath(sub) {
		t.Fatalf("expected forward to sub, got %q", p.Path)
	}
}

func TestRetryFailedNavigationCommitsHistory(t *testing.T) {
	root := t.TempDir()
	s := NewAppStateWithPath(root)
	s.HomeDir = root
	s.WaitAllAsync()

	late := filepath.Join(root, "late-dir")
	s.NavigateCurrent(late)
	s.WaitAllAsync()
	if s.ActivePane().ErrNotExist == false {
		t.Fatalf("expected missing dir classification")
	}

	// 目录在重试前被创建：重试成功后该路径应正常进入历史，后退可用
	if err := os.Mkdir(late, 0o755); err != nil {
		t.Fatal(err)
	}
	s.NavigateCurrent(late)
	s.WaitAllAsync()
	p := s.ActivePane()
	if p.ErrMsg != "" || !p.CanBack() {
		t.Fatalf("expected successful retry with back available, err=%q canBack=%v", p.ErrMsg, p.CanBack())
	}
	if !s.BackCurrent() {
		t.Fatal("expected back after retry success")
	}
	s.WaitAllAsync()
	if p.Path != platform.CleanPath(root) {
		t.Fatalf("expected back to root, got %q", p.Path)
	}
}

func TestRecoverToLastGoodAndGoHome(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "inner", "deeper")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(sub)
	s.HomeDir = root
	s.WaitAllAsync()

	missing := filepath.Join(sub, "typo")
	s.NavigateCurrent(missing)
	s.WaitAllAsync()
	if s.ActivePane().ErrMsg == "" {
		t.Fatal("expected error state before recovery")
	}

	if !s.RecoverToLastGood() {
		t.Fatal("expected RecoverToLastGood to navigate")
	}
	s.WaitAllAsync()
	if got := s.ActivePane().Path; got != platform.CleanPath(sub) {
		t.Fatalf("expected recovery to last good %q, got %q", sub, got)
	}

	if !s.GoHome() {
		t.Fatal("expected GoHome to navigate")
	}
	s.WaitAllAsync()
	if got := s.ActivePane().Path; got != platform.CleanPath(root) {
		t.Fatalf("expected home %q, got %q", root, got)
	}
	if s.GoHome() {
		t.Fatal("expected GoHome=false when already at home")
	}
}
