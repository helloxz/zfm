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
	"time"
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

// DeleteProgress 描述永久删除在「顶层条目」粒度的进度快照：
// 大目录内部逐个子项删除不逐条上报，避免一次选中上万条时把 UI 队列塞满。
type DeleteProgress struct {
	Done    int    // 已处理的顶层条目数（含失败项）
	Total   int    // 顶层条目总数
	Current string // 当前正在处理的条目基名
}

// DeleteResult 汇总一次永久删除的结果。
// 顶层条目之间相互独立：单项失败不会中断其余条目，调用方据此提示「已删除 x 项、y 项失败」。
type DeleteResult struct {
	Deleted  int      // 成功删除的顶层条目数
	Failed   []string // 失败的顶层条目路径（保持输入顺序）
	FirstErr error    // 首个错误，便于全部失败时复用原有错误详情
}

// Err 在存在失败条目时返回首个错误，兼容只关心成功/失败的调用方。
func (r DeleteResult) Err() error {
	return r.FirstErr
}

// DeletePermanent 永久递归删除指定路径列表（不可恢复，调用前必须由 UI 层完成二次确认）。
// 若目标属于 Windows 回收站内的 $R* 条目，同步清理对应的 $I* 元数据文件。
// 遇到单项失败只记录并继续删除后续条目，汇总结果见 DeletePermanentWithProgress。
func DeletePermanent(ctx context.Context, paths []string) error {
	return DeletePermanentWithProgress(ctx, paths, nil).Err()
}

// DeletePermanentWithProgress 逐个永久删除 paths，并在每个顶层条目开始/结束时通过 onProgress 上报进度。
// onProgress 在调用方的后台 goroutine 中被调用（可为 nil），节流由调用方按需处理。
func DeletePermanentWithProgress(ctx context.Context, paths []string, onProgress func(DeleteProgress)) DeleteResult {
	var res DeleteResult
	prog := DeleteProgress{Total: len(paths)}
	report := func() {
		if onProgress != nil {
			onProgress(prog)
		}
	}

	for i, p := range paths {
		// 取消只发生在顶层条目之间：单个 os.RemoveAll 内部无安全中断点
		if err := ctx.Err(); err != nil {
			res.Failed = append(res.Failed, paths[i:]...)
			if res.FirstErr == nil {
				res.FirstErr = err
			}
			prog.Done = prog.Total
			prog.Current = ""
			report()
			return res
		}
		prog.Current = filepath.Base(p)
		report()

		if err := os.RemoveAll(p); err != nil {
			res.Failed = append(res.Failed, p)
			if res.FirstErr == nil {
				res.FirstErr = err
			}
		} else {
			res.Deleted++
			if infoPath := companionRecycleInfoPath(p); infoPath != "" {
				_ = os.Remove(infoPath)
			}
		}

		prog.Done = i + 1
		report()
	}
	return res
}

// ConflictPolicy 指定跨目录复制/移动遇到同名目标时的处理策略。
type ConflictPolicy uint8

const (
	ConflictKeepBoth ConflictPolicy = iota // 自动在文件名末尾追加编号保留两者（默认）
	ConflictReplace                        // 安全替换目标目录中的已有同名项目
	ConflictSkip                           // 跳过已存在同名项的源文件
)

// isDirEmpty 通过单次 ReadDir(1) 轻量探测目录是否完全为空，
// 用于批量粘贴到空目录时跳过上万次目标路径 os.Lstat 冲突探测。
func isDirEmpty(dir string) bool {
	f, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer f.Close()
	_, err = f.ReadDir(1)
	return errors.Is(err, io.EOF)
}

