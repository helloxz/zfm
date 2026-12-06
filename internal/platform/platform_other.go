//go:build !darwin && !windows

package platform

import (
	"os/exec"
	"strings"
)

// RootDir 返回其他类 Unix 系统根目录。
func RootDir() string {
	return "/"
}

// Volumes 返回基础根卷。
func Volumes() []Volume {
	return []Volume{{ID: "vol-root", Name: "/", Path: "/"}}
}

// IsHidden 判断是否以 "." 开头。
func IsHidden(name, _ string) bool {
	return strings.HasPrefix(name, ".")
}

// OpenDefault 调用 xdg-open 打开文件。
func OpenDefault(path string) error {
	return exec.Command("xdg-open", path).Start()
}
