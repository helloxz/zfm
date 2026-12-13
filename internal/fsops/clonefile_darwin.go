//go:build darwin

package fsops

import "golang.org/x/sys/unix"

// tryCloneFile 在 macOS APFS 同卷上尝试通过 clonefile(2) 执行写时复制（Copy-on-Write）克隆普通文件：
// - 仅拷贝元数据引用、零数据块读写，大批量复制上万文件或单个大文件时与访达同速；
// - CLONE_NOFOLLOW 避免跟随软链，CLONE_NOOWNERCOPY 保持当前用户归属避免跨属主 EPERM；
// - 跨卷（EXDEV）、非 APFS（ENOTSUP/EINVAL）或目标已存在（EEXIST）时返回 false，由调用方无缝回退流式拷贝。
func tryCloneFile(src, dst string) bool {
	return unix.Clonefile(src, dst, unix.CLONE_NOFOLLOW|unix.CLONE_NOOWNERCOPY) == nil
}
