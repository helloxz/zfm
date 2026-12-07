package platform

import (
	"errors"
	"sync"
)

// ErrClipboardFilesUnsupported 表示当前宿主未注入文件剪贴板实现
// （无头测试或非 MyGo 宿主下静默降级为应用内剪贴板）。
var ErrClipboardFilesUnsupported = errors.New("clipboard files unsupported")

var (
	clipboardFilesMu      sync.RWMutex
	clipboardFilesWriteFn func(paths []string) error
	clipboardFilesReadFn  func() ([]string, error)
)

// SetClipboardFilesHandler 允许入口层注入宿主框架的文件剪贴板读写实现
// （如 macOS/Windows 下 mygo.Clipboard.WriteFiles / ReadFiles）。
// 任一项传 nil 表示该方向不支持，调用方应静默降级。
func SetClipboardFilesHandler(write func(paths []string) error, read func() ([]string, error)) {
	clipboardFilesMu.Lock()
	clipboardFilesWriteFn = write
	clipboardFilesReadFn = read
	clipboardFilesMu.Unlock()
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
