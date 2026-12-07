//go:build darwin

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// SupportsSystemOpenWithDialog macOS 使用应用内「打开方式」子菜单 + 原生 .app 选择器，不走独立系统弹窗。
func SupportsSystemOpenWithDialog() bool {
	return false
}

func showSystemOpenWithDialogPlatform(_ string) error {
	return fmt.Errorf("system open-with dialog is not used on macOS")
}

func openWithAppPlatform(filePath, appPath string) error {
	return exec.Command("open", "-a", appPath, filePath).Start()
}

func writeClipboardTextPlatform(text string) error {
	cmd := exec.Command("pbcopy")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

// listInstalledAppsPlatform 未注入 mygo.Shell.InstalledApps 时的轻量兜底：扫描标准应用目录中的 .app 应用包。
func listInstalledAppsPlatform() ([]InstalledApp, error) {
	roots := []string{
		"/Applications",
		"/System/Applications",
		"/System/Applications/Utilities",
		filepath.Join(HomeDir(), "Applications"),
	}
	seen := make(map[string]struct{}, 64)
	var apps []InstalledApp
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if !strings.HasSuffix(strings.ToLower(name), ".app") {
				continue
			}
			full := filepath.Join(root, name)
			if _, ok := seen[full]; ok {
				continue
			}
			seen[full] = struct{}{}
			display := strings.TrimSuffix(name, filepath.Ext(name))
			apps = append(apps, InstalledApp{
				Name: display,
				Path: full,
			})
		}
	}
	return apps, nil
}
