//go:build !darwin

package platform

// InstallNativeClipboardFilesHandler 在非 macOS 平台直接使用宿主框架（MyGo）提供的文件剪贴板实现
// （Windows 走 CF_HDROP 单缓冲，Linux 走 text/uri-list 单缓冲，均不存在逐项 NSPasteboardItem 懒加载风暴）。
func InstallNativeClipboardFilesHandler(fallbackWrite func([]string) error, fallbackRead func() ([]string, error)) {
	SetClipboardFilesHandler(fallbackWrite, fallbackRead)
}
