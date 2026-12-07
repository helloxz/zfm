//go:build !darwin && !windows

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// IsAppBundle 在非 macOS 平台下恒为 false。
func IsAppBundle(_ string, _ bool) bool {
	return false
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
