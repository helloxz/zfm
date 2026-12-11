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

// TestVolumeSpaceRoot 校验根文件系统能读到容量，且可用不超过总量。
func TestVolumeSpaceRoot(t *testing.T) {
	total, free, ok := volumeSpace("/")
	if !ok || total == 0 {
		t.Fatalf("volumeSpace(/) = %d, %d, %v; want a positive total", total, free, ok)
	}
	if free > total {
		t.Fatalf("free = %d exceeds total = %d", free, total)
	}
}

// TestListVolumesCapacityOnlyOnLocalFS 校验只有本地文件系统类型的卷才带容量。
func TestListVolumesCapacityOnlyOnLocalFS(t *testing.T) {
	entries, err := readMountEntries()
	if err != nil {
		t.Skipf("read /proc/self/mounts: %v", err)
	}
	localPaths := make(map[string]bool, len(entries))
	fsTypeOf := make(map[string]string, len(entries))
	for _, e := range entries {
		fsTypeOf[e.Path] = e.FSType
		if _, ok := localLinuxFSTypes[e.FSType]; ok {
			localPaths[e.Path] = true
		}
	}
	for _, v := range listVolumesPlatform() {
		if v.TotalBytes == 0 {
			continue
		}
		if !localPaths[v.Path] {
			t.Fatalf("volume %q (type %q) must not report capacity", v.Path, fsTypeOf[v.Path])
		}
		if v.FreeBytes > v.TotalBytes {
			t.Fatalf("volume %q reports free=%d > total=%d", v.Path, v.FreeBytes, v.TotalBytes)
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
