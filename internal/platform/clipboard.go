package platform

import (
	"errors"
	"sync"
)

// ErrClipboardFilesUnsupported 表示当前宿主未注入文件剪贴板实现
// （无头测试或非 MyGo 宿主下静默降级为应用内剪贴板）。
var ErrClipboardFilesUnsupported = errors.New("clipboard files unsupported")

var (
	clipboardFilesMu          sync.RWMutex
	clipboardFilesWriteFn     func(paths []string) error
	clipboardFilesReadFn      func() ([]string, error)
	clipboardFilesUnchangedFn func() bool
)

// SetClipboardFilesHandler 允许入口层注入宿主框架的文件剪贴板读写实现
// （如 macOS/Windows 下 mygo.Clipboard.WriteFiles / ReadFiles）。
// 任一项传 nil 表示该方向不支持，调用方应静默降级；重新注入时会重置变更探针避免沿用旧实现状态。
func SetClipboardFilesHandler(write func(paths []string) error, read func() ([]string, error)) {
	clipboardFilesMu.Lock()
	clipboardFilesWriteFn = write
	clipboardFilesReadFn = read
	clipboardFilesUnchangedFn = nil
	clipboardFilesMu.Unlock()
}

// SetClipboardFilesUnchangedProbe 注册 O(1) 的系统剪贴板未变更探针（如 macOS NSPasteboard.changeCount），
// 让应用内大批量复制后再粘贴时无需反序列化上万条路径与全量排序比对。
func SetClipboardFilesUnchangedProbe(fn func() bool) {
	clipboardFilesMu.Lock()
	clipboardFilesUnchangedFn = fn
	clipboardFilesMu.Unlock()
}

// ClipboardFilesUnchanged 报告系统剪贴板自本应用上次写入文件以来是否未被外部应用改动。
// 未注册探针时保守返回 false，退回读取并比对系统剪贴板路径。
func ClipboardFilesUnchanged() bool {
	clipboardFilesMu.RLock()
	fn := clipboardFilesUnchangedFn
	clipboardFilesMu.RUnlock()
	if fn == nil {
		return false
	}
	return fn()
}

// WriteClipboardFiles 将本地绝对路径以系统原生文件 URL/文件列表写入剪贴板，
// 供访达、资源管理器、微信等外部应用直接粘贴（复制/剪切共用）。
func WriteClipboardFiles(paths []string) error {
	clipboardFilesMu.RLock()
	fn := clipboardFilesWriteFn
	clipboardFilesMu.RUnlock()
	if fn == nil {
		return ErrClipboardFilesUnsupported
	}
	return fn(paths)
}

// ReadClipboardFiles 读取系统剪贴板中的本地文件路径列表；无文件时返回错误或空切片。
// 仅应在用户触发的低频路径（粘贴、右键菜单）调用，禁止在渲染帧内读取。
func ReadClipboardFiles() ([]string, error) {
	clipboardFilesMu.RLock()
	fn := clipboardFilesReadFn
	clipboardFilesMu.RUnlock()
	if fn == nil {
		return nil, ErrClipboardFilesUnsupported
	}
	return fn()
}
