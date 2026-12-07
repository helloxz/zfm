package fsops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

var (
	ErrInvalidName    = errors.New("invalid file name")
	ErrAlreadyExists  = errors.New("target already exists")
	ErrCopyIntoSelf   = errors.New("cannot copy or move a folder into itself")
)

// ValidateName 校验文件名合法性（禁止空名、路径分隔符、"."/".." 以及 Windows 保留字符）。
func ValidateName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return ErrInvalidName
	}
	if strings.ContainsAny(name, `/\`+"\x00") {
		return ErrInvalidName
	}
	if runtime.GOOS == "windows" {
		if strings.ContainsAny(name, `<>:"|?*`) || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
			return ErrInvalidName
		}
	}
	return nil
}

// UniquePath 在 dir 内生成不冲突的目标路径；若 baseName 已存在则按 "名称 2.ext" 递增避让。
func UniquePath(dir, baseName string) string {
	candidate := filepath.Join(dir, baseName)
	if _, err := os.Lstat(candidate); os.IsNotExist(err) {
		return candidate
	}
	ext := filepath.Ext(baseName)
	stem := strings.TrimSuffix(baseName, ext)
	// 对于以 "." 开头且无其他后缀的隐藏文件（如 .env），保留完整名称作为 stem
	if stem == "" && strings.HasPrefix(baseName, ".") {
		stem = baseName
		ext = ""
	}
	for i := 2; i < 10000; i++ {
		next := filepath.Join(dir, fmt.Sprintf("%s %d%s", stem, i, ext))
		if _, err := os.Lstat(next); os.IsNotExist(err) {
			return next
		}
	}
	return candidate
}

// CreateFolder 在目标目录内创建一个不重名的新文件夹并返回完整路径。
func CreateFolder(dir, defaultName string) (string, error) {
	if err := ValidateName(defaultName); err != nil {
		return "", err
	}
	target := UniquePath(dir, defaultName)
	if err := os.Mkdir(target, 0o755); err != nil {
		return "", err
	}
	return target, nil
}

// CreateFile 在目标目录内创建一个不重名的新空文件并返回完整路径。
func CreateFile(dir, defaultName string) (string, error) {
	if err := ValidateName(defaultName); err != nil {
		return "", err
	}
	target := UniquePath(dir, defaultName)
	f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	if cerr := f.Close(); cerr != nil {
		return "", cerr
	}
	return target, nil
}

// Rename 对文件或目录执行同目录重命名，自动校验非法字符与重名冲突。
func Rename(oldPath, newName string) (string, error) {
	newName = strings.TrimSpace(newName)
	if err := ValidateName(newName); err != nil {
		return "", err
	}
	dir := filepath.Dir(oldPath)
	oldBase := filepath.Base(oldPath)
	if oldBase == newName {
		return oldPath, nil
	}
	newPath := filepath.Join(dir, newName)

	// 除仅修改大小写外（macOS/Windows 大小写不敏感文件系统），若目标已存在则拒绝覆盖
	caseOnlyChange := strings.EqualFold(oldBase, newName)
	if !caseOnlyChange {
		if _, err := os.Lstat(newPath); err == nil {
			return "", ErrAlreadyExists
		}
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		return "", err
	}
	return newPath, nil
}

// DeletePermanent 永久递归删除指定路径列表（不可恢复，调用前必须由 UI 层完成二次确认）。
// 若目标属于 Windows 回收站内的 $R* 条目，同步清理对应的 $I* 元数据文件。
func DeletePermanent(ctx context.Context, paths []string) error {
	for _, p := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := os.RemoveAll(p); err != nil {
			return err
		}
		if infoPath := companionRecycleInfoPath(p); infoPath != "" {
			_ = os.Remove(infoPath)
		}
	}
	return nil
}

// ConflictPolicy 指定跨目录复制/移动遇到同名目标时的处理策略。
type ConflictPolicy uint8

