package fsops

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"zfm/internal/platform"
)

// EmptyTrashWithProgress 清空当前用户系统废纸篓/回收站中的全部顶层内容，并在删除每个顶层条目时上报进度。
//
// 与 DeletePermanentWithProgress 不同，待删列表由本函数在后台重新枚举回收站真实内容得到：
// 不受界面过滤、隐藏文件开关或旧快照影响，确保「清空」语义完整。
// 仅删除回收站目录的直接子项，绝不删除回收站目录本身；符号链接由 os.RemoveAll 直接移除、不跟随目标。
func EmptyTrashWithProgress(ctx context.Context, onProgress func(DeleteProgress)) DeleteResult {
	trashDir := platform.TrashDir()
	if trashDir == "" {
		return DeleteResult{FirstErr: errors.New("trash directory unavailable")}
	}
	if platform.IsVirtualTrash(trashDir) {
		return emptyVirtualTrashWithProgress(ctx, onProgress)
	}
	// 防御性校验：任何情况下都不允许把根目录或用户主目录当作回收站清空。
	clean := filepath.Clean(trashDir)
	if clean == string(filepath.Separator) || clean == filepath.Clean(platform.HomeDir()) {
		return DeleteResult{Failed: []string{clean}, FirstErr: errors.New("refusing to empty unsafe trash path")}
	}
	return emptyPhysicalTrashWithProgress(ctx, clean, onProgress)
}

// emptyPhysicalTrashWithProgress 清空 macOS ~/.Trash 或 Linux XDG 回收站 files 目录下的全部直接子项。
func emptyPhysicalTrashWithProgress(ctx context.Context, trashDir string, onProgress func(DeleteProgress)) DeleteResult {
	entries, err := os.ReadDir(trashDir)
	if err != nil {
		if os.IsNotExist(err) {
			return DeleteResult{}
		}
		return DeleteResult{Failed: []string{trashDir}, FirstErr: err}
	}
	targets := make([]string, 0, len(entries))
	for _, de := range entries {
		targets = append(targets, filepath.Join(trashDir, de.Name()))
	}
	res := DeletePermanentWithProgress(ctx, targets, onProgress)
	cleanupXDGTrashInfo(trashDir, targets, res)
	return res
}

// cleanupXDGTrashInfo 在 Linux freedesktop 回收站布局（Trash/files + Trash/info）下，
// 同步删除已成功清空的条目对应的 .trashinfo 元数据，避免 files 已空而 info 残留。
// 删除失败的条目保留其 .trashinfo，以便仍能恢复原路径。清理失败不影响主结果。
func cleanupXDGTrashInfo(trashDir string, targets []string, res DeleteResult) {
	if filepath.Base(trashDir) != "files" {
		return
	}
	infoDir := filepath.Join(filepath.Dir(trashDir), "info")
	if st, err := os.Stat(infoDir); err != nil || !st.IsDir() {
		return
	}
	failed := make(map[string]struct{}, len(res.Failed))
	for _, f := range res.Failed {
		failed[f] = struct{}{}
	}
	for _, target := range targets {
		if _, ok := failed[target]; ok {
			continue
		}
		base := filepath.Base(target)
		// freedesktop 规范使用原名 + .trashinfo；部分实现会做 URL 转义，两种命名都尝试清理。
		_ = os.Remove(filepath.Join(infoDir, base+".trashinfo"))
		if escaped := url.PathEscape(base); escaped != base {
			_ = os.Remove(filepath.Join(infoDir, escaped+".trashinfo"))
		}
	}
}

// emptyVirtualTrashWithProgress 清空 Windows 各卷 $Recycle.Bin\<SID> 下的全部回收项。
// $R* 数据项复用 DeletePermanentWithProgress 删除，并自动清理配对的 $I* 元数据；
// 额外顺带清理没有对应 $R* 的孤立 $I* 元数据，避免回收站残留幽灵记录。
func emptyVirtualTrashWithProgress(ctx context.Context, onProgress func(DeleteProgress)) DeleteResult {
	dirs := recycleBinDirs()
	var targets []string
	var orphanInfos []string
	var readFailed []string
	var firstReadErr error

	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			readFailed = append(readFailed, dir)
			if firstReadErr == nil {
				firstReadErr = err
			}
			continue
		}
		// Windows 文件名大小写不敏感，按小写后缀配对 $R* 与 $I*。
		rSuffixes := make(map[string]struct{})
		var infoPaths []string
		for _, de := range entries {
			name := de.Name()
			if len(name) < 2 || name[0] != '$' {
				continue
			}
			switch name[1] {
			case 'R', 'r':
				targets = append(targets, filepath.Join(dir, name))
				rSuffixes[strings.ToLower(name[2:])] = struct{}{}
			case 'I', 'i':
				infoPaths = append(infoPaths, filepath.Join(dir, name))
			}
		}
		for _, infoPath := range infoPaths {
			suffix := strings.ToLower(filepath.Base(infoPath)[2:])
			if _, ok := rSuffixes[suffix]; !ok {
				orphanInfos = append(orphanInfos, infoPath)
			}
		}
	}

	res := DeletePermanentWithProgress(ctx, targets, onProgress)
	for _, infoPath := range orphanInfos {
		_ = os.Remove(infoPath)
	}
	if len(readFailed) > 0 {
		res.Failed = append(res.Failed, readFailed...)
		if res.FirstErr == nil {
			res.FirstErr = firstReadErr
		}
	}
	return res
}
