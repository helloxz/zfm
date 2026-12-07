//go:build windows

package platform

import (
	"os/exec"
	"strings"
)

// SupportsSystemOpenWithDialog Windows 直接唤起系统原生「选择打开方式」对话框，原生体验最完整。
func SupportsSystemOpenWithDialog() bool {
	return true
}

func showSystemOpenWithDialogPlatform(filePath string) error {
	return exec.Command("rundll32.exe", "shell32.dll,OpenAs_RunDLL", filePath).Start()
}

func openWithAppPlatform(filePath, appPath string) error {
	return exec.Command(appPath, filePath).Start()
}

func writeClipboardTextPlatform(text string) error {
	cmd := exec.Command("cmd.exe", "/c", "clip")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

func listInstalledAppsPlatform() ([]InstalledApp, error) {
	return nil, nil
}