// DetectNameConflicts 检查跨目录复制/移动中目标目录已存在同名项的源文件基名列表（保持源顺序去重）。
// 同目录内操作（原地复制建副本 / 原地剪切无操作）不视为冲突。
func DetectNameConflicts(sources []string, destDir string) []string {
	if len(sources) == 0 {
		return nil
	}
	cleanDest := filepath.Clean(destDir)
	if len(sources) > 1 && isDirEmpty(cleanDest) {
		return nil
	}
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

// TransferPhase 表示复制/移动任务的当前阶段。
type TransferPhase uint8

const (
	TransferPhasePreparing TransferPhase = iota // 正在预统计待拷贝目录与文件总大小
	TransferPhaseRunning                        // 正在执行文件拷贝或移动
)

// TransferProgress 描述一次复制或移动操作的实时进度快照。
type TransferProgress struct {
	Phase       TransferPhase
	CurrentName string // 当前正在处理的文件或目录基名
	DoneBytes   int64  // 已完成拷贝字节数
	TotalBytes  int64  // 预估总字节数（<=0 表示尚未确定或纯空文件/符号链接）
	DoneItems   int    // 已完成文件/符号链接数
	TotalItems  int    // 预估总文件/符号链接数
}

// transferProgressMinInterval 控制流式拷贝期间进度回调的最小上报间隔，
// 避免每写入 64KB 就触发一次 UI 唤醒而拖慢高速磁盘吞吐。
const transferProgressMinInterval = 60 * time.Millisecond

type transferReporter struct {
	fn       func(TransferProgress)
	state    TransferProgress
	measured bool
	lastEmit time.Time
}

func (r *transferReporter) emit(force bool) {
	if r == nil || r.fn == nil {
		return
	}
	now := time.Now()
	if !force && !r.lastEmit.IsZero() && now.Sub(r.lastEmit) < transferProgressMinInterval {
		return
	}
	r.lastEmit = now
	r.fn(r.state)
}

func (r *transferReporter) addBytes(n int64) {
	if r == nil || r.fn == nil || n <= 0 {
		return
	}
	r.state.DoneBytes += n
	r.emit(false)
}

func (r *transferReporter) startEntry(name string) {
	if r == nil || r.fn == nil {
		return
	}
	r.state.Phase = TransferPhaseRunning
	r.state.CurrentName = name
	r.emit(false)
}

func (r *transferReporter) finishEntry() {
	if r == nil || r.fn == nil {
		return
	}
	r.state.DoneItems++
	r.emit(false)
}

// ensureMeasured 仅在真正需要流式拷贝前按需统计剩余条目的总字节数与总文件数：
// 若剩余条目全为普通文件/符号链接则直接通过 Lstat 瞬时汇总；仅含目录时才发出 Preparing 阶段并递归遍历。
// 同卷移动（os.Rename）不会触发此函数，从而避免把毫秒级移动拖成目录遍历。
func (r *transferReporter) ensureMeasured(ctx context.Context, sources []string, cleanDest string, cut bool, policy ConflictPolicy) error {
	if r == nil || r.fn == nil || r.measured {
		return nil
	}
	r.measured = true

	var (
		dirs       []string
		firstDir   string
		totalBytes int64
		totalItems int
	)

	for _, src := range sources {
		if err := ctx.Err(); err != nil {
			return err
		}
		cleanSrc := filepath.Clean(src)
		sameDir := filepath.Dir(cleanSrc) == cleanDest
		if cut && sameDir {
			continue
		}
		if !sameDir && policy == ConflictSkip {
			if _, err := os.Lstat(filepath.Join(cleanDest, filepath.Base(cleanSrc))); err == nil {
				continue
			}
		}
		info, err := os.Lstat(cleanSrc)
		if err != nil {
			continue
		}
		if info.IsDir() {
			if isSubPath(cleanDest, cleanSrc) {
				continue
			}
			dirs = append(dirs, cleanSrc)
			if firstDir == "" {
				firstDir = filepath.Base(cleanSrc)
			}
		} else {
			totalItems++
			if info.Mode()&os.ModeSymlink == 0 {
				totalBytes += info.Size()
			}
		}
	}

	if len(dirs) > 0 {
		r.state.Phase = TransferPhasePreparing
		r.state.CurrentName = firstDir
		r.emit(true)

		for _, dir := range dirs {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := measureDirRecursive(ctx, dir, &totalBytes, &totalItems, r); err != nil {
				return err
			}
		}
	}

	r.state.Phase = TransferPhaseRunning
	r.state.TotalBytes = totalBytes
	r.state.TotalItems = totalItems
	if r.state.CurrentName == "" && len(sources) > 0 {
		r.state.CurrentName = filepath.Base(filepath.Clean(sources[0]))
	}
	r.emit(true)
	return nil
}

func measureDirRecursive(ctx context.Context, dir string, totalBytes *int64, totalItems *int, rep *transferReporter) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		// 统计阶段忽略单个无权限子目录，交由真实拷贝阶段按原有语义报错
		return nil
	}
	for _, de := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if de.IsDir() {
			if err := measureDirRecursive(ctx, filepath.Join(dir, de.Name()), totalBytes, totalItems, rep); err != nil {
				return err
			}
			continue
		}
		*totalItems++
		// 符号链接不计入字节数；普通文件用 de.Info()（Windows 下直接复用 FindNextFile 元数据零 syscall）
		if de.Type()&os.ModeSymlink == 0 {
			if info, err := de.Info(); err == nil && info.Mode()&os.ModeSymlink == 0 {
				*totalBytes += info.Size()
			}
		}
		// 大目录统计期间定期节流刷新准备态，保持取消响应与界面活性
		rep.state.TotalBytes = *totalBytes
		rep.state.TotalItems = *totalItems
		rep.emit(false)
	}
	return nil
}

// CopyOrMove 将 sources 复制或移动到 destDir（默认保留两者自动避让同名）。
func CopyOrMove(ctx context.Context, sources []string, destDir string, cut bool) ([]string, error) {
	return CopyOrMoveWithProgress(ctx, sources, destDir, cut, ConflictKeepBoth, nil)
}

