//go:build !darwin && !windows

package platform

import (
	"fmt"
	"os/exec"
)

func detectOpenInTargetsPlatform() []OpenInTarget {
	targets := DefaultOpenInTargets()
	if _, err := exec.LookPath("code"); err == nil {
		targets = append(targets, OpenTargetVSCode)
	}
	if _, err := exec.LookPath("zed"); err == nil {
		targets = append(targets, OpenTargetZed)
	} else if _, err := exec.LookPath("zeditor"); err == nil {
		targets = append(targets, OpenTargetZed)
	}
	return targets
}

func openDirInPlatform(target OpenInTarget, dirPath string) error {
	switch target {
	case OpenTargetFileManager:
		return exec.Command("xdg-open", dirPath).Start()
	case OpenTargetTerminal:
		for _, term := range []string{"x-terminal-emulator", "gnome-terminal", "konsole", "xfce4-terminal", "kitty", "alacritty", "xterm"} {
			if bin, err := exec.LookPath(term); err == nil {
				cmd := exec.Command(bin)
				cmd.Dir = dirPath
				return cmd.Start()
			}
		}
		return fmt.Errorf("no terminal emulator found")
	case OpenTargetVSCode:
		return exec.Command("code", dirPath).Start()
	case OpenTargetZed:
		if bin, err := exec.LookPath("zed"); err == nil {
			return exec.Command(bin, dirPath).Start()
		}
		return exec.Command("zeditor", dirPath).Start()
	default:
		return fmt.Errorf("unsupported open-in target: %d", target)
	}
}

func openInTargetIconPathPlatform(_ OpenInTarget) string {
	return ""
}
