//go:build !darwin && !windows && !linux

package platform

import "os/exec"

// openWithAppPlatform 用指定应用打开文件：其它类 Unix 平台（Linux 走 desktop entry，
// 见 openwith_open_linux.go）直接以应用路径作为可执行文件启动。
func openWithAppPlatform(filePath, appPath string) error {
	return exec.Command(appPath, filePath).Start()
}
