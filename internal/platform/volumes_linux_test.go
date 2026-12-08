//go:build linux

package platform

import (
	"os"
	"testing"
)

// TestListVolumesPlatformHasRoot 校验 Linux 枚举至少包含根卷，且顺序稳定。
func TestListVolumesPlatformHasRoot(t *testing.T) {
	vols := listVolumesPlatform()
	if len(vols) == 0 {
		t.Fatal("listVolumesPlatform returned no volumes")
	}
	if vols[0].Path != "/" || vols[0].ID != "vol-root" {
		t.Fatalf("first volume = %#v, want root", vols[0])
	}
	for _, v := range vols {
		if !isAbsPath(v.Path) {
			t.Fatalf("volume path %q is not absolute", v.Path)
		}
	}
}

// TestEjectWithoutDevice 校验对不存在的挂载点弹出时返回错误而不是 panic。
func TestEjectWithoutDevice(t *testing.T) {
	if err := ejectVolumePlatform("/nonexistent-zfm-mount"); err == nil {
		t.Fatal("ejectVolumePlatform on missing mount should fail")
	}
}

// TestDiskLabelByDeviceNoPanic 校验没有 /dev/disk/by-label 时安全返回空映射。
func TestDiskLabelByDeviceNoPanic(t *testing.T) {
	labels := diskLabelByDevice()
	if labels != nil {
		for device, label := range labels {
			if device == "" || label == "" {
				t.Fatalf("invalid label entry %q -> %q", device, label)
			}
		}
	}
}

// TestReadMountEntries 校验能从 /proc/self/mounts 读到根卷。
func TestReadMountEntries(t *testing.T) {
	entries, err := readMountEntries()
	if err != nil {
		t.Skipf("/proc/self/mounts unavailable: %v", err)
	}
	found := false
	for _, e := range entries {
		if e.Path == "/" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("root mount not found in %d entries", len(entries))
	}
}

func isAbsPath(p string) bool {
	return len(p) > 0 && p[0] == os.PathSeparator
}
