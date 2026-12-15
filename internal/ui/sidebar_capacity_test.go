package zfmui

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// TestSidebarEntryCapacity 校验容量资格判定、可用空间钳制与已用比例计算。
func TestSidebarEntryCapacity(t *testing.T) {
	const gb = uint64(1) << 30
	cases := []struct {
		name      string
		entry     core.SidebarEntry
		wantOK    bool
		wantFree  uint64
		wantTotal uint64
		wantUsed  float64
	}{
		{
			name:  "非位置与设备分组不展示容量",
			entry: core.SidebarEntry{Group: core.GroupQuickAccess, TotalBytes: 100 * gb, FreeBytes: 50 * gb},
		},
		{
			name:  "容量未知不展示",
			entry: core.SidebarEntry{Group: core.GroupLocations, TotalBytes: 0, FreeBytes: 0},
		},
		{
			name:      "常规卷按已用比例展示",
			entry:     core.SidebarEntry{Group: core.GroupLocations, TotalBytes: 512 * gb, FreeBytes: 128 * gb},
			wantOK:    true,
			wantFree:  128 * gb,
			wantTotal: 512 * gb,
			wantUsed:  0.75,
		},
		{
			name:      "已满卷进度条为 100%",
			entry:     core.SidebarEntry{Group: core.GroupLocations, TotalBytes: 100 * gb, FreeBytes: 0},
			wantOK:    true,
			wantFree:  0,
			wantTotal: 100 * gb,
			wantUsed:  1,
		},
		{
			name:      "空卷进度条为 0%",
			entry:     core.SidebarEntry{Group: core.GroupLocations, TotalBytes: 100 * gb, FreeBytes: 100 * gb},
			wantOK:    true,
			wantFree:  100 * gb,
			wantTotal: 100 * gb,
			wantUsed:  0,
		},
		{
			name:      "可用空间超过总量时钳制",
			entry:     core.SidebarEntry{Group: core.GroupLocations, TotalBytes: 100 * gb, FreeBytes: 150 * gb},
			wantOK:    true,
			wantFree:  100 * gb,
			wantTotal: 100 * gb,
			wantUsed:  0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			used, free, total, ok := sidebarEntryCapacity(tc.entry)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if !tc.wantOK {
				return
			}
			if free != tc.wantFree || total != tc.wantTotal {
				t.Fatalf("free/total = %d/%d, want %d/%d", free, total, tc.wantFree, tc.wantTotal)
			}
			if math.Abs(used-tc.wantUsed) > 1e-9 {
				t.Fatalf("used ratio = %v, want %v", used, tc.wantUsed)
			}
		})
	}
}

