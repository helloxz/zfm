package zfmui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/platform"
)

const capacityTestWindowHeight float32 = 760

// findCapacityInSidebar 校验容量文字出现在左侧边栏内（默认宽度 216）。
func findCapacityInSidebar(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	rect, ok := tt.Find(text)
	if !ok {
		t.Fatalf("expected capacity %q in sidebar, texts=%v", text, tt.Texts())
	}
	if rect.X >= core.DefaultSidebarWidth {
		t.Fatalf("expected capacity %q in sidebar, got rect=%+v", text, rect)
	}
}

// findCapacityInStatusBar 校验容量文字出现在底部状态栏内。
func findCapacityInStatusBar(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	rect, ok := tt.Find(text)
	if !ok {
		t.Fatalf("expected capacity %q in status bar, texts=%v", text, tt.Texts())
	}
	if rect.Y < capacityTestWindowHeight-statusHeight-6 {
		t.Fatalf("expected capacity %q in status bar, got rect=%+v", text, rect)
	}
}

// TestStatusBarVolumeCapacity 覆盖容量展示分工：
// 侧边栏展开时容量常驻「位置与设备」，底栏不重复；
// 侧边栏收起时底栏在卷根且未选中条目时兜底，进入子目录或选中条目后隐藏（与原有约定一致）。
func TestStatusBarVolumeCapacity(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "b.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	platform.SetVolumesHandler(func() []platform.Volume {
		return []platform.Volume{{
			ID: "vol-root", Name: "TestDisk", Path: root,
			TotalBytes: 512 << 30, FreeBytes: 128 << 30,
		}}
	})
	defer platform.SetVolumesHandler(nil)

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()
	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	want := "可用 128 GB / 共 512 GB"

	// 1. 侧边栏展开：容量显示在侧边栏，不依赖当前是否位于卷根。
	findCapacityInSidebar(t, tt, want)

	// 2. 进入子目录：侧边栏仍展示所属卷的容量（卷级信息，不是目录容量）。
	state.NavigateCurrent(sub)
	state.WaitAllAsync()
	tt.Frame()
	findCapacityInSidebar(t, tt, want)

	// 3. 回到卷根并收起侧边栏：底栏作为兜底显示容量。
	state.NavigateCurrent(root)
	state.WaitAllAsync()
	tt.Frame()
	v.sidebarCollapsed = true
	tt.Frame()
	findCapacityInStatusBar(t, tt, want)

	// 4. 收起状态下进入子目录：底栏容量隐藏，窗口内不再出现容量文字。
	state.NavigateCurrent(sub)
	state.WaitAllAsync()
	tt.Frame()
	if tt.HasText(want) {
		t.Fatalf("capacity must hide inside a subdirectory when sidebar is collapsed, texts=%v", tt.Texts())
	}

	// 5. 回到卷根并选中条目：让位给已选摘要，避免底栏塞入两段长文本。
	state.NavigateCurrent(root)
	state.WaitAllAsync()
	tt.Frame()
	if !tt.HasText(want) {
		t.Fatalf("expected capacity fallback at volume root, texts=%v", tt.Texts())
	}
	if err := tt.Click("a.txt"); err != nil {
		t.Fatalf("click file: %v", err)
	}
	tt.Frame()
	if tt.HasText(want) {
		t.Fatalf("capacity fallback must hide while items are selected, texts=%v", tt.Texts())
	}
	if !tt.HasText("已选 1 项 · 5 B") {
		t.Fatalf("expected selected summary, texts=%v", tt.Texts())
	}

	// 6. 重新展开侧边栏：容量回到侧边栏常驻展示，选中项摘要保留在底栏。
	v.sidebarCollapsed = false
	tt.Frame()
	findCapacityInSidebar(t, tt, want)
	if !tt.HasText("已选 1 项 · 5 B") {
		t.Fatalf("expected selected summary to stay in status bar, texts=%v", tt.Texts())
	}
}

// TestStatusBarVolumeCapacityUnknown 校验容量未知的卷（网络卷、光驱）在侧边栏与底栏都不显示容量段。
func TestStatusBarVolumeCapacityUnknown(t *testing.T) {
	root := t.TempDir()
	platform.SetVolumesHandler(func() []platform.Volume {
		return []platform.Volume{{ID: "vol-root", Name: "NetworkShare", Path: root}}
	})
	defer platform.SetVolumesHandler(nil)

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()
	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	assertNoCapacityText := func() {
		t.Helper()
		for _, s := range tt.Texts() {
			if strings.HasPrefix(s, "可用 ") {
				t.Fatalf("volume without capacity must not show it, got %q", s)
			}
		}
	}
	assertNoCapacityText()

	// 收起侧边栏后，底栏兜底同样不能显示未知容量。
	v.sidebarCollapsed = true
	tt.Frame()
	assertNoCapacityText()
}