const (
	ConflictKeepBoth ConflictPolicy = iota // 自动在文件名末尾追加编号保留两者（默认）
	ConflictReplace                        // 安全替换目标目录中的已有同名项目
	ConflictSkip                           // 跳过已存在同名项的源文件
)

// DetectNameConflicts 检查跨目录复制/移动中目标目录已存在同名项的源文件基名列表（保持源顺序去重）。
// 同目录内操作（原地复制建副本 / 原地剪切无操作）不视为冲突。
func DetectNameConflicts(sources []string, destDir string) []string {
	cleanDest := filepath.Clean(destDir)
	var conflicts []string
	seen := make(map[string]struct{}, len(sources))
	for _, src := range sources {
		cleanSrc := filepath.Clean(src)
		if filepath.Dir(cleanSrc) == cleanDest {
			continue
		}
		base := filepath.Base(cleanSrc)
		if _, dup := seen[base]; dup {
			continue
		}
		target := filepath.Join(cleanDest, base)
		if _, err := os.Lstat(target); err == nil {
			seen[base] = struct{}{}
			conflicts = append(conflicts, base)
		}
	}
	return conflicts
}

// CopyOrMove 将 sources 复制或移动到 destDir（默认保留两者自动避让同名）。
func CopyOrMove(ctx context.Context, sources []string, destDir string, cut bool) ([]string, error) {
	return CopyOrMoveWithPolicy(ctx, sources, destDir, cut, ConflictKeepBoth)
}

// CopyOrMoveWithPolicy 按指定同名冲突策略将 sources 复制或移动到 destDir：
// 1. 同目录原地复制始终自动追加编号生成副本，同目录剪切直接跳过；
// 2. 跨目录冲突支持保留两者（UniquePath）、跳过或安全替换（先备后换，避免中途失败损坏原文件）；
// 3. 拦截把目录复制/移动到自身子目录的非法操作，复用单块 64KB 缓冲区流式拷贝控制峰值内存。
func CopyOrMoveWithPolicy(ctx context.Context, sources []string, destDir string, cut bool, policy ConflictPolicy) ([]string, error) {
	cleanDest := filepath.Clean(destDir)
	created := make([]string, 0, len(sources))
	buf := make([]byte, 64*1024)

	for _, src := range sources {
		if err := ctx.Err(); err != nil {
			return created, err
		}
		cleanSrc := filepath.Clean(src)
		info, err := os.Lstat(cleanSrc)
		if err != nil {
			return created, err
		}

		// 禁止将目录复制/移动到其自身或子目录下
		if info.IsDir() && isSubPath(cleanDest, cleanSrc) {
			return created, ErrCopyIntoSelf
		}

		base := filepath.Base(cleanSrc)
		sameDir := filepath.Dir(cleanSrc) == cleanDest
		// 剪切到同一目录属于无操作，直接跳过
		if cut && sameDir {
			created = append(created, cleanSrc)
			continue
		}

		exactTarget := filepath.Join(cleanDest, base)
		var target string
		if sameDir {
			// 同目录原地复制明确用于创建副本，始终生成不重名路径
			target = UniquePath(cleanDest, base)
		} else {
			_, statErr := os.Lstat(exactTarget)
			exists := statErr == nil
			if statErr != nil && !os.IsNotExist(statErr) {
				return created, statErr
			}
			switch {
			case !exists:
				target = exactTarget
			case policy == ConflictSkip:
				continue
			case policy == ConflictReplace:
				if err := replaceEntrySafe(ctx, cleanSrc, exactTarget, cleanDest, base, info, cut, buf); err != nil {
					return created, err
				}
				created = append(created, exactTarget)
				continue
			default:
				target = UniquePath(cleanDest, base)
			}
		}

		if cut {
			if err := os.Rename(cleanSrc, target); err == nil {
				created = append(created, target)
				continue
			} else if !isCrossDeviceErr(err) {
				return created, err
			}
		}

		if err := copyPathRecursive(ctx, cleanSrc, target, info, buf); err != nil {
			return created, err
		}
		if cut {
			if err := os.RemoveAll(cleanSrc); err != nil {
				return created, err
			}
		}
		created = append(created, target)
	}
	return created, nil
}

