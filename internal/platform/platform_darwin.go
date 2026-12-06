//go:build darwin

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// RootDir 返回 macOS 根目录。
func RootDir() string {
	return "/"
}

// Volumes 枚举 macOS 系统卷与外置卷：
// 优先从 /Volumes 识别指向 "/" 的系统盘名称（通常为 Macintosh HD），再列出其他已挂载卷，避免重复显示根卷。
func Volumes() []Volume {
	rootName := "Macintosh HD"
	var extras []Volume

	entries, err := os.ReadDir("/Volumes")
	if err == nil {
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			full := filepath.Join("/Volumes", name)
			// 如果软链接指向根目录 "/"，仅采用其卷名作为主磁盘标题，不重复添加
			if target, lerr := os.Readlink(full); lerr == nil && filepath.Clean(target) == "/" {
				rootName = name
				continue
			}
			if info, serr := os.Stat(full); serr == nil && info.IsDir() {
				extras = append(extras, Volume{
					ID:   "vol-" + name,
					Name: name,
					Path: full,
				})
			}
		}
	}

	out := make([]Volume, 0, 1+len(extras))
	out = append(out, Volume{
		ID:   "vol-root",
		Name: rootName,
		Path: "/",
	})
	out = append(out, extras...)
	return out
}

// IsHidden 判断文件在 macOS 下是否属于隐藏项（以 "." 开头）。
func IsHidden(name, _ string) bool {
	return strings.HasPrefix(name, ".")
}

// OpenDefault 调用 macOS 默认关联程序异步打开文件或目录。
func OpenDefault(path string) error {
	return exec.Command("open", path).Start()
}

// TrashDir 返回 macOS 当前用户废纸篓路径（~/.Trash）。
func TrashDir() string {
	return filepath.Join(HomeDir(), ".Trash")
}

// moveToTrashFallback 将文件移入 ~/.Trash（重名自动追加时间戳后缀），用于未注入宿主回调时的兜底与单测。
func moveToTrashFallback(path string) error {
	trashDir := TrashDir()
	if err := os.MkdirAll(trashDir, 0o700); err != nil {
		return err
	}
	base := filepath.Base(path)
	dst := filepath.Join(trashDir, base)
	if _, err := os.Lstat(dst); err == nil {
		ext := filepath.Ext(base)
		stem := strings.TrimSuffix(base, ext)
		dst = filepath.Join(trashDir, fmt.Sprintf("%s_%d%s", stem, time.Now().UnixNano(), ext))
	}
	return os.Rename(path, dst)
}
