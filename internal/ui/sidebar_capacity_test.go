package zfmui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/i18n"
)

// TestSidebarVolumeCapacity 覆盖「位置与设备」的容量展示：
// 本地卷在名称下方显示「可用 / 共」与使用率细条（行高变高），
// 容量未知的卷（网络卷、光驱）保持单行且不占位。
func TestSidebarVolumeCapacity(t *testing.T) {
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
			ID: "vol-net", Path: root, LabelKey: i18n.LocalDisk, CustomLabel: "共享盘 (Z:)",
			Icon: icons.HardDrive, Group: core.GroupLocations,
		},
	}

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	want := "可用 128 GB / 共 512 GB"
	if !tt.HasText(want) {
		t.Fatalf("expected capacity line %q, texts=%v", want, tt.Texts())
	}
	capacityLines := 0
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "可用 ") {
			capacityLines++
		}
	}
	if capacityLines != 1 {
		t.Fatalf("only the volume with capacity should show it, got %d, texts=%v", capacityLines, tt.Texts())
	}

	// 有容量的卷采用两行布局，应当比单行卷更高；网络卷不能因为容量出现而变高。
	volRect, ok := tt.Find("本地磁盘 (C:)")
	if !ok {
		t.Fatalf("find local volume row, texts=%v", tt.Texts())
	}
	netRect, ok := tt.Find("共享盘 (Z:)")
	if !ok {
		t.Fatalf("find volume without capacity, texts=%v", tt.Texts())
	}
	if volRect.H <= netRect.H {
		t.Fatalf("capacity row height = %.1f, want taller than %.1f", volRect.H, netRect.H)
	}
}

// TestVolumeUsedPercent 校验使用率细条的百分比计算与边界钳制。
func TestVolumeUsedPercent(t *testing.T) {
	cases := []struct {
		entry core.SidebarEntry
		want  float32
	}{
		{core.SidebarEntry{}, 0},
		{core.SidebarEntry{TotalBytes: 100, FreeBytes: 100}, 0},
		{core.SidebarEntry{TotalBytes: 100, FreeBytes: 200}, 0},
		{core.SidebarEntry{TotalBytes: 100, FreeBytes: 50}, 50},
		{core.SidebarEntry{TotalBytes: 100, FreeBytes: 25}, 75},
		{core.SidebarEntry{TotalBytes: 100, FreeBytes: 0}, 100},
	}
	for _, tc := range cases {
		if got := volumeUsedPercent(tc.entry); got != tc.want {
			t.Fatalf("volumeUsedPercent(%+v) = %v, want %v", tc.entry, got, tc.want)
		}
	}
}
