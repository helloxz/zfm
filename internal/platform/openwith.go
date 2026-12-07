package platform

import (
	"errors"
	"sync"
)

// InstalledApp 描述本机已安装、可用于「打开方式」的桌面应用程序。
type InstalledApp struct {
	Name string // 本地化应用名称（例如“预览”、“Visual Studio Code”）
	ID   string // macOS Bundle ID / Windows AUMID / Linux Desktop ID
	Path string // macOS .app 路径或可执行文件路径
}

// ErrPickAppUnsupported 表示当前运行环境未注入宿主应用选择器对话框。
var ErrPickAppUnsupported = errors.New("application picker unavailable")

var (
	clipboardTextMu    sync.RWMutex
	clipboardTextFn    func(text string) error
	installedAppsMu    sync.RWMutex
	installedAppsFn    func() ([]InstalledApp, error)
	openWithAppMu      sync.RWMutex
	openWithAppFn      func(filePath, appPath string) error
	pickOpenWithAppMu  sync.RWMutex
	pickOpenWithAppFn  func(title string) (string, error)
	systemOpenWithMu   sync.RWMutex
	systemOpenWithFn   func(filePath string) error
)

// SetClipboardTextHandler 允许入口层注入宿主框架剪贴板写入实现（如 mygo.Clipboard.WriteText）。
func SetClipboardTextHandler(fn func(text string) error) {
	clipboardTextMu.Lock()
	clipboardTextFn = fn
	clipboardTextMu.Unlock()
}

// WriteClipboardText 将纯文本写入系统剪贴板（用于「复制路径」等操作）。
func WriteClipboardText(text string) error {
	clipboardTextMu.RLock()
	fn := clipboardTextFn
	clipboardTextMu.RUnlock()
	if fn != nil {
		return fn(text)
	}
	return writeClipboardTextPlatform(text)
}

// SetInstalledAppsHandler 允许入口层注入宿主已安装应用列表实现（如 mygo.Shell.InstalledApps）。
func SetInstalledAppsHandler(fn func() ([]InstalledApp, error)) {
	installedAppsMu.Lock()
	installedAppsFn = fn
	installedAppsMu.Unlock()
}

// InstalledApps 枚举本机已安装应用程序（应在后台 goroutine 调用，禁止在渲染帧内同步触发）。
func InstalledApps() ([]InstalledApp, error) {
	installedAppsMu.RLock()
	fn := installedAppsFn
	installedAppsMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return listInstalledAppsPlatform()
}

// SetOpenWithAppHandler 允许测试注入指定应用打开文件处理器。
func SetOpenWithAppHandler(fn func(filePath, appPath string) error) {
	openWithAppMu.Lock()
	openWithAppFn = fn
	openWithAppMu.Unlock()
}

// OpenWithApp 使用指定应用程序异步打开目标文件。
func OpenWithApp(filePath, appPath string) error {
	openWithAppMu.RLock()
	fn := openWithAppFn
	openWithAppMu.RUnlock()
	if fn != nil {
		return fn(filePath, appPath)
	}
	return openWithAppPlatform(filePath, appPath)
}

// SetPickOpenWithAppHandler 允许入口层注入原生应用选择器对话框（如 macOS 定位到 /Applications 的 mygo.Dialog.Open）。
func SetPickOpenWithAppHandler(fn func(title string) (string, error)) {
	pickOpenWithAppMu.Lock()
	pickOpenWithAppFn = fn
	pickOpenWithAppMu.Unlock()
}

// PickOpenWithApp 弹出原生应用选择面板并返回选中的应用路径；用户取消时返回空字符串与 nil。
func PickOpenWithApp(title string) (string, error) {
	pickOpenWithAppMu.RLock()
	fn := pickOpenWithAppFn
	pickOpenWithAppMu.RUnlock()
	if fn != nil {
		return fn(title)
	}
	return "", ErrPickAppUnsupported
}

// SetSystemOpenWithDialogHandler 允许测试注入系统「打开方式」对话框处理器（Windows 原生弹窗）。
func SetSystemOpenWithDialogHandler(fn func(filePath string) error) {
	systemOpenWithMu.Lock()
	systemOpenWithFn = fn
	systemOpenWithMu.Unlock()
}

// ShowSystemOpenWithDialog 唤起系统原生「打开方式」选择窗口（Windows 原生支持）。
func ShowSystemOpenWithDialog(filePath string) error {
	systemOpenWithMu.RLock()
	fn := systemOpenWithFn
	systemOpenWithMu.RUnlock()
	if fn != nil {
		return fn(filePath)
	}
	return showSystemOpenWithDialogPlatform(filePath)
}
