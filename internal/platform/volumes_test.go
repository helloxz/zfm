package platform

import (
	"path/filepath"
	"testing"
)

// TestVolumeNameForPathFromInjectedVolumes 验证卷枚举会把展示名写入缓存：
// 卷根与带尾分隔符的写法都能命中，普通子目录不会被误判为卷根。
func TestVolumeNameForPathFromInjectedVolumes(t *testing.T) {
	root := RootDir()
	usb := filepath.Join(root, "Volumes", "USBStick")
	SetVolumesHandler(func() []Volume {
		return []Volume{
			{ID: "vol-root", Name: "TestDisk", Path: root},
			{ID: "vol-usb", Name: "USBStick", Path: usb},
		}
	})
	defer SetVolumesHandler(nil)

	Volumes()

	if got, ok := VolumeNameForPath(root); !ok || got != "TestDisk" {
		t.Fatalf("root volume name = %q, ok=%v; want TestDisk/true", got, ok)
	}
	if got, ok := VolumeNameForPath(usb + string(filepath.Separator)); !ok || got != "USBStick" {
		t.Fatalf("trailing separator should still hit cache, got %q, ok=%v", got, ok)
	}
	if _, ok := VolumeNameForPath(filepath.Join(root, "Users")); ok {
		t.Fatal("nested directory must not resolve as a volume root")
	}
}

// TestVolumeCapacityAtRoot 校验容量只对卷根生效：子目录、兄弟前缀与未知容量都不显示。
func TestVolumeCapacityAtRoot(t *testing.T) {
	root := RootDir()
	usb := filepath.Join(root, "Volumes", "USBStick")
	share := filepath.Join(root, "Volumes", "Share")
	SetVolumesHandler(func() []Volume {
		return []Volume{
			{ID: "vol-root", Name: "TestDisk", Path: root, TotalBytes: 512 << 30, FreeBytes: 128 << 30},
			{ID: "vol-usb", Name: "USBStick", Path: usb, TotalBytes: 32 << 30, FreeBytes: 30 << 30},
			{ID: "vol-net", Name: "Share", Path: share},
		}
	})
	defer SetVolumesHandler(nil)

	Volumes()

	if free, total, ok := VolumeCapacityAtRoot(root); !ok || free != 128<<30 || total != 512<<30 {
		t.Fatalf("root capacity = (%d, %d), ok=%v; want (128GB, 512GB)/true", free, total, ok)
	}
	if free, total, ok := VolumeCapacityAtRoot(usb); !ok || free != 30<<30 || total != 32<<30 {
		t.Fatalf("usb capacity = (%d, %d), ok=%v; want (30GB, 32GB)/true", free, total, ok)
	}
	// 带尾分隔符的卷根仍应命中。
	if free, total, ok := VolumeCapacityAtRoot(usb + string(filepath.Separator)); !ok || free != 30<<30 || total != 32<<30 {
		t.Fatalf("usb trailing separator capacity = (%d, %d), ok=%v; want the USB volume's", free, total, ok)
	}
	// 子目录不是卷根：不显示容量，避免被误认为目录的容量。
	if _, _, ok := VolumeCapacityAtRoot(filepath.Join(root, "Users")); ok {
		t.Fatal("nested directory must not report volume capacity")
	}
	if _, _, ok := VolumeCapacityAtRoot(filepath.Join(usb, "photos")); ok {
		t.Fatal("directory inside a volume must not report volume capacity")
	}
	if _, _, ok := VolumeCapacityAtRoot(usb + "2"); ok {
		t.Fatal("sibling prefix must not report volume capacity")
	}
	// 网络卷容量未知，即使路径正好是卷根也不显示。
	if _, _, ok := VolumeCapacityAtRoot(share); ok {
		t.Fatal("network volume without capacity must report unknown")
	}
}

// TestVolumeNameCacheReplacesStaleEntries 验证重新枚举会整体替换缓存，
// 已弹出的卷不再残留旧名称。
func TestVolumeNameCacheReplacesStaleEntries(t *testing.T) {
	root := RootDir()
	usb := filepath.Join(root, "Volumes", "USBStick")
	mounted := true
	SetVolumesHandler(func() []Volume {
		vols := []Volume{{ID: "vol-root", Name: "TestDisk", Path: root}}
		if mounted {
			vols = append(vols, Volume{ID: "vol-usb", Name: "USBStick", Path: usb})
		}
		return vols
	})
	defer SetVolumesHandler(nil)

	Volumes()
	if _, ok := VolumeNameForPath(usb); !ok {
		t.Fatal("expected mounted volume to be cached")
	}

	mounted = false
	Volumes()
	if _, ok := VolumeNameForPath(usb); ok {
		t.Fatal("expected ejected volume to disappear from cache")
	}
}
