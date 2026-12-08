package platform

// DirWatchEvent 表示单层目录监听捕获到的一次变更信号。
type DirWatchEvent struct {
	Dir     string // 发生变化的被监听目录（规范化路径）
	Removed bool   // 目录自身被删除、移动或所在卷被卸载
}

// normalizeWatchPaths 规范化、去重并过滤不可监听的虚拟路径（如 Windows 虚拟回收站）。
// 仅保留少量当前可见面板目录（通常 1~2 个），避免产生冗余系统句柄。
func normalizeWatchPaths(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	out := make([]string, 0, len(paths))
	for _, raw := range paths {
		if raw == "" || IsVirtualTrash(raw) {
			continue
		}
		clean := CleanPath(raw)
		if clean == "" || IsVirtualTrash(clean) {
			continue
		}
		dup := false
		for _, existing := range out {
			if existing == clean {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, clean)
		}
	}
	return out
}
