package platform

import (
	"reflect"
	"testing"
)

const sampleMounts = `/dev/sda2 / ext4 rw,relatime 0 0
proc /proc proc rw,nosuid,nodev,noexec 0 0
sysfs /sys sysfs rw,nosuid,nodev,noexec 0 0
tmpfs /run tmpfs rw,nosuid,nodev 0 0
devtmpfs /dev devtmpfs rw,nosuid 0 0
/dev/sda1 /boot/efi vfat rw,relatime 0 0
/dev/sda3 /home ext4 rw,relatime 0 0
/dev/sdb1 /media/xiaoz/USB\040DISK vfat rw,nosuid 0 0
/dev/sdb1 /media/xiaoz/USB\040DISK vfat rw,nosuid 0 0
/dev/sdc1 /mnt/data btrfs rw,compress=zstd 0 0
overlay /var/lib/docker/overlay2/abc overlay rw,lowerdir=/var/lib 0 0
`

// TestParseMountTableFiltersAndOrder 校验伪文件系统过滤、八进制转义、bind mount 去重与排序。
func TestParseMountTableFiltersAndOrder(t *testing.T) {
	entries := parseMountTable([]byte(sampleMounts))
	got := make([]string, len(entries))
	for i, e := range entries {
		got[i] = e.Path
	}
	want := []string{"/", "/home", "/media/xiaoz/USB DISK", "/mnt/data"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mount paths = %#v, want %#v", got, want)
	}
	if entries[0].FSType != "ext4" {
		t.Fatalf("root fstype = %q, want ext4", entries[0].FSType)
	}
	if entries[2].Device != "/dev/sdb1" {
		t.Fatalf("usb device = %q, want /dev/sdb1", entries[2].Device)
	}
}

// TestParseMountTableSkipsSystemPoints 校验 /boot/efi、/var/lib 这类系统挂载不会进入侧边栏。
func TestParseMountTableSkipsSystemPoints(t *testing.T) {
	for _, e := range parseMountTable([]byte(sampleMounts)) {
		switch e.Path {
		case "/boot/efi", "/var/lib/docker/overlay2/abc":
			t.Fatalf("%s should not be listed as a volume", e.Path)
		}
	}
}

// TestParseMountTableEmpty 校验空输入不会 panic，且返回空列表由平台层回退根卷。
func TestParseMountTableEmpty(t *testing.T) {
	if got := parseMountTable(nil); len(got) != 0 {
		t.Fatalf("parseMountTable(nil) = %#v, want empty", got)
	}
	if got := parseMountTable([]byte("garbage\n")); len(got) != 0 {
		t.Fatalf("parseMountTable(garbage) = %#v, want empty", got)
	}
}

// TestVolumesFromMounts 校验根卷留空名称（由 UI 本地化为「根目录」），其余用挂载点目录名占位。
func TestVolumesFromMounts(t *testing.T) {
	vols := volumesFromMounts(parseMountTable([]byte(sampleMounts)))
	if len(vols) != 4 {
		t.Fatalf("got %d volumes, want 4", len(vols))
	}
	if vols[0].Path != "/" || vols[0].ID != "vol-root" || vols[0].Name != "" {
		t.Fatalf("root volume = %#v, want / vol-root with empty name", vols[0])
	}
	if vols[1].Name != "home" {
		t.Fatalf("home volume name = %q, want home", vols[1].Name)
	}
	if vols[2].Name != "USB DISK" {
		t.Fatalf("usb volume name = %q, want USB DISK", vols[2].Name)
	}
}

// TestEjectableMountPath 校验只有移动介质目录才提供弹出入口。
func TestEjectableMountPath(t *testing.T) {
	cases := map[string]bool{
		"/":                    false,
		"/home":                false,
		"/media/xiaoz/USB":     true,
		"/run/media/xiaoz/USB": true,
		"/mnt/data":            true,
		"/media":               false,
		"/mnt":                 false,
		"/var/lib/docker":      false,
		"/mediax/not-a-mount":  false,
	}
	for path, want := range cases {
		if got := ejectableMountPath(path); got != want {
			t.Fatalf("ejectableMountPath(%q) = %v, want %v", path, got, want)
		}
	}
}

// TestMountPathEscapes 校验八进制与 udev 的 \xNN 两种转义还原。
func TestMountPathEscapes(t *testing.T) {
	if got := unescapeMountPath(`/media/x/USB\040DISK`); got != "/media/x/USB DISK" {
		t.Fatalf("octal unescape = %q, want /media/x/USB DISK", got)
	}
	if got := unescapeMountPath(`/tmp/a\134b`); got != `/tmp/a\b` {
		t.Fatalf("backslash unescape = %q, want /tmp/a\\b", got)
	}
	if got := unescapeMountPath(`/media/a-b`); got != "/media/a-b" {
		t.Fatalf("plain path changed: %q", got)
	}
	if got := decodeUdevEscape(`USB\x20DISK`); got != "USB DISK" {
		t.Fatalf("udev unescape = %q, want USB DISK", got)
	}
	if got := decodeUdevEscape(`data-disk`); got != "data-disk" {
		t.Fatalf("plain label changed: %q", got)
	}
}
