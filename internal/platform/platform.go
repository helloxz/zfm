package platform

import (
	"os"
	"path/filepath"
	"strings"
)

// Volume 描述系统中的一个磁盘卷或盘符（macOS 卷 / Windows 盘符）。
type Volume struct {
	ID   string
	Name string
	Path string
}

// HomeDir 返回当前用户主目录；获取失败时回退至系统根目录。
func HomeDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return RootDir()
	}
	return filepath.Clean(home)
}

// ExpandPath 规范化用户输入路径，支持 "~" 与 "~/..." 展开为主目录。
func ExpandPath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if s == "~" {
		return HomeDir()
	}
	if strings.HasPrefix(s, "~/") || strings.HasPrefix(s, `~\`) {
		return filepath.Clean(filepath.Join(HomeDir(), s[2:]))
	}
	return filepath.Clean(s)
}