// CopyOrMoveWithPolicy 按指定同名冲突策略将 sources 复制或移动到 destDir（无进度回调）。
func CopyOrMoveWithPolicy(ctx context.Context, sources []string, destDir string, cut bool, policy ConflictPolicy) ([]string, error) {
	return CopyOrMoveWithProgress(ctx, sources, destDir, cut, policy, nil)
}

// CopyOrMoveWithProgress 按指定同名冲突策略将 sources 复制或移动到 destDir，并通过 onProgress 节流上报进度：
// 1. 同目录原地复制始终自动追加编号生成副本，同目录剪切直接跳过；
// 2. 跨目录冲突支持保留两者（UniquePath）、跳过或安全替换（先备后换，避免中途失败损坏原文件）；
// 3. 拦截把目录复制/移动到自身子目录的非法操作，复用单块 64KB 缓冲区流式拷贝控制峰值内存；
// 4. 复制操作在拷贝前汇总总字节数；移动操作优先尝试 os.Rename，仅在跨卷（EXDEV）回退流式拷贝时才统计剩余字节。
func CopyOrMoveWithProgress(ctx context.Context, sources []string, destDir string, cut bool, policy ConflictPolicy, onProgress func(TransferProgress)) ([]string, error) {
	cleanDest := filepath.Clean(destDir)
	created := make([]string, 0, len(sources))
	buf := make([]byte, 64*1024)

	var rep *transferReporter
	if onProgress != nil {
		rep = &transferReporter{fn: onProgress}
	}

	// 复制模式必然走流式拷贝，提前一次性统计总大小以获得准确百分比
	if !cut && rep != nil {
		if err := rep.ensureMeasured(ctx, sources, cleanDest, false, policy); err != nil {
			return created, err
		}
	}

	for i, src := range sources {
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
				measureRemaining := func() error {
					return rep.ensureMeasured(ctx, sources[i:], cleanDest, cut, policy)
				}
				if err := replaceEntrySafe(ctx, cleanSrc, exactTarget, cleanDest, base, info, cut, buf, rep, measureRemaining); err != nil {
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
			// 跨卷移动首次触发回退时，按需统计剩余条目总字节数
			if err := rep.ensureMeasured(ctx, sources[i:], cleanDest, true, policy); err != nil {
				return created, err
			}
		}

		if err := copyPathRecursive(ctx, cleanSrc, target, info, buf, rep); err != nil {
			return created, err
		}
		if cut {
			if err := os.RemoveAll(cleanSrc); err != nil {
				return created, err
			}
		}
		created = append(created, target)
	}

	if rep != nil && rep.measured {
		rep.state.Phase = TransferPhaseRunning
		rep.emit(true)
	}
	return created, nil
}

// replaceEntrySafe 采用“先准备/暂存备份 -> 原子切换 -> 清理备份”的安全流程替换已有同名项目，
// 确保拷贝中途出错或空间不足时不会破坏或丢失目标位置原有文件。
func replaceEntrySafe(ctx context.Context, cleanSrc, exactTarget, cleanDest, base string, info os.FileInfo, cut bool, buf []byte, rep *transferReporter, measureRemaining func() error) error {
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
		// 跨卷移动：按需统计剩余字节后拷贝到目标位置，再删除源与备份；失败或取消时还原备份
		if measureRemaining != nil {
			if err := measureRemaining(); err != nil {
				_ = os.Rename(backup, exactTarget)
				return err
			}
		}
		if err := copyPathRecursive(ctx, cleanSrc, exactTarget, info, buf, rep); err != nil {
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
	if err := copyPathRecursive(ctx, cleanSrc, staging, info, buf, rep); err != nil {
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

func copyPathRecursive(ctx context.Context, src, dst string, info os.FileInfo, buf []byte, rep *transferReporter) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	mode := info.Mode()
	if mode&os.ModeSymlink != 0 {
		rep.startEntry(filepath.Base(src))
		linkTarget, err := os.Readlink(src)
		if err != nil {
			return err
		}
		if err := os.Symlink(linkTarget, dst); err != nil {
			return err
		}
		rep.finishEntry()
		return nil
	}
	if !info.IsDir() {
		rep.startEntry(filepath.Base(src))
		if mode.IsRegular() && tryCloneFile(src, dst) {
			rep.addBytes(info.Size())
			rep.finishEntry()
			return nil
		}
		if err := copyFileStream(ctx, src, dst, mode.Perm(), buf, rep); err != nil {
			return err
		}
		rep.finishEntry()
		return nil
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
		childInfo, err := de.Info()
		if err != nil {
			return err
		}
		childSrc := filepath.Join(src, de.Name())
		childDst := filepath.Join(dst, de.Name())
		if err := copyPathRecursive(ctx, childSrc, childDst, childInfo, buf, rep); err != nil {
			return err
		}
	}
	return nil
}

func copyFileStream(ctx context.Context, src, dst string, perm os.FileMode, buf []byte, rep *transferReporter) error {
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
			rep.addBytes(int64(n))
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
