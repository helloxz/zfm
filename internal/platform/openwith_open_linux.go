//go:build linux

package platform

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// openWithAppPlatform 用指定的桌面应用打开文件。
// Linux 上 mygo.Shell.InstalledApps 返回的是 .desktop 路径而不是可执行文件，
// 直接 exec 必然失败：优先用 gio launch（处理 DBus 激活与启动通知），
// 系统没有 gio 时回退到解析 desktop entry 的 Exec= 行。
func openWithAppPlatform(filePath, appPath string) error {
	if !strings.HasSuffix(strings.ToLower(appPath), ".desktop") {
		// 用户显式选择的可执行文件：按原样带文件参数启动。
		return exec.Command(appPath, filePath).Start()
	}
	if bin, err := exec.LookPath("gio"); err == nil {
		return exec.Command(bin, "launch", appPath, filePath).Start()
	}
	argv, err := desktopExecArgv(appPath, filePath)
	if err != nil {
		return err
	}
	return exec.Command(argv[0], argv[1:]...).Start()
}

// desktopExecArgv 读取 desktop entry 并构造「应用 + 目标文件」的 argv。
func desktopExecArgv(desktopPath, filePath string) ([]string, error) {
	data, err := os.ReadFile(desktopPath)
	if err != nil {
		return nil, err
	}
	execLine := desktopEntryExec(data)
	if execLine == "" {
		return nil, fmt.Errorf("desktop entry has no Exec line: %s", filepath.Base(desktopPath))
	}
	argv := desktopExecArgs(execLine, filePath)
	if len(argv) == 0 {
		return nil, errors.New("desktop entry Exec line expands to nothing")
	}
	return argv, nil
}