// TestSidebarVolumeCapacityRows 覆盖侧边栏里的容量展示与交互：
// 已知容量的卷在卷名下方展示进度条与容量文字（缩进与卷名左对齐），容量未知的卷保持单行；
// 整个容量块都可点击进入卷，可弹出卷的 ⏏ 按钮仍只负责弹出且不与导航混淆。
func TestSidebarVolumeCapacityRows(t *testing.T) {
	root := t.TempDir()
	dmgDir := filepath.Join(t.TempDir(), "Installer")
	netDir := filepath.Join(t.TempDir(), "NetworkShare")
	for _, dir := range []string{dmgDir, netDir} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	mounted := true
	platform.SetVolumesHandler(func() []platform.Volume {
		vols := []platform.Volume{
			{
				ID: "vol-root", Name: "LocalDisk", Path: root,
				TotalBytes: 512 << 30, FreeBytes: 128 << 30,
			},
			{
				ID: "vol-net", Name: "NetworkShare", Path: netDir,
				// 网络卷容量未知：必须保持单行，不出现容量文字。
			},
		}
		if mounted {
			vols = append(vols, platform.Volume{
				ID: "vol-dmg", Name: "Installer", Path: dmgDir, Ejectable: true,
				TotalBytes: 32 << 30, FreeBytes: 24 << 30,
			})
		}
		return vols
	})
	defer platform.SetVolumesHandler(nil)

	var ejectedPath string
	platform.SetEjectHandler(func(p string) error {
		ejectedPath = p
		mounted = false
		return nil
	})
	defer platform.SetEjectHandler(nil)

	state := core.NewAppStateWithPath(root)
	state.HomeDir = root
	state.WaitAllAsync()
	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()
	saveSnapshot(t, tt, "sidebar_volume_capacity.png")

	lang := state.Lang
	rootCap := fmt.Sprintf(i18n.T(lang, i18n.SpaceLine),
		fsops.FormatCapacity(128<<30), fsops.FormatCapacity(512<<30))
	dmgCap := fmt.Sprintf(i18n.T(lang, i18n.SpaceLine),
		fsops.FormatCapacity(24<<30), fsops.FormatCapacity(32<<30))

	findSidebarText := func(text string) ui.Rect {
		t.Helper()
		rect, ok := tt.Find(text)
		if !ok {
			t.Fatalf("expected sidebar text %q, texts=%v", text, tt.Texts())
		}
		if rect.X >= core.DefaultSidebarWidth {
			t.Fatalf("expected %q inside sidebar, got rect=%+v", text, rect)
		}
		return rect
	}

	rootLabel := findSidebarText("LocalDisk")
	rootCapRect := findSidebarText(rootCap)
	dmgLabel := findSidebarText("Installer")
	dmgCapRect := findSidebarText(dmgCap)
	findSidebarText("NetworkShare")

	// 容量区紧跟在所属卷名下方；两种卷行的容量区缩进保持一致，且不超出侧边栏宽度。
	// 注：tt.Find(卷名) 命中的是整行按钮的无障碍框，因此用其左边缘确认容量区已缩进到标题文字列。
	if rootCapRect.Y <= rootLabel.Y {
		t.Fatalf("root capacity should sit below volume label, label=%+v capacity=%+v", rootLabel, rootCapRect)
	}
	if dmgCapRect.Y <= dmgLabel.Y {
		t.Fatalf("dmg capacity should sit below volume label, label=%+v capacity=%+v", dmgLabel, dmgCapRect)
	}
	if rootCapRect.X-rootLabel.X < sidebarCapacityIndent {
		t.Fatalf("root capacity should align under volume name, label=%+v capacity=%+v", rootLabel, rootCapRect)
	}
	if dmgCapRect.X-dmgLabel.X < sidebarCapacityIndent {
		t.Fatalf("dmg capacity should align under volume name, label=%+v capacity=%+v", dmgLabel, dmgCapRect)
	}
	if math.Abs(float64(rootCapRect.X-dmgCapRect.X)) > 1 {
		t.Fatalf("capacity x should align across normal and ejectable rows, root=%v dmg=%v", rootCapRect.X, dmgCapRect.X)
	}
	if rootCapRect.X+rootCapRect.W > core.DefaultSidebarWidth || dmgCapRect.X+dmgCapRect.W > core.DefaultSidebarWidth {
		t.Fatalf("capacity overflows sidebar: root=%+v dmg=%+v", rootCapRect, dmgCapRect)
	}

	// 点击容量文字（容量块内部）仍应进入对应卷。
	if err := tt.Click(dmgCap); err != nil {
		t.Fatalf("click dmg capacity: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if got := state.ActivePane().Path; got != dmgDir {
		t.Fatalf("clicking capacity text should navigate to volume, got %q want %q", got, dmgDir)
	}
	if err := tt.Click(rootCap); err != nil {
		t.Fatalf("click root capacity: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if got := state.ActivePane().Path; got != root {
		t.Fatalf("clicking root capacity should navigate back, got %q want %q", got, root)
	}

	// 可弹出卷的容量行变高后，⏏ 仍独立弹出且不误触发进入该卷。
	ejectLabel := i18n.T(lang, i18n.EjectVolume) + " Installer"
	if err := tt.Click(ejectLabel); err != nil {
		t.Fatalf("click eject button: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if ejectedPath != dmgDir {
		t.Fatalf("ejected path = %q, want %q", ejectedPath, dmgDir)
	}
	if got := state.ActivePane().Path; got != root {
		t.Fatalf("clicking eject must not navigate into volume, got %q", got)
	}
	// 卸载后卷与容量行一并消失。
	if _, ok := tt.Find("Installer"); ok {
		t.Fatalf("ejected volume should disappear from sidebar")
	}
	if _, ok := tt.Find(dmgCap); ok {
		t.Fatalf("ejected volume capacity should disappear from sidebar")
	}
}
