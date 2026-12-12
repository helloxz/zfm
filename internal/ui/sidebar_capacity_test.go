package zfmui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/i18n"
)

// TestSidebarVolumeCapacityTip 覆盖「位置与设备」的容量提示：
// 行内保持与无容量卷完全一致的单行外观（28px、14px 图标），
// 容量只在悬停后以右侧气泡展示；容量未知的网络卷不挂载气泡。
func TestSidebarVolumeCapacityTip(t *testing.T) {
	root := t.TempDir()
	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()
	state.QuickAccess = nil
	state.Locations = []core.SidebarEntry{
		{
			ID: "vol-cap", Path: root, LabelKey: i18n.LocalDisk, CustomLabel: "本地磁盘 (C:)",
			Icon: icons.HardDrive, Group: core.GroupLocations,
			TotalBytes: 512 << 30, FreeBytes: 128 << 30,
		},
		{
			ID: "vol-dmg", Path: root, LabelKey: i18n.LocalDisk, CustomLabel: "Flectar Mail",
			Icon: icons.HardDrive, Group: core.GroupLocations, Ejectable: true,
			TotalBytes: 143 << 20, FreeBytes: 21 << 20,
		},
		{
			ID: "vol-net", Path: root, LabelKey: i18n.LocalDisk, CustomLabel: "共享盘 (Z:)",
			Icon: icons.HardDrive, Group: core.GroupLocations,
		},
	}

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	want := "可用 128 GB / 共 512 GB"
	if tt.HasText(want) {
		t.Fatalf("capacity must stay hidden until hover, texts=%v", tt.Texts())
	}

	// 行内布局与没有容量的卷一致：全部 28px 单行，不再有容量副标题与细条。
	for _, label := range []string{"本地磁盘 (C:)", "Flectar Mail", "共享盘 (Z:)"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("find volume row %q, texts=%v", label, tt.Texts())
		}
		if r.H != sidebarRowHeight {
			t.Fatalf("row %q height = %.1f, want %.1f", label, r.H, sidebarRowHeight)
		}
	}

	// 悬停本地卷：容量气泡出现在侧边栏右侧。
	volRect, _ := tt.Find("本地磁盘 (C:)")
	tt.Move(volRect.X+volRect.W/2, volRect.Y+volRect.H/2)
	tt.Frame()
	tt.Advance(800 * time.Millisecond)
	tt.Frame()
	tip, ok := tt.Find(want)
	if !ok {
		t.Fatalf("expected capacity tooltip %q, texts=%v", want, tt.Texts())
	}
	if tip.X <= core.MinSidebarWidth {
		t.Fatalf("tooltip should appear right of the sidebar, got x=%.1f", tip.X)
	}

	// 可弹出卷同样通过悬停展示容量，且弹出按钮保持自己的提示。
	dmgRect, _ := tt.Find("Flectar Mail")
	tt.Move(dmgRect.X+dmgRect.W/2, dmgRect.Y+dmgRect.H/2)
	tt.Frame()
	tt.Advance(800 * time.Millisecond)
	tt.Frame()
	dmgWant := "可用 21 MB / 共 143 MB"
	if !tt.HasText(dmgWant) {
		t.Fatalf("expected capacity tooltip %q on ejectable volume, texts=%v", dmgWant, tt.Texts())
	}

	// 网络卷没有容量：悬停不出现容量气泡。
	netRect, _ := tt.Find("共享盘 (Z:)")
	tt.Move(netRect.X+netRect.W/2, netRect.Y+netRect.H/2)
	tt.Frame()
	tt.Advance(800 * time.Millisecond)
	tt.Frame()
	if tt.HasText(want) || tt.HasText(dmgWant) {
		t.Fatalf("volume without capacity must not show a tooltip, texts=%v", tt.Texts())
	}
}
