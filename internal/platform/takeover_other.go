//go:build !darwin

package platform

// 非 macOS 平台暂不支持接管系统文件管理器：
// Windows 需要改写 Winlogon\Shell（系统级高风险改造），Linux 依赖桌面环境各自的默认文件管理器机制，
// 均不在一期的轻量级定位内，因此这里统一降级为「不支持」，设置界面会隐藏该开关。
func systemFileViewerSupportedPlatform() bool { return false }

func setSystemFileViewerTakenOverPlatform(bool) error {
	return ErrSystemFileViewerUnsupported
}

func isSystemFileViewerTakenOverPlatform() (bool, error) {
	return false, ErrSystemFileViewerUnsupported
}
