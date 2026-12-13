//go:build darwin

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// RootDir 返回 macOS 根目录。
func RootDir() string {
	return "/"
}

// listVolumesPlatform 枚举 macOS 系统卷与外置/镜像卷：
// 优先从 /Volumes 识别指向 "/" 的系统盘名称（通常为 Macintosh HD），再列出其他已挂载卷（标记为可弹出）。
// 本地文件系统会附带总容量与可用空间；网络卷与未知类型不查询，避免 statfs 阻塞。
func listVolumesPlatform() []Volume {
	rootName := "Macintosh HD"
	var extras []Volume

	entries, err := os.ReadDir("/Volumes")
	if err == nil {
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			full := filepath.Join("/Volumes", name)
			// 如果软链接指向根目录 "/"，仅采用其卷名作为主磁盘标题，不重复添加
			if target, lerr := os.Readlink(full); lerr == nil && filepath.Clean(target) == "/" {
				rootName = name
				continue
			}
			if info, serr := os.Stat(full); serr == nil && info.IsDir() {
				extras = append(extras, Volume{
					ID:        "vol-" + name,
					Name:      name,
					Path:      full,
					Ejectable: true,
				})
			}
		}
	}

	out := make([]Volume, 0, 1+len(extras))
	out = append(out, Volume{
		ID:        "vol-root",
		Name:      rootName,
		Path:      "/",
		Ejectable: false,
	})
	out = append(out, extras...)

	// 挂载类型只用一次 getfsstat(MNT_NOWAIT) 读取内核缓存，再对本地卷逐卷 statfs 取新数字。
	types := mountTypes()
	for i := range out {
		if total, free, ok := volumeSpace(out[i].Path, types[out[i].Path]); ok {
			out[i].TotalBytes = total
			out[i].FreeBytes = free
		}
	}
	return out
}

// mntNoWait 对应 sys/mount.h 的 MNT_NOWAIT：只返回内核缓存的挂载信息，
// 不会等待暂时无响应的文件系统（例如已断线的网络共享）。
// Go 的 syscall 包未导出该常量，这里按 Darwin 头文件取值。
const mntNoWait = 2

// localVolumeFSTypes 是允许同步查询容量的本地文件系统白名单。
// 网络卷（smbfs / nfs / afpfs / webdav / autofs）与未知类型一律跳过，
// 因为失联共享上的 statfs 可能长时间阻塞。DMG 与外置盘通常是 apfs / hfs / exfat，
// 仍会正常显示容量。
var localVolumeFSTypes = map[string]struct{}{
	"apfs":   {},
	"hfs":    {},
	"msdos":  {},
	"exfat":  {},
	"ntfs":   {},
	"cd9660": {},
	"udf":    {},
}

// mountTypes 用一次 getfsstat(MNT_NOWAIT) 取回「挂载点 → 文件系统类型」映射。
// 这里绝不使用 MNT_WAIT：它会逐个文件系统取新数据，失联的网络卷能把启动枚举卡住。
func mountTypes() map[string]string {
	n, err := syscall.Getfsstat(nil, mntNoWait)
	if err != nil || n <= 0 {
		return nil
	}
	buf := make([]syscall.Statfs_t, n)
	n, err = syscall.Getfsstat(buf, mntNoWait)
	if err != nil || n <= 0 {
		return nil
	}
	out := make(map[string]string, n)
	for i := 0; i < n; i++ {
		mountPoint := darwinCString(buf[i].Mntonname[:])
		if mountPoint == "" {
			continue
		}
		out[filepath.Clean(mountPoint)] = darwinCString(buf[i].Fstypename[:])
	}
	return out
}

// volumeSpace 读取本地卷的总容量与可用空间（statfs，无 CGO）。
// fsType 不在本地白名单内、查询失败或容量为 0 时返回 ok=false。
// FreeBytes 取 Bavail，与 Finder 的「可用」同语义（不含 root 保留块）。
func volumeSpace(path, fsType string) (total, free uint64, ok bool) {
	if _, local := localVolumeFSTypes[fsType]; !local {
		return 0, 0, false
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil || st.Blocks == 0 {
		return 0, 0, false
	}
	bsize := uint64(st.Bsize)
	return bsize * st.Blocks, bsize * st.Bavail, true
}

// darwinCString 把 Darwin 的定长 int8 数组按 NUL 截断转为 Go 字符串。
func darwinCString(buf []int8) string {
	n := 0
	for n < len(buf) && buf[n] != 0 {
		n++
	}
	if n == 0 {
		return ""
	}
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[i] = byte(buf[i])
	}
	return string(out)
}

