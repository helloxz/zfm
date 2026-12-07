package core

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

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

	// 1. 复制与粘贴成功应静默不产生 Toast
	s.CopyPaths([]string{srcFile})
	if toasts := s.DrainToasts(); len(toasts) != 0 {
		t.Fatalf("expected no toast on copy, got %+v", toasts)
	}
	s.NavigateCurrent(sub)
	s.WaitAllAsync()
	s.PasteIntoCurrent()
	s.WaitAllAsync()
	if toasts := s.DrainToasts(); len(toasts) != 0 {
		t.Fatalf("expected no toast on paste success, got %+v", toasts)
	}
	if _, err := os.Stat(filepath.Join(sub, "alpha.txt")); err != nil {
		t.Fatalf("expected pasted file in dest: %v", err)
	}

	// 2. 剪切静默且 IsCutPath 返回 true，粘贴后自动清空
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

	s := NewAppStateWithPath(root)
	if len(s.Favorites) != 3 {
		t.Fatalf("expected home + 2 known folders, got %+v", s.Favorites)
	}
	if s.Favorites[0].ID != "home" || s.Favorites[0].Path != platform.HomeDir() {
		t.Fatalf("expected home entry first, got %+v", s.Favorites[0])
	}
	if s.Favorites[1].ID != string(platform.KnownFolderDesktop) || s.Favorites[1].Path != desktop {
		t.Fatalf("unexpected desktop entry: %+v", s.Favorites[1])
	}
	if s.Favorites[2].ID != string(platform.KnownFolderPictures) || s.Favorites[2].Path != pictures {
		t.Fatalf("unexpected pictures entry: %+v", s.Favorites[2])
	}
	if s.Favorites[2].Label(i18n.LangZH) != "图片" {
		t.Fatalf("unexpected pictures label: %q", s.Favorites[2].Label(i18n.LangZH))
	}
}
