package platform

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	trashMu sync.RWMutex
	trashFn func(path string) error
)

// SetTrashHandler 允许入口层注入宿主框架的原生回收站实现（例如 mygo.Shell.TrashItem，
// 可在 macOS 上保留 Finder“放回原处”元数据）；未注入时使用平台默认纯 Go 实现，便于单测隔离。
func SetTrashHandler(fn func(path string) error) {
	trashMu.Lock()
	trashFn = fn
	trashMu.Unlock()
}

// MoveToTrash 将单个文件或目录移入系统回收站。
func MoveToTrash(path string) error {
	trashMu.RLock()
	fn := trashFn
	trashMu.RUnlock()
	if fn != nil {
		return fn(path)
	}
	return moveToTrashFallback(path)
}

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
