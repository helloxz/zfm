package zfmui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/platform"
)

// TestSidebarOneDriveEntries 覆盖 Windows OneDrive 入口在侧边栏的完整呈现与导航：
// 个人版与商业版同步根分别展示，点击后进入对应目录并高亮对应侧边栏条目。
func TestSidebarOneDriveEntries(t *testing.T) {
	root := t.TempDir()
	current := filepath.Join(root, "Current")
	primary := filepath.Join(root, "OneDrive")
	business := filepath.Join(root, "OneDrive - 公司")
	for _, dir := range []string{current, primary, business} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	platform.SetKnownFoldersHandler(func() []platform.KnownFolder { return nil })
	defer platform.SetKnownFoldersHandler(nil)
	platform.SetVolumesHandler(func() []platform.Volume { return nil })
	defer platform.SetVolumesHandler(nil)
	platform.SetOneDriveRootsHandler(func() []platform.OneDriveRoot {
		return []platform.OneDriveRoot{{Path: primary}, {Path: business}}
	})
	defer platform.SetOneDriveRootsHandler(nil)

	state := core.NewAppStateWithPath(current)
	state.WaitAllAsync()
	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	for _, label := range []string{"OneDrive", "OneDrive - 公司"} {
		rect, ok := tt.Find(label)
		if !ok {
			t.Fatalf("expected sidebar text %q, texts=%v", label, tt.Texts())
		}
		if rect.X >= core.DefaultSidebarWidth {
			t.Fatalf("expected %q inside sidebar, got rect=%+v", label, rect)
		}
	}

	// 点击个人版 OneDrive 入口 → 导航到同步根并高亮。
	if err := tt.Click("OneDrive"); err != nil {
		t.Fatalf("click primary OneDrive entry: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if got := state.ActivePane().Path; got != primary {
		t.Fatalf("clicking OneDrive should navigate to %q, got %q", primary, got)
	}
	primaryID := state.SidebarSelected
	if primaryID == "" {
		t.Fatalf("expected primary OneDrive entry highlighted")
	}

	// 点击商业版 OneDrive 入口 → 导航并切换到另一条唯一高亮。
	if err := tt.Click("OneDrive - 公司"); err != nil {
		t.Fatalf("click business OneDrive entry: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if got := state.ActivePane().Path; got != business {
		t.Fatalf("clicking business OneDrive should navigate to %q, got %q", business, got)
	}
	if state.SidebarSelected == "" || state.SidebarSelected == primaryID {
		t.Fatalf("expected business OneDrive entry highlighted with distinct ID, got %q (primary %q)", state.SidebarSelected, primaryID)
	}
}