// ejectVolumePlatform 在 macOS 上通过 diskutil 卸载并弹出磁盘卷（DMG 会同步 detach 镜像设备）。
// 若遇到网络卷不支持 eject，自动回退为 diskutil unmount。
func ejectVolumePlatform(path string) error {
	out, err := exec.Command("diskutil", "eject", path).CombinedOutput()
	if err == nil {
		return nil
	}
	if out2, err2 := exec.Command("diskutil", "unmount", path).CombinedOutput(); err2 == nil {
		return nil
	} else if msg := cleanCmdOutput(out2); msg != "" {
		if msg1 := cleanCmdOutput(out); msg1 != "" {
			return fmt.Errorf("%s", msg1)
		}
		return fmt.Errorf("%s", msg)
	}
	if msg := cleanCmdOutput(out); msg != "" {
		return fmt.Errorf("%s", msg)
	}
	return err
}

func cleanCmdOutput(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return ""
	}
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		return strings.TrimSpace(s[:idx])
	}
	return s
}

// ufHidden 是 macOS 的 UF_HIDDEN 文件标志位；系统内置目录（/usr、/etc、~/Library 等）
// 普遍带此标志，访达据此默认隐藏，而 syscall 包未导出该常量。
const ufHidden = 0x8000

// IsHidden 判断文件在 macOS 下是否属于隐藏项（以 "." 开头）。
func IsHidden(name, _ string) bool {
	return strings.HasPrefix(name, ".")
}

// IsHiddenWithInfo 复用已获取的 FileInfo 判定隐藏状态：
// 除 "." 前缀外，同时识别 Finder 使用的 UF_HIDDEN 标志（如 /usr、/etc、~/Library），
// 从而与访达的默认可见性保持一致；复用扫描阶段已读到的信息，零额外 syscall。
func IsHiddenWithInfo(name, _ string, info os.FileInfo) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	if info == nil {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return false
	}
	return st.Flags&ufHidden != 0
}

// IsAppBundle 判断目录项是否为 macOS .app 应用程序包。
func IsAppBundle(name string, isDir bool) bool {
	return isDir && len(name) > 4 && strings.EqualFold(name[len(name)-4:], ".app")
}

// usesNativeExecutableIconPlatform 在 macOS 下保持 .app 原生图标；
// .exe/.msi 继续使用应用内语义图标，不做无意义的 Shell 查询。
func usesNativeExecutableIconPlatform(_ string) bool {
	return false
}

// wrapFileIcon 在 macOS 下无需 COM 初始化，直接透传宿主图标实现。
func wrapFileIcon(fn func(path string, size int) ([]byte, error)) func(path string, size int) ([]byte, error) {
	return fn
}

// wrapTypeIcon 在 macOS 下同样无需线程包装，直接透传宿主类型图标实现。
func wrapTypeIcon(fn func(ext string, size int) ([]byte, error)) func(ext string, size int) ([]byte, error) {
	return fn
}

// openDefaultPlatform 调用 macOS 默认关联程序异步打开文件或目录。
func openDefaultPlatform(path string) error {
	return exec.Command("open", path).Start()
}

// trashDirPlatform 返回 macOS 当前用户废纸篓路径（~/.Trash）。
func trashDirPlatform() string {
	return filepath.Join(HomeDir(), ".Trash")
}

// SupportsFullDiskAccessSettings 表示当前平台是否提供「完全磁盘访问权限」系统设置入口。
func SupportsFullDiskAccessSettings() bool {
	return true
}

// openFullDiskAccessPlatform 打开 macOS「系统设置 → 隐私与安全性 → 完全磁盘访问权限」面板。
func openFullDiskAccessPlatform() error {
	return exec.Command("open", "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles").Start()
}

// openTrashExternalPlatform 调用 macOS 访达打开当前用户的废纸篓窗口（无需完全磁盘访问权限）。
// 显式点名 Finder：接管访达打开后，`open ~/.Trash` 会被路由回本应用。
func openTrashExternalPlatform() error {
	return exec.Command("open", "-a", "Finder", TrashDir()).Start()
}

// moveToTrashFallback 将文件移入 ~/.Trash（重名自动追加时间戳后缀），用于未注入宿主回调时的兜底与单测。
func moveToTrashFallback(path string) error {
	trashDir := TrashDir()
	if err := os.MkdirAll(trashDir, 0o700); err != nil {
		return err
	}
	base := filepath.Base(path)
	dst := filepath.Join(trashDir, base)
	if _, err := os.Lstat(dst); err == nil {
		ext := filepath.Ext(base)
		stem := strings.TrimSuffix(base, ext)
		dst = filepath.Join(trashDir, fmt.Sprintf("%s_%d%s", stem, time.Now().UnixNano(), ext))
	}
	return os.Rename(path, dst)
}

// VolumeKey 返回 path 所在挂载卷的稳定标识（macOS 使用内核设备号 st_dev），用于零猜测判断拖拽是否同卷。
func VolumeKey(path string) string {
	if path == "" || IsVirtualPath(path) {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return strconv.FormatInt(int64(st.Dev), 10)
	}
	return ""
}
