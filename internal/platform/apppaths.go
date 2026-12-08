package platform

import (
	"os"
	"os/exec"
	"path/filepath"
)

// pathIsFile 判断路径是否指向一个真实存在的文件（而非目录）。
// os.Stat 会跟随软链：卸载应用后残留的失效软链（例如指向已删除 app 二进制的
// /usr/local/bin/code）会因此被判定为不存在，避免菜单里出现点了必然报错的外部应用条目。
func pathIsFile(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// firstExistingFile 返回候选列表中第一个真实存在的文件路径，全部不存在时返回空串。
func firstExistingFile(candidates ...string) string {
	for _, p := range candidates {
		if pathIsFile(p) {
			return p
		}
	}
	return ""
}

// exeCandidatesIn 按「根目录 × 相对路径」展开候选可执行文件路径，跳过空的根目录。
// 抽成纯函数是为了让 Windows 的路径拼接逻辑能脱离环境变量与真实安装在任意宿主平台单测。
func exeCandidatesIn(roots, relPaths []string) []string {
	out := make([]string, 0, len(roots)*len(relPaths))
	for _, root := range roots {
		if root == "" {
			continue
		}
		for _, rel := range relPaths {
			out = append(out, filepath.Join(root, rel))
		}
	}
	return out
}

// lookPathExecutable 在 PATH 中查找第一个仍然有效的可执行文件。
// 仅凭 exec.LookPath 不足以判定可用：卸载后残留的软链依旧能被命中，
// 所以再用 pathIsFile 跟随链接确认目标真实存在。
func lookPathExecutable(names ...string) string {
	for _, name := range names {
		if bin, err := exec.LookPath(name); err == nil && pathIsFile(bin) {
			return bin
		}
	}
	return ""
}
