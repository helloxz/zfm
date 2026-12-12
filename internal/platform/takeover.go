package platform

import (
	"errors"
	"sync"
)

// ErrSystemFileViewerUnsupported 表示当前平台或运行方式不支持接管系统文件查看器：
// 未运行在 .app 包内（如 go run）、非 macOS，或系统缺少 LaunchServices。
var ErrSystemFileViewerUnsupported = errors.New("system file viewer takeover unsupported")

// ErrSystemFileViewerNotInstalled 表示应用当前运行在临时只读路径（如 macOS Gatekeeper 的
// App Translocation 隔离目录或挂载的 DMG 磁盘镜像内），无法可靠注册为系统默认文件查看器。
var ErrSystemFileViewerNotInstalled = errors.New("app must be moved to Applications before taking over Finder")

// ErrSystemFileViewerCancelled 表示用户在系统弹出的默认应用授权确认框中取消了本次更改。
var ErrSystemFileViewerCancelled = errors.New("system file viewer change cancelled by user")

// 系统文件查看器（macOS 上即访达）接管能力的平台注入点：
// 默认走 build tag 隔离的原生实现，单测可注入假实现，避免改写真实系统设置。
var (
	fileViewerMu          sync.RWMutex
	fileViewerSupportedFn func() bool
	fileViewerSetFn       func(enable bool) error
	fileViewerReadFn      func() (bool, error)
)

// SetSystemFileViewerHandlers 注入接管系统文件查看器的平台实现（仅测试使用）。
func SetSystemFileViewerHandlers(supported func() bool, set func(enable bool) error, read func() (bool, error)) {
	fileViewerMu.Lock()
	fileViewerSupportedFn, fileViewerSetFn, fileViewerReadFn = supported, set, read
	fileViewerMu.Unlock()
}

// SystemFileViewerSupported 返回当前环境是否支持接管系统文件查看器。
// macOS 需要运行在 .app 包内（LaunchServices 才能识别并接收文件夹打开事件）。
func SystemFileViewerSupported() bool {
	fileViewerMu.RLock()
	fn := fileViewerSupportedFn
	fileViewerMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return systemFileViewerSupportedPlatform()
}

// SetSystemFileViewerTakenOver 接管或还原系统「打开文件夹 / 在访达中显示」的默认目标。
// 会改写系统默认打开方式与全局偏好，必须在后台 goroutine 调用。
func SetSystemFileViewerTakenOver(enable bool) error {
	fileViewerMu.RLock()
	fn := fileViewerSetFn
	fileViewerMu.RUnlock()
	if fn != nil {
		return fn(enable)
	}
	if !SystemFileViewerSupported() {
		return ErrSystemFileViewerUnsupported
	}
	return setSystemFileViewerTakenOverPlatform(enable)
}

// IsSystemFileViewerTakenOver 查询系统当前是否已由本应用接管文件查看器，
// 以系统实际状态为准（用户可能在访达「显示简介 → 打开方式」里改回去）。
func IsSystemFileViewerTakenOver() (bool, error) {
	fileViewerMu.RLock()
	fn := fileViewerReadFn
	fileViewerMu.RUnlock()
	if fn != nil {
		return fn()
	}
	if !SystemFileViewerSupported() {
		return false, ErrSystemFileViewerUnsupported
	}
	return isSystemFileViewerTakenOverPlatform()
}
