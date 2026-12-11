//go:build darwin

package platform

import "testing"

// TestMountTypesHasRoot 校验 getfsstat(MNT_NOWAIT) 能读到根挂载点与文件系统类型。
func TestMountTypesHasRoot(t *testing.T) {
	types := mountTypes()
	if len(types) == 0 {
		t.Fatal("mountTypes returned no mounts")
	}
	if types["/"] == "" {
		t.Fatalf("missing file system type for /: %#v", types)
	}
}

// TestVolumeSpaceLocalRoot 校验真实系统盘能返回容量且可用不超过总量；
// 网络文件系统类型必须被跳过，不能向 statfs 发起可能阻塞的查询。
func TestVolumeSpaceLocalRoot(t *testing.T) {
	total, free, ok := volumeSpace("/", mountTypes()["/"])
	if !ok || total == 0 {
		t.Fatalf("volumeSpace(/, apfs) = %d, %d, %v; want a positive total", total, free, ok)
	}
	if free > total {
		t.Fatalf("free = %d exceeds total = %d", free, total)
	}

	for _, fsType := range []string{"smbfs", "nfs", "afpfs", "webdav", "autofs", ""} {
		if _, _, ok := volumeSpace("/", fsType); ok {
			t.Fatalf("fs type %q must be skipped for capacity", fsType)
		}
	}
}

// TestVolumesCarryCapacityForRoot 校验卷枚举会为主系统盘填入容量，且只在本地卷上出现。
func TestVolumesCarryCapacityForRoot(t *testing.T) {
	vols := listVolumesPlatform()
	if len(vols) == 0 {
		t.Fatal("listVolumesPlatform returned no volumes")
	}
	if vols[0].Path != "/" {
		t.Fatalf("first volume path = %q, want /", vols[0].Path)
	}
	if vols[0].TotalBytes == 0 {
		t.Fatal("root volume has no capacity")
	}
	for _, v := range vols {
		if v.FreeBytes > v.TotalBytes {
			t.Fatalf("volume %q reports free=%d > total=%d", v.Path, v.FreeBytes, v.TotalBytes)
		}
	}
}
