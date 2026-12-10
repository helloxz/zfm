//go:build linux

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// supportsDirectExecPlatform 仅 Linux 需要应用自行拉起可执行文件：
// xdg-open / gio open / exo-open 只按 MIME 找已注册应用，不会执行 AppImage 这类文件。
func supportsDirectExecPlatform() bool {
	return true
}

// runExecutablePlatform 直接执行目标文件，工作目录设为文件所在目录
// （AppImage 运行时可能读取同目录资源），并起一个 goroutine 回收子进程避免僵尸进程。
func runExecutablePlatform(path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("refusing to run a non-absolute path: %s", path)
	}
	cmd := exec.Command(path)
	cmd.Dir = filepath.Dir(path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}

// makeExecutablePlatform 在保留原权限位的前提下追加 u/g/o 执行位。
func makeExecutablePlatform(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("refusing to chmod a directory: %s", path)
	}
	return os.Chmod(path, info.Mode().Perm()|0o111)
}
