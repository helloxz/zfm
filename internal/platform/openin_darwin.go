//go:build darwin

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func detectOpenInTargetsPlatform() []OpenInTarget {
	targets := DefaultOpenInTargets()
	if resolveDarwinApp([]string{
		"/Applications/Visual Studio Code.app",
		filepath.Join(HomeDir(), "Applications", "Visual Studio Code.app"),
		"/Applications/Visual Studio Code - Insiders.app",
		filepath.Join(HomeDir(), "Applications", "Visual Studio Code - Insiders.app"),
	}, "code") != "" {
		targets = append(targets, OpenTargetVSCode)
	}
	if resolveDarwinApp([]string{
		"/Applications/Zed.app",
		filepath.Join(HomeDir(), "Applications", "Zed.app"),
		"/Applications/Zed Preview.app",
		filepath.Join(HomeDir(), "Applications", "Zed Preview.app"),
	}, "zed") != "" {
		targets = append(targets, OpenTargetZed)
	}
	return targets
}

func openDirInPlatform(target OpenInTarget, dirPath string) error {
	switch target {
	case OpenTargetFileManager:
		// 显式指定访达：若用户已把 ZFM 设为文件夹默认打开方式（接管访达打开），
		// 直接用 `open <dir>` 会回环到本应用自身，这里必须点名 Finder。
		return exec.Command("open", "-a", "Finder", dirPath).Start()
	case OpenTargetTerminal:
		return exec.Command("open", "-a", "Terminal", dirPath).Start()
	case OpenTargetVSCode:
		return launchDarwinAppOrCLI([]string{
			"/Applications/Visual Studio Code.app",
			filepath.Join(HomeDir(), "Applications", "Visual Studio Code.app"),
			"/Applications/Visual Studio Code - Insiders.app",
			filepath.Join(HomeDir(), "Applications", "Visual Studio Code - Insiders.app"),
		}, "code", "Visual Studio Code", dirPath)
	case OpenTargetZed:
		return launchDarwinAppOrCLI([]string{
			"/Applications/Zed.app",
			filepath.Join(HomeDir(), "Applications", "Zed.app"),
			"/Applications/Zed Preview.app",
			filepath.Join(HomeDir(), "Applications", "Zed Preview.app"),
		}, "zed", "Zed", dirPath)
	default:
		return fmt.Errorf("unsupported open-in target: %d", target)
	}
}

func resolveDarwinApp(bundlePaths []string, cliName string) string {
	for _, p := range bundlePaths {
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			return p
		}
	}
	// 回退到命令行工具时同样校验目标是否存在：卸载应用后残留的软链不算已安装。
	if cliName != "" {
		if bin := lookPathExecutable(cliName); bin != "" {
			return bin
		}
	}
	return ""
}

func launchDarwinAppOrCLI(bundlePaths []string, cliName, fallbackAppName, dirPath string) error {
	for _, p := range bundlePaths {
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			return exec.Command("open", "-a", p, dirPath).Start()
		}
	}
	if cliName != "" {
		if bin := lookPathExecutable(cliName); bin != "" {
			return exec.Command(bin, dirPath).Start()
		}
	}
	return exec.Command("open", "-a", fallbackAppName, dirPath).Start()
}

func openInTargetIconPathPlatform(target OpenInTarget) string {
	switch target {
	case OpenTargetFileManager:
		return firstExistingDir("/System/Library/CoreServices/Finder.app")
	case OpenTargetTerminal:
		return firstExistingDir("/System/Applications/Utilities/Terminal.app", "/Applications/Utilities/Terminal.app")
	case OpenTargetVSCode:
		return firstExistingDir(
			"/Applications/Visual Studio Code.app",
			filepath.Join(HomeDir(), "Applications", "Visual Studio Code.app"),
			"/Applications/Visual Studio Code - Insiders.app",
			filepath.Join(HomeDir(), "Applications", "Visual Studio Code - Insiders.app"),
		)
	case OpenTargetZed:
		return firstExistingDir(
			"/Applications/Zed.app",
			filepath.Join(HomeDir(), "Applications", "Zed.app"),
			"/Applications/Zed Preview.app",
			filepath.Join(HomeDir(), "Applications", "Zed Preview.app"),
		)
	default:
		return ""
	}
}

func firstExistingDir(paths ...string) string {
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			return p
		}
	}
	return ""
}
