package platform

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	trashMu    sync.RWMutex
	trashFn    func(path string) error
	ejectMu    sync.RWMutex
	ejectFn    func(path string) error
	volumesMu  sync.RWMutex
	volumesFn  func() []Volume
	fileIconMu sync.RWMutex
	fileIconFn func(path string, size int) ([]byte, error)
)

// ErrFileIconUnsupported 表示当前运行环境未注入宿主文件图标处理器。
var ErrFileIconUnsupported = errors.New("file icon handler unavailable")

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

// SetEjectHandler 允许测试注入自定义卷弹出实现，避免触碰真实挂载卷。
func SetEjectHandler(fn func(path string) error) {
	ejectMu.Lock()
	ejectFn = fn
	ejectMu.Unlock()
}

// EjectVolume 卸载并弹出可移动磁盘或磁盘镜像卷（需在后台 goroutine 调用）。
func EjectVolume(path string) error {
	ejectMu.RLock()
	fn := ejectFn
	ejectMu.RUnlock()
	if fn != nil {
		return fn(path)
	}
	return ejectVolumePlatform(path)
}

// SetVolumesHandler 允许测试注入自定义卷枚举实现，便于隔离真实文件系统。
func SetVolumesHandler(fn func() []Volume) {
	volumesMu.Lock()
	volumesFn = fn
	volumesMu.Unlock()
}

// Volumes 枚举系统中的磁盘卷或盘符（优先使用测试注入实现，否则调用平台原生枚举）。
func Volumes() []Volume {
	volumesMu.RLock()
	fn := volumesFn
	volumesMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return listVolumesPlatform()
}

// SetFileIconHandler 允许入口层注入宿主框架原生文件图标实现（如 mygo.Shell.FileIcon）。
func SetFileIconHandler(fn func(path string, size int) ([]byte, error)) {
	fileIconMu.Lock()
	fileIconFn = fn
	fileIconMu.Unlock()
}

// HasFileIconHandler 返回是否已注册原生文件图标处理器，便于渲染层快速跳过无效异步请求。
func HasFileIconHandler() bool {
	fileIconMu.RLock()
	ok := fileIconFn != nil
	fileIconMu.RUnlock()
	return ok
}

// FileIcon 获取指定路径（如 macOS .app 应用包）的原生 PNG 图标字节流，应在后台 worker 中调用。
func FileIcon(path string, size int) ([]byte, error) {
	fileIconMu.RLock()
	fn := fileIconFn
	fileIconMu.RUnlock()
	if fn == nil {
		return nil, ErrFileIconUnsupported
	}
	return fn(path, size)
}

// Volume 描述系统中的一个磁盘卷或盘符（macOS 卷 / Windows 盘符）。
type Volume struct {
	ID        string
	Name      string
	Path      string
	Ejectable bool // 是否支持弹出（如 macOS 挂载的 DMG 镜像、U 盘或外置磁盘）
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