// replaceEntrySafe 采用“先准备/暂存备份 -> 原子切换 -> 清理备份”的安全流程替换已有同名项目，
// 确保拷贝中途出错或空间不足时不会破坏或丢失目标位置原有文件。
func replaceEntrySafe(ctx context.Context, cleanSrc, exactTarget, cleanDest, base string, info os.FileInfo, cut bool, buf []byte) error {
	if cleanSrc == exactTarget {
		return nil
	}
	backup := UniquePath(cleanDest, ".zfm-replace-"+base)

	if cut {
		if err := os.Rename(exactTarget, backup); err != nil {
			return err
		}
		if err := os.Rename(cleanSrc, exactTarget); err == nil {
			_ = os.RemoveAll(backup)
			return nil
		} else if !isCrossDeviceErr(err) {
			_ = os.Rename(backup, exactTarget)
			return err
		}
		// 跨卷移动：拷贝到目标位置后再删除源与备份；失败时还原备份
		if err := copyPathRecursive(ctx, cleanSrc, exactTarget, info, buf); err != nil {
			_ = os.RemoveAll(exactTarget)
			_ = os.Rename(backup, exactTarget)
			return err
		}
		if err := os.RemoveAll(cleanSrc); err != nil {
			_ = os.RemoveAll(backup)
			return err
		}
		_ = os.RemoveAll(backup)
		return nil
	}

	// 复制替换：先完整拷贝到同目录临时路径，再交换备份与新文件
	staging := UniquePath(cleanDest, ".zfm-copy-"+base)
	if err := copyPathRecursive(ctx, cleanSrc, staging, info, buf); err != nil {
		_ = os.RemoveAll(staging)
		return err
	}
	if err := os.Rename(exactTarget, backup); err != nil {
		_ = os.RemoveAll(staging)
		return err
	}
	if err := os.Rename(staging, exactTarget); err != nil {
		_ = os.Rename(backup, exactTarget)
		_ = os.RemoveAll(staging)
		return err
	}
	_ = os.RemoveAll(backup)
	return nil
}

func copyPathRecursive(ctx context.Context, src, dst string, info os.FileInfo, buf []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	mode := info.Mode()
	if mode&os.ModeSymlink != 0 {
		linkTarget, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(linkTarget, dst)
	}
	if !info.IsDir() {
		return copyFileStream(ctx, src, dst, mode.Perm(), buf)
	}

	if err := os.MkdirAll(dst, mode.Perm()); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, de := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		childSrc := filepath.Join(src, de.Name())
		childDst := filepath.Join(dst, de.Name())
		childInfo, err := os.Lstat(childSrc)
		if err != nil {
			return err
		}
		if err := copyPathRecursive(ctx, childSrc, childDst, childInfo, buf); err != nil {
			return err
		}
	}
	return nil
}

func copyFileStream(ctx context.Context, src, dst string, perm os.FileMode, buf []byte) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return err
	}

	for {
		if err := ctx.Err(); err != nil {
			_ = out.Close()
			_ = os.Remove(dst)
			return err
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				_ = out.Close()
				_ = os.Remove(dst)
				return werr
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			_ = out.Close()
			_ = os.Remove(dst)
			return rerr
		}
	}
	return out.Close()
}

func isSubPath(candidate, parent string) bool {
	rel, err := filepath.Rel(parent, candidate)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "..")
}

func isCrossDeviceErr(err error) bool {
	var linkErr *os.LinkError
	if errors.As(err, &linkErr) {
		return errors.Is(linkErr.Err, syscall.EXDEV)
	}
	return errors.Is(err, syscall.EXDEV)
}
