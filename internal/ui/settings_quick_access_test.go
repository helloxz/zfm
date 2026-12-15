package zfmui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// newSettingsQuickAccessTestView 注入完整平台快速访问入口（六大已知文件夹 + OneDrive），
// 返回已打开设置弹窗的视图，便于验证滚动、折叠与条目开关交互。
func newSettingsQuickAccessTestView(t *testing.T) (*core.AppState, *AppView, *ui.Tester) {
	t.Helper()
	root := t.TempDir()
	current := filepath.Join(root, "Current")
	if err := os.MkdirAll(current, 0o755); err != nil {
		t.Fatal(err)
	}
	known := []struct {
		id   platform.KnownFolderID
		name string
	}{
		{platform.KnownFolderDesktop, "Desktop"},
		{platform.KnownFolderDocuments, "Documents"},
		{platform.KnownFolderDownloads, "Downloads"},
		{platform.KnownFolderPictures, "Pictures"},
		{platform.KnownFolderMusic, "Music"},
		{platform.KnownFolderMovies, "Movies"},
	}
	folders := make([]platform.KnownFolder, 0, len(known))
	for _, item := range known {
		p := filepath.Join(root, item.name)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		folders = append(folders, platform.KnownFolder{ID: item.id, Path: p})
	}
	oneDrive := filepath.Join(root, "OneDrive")
	business := filepath.Join(root, "OneDrive - 公司")
	for _, dir := range []string{oneDrive, business} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	platform.SetKnownFoldersHandler(func() []platform.KnownFolder { return folders })
	platform.SetOneDriveRootsHandler(func() []platform.OneDriveRoot {
		return []platform.OneDriveRoot{{Path: oneDrive}, {Path: business}}
	})
	platform.SetVolumesHandler(func() []platform.Volume { return nil })
	t.Cleanup(func() {
		platform.SetKnownFoldersHandler(nil)
		platform.SetOneDriveRootsHandler(nil)
		platform.SetVolumesHandler(nil)
	})

	state := core.NewAppStateWithPath(current)
	state.WaitAllAsync()
	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})

	state.ToggleSettings()
	tt.Frame()
	return state, v, tt
}

// TestSettingsQuickAccessOptionsAndToggle 覆盖设置弹窗中快速访问入口分组：
// 内容超出最大高度时出现滚动区域、平台选项正确呈现、开关可隐藏/恢复侧边栏入口。
func TestSettingsQuickAccessOptionsAndToggle(t *testing.T) {
	state, v, tt := newSettingsQuickAccessTestView(t)

	title := i18n.T(i18n.LangZH, i18n.SettingsQuickAccess)
	if !tt.HasText(title) {
		t.Fatalf("settings modal should show %q, texts=%v", title, tt.Texts())
	}
	if !v.quickAccessSettingsCollapsed {
		t.Fatal("quick access settings section should be collapsed by default")
	}

	options := state.QuickAccessOptions()
	wantIDs := []string{"recent", "home", "onedrive", "desktop", "documents", "downloads", "pictures", "music", "movies"}
	if len(options) != len(wantIDs) {
		t.Fatalf("QuickAccessOptions = %+v, want IDs %v", options, wantIDs)
	}
	for i, id := range wantIDs {
		if options[i].ID != id {
			t.Fatalf("option[%d].ID = %q, want %q", i, options[i].ID, id)
		}
	}

	// 展开快速访问入口列表：完整条目超出内容区最大高度后出现滚动条。
	if err := tt.Click(title); err != nil {
		t.Fatalf("click quick access settings header to expand: %v", err)
	}
	tt.Frame()
	if v.quickAccessSettingsCollapsed {
		t.Fatal("expected quick access settings section expanded after click")
	}
	if v.settingsScroll.MaxY <= 0 {
		t.Fatalf("expected settings body to overflow and scroll after expanding quick access, MaxY=%v", v.settingsScroll.MaxY)
	}

	// 点击 OneDrive 开关（设置列表行位于侧边栏同名的右侧）：侧边栏立即不再展示该入口。
	clickRightmostNamed(t, tt, "OneDrive")
	tt.Frame()
	if len(state.QuickAccess) == 0 {
		t.Fatal("hiding OneDrive must not hide all quick access entries")
	}
	for _, e := range state.QuickAccess {
		if strings.HasPrefix(e.ID, "onedrive:") {
			t.Fatalf("OneDrive entry still visible after switch off: %+v", e)
		}
	}
	if got := state.QuickAccessHiddenIDs(); len(got) != 1 || got[0] != "onedrive" {
		t.Fatalf("QuickAccessHiddenIDs = %v, want [onedrive]", got)
	}
	if got := state.QuickAccessOptions()[2]; got.ID != "onedrive" || got.Visible {
		t.Fatalf("OneDrive option should be marked hidden, got %+v", got)
	}
	// 再次点击恢复显示。
	clickRightmostNamed(t, tt, "OneDrive")
	tt.Frame()
	if got := state.QuickAccessHiddenIDs(); len(got) != 0 {
		t.Fatalf("re-enabling OneDrive should clear hidden IDs, got %v", got)
	}

	// 设置分组可折叠：点击标题隐藏选项列表，再次点击恢复；不影响底层状态。
	if err := tt.Click(title); err != nil {
		t.Fatalf("click quick access settings header: %v", err)
	}
	tt.Frame()
	if !v.quickAccessSettingsCollapsed {
		t.Fatal("expected quick access settings section collapsed")
	}
	if err := tt.Click(title); err != nil {
		t.Fatalf("click quick access settings header to expand: %v", err)
	}
	tt.Frame()
	if v.quickAccessSettingsCollapsed {
		t.Fatal("expected quick access settings section expanded")
	}

	// 全部隐藏：侧边栏整组隐藏，设置内仍保留全部可重新开启的选项。
	for _, opt := range state.QuickAccessOptions() {
		if opt.Visible {
			if !state.SetQuickAccessVisible(opt.ID, false) {
				t.Fatalf("hiding option %q failed", opt.ID)
			}
		}
	}
	state.SettingsOpen = false
	tt.Frame()
	if len(state.QuickAccess) != 0 {
		t.Fatalf("expected all quick access entries hidden, got %+v", state.QuickAccess)
	}
	if tt.HasText(i18n.T(i18n.LangZH, i18n.QuickAccess)) {
		t.Fatal("quick access sidebar section should hide when all entries are hidden")
	}
	if len(state.QuickAccessOptions()) != len(wantIDs) {
		t.Fatal("all options should remain available in settings after hiding")
	}
	state.SettingsOpen = true
	tt.Frame()
	if !tt.HasText(title) {
		t.Fatal("settings should still offer hidden quick access options for re-enable")
	}
}

// TestSettingsQuickAccessReopenResetsState 验证关闭后重新打开设置弹窗时，
// 折叠状态恢复默认折叠且滚动位置复位，避免继承上次的局部视图。
func TestSettingsQuickAccessReopenResetsState(t *testing.T) {
	state, v, tt := newSettingsQuickAccessTestView(t)
	v.quickAccessSettingsCollapsed = false
	v.settingsScroll.Y = 120
	tt.Frame()

	state.SettingsOpen = false
	tt.Frame()
	state.SettingsOpen = true
	tt.Frame()
	if !v.quickAccessSettingsCollapsed {
		t.Fatal("reopening settings should restore quick access section collapsed")
	}
	if v.settingsScroll.Y != 0 {
		t.Fatalf("reopening settings should reset scroll to top, got Y=%v", v.settingsScroll.Y)
	}
}
