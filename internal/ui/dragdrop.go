package zfmui

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// fileDragPayload 封装应用内拖拽传输的文件路径与来源目录/卷元数据。
// 单项拖拽使用 SinglePath 避免网格卡片每帧分配切片，多选拖拽使用 Paths。
type fileDragPayload struct {
	SourcePaneID uint64
	SourceDir    string
	SourceVolKey string
	SinglePath   string
	Paths        []string
}

func (p fileDragPayload) paths() []string {
	if len(p.Paths) > 0 {
		return p.Paths
	}
	if p.SinglePath != "" {
		return []string{p.SinglePath}
	}
	return nil
}

func (p fileDragPayload) hasItems() bool {
	return len(p.Paths) > 0 || p.SinglePath != ""
}

// dropHint 记录当前帧鼠标悬停在有效投放目标上时的动作提示，交由底部共享状态栏展示（零布局抖动）。
type dropHint struct {
	Active   bool
	DestName string
	Move     bool
	SameVol  bool
}

// isSameVolume 判断源目录与目标目录是否位于同一磁盘卷（任一卷键尚未就绪时保守按同卷处理）。
func isSameVolume(srcVolKey, dstVolKey string) bool {
	if srcVolKey == "" || dstVolKey == "" {
		return true
	}
	return srcVolKey == dstVolKey
}

// dragShouldMove 根据源/目标是否同卷及当前按住的修饰键决定拖动行为是「移动」还是「复制」：
//   - 同卷默认移动，macOS 按住 Option（Windows 按住 Ctrl）改为复制；
//   - 跨卷默认复制，macOS 按住 Cmd（Windows 按住 Shift）改为移动。
func dragShouldMove(srcVolKey, dstVolKey string, mods ui.Modifiers) bool {
	return dragShouldMoveForOS(runtime.GOOS == "darwin", isSameVolume(srcVolKey, dstVolKey), mods)
}

func dragShouldMoveForOS(isDarwin, sameVolume bool, mods ui.Modifiers) bool {
	if isDarwin {
		if mods&ui.Alt != 0 {
			return false
		}
		if mods&ui.Cmd != 0 {
			return true
		}
		return sameVolume
	}
	if mods&ui.Ctrl != 0 {
		return false
	}
	if mods&ui.Shift != 0 {
		return true
	}
	return sameVolume
}

// canDropIntoDir 校验拖拽负载是否允许投放到目标目录：
// 拒绝虚拟回收站、同目录原地投放以及把文件夹拖入自身或其子目录。
func canDropIntoDir(payload fileDragPayload, destDir string) bool {
	if !payload.hasItems() || destDir == "" || platform.IsVirtualTrash(destDir) {
		return false
	}
	cleanDest := platform.CleanPath(destDir)
	if cleanDest == "" || cleanDest == payload.SourceDir {
		return false
	}
	if len(payload.Paths) > 0 {
		for _, src := range payload.Paths {
			if !canDropPathInto(src, cleanDest) {
				return false
			}
		}
		return true
	}
	return canDropPathInto(payload.SinglePath, cleanDest)
}

func canDropPathInto(src, cleanDest string) bool {
	cleanSrc := platform.CleanPath(src)
	if cleanSrc == "" {
		return false
	}
	if filepath.Dir(cleanSrc) == cleanDest {
		return false
	}
	return !isDropSameOrUnder(cleanDest, cleanSrc)
}

func isDropSameOrUnder(target, base string) bool {
	if target == base {
		return true
	}
	sep := string(filepath.Separator)
	if !strings.HasSuffix(base, sep) {
		base += sep
	}
	return strings.HasPrefix(target, base)
}

func formatDragLabel(lang i18n.Lang, firstName string, count int) string {
	if count <= 1 {
		return firstName
	}
	return fmt.Sprintf("%d %s", count, i18n.T(lang, i18n.ItemsUnit))
}

// dragModifierHint 返回与当前默认动作相反的修饰键快捷提示，帮助用户即时发现复制/移动切换方式。
func dragModifierHint(lang i18n.Lang, move bool) string {
	if runtime.GOOS == "darwin" {
		if move {
			return i18n.T(lang, i18n.DragHintCopyMac)
		}
		return i18n.T(lang, i18n.DragHintMoveMac)
	}
	if move {
		return i18n.T(lang, i18n.DragHintCopyWin)
	}
	return i18n.T(lang, i18n.DragHintMoveWin)
}
