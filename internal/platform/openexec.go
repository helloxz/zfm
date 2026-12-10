package platform

import (
	"errors"
	"strings"
	"sync"
)

// ErrMakeExecutableUnsupported 表示当前平台不支持为文件补齐执行位（仅 Linux 需要该能力）。
var ErrMakeExecutableUnsupported = errors.New("making files executable is not supported on this platform")

// directExecExts 是允许「双击直接运行」的小写扩展名白名单（不含点）。
//
// 只收录语义上明确为「独立可执行包 / 安装器」的类型：Linux 上 xdg-open（以及 gio open / exo-open）
// 只会按 MIME 查找已注册的 .desktop，不会执行可执行文件，AppImage 这类文件双击必然失败，
// 因此需要应用自己直接拉起。.deb/.rpm/.so/.sh 等一律保持走系统默认关联，避免行为突变。
var directExecExts = map[string]struct{}{
	"appimage": {},
	"run":      {},
	"bin":      {},
}

// IsDirectExecExt 判断扩展名（不含点，大小写不敏感）是否属于可直接运行的白名单。
// 纯字符串查表，无 I/O，可在渲染帧内安全调用。
func IsDirectExecExt(ext string) bool {
	if ext == "" {
		return false
	}
	_, ok := directExecExts[strings.ToLower(ext)]
	return ok
}

var (
	directExecSupportedMu sync.RWMutex
	directExecSupportedFn func() bool

	runExecutableMu sync.RWMutex
	runExecutableFn func(path string) error

	makeExecutableMu sync.RWMutex
	makeExecutableFn func(path string) error
)

// SetDirectExecSupportedHandler 允许测试覆盖「当前平台是否支持直接运行」的能力判定。
func SetDirectExecSupportedHandler(fn func() bool) {
	directExecSupportedMu.Lock()
	directExecSupportedFn = fn
	directExecSupportedMu.Unlock()
}

// SupportsDirectExec 返回当前平台是否支持「直接运行可执行文件」。
// 仅 Linux 为 true：macOS 由 LaunchServices、Windows 由 ShellExecuteW 负责运行可执行文件，
// 无需应用自行拉起，也就不应改变既有打开行为。
func SupportsDirectExec() bool {
	directExecSupportedMu.RLock()
	fn := directExecSupportedFn
	directExecSupportedMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return supportsDirectExecPlatform()
}

// SetRunExecutableHandler 允许测试注入直接运行实现，避免真的拉起进程。
func SetRunExecutableHandler(fn func(path string) error) {
	runExecutableMu.Lock()
	runExecutableFn = fn
	runExecutableMu.Unlock()
}

// RunExecutable 直接运行指定可执行文件（需在后台 goroutine 调用）。
// 非 Linux 平台回退到系统默认打开，行为与 OpenDefault 一致。
func RunExecutable(path string) error {
	runExecutableMu.RLock()
	fn := runExecutableFn
	runExecutableMu.RUnlock()
	if fn != nil {
		return fn(path)
	}
	return runExecutablePlatform(path)
}

// SetMakeExecutableHandler 允许测试注入补执行位的实现，避免真的改动文件权限。
func SetMakeExecutableHandler(fn func(path string) error) {
	makeExecutableMu.Lock()
	makeExecutableFn = fn
	makeExecutableMu.Unlock()
}

// MakeExecutable 为指定文件补齐执行位（保留原有权限位，仅追加 u/g/o 的 x）。
// 非 Linux 平台返回 ErrMakeExecutableUnsupported。
func MakeExecutable(path string) error {
	makeExecutableMu.RLock()
	fn := makeExecutableFn
	makeExecutableMu.RUnlock()
	if fn != nil {
		return fn(path)
	}
	return makeExecutablePlatform(path)
}
