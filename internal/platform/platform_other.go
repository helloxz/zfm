//go:build !darwin && !windows

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// RootDir 返回其他类 Unix 系统根目录。
func RootDir() string {
	return "/"
}

// listVolumesPlatform 返回基础根卷。
func listVolumesPlatform() []Volume {
	return []Volume{{ID: "vol-root", Name: "/", Path: "/"}}
}

func ejectVolumePlatform(path string) error {
	return fmt.Errorf("eject volume is not supported on this platform: %s", path)
}

// IsHidden 判断是否以 "." 开头。
func IsHidden(name, _ string) bool {
	return strings.HasPrefix(name, ".")
}

// IsHiddenWithInfo 复用 FileInfo 判定隐藏状态；类 Unix 仅按 "." 前缀判定。
func IsHiddenWithInfo(name, _ string, _ os.FileInfo) bool {
	return strings.HasPrefix(name, ".")
}

// IsAppBundle 在非 macOS 平台下恒为 false。
func IsAppBundle(_ string, _ bool) bool {
	return false
}

// usesNativeExecutableIconPlatform 在其他平台下不启用 exe/msi 原生图标。
func usesNativeExecutableIconPlatform(_ string) bool {
	return false
}

// wrapFileIcon 在非 Windows 平台无需 COM 初始化，直接透传宿主图标实现。
func wrapFileIcon(fn func(path string, size int) ([]byte, error)) func(path string, size int) ([]byte, error) {
	return fn
}

// wrapTypeIcon 在非 Windows 平台同样无需线程包装，直接透传宿主类型图标实现。
func wrapTypeIcon(fn func(ext string, size int) ([]byte, error)) func(ext string, size int) ([]byte, error) {
	return fn
}

// OpenDefault 调用 xdg-open 打开文件。
func OpenDefault(path string) error {
	return exec.Command("xdg-open", path).Start()
}

// trashDirPlatform 返回 XDG 废纸篓文件目录。
func trashDirPlatform() string {
	return filepath.Join(HomeDir(), ".local", "share", "Trash", "files")
}

// SupportsFullDiskAccessSettings 非 macOS 平台返回 false。
func SupportsFullDiskAccessSettings() bool {
	return false
}

func openFullDiskAccessPlatform() error {
	return nil
}

func openTrashExternalPlatform() error {
	return OpenDefault(TrashDir())
}

func moveToTrashFallback(path string) error {
	trashDir := TrashDir()
	if err := os.MkdirAll(trashDir, 0o700); err != nil {
		return err
	}
	return os.Rename(path, filepath.Join(trashDir, filepath.Base(path)))
}

// VolumeKey 返回 path 所在文件系统的设备标识（st_dev），用于判断拖拽是否同卷。
func VolumeKey(path string) string {
	if path == "" || IsVirtualTrash(path) {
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
