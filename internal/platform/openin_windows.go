//go:build windows

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func detectOpenInTargetsPlatform() []OpenInTarget {
	targets := DefaultOpenInTargets()
	if resolveWindowsVSCode() != "" {
		targets = append(targets, OpenTargetVSCode)
	}
	if resolveWindowsZed() != "" {
		targets = append(targets, OpenTargetZed)
	}
	return targets
}

func openDirInPlatform(target OpenInTarget, dirPath string) error {
	switch target {
	case OpenTargetFileManager:
		return exec.Command("explorer.exe", dirPath).Start()
	case OpenTargetTerminal:
		return openWindowsTerminal(dirPath)
	case OpenTargetVSCode:
		bin := resolveWindowsVSCode()
		if bin == "" {
			return fmt.Errorf("VS Code not found")
		}
		return exec.Command(bin, dirPath).Start()
	case OpenTargetZed:
		bin := resolveWindowsZed()
		if bin == "" {
			return fmt.Errorf("Zed not found")
		}
		return exec.Command(bin, dirPath).Start()
	default:
		return fmt.Errorf("unsupported open-in target: %d", target)
	}
}

func openWindowsTerminal(dirPath string) error {
	// 优先拉起现代 Windows Terminal，未安装时自动回退至 PowerShell / CMD
	if wt, err := exec.LookPath("wt.exe"); err == nil {
		return exec.Command(wt, "-d", dirPath).Start()
	}
	shellBin := "cmd.exe"
	for _, cand := range []string{"pwsh.exe", "powershell.exe"} {
		if p, err := exec.LookPath(cand); err == nil {
			shellBin = p
			break
		}
	}
	cmd := exec.Command("cmd.exe", "/c", "start", "", shellBin)
	cmd.Dir = dirPath
	return cmd.Start()
}

func resolveWindowsVSCode() string {
	// 优先定位 Code.exe，避免调用 code.cmd 时闪现控制台黑窗
	candidates := windowsExeCandidates(
		`Programs\Microsoft VS Code\Code.exe`,
		`Microsoft VS Code\Code.exe`,
		`Programs\Microsoft VS Code Insiders\Code - Insiders.exe`,
	)
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	for _, cli := range []string{"code.exe", "code.cmd", "code"} {
		if bin, err := exec.LookPath(cli); err == nil {
			return bin
		}
	}
	return ""
}

func resolveWindowsZed() string {
	candidates := windowsExeCandidates(
		`Programs\Zed\Zed.exe`,
		`Zed\Zed.exe`,
	)
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	for _, cli := range []string{"zed.exe", "zed"} {
		if bin, err := exec.LookPath(cli); err == nil {
			return bin
		}
	}
	return ""
}

func windowsExeCandidates(relPaths ...string) []string {
	var roots []string
	for _, env := range []string{"LocalAppData", "ProgramFiles", "ProgramFiles(x86)"} {
		if v := os.Getenv(env); v != "" {
			roots = append(roots, v)
		}
	}
	out := make([]string, 0, len(roots)*len(relPaths))
	for _, root := range roots {
		for _, rel := range relPaths {
			out = append(out, filepath.Join(root, rel))
		}
	}
	return out
}

func openInTargetIconPathPlatform(target OpenInTarget) string {
	switch target {
	case OpenTargetFileManager:
		if winDir := os.Getenv("WINDIR"); winDir != "" {
			return filepath.Join(winDir, "explorer.exe")
		}
		return `C:\Windows\explorer.exe`
	case OpenTargetTerminal:
		for _, bin := range []string{"wt.exe", "pwsh.exe", "powershell.exe", "cmd.exe"} {
			if p, err := exec.LookPath(bin); err == nil {
				return p
			}
		}
		return ""
	case OpenTargetVSCode:
		return resolveWindowsVSCode()
	case OpenTargetZed:
		return resolveWindowsZed()
	default:
		return ""
	}
}
