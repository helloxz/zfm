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
