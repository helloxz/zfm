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

// TestStatusBarVolumeCapacity 覆盖状态栏容量：只有当前目录正好是卷根时显示「可用 / 共」，
// 进入子目录后隐藏，选中文件时让位给已选大小。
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
	if !tt.HasText(want) {
		t.Fatalf("expected status bar capacity %q, texts=%v", want, tt.Texts())
	}

	// 进入子目录：不再显示父卷容量，避免被误认为目录的容量。
	state.NavigateCurrent(sub)
	state.WaitAllAsync()
	tt.Frame()
	if tt.HasText(want) {
		t.Fatalf("capacity must hide inside a subdirectory, texts=%v", tt.Texts())
	}

	// 回到卷根：容量重新出现。
	state.NavigateCurrent(root)
	state.WaitAllAsync()
	tt.Frame()
	if !tt.HasText(want) {
		t.Fatalf("expected capacity again at the volume root, texts=%v", tt.Texts())
	}

	if err := tt.Click("a.txt"); err != nil {
		t.Fatalf("click file: %v", err)
	}
	tt.Frame()
	if tt.HasText(want) {
		t.Fatalf("capacity must hide while items are selected, texts=%v", tt.Texts())
	}
	if !tt.HasText("已选 1 项 · 5 B") {
		t.Fatalf("expected selected summary, texts=%v", tt.Texts())
	}
}

// TestStatusBarVolumeCapacityUnknown 校验容量未知的卷（网络卷、光驱）不显示容量段。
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

	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "可用 ") {
			t.Fatalf("volume without capacity must not show it, got %q", s)
		}
	}
}
