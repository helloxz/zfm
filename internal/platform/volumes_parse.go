package platform

import (
	"path/filepath"
	"sort"
	"strings"
)

// 本文件只做「挂载表文本 → 卷条目」的纯解析，不含任何系统调用，
// 因此没有 build tag：macOS / Windows 的 CI 也能跑这里的 Linux 枚举单测，
// 不必等 Linux 机器就能验证解析逻辑。

// mountEntry 是 /proc/self/mounts 中的一行：
// device mountpoint fstype options dump pass。
type mountEntry struct {
	Device string
	Path   string
	FSType string
}

// pseudoFSTypes 是不应向用户展示的伪文件系统与内核文件系统。
var pseudoFSTypes = map[string]struct{}{
	"proc":            {},
	"sysfs":           {},
	"devpts":          {},
	"tmpfs":           {},
	"devtmpfs":        {},
	"cgroup":          {},
	"cgroup2":         {},
	"mqueue":          {},
	"hugetlbfs":       {},
	"securityfs":      {},
	"debugfs":         {},
	"tracefs":         {},
	"bpf":             {},
	"autofs":          {},
	"configfs":        {},
	"ramfs":           {},
	"squashfs":        {},
	"nsfs":            {},
	"efivarfs":        {},
	"fusectl":         {},
	"fuse.gvfsd-fuse": {},
	"fuse.portal":     {},
	"overlay":         {},
	"binfmt_misc":     {},
	"pstore":          {},
	"rpc_pipefs":      {},
	"selinuxfs":       {},
	"systemd-1":       {},
}

// systemMountPoints 是一级挂载点中只属于系统的目录，默认不进侧边栏；
// 普通数据盘与家目录所在分区仍会展示。
var systemMountPoints = map[string]struct{}{
	"/boot":     {},
	"/boot/efi": {},
	"/var":      {},
	"/usr":      {},
	"/opt":      {},
	"/srv":      {},
	"/tmp":      {},
	"/run":      {},
	"/dev":      {},
	"/proc":     {},
	"/sys":      {},
	"/snap":     {},
}

// userFacingMount 判断挂载点是否值得展示在「位置与设备」：
// 根卷、家目录与移动介质目录（/media、/run/media、/mnt）及其子目录，以及一级数据挂载点。
func userFacingMount(path string) bool {
	if path == "/" {
		return true
	}
	for _, root := range []string{"/media", "/run/media", "/mnt", "/home"} {
		if strings.HasPrefix(path, root+"/") {
			return true
		}
	}
	// 只保留一级挂载点（如 /data），更深层的系统挂载（/var/lib/… 等）一律不展示。
	if strings.Count(path, "/") != 1 {
		return false
	}
	if _, skip := systemMountPoints[path]; skip {
		return false
	}
	return true
}

// parseMountTable 解析挂载表文本，过滤伪文件系统与非用户可见目录，按挂载点去重，
// 并保证根卷在首位、其余按路径字典序稳定排序。
func parseMountTable(data []byte) []mountEntry {
	seen := make(map[string]struct{}, 16)
	out := make([]mountEntry, 0, 16)
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		device := unescapeMountPath(fields[0])
		mountPath := unescapeMountPath(fields[1])
		fsType := fields[2]
		if !strings.HasPrefix(mountPath, "/") {
			continue
		}
		if _, skip := pseudoFSTypes[fsType]; skip {
			continue
		}
		clean := filepath.Clean(mountPath)
		if !userFacingMount(clean) {
			continue
		}
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, mountEntry{Device: device, Path: clean, FSType: fsType})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path == "/" {
			return true
		}
		if out[j].Path == "/" {
			return false
		}
		return out[i].Path < out[j].Path
	})
	return out
}

// volumesFromMounts 把挂载条目转换为卷列表：
// 根卷的 Name 留空，由 UI 层回退到本地化的「根目录 / Root」；其余卷先用挂载点目录名占位，
// 平台层随后用 /dev/disk/by-label 的卷标覆盖。
func volumesFromMounts(entries []mountEntry) []Volume {
	out := make([]Volume, 0, len(entries))
	for _, e := range entries {
		if e.Path == "/" {
			out = append(out, Volume{ID: "vol-root", Path: "/"})
			continue
		}
		out = append(out, Volume{
			ID:   "vol-" + e.Path,
			Name: filepath.Base(e.Path),
			Path: e.Path,
		})
	}
	return out
}

// ejectableMountPath 判断挂载点是否属于用户可移除介质目录（/media、/run/media、/mnt）。
// 是否真正显示「弹出」按钮还要叠加「系统里存在 udisksctl/gio」的判断。
func ejectableMountPath(path string) bool {
	clean := filepath.Clean(path)
	for _, root := range []string{"/media", "/run/media", "/mnt"} {
		if strings.HasPrefix(clean, root+"/") {
			return true
		}
	}
	return false
}

// unescapeMountPath 还原挂载表里的八进制转义（空格 \040、制表符 \011、换行 \012、反斜杠 \134）。
func unescapeMountPath(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && isOctalDigit(s[i+1]) && isOctalDigit(s[i+2]) && isOctalDigit(s[i+3]) {
			b.WriteByte((s[i+1]-'0')<<6 | (s[i+2]-'0')<<3 | (s[i+3] - '0'))
			i += 3
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isOctalDigit(c byte) bool { return c >= '0' && c <= '7' }

// decodeUdevEscape 还原 udev 文件名里的 \xNN 转义（/dev/disk/by-label 用它将空格等字符编码）。
func decodeUdevEscape(s string) string {
	if !strings.Contains(s, `\x`) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && (s[i+1] == 'x' || s[i+1] == 'X') &&
			isHexDigit(s[i+2]) && isHexDigit(s[i+3]) {
			b.WriteByte(hexVal(s[i+2])<<4 | hexVal(s[i+3]))
			i += 3
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func hexVal(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	default:
		return c - 'A' + 10
	}
}
