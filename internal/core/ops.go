package core

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"zfm/internal/applog"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// ClipboardState 保存应用内的文件复制/剪切板状态。
type ClipboardState struct {
	Paths []string
	Cut   bool
}

// HasItems 返回剪贴板中是否有待粘贴条目。
func (c ClipboardState) HasItems() bool {
	return len(c.Paths) > 0
}

// ToastNotice 为轻量通知消息，由 UI 层在渲染周期中消费并展示。
type ToastNotice struct {
	Title   string
	Desc    string
	IsError bool
}

// TransferConflictState 保存跨目录复制/移动遇到同名项目时的汇总确认会话状态。
type TransferConflictState struct {
	Open       bool
	DestPaneID uint64
	DestDir    string
	Sources    []string
	Conflicts  []string // 目标目录中已存在的同名文件/文件夹基名（有序去重）
	Move       bool
	ClearClip  bool // 来源于剪贴板剪切粘贴时为 true
	IsTransfer bool // true=跨栏复制/移动，false=剪贴板粘贴
}

type opResult struct {
	paneID           uint64
	refreshDirs      []string
	refreshSilent    bool // true 时目录刷新走静默路径，不置 Loading 态
	selectPath       string
	selectPaths      []string
	renamePath       string
	clearClip        bool
	conflict         *TransferConflictState
	volumes          *[]platform.Volume
	openInTargets    *[]platform.OpenInTarget
	openInIconPaths  map[platform.OpenInTarget]string
	installedApps      *[]platform.InstalledApp
	openWithIconsDirty bool // 后台按文件查询发现新的打开方式应用，触发 UI 预热菜单图标
	properties       *propertiesResult
	archiveInspect   *archiveInspectResult
	systemFileViewer *systemFileViewerResult
	externalOpen     *externalOpenBatch
	viewerTrash      *imageViewerTrashResult
	viewerOCR        *imageViewerOCRResult
	// bookmarkAvailability 是后台收藏可用性探测结果（ID → 目录是否存在）。
	bookmarkAvailability map[string]bool
	deleteProgress       *DeleteTask // 非 nil 时新增或更新对应永久删除任务快照
	deleteTaskDone       uint64      // 非 0 时移除该 ID 的永久删除任务快照
	recordRecent         string      // 非空时记录该文件到「最近打开」
	renameRecent         *[2]string  // 非 nil 时同步更新「最近打开」中的路径（[old, new]）
	movedRecent          [][2]string // 移动成功后同步更新「最近打开」中的路径映射
	removeRecent         []string    // 删除或移入回收站成功后同步清理「最近打开」记录
	toast                *ToastNotice
}

// DrainToasts 取出当前所有待展示的通知消息（主线程调用）。
func (s *AppState) DrainToasts() []ToastNotice {
	s.asyncMu.Lock()
	if len(s.toasts) == 0 {
		s.asyncMu.Unlock()
		return nil
	}
	out := s.toasts
	s.toasts = nil
	s.asyncMu.Unlock()
	return out
}

func (s *AppState) pushToast(title, desc string, isErr bool) {
	// 所有用户可见的错误统一在此落一条本地日志：一处覆盖编辑器保存、图片解码、
	// 打开失败、收藏失效等全部散落调用点，不必在每个业务分支重复埋点。
	if isErr {
		applog.Error(title, desc)
	}
	s.asyncMu.Lock()
	s.toasts = append(s.toasts, ToastNotice{Title: title, Desc: desc, IsError: isErr})
	wake := s.onWake
	s.asyncMu.Unlock()
	if wake != nil {
		wake()
	}
}

// Notify 供界面层展示一条轻量结果提示（如「日志已复制」），不写入错误日志。
func (s *AppState) Notify(title, desc string) {
	s.pushToast(title, desc, false)
}

// ClearLogs 在后台删除本地日志文件并清空内存缓冲。
// 放到协程里执行：渲染帧内不做磁盘 I/O；清空后 applog 版本号自增，界面下一帧自动刷新。
func (s *AppState) ClearLogs() {
	lang := s.Lang
	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		if err := applog.Clear(); err != nil {
			s.pushToast(i18n.T(lang, i18n.ToastOpFailed), err.Error(), true)
			return
		}
		s.pushToast(i18n.T(lang, i18n.LogsCleared), "", false)
	}()
}

// sampleLogNames 取少量代表条目的展示名（最多 2 个）：日志是概要而非完整审计，
// 批量操作只留前几个名字，其余通过总数体现；超长名字由 applog 统一截断。
func sampleLogNames(paths []string) []string {
	const max = 2
	n := len(paths)
	if n > max {
		n = max
	}
	if n == 0 {
		return nil
	}
	names := make([]string, n)
	for i := 0; i < n; i++ {
		names[i] = filepath.Base(paths[i])
	}
	return names
}

// logOpSummary 记录一次文件操作概要。调用点均为后台 goroutine 的收尾分支，
// 因此不会进入渲染帧；落盘由 applog 的独立协程完成，不阻塞操作本身。
func logOpSummary(kind string, total, done int, src, dest string, paths []string, err error) {
	applog.Op(kind, total, done, src, dest, sampleLogNames(paths), err)
}

func (s *AppState) enqueueOpResult(res opResult) {
	s.asyncMu.Lock()
	s.pendingOps = append(s.pendingOps, res)
	wake := s.onWake
	s.asyncMu.Unlock()
	if wake != nil {
		wake()
	}
}

// CreateNewFolder 在当前目录异步新建文件夹，创建成功后自动选中并进入行内重命名。
func (s *AppState) CreateNewFolder() {
	p := s.ActivePane()
	if p == nil || p.IsVirtual() {
		return
	}
	paneID := p.ID
	dir := p.Path
	lang := s.Lang
	defaultName := i18n.T(lang, i18n.DefaultFolderName)

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		created, err := fsops.CreateFolder(dir, defaultName)
		if err != nil {
			s.enqueueOpResult(opResult{
				paneID: paneID,
				toast:  &ToastNotice{Title: i18n.T(lang, i18n.ToastOpFailed), Desc: err.Error(), IsError: true},
			})
			return
		}
		s.enqueueOpResult(opResult{
			paneID:      paneID,
			refreshDirs: []string{dir},
			selectPath:  created,
			renamePath:  created,
		})
	}()
}

// CreateNewFile 在当前目录异步新建空白文件，创建成功后自动选中并进入行内重命名。
func (s *AppState) CreateNewFile() {
	p := s.ActivePane()
	if p == nil || p.IsVirtual() {
		return
	}
	paneID := p.ID
	dir := p.Path
	lang := s.Lang
	defaultName := i18n.T(lang, i18n.DefaultFileName)

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		created, err := fsops.CreateFile(dir, defaultName)
		if err != nil {
			s.enqueueOpResult(opResult{
				paneID: paneID,
				toast:  &ToastNotice{Title: i18n.T(lang, i18n.ToastOpFailed), Desc: err.Error(), IsError: true},
			})
			return
		}
		s.enqueueOpResult(opResult{
			paneID:      paneID,
			refreshDirs: []string{dir},
			selectPath:  created,
			renamePath:  created,
		})
	}()
}

// StartRename 对指定路径条目开启行内重命名。
func (s *AppState) StartRename(path, currentName string) {
	p := s.ActivePane()
	if p == nil || path == "" || p.IsVirtualTrash() {
		return
	}
	p.EditingPath = false
	p.clearPathSuggestions()
	p.RenamingPath = path
	p.RenameInput = currentName
	p.FocusRename = true
}

// CancelRename 取消当前面板的行内重命名，并落地重命名期间暂存的静默目录更新。
func (s *AppState) CancelRename() {
	if p := s.ActivePane(); p != nil {
		p.RenamingPath = ""
		p.RenameInput = ""
		p.FocusRename = false
		s.flushDeferredSilent(p)
	}
}

// CommitRename 提交行内重命名，执行合法性与重名校验并异步落盘刷新。
func (s *AppState) CommitRename() {
	p := s.ActivePane()
	if p == nil || p.RenamingPath == "" {
		return
	}
	oldPath := p.RenamingPath
	newName := p.RenameInput
	paneID := p.ID
	dir := filepath.Dir(oldPath)
	lang := s.Lang

	p.RenamingPath = ""
	p.RenameInput = ""
	p.FocusRename = false

	if filepath.Base(oldPath) == newName {
		s.flushDeferredSilent(p)
		return
	}

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		newPath, err := fsops.Rename(oldPath, newName)
		if err != nil {
			desc := err.Error()
			switch {
			case errors.Is(err, fsops.ErrInvalidName):
				desc = i18n.T(lang, i18n.ToastInvalidName)
			case errors.Is(err, fsops.ErrAlreadyExists):
				desc = i18n.T(lang, i18n.ToastAlreadyExists)
			}
			s.enqueueOpResult(opResult{
				paneID: paneID,
				toast:  &ToastNotice{Title: i18n.T(lang, i18n.ToastOpFailed), Desc: desc, IsError: true},
			})
			return
		}
		s.enqueueOpResult(opResult{
			paneID:       paneID,
			refreshDirs:  []string{dir},
			selectPath:   newPath,
			renameRecent: &[2]string{oldPath, newPath},
		})
	}()
}

// clipboardFilePaths 过滤虚拟回收站、空值与非法路径并规范化，
// 确保写入系统剪贴板的都是外部应用可访问的本地绝对路径。
func clipboardFilePaths(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if p == "" || platform.IsVirtualPath(p) {
			continue
		}
		clean := platform.CleanPath(p)
		if clean == "" || !filepath.IsAbs(clean) {
			continue
		}
		out = append(out, clean)
	}
	return out
}

// sameClipboardPaths 忽略顺序比较两组路径，用于判断系统剪贴板是否就是 zfm 自己写入的内容。
func sameClipboardPaths(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	ac := slices.Clone(a)
	bc := slices.Clone(b)
	slices.Sort(ac)
	slices.Sort(bc)
	return slices.Equal(ac, bc)
}

// syncSystemClipboardFiles 把复制/剪切结果同步到系统剪贴板，供访达、微信等外部应用直接粘贴。
// 宿主未注入文件剪贴板时静默降级；仅真实写入错误提示一次，不打断应用内复制流程。
func (s *AppState) syncSystemClipboardFiles(paths []string) {
	err := platform.WriteClipboardFiles(paths)
	if err == nil || errors.Is(err, platform.ErrClipboardFilesUnsupported) {
		return
	}
	s.pushToast(i18n.T(s.Lang, i18n.ToastOpFailed), err.Error(), true)
}

// CopyPaths 将选中路径写入应用剪贴板并同步到系统文件剪贴板（复制模式，静默不弹成功 Toast）。
func (s *AppState) CopyPaths(paths []string) {
	cleanPaths := clipboardFilePaths(paths)
	if len(cleanPaths) == 0 {
		return
	}
	s.Clipboard = ClipboardState{
		Paths: cleanPaths,
		Cut:   false,
	}
	clear(s.cutSet)
	s.syncSystemClipboardFiles(cleanPaths)
}

// CutPaths 将选中路径写入应用剪贴板并同步到系统文件剪贴板（剪切模式，静默并通过条目半透明样式反馈）。
// 跨应用粘贴时系统剪贴板只能表达“复制”，移动语义仍由 zfm 内部剪切粘贴保证。
func (s *AppState) CutPaths(paths []string) {
	cleanPaths := clipboardFilePaths(paths)
	if len(cleanPaths) == 0 {
		return
	}
	s.Clipboard = ClipboardState{
		Paths: cleanPaths,
		Cut:   true,
	}
	if s.cutSet == nil {
		s.cutSet = make(map[string]struct{}, len(cleanPaths))
	} else {
		clear(s.cutSet)
	}
	for _, p := range cleanPaths {
		s.cutSet[p] = struct{}{}
	}
	s.syncSystemClipboardFiles(cleanPaths)
}

// IsCutPath 在 O(1) 内判断条目是否正处于剪贴板待移动状态，供渲染帧置灰展示。
func (s *AppState) IsCutPath(path string) bool {
	if !s.Clipboard.Cut || len(s.cutSet) == 0 {
		return false
	}
	_, ok := s.cutSet[path]
	return ok
}

// CanPaste 判断当前是否有可粘贴的文件：应用内剪贴板或系统文件剪贴板任一非空。
// 仅供右键菜单等用户触发的低频路径调用，避免在渲染帧内读取系统剪贴板。
func (s *AppState) CanPaste() bool {
	if s.Clipboard.HasItems() {
		return true
	}
	paths, err := platform.ReadClipboardFiles()
	if err != nil {
		return false
	}
	return len(clipboardFilePaths(paths)) > 0
}

// PasteIntoCurrent 将剪贴板条目异步复制或移动到当前激活面板所在目录：
// 同目录原地复制直接自动追加编号生成副本；跨目录存在同名项目时先弹出一次汇总确认框。
func (s *AppState) PasteIntoCurrent() {
	p := s.ActivePane()
	if p == nil || p.IsVirtual() {
		return
	}
	paths, move := s.pasteSources()
	if len(paths) == 0 {
		return
	}
	s.startTransferAsync(p.ID, p.Path, paths, move, move, false)
}

// pasteSources 解析本次粘贴的来源与移动语义：
// 应用内剪贴板非空且系统剪贴板自本应用写入后未被外部修改时（O(1) 探针），直接复用内部列表，
// 避免批量复制上万文件后在主线程重复反序列化 URL 与排序比对；
// 否则读取系统文件剪贴板：内容一致时沿用内部状态（保留剪切/移动），不一致则以系统为准并退化为复制。
func (s *AppState) pasteSources() ([]string, bool) {
	internal := s.Clipboard.Paths
	move := s.Clipboard.Cut
	if len(internal) > 0 && platform.ClipboardFilesUnchanged() {
		return slices.Clone(internal), move
	}
	if sysPaths, err := platform.ReadClipboardFiles(); err == nil {
		clean := clipboardFilePaths(sysPaths)
		if len(clean) > 0 && !sameClipboardPaths(clean, internal) {
			s.Clipboard = ClipboardState{Paths: slices.Clone(clean)}
			clear(s.cutSet)
			return clean, false
		}
	}
	return slices.Clone(internal), move
}

// TransferToOtherPane 在左右双栏模式下将选中条目直接异步复制或移动到对侧分栏所在目录，
// 存在同名项目时先弹出汇总确认框，完成后自动刷新源/目标目录并在对侧栏高亮滚入新落地条目。
func (s *AppState) TransferToOtherPane(paths []string, move bool) {
	tb := s.ActiveTab()
	if tb == nil || !tb.IsSplit() || len(paths) == 0 {
		return
	}
	active := tb.Active()
	other := tb.OtherPane()
	if active == nil || other == nil || other.IsVirtual() || other.Path == "" || other.Path == active.Path {
		return
	}
	s.startTransferAsync(other.ID, other.Path, slices.Clone(paths), move, false, true)
}

// DropTransfer 处理应用内拖拽投放（跨栏拖拽或拖入子文件夹）：
// 自动过滤同目录原地投放与拖入自身/子目录的非法项，并复用同名冲突汇总弹窗、安全替换、刷新与 Toast 链路。
// 当 destPaneID > 0（投放到某分栏当前目录）时，完成后自动在该栏高亮并滚入新落地条目。
func (s *AppState) DropTransfer(paths []string, destPaneID uint64, destDir string, move bool) {
	if destDir == "" || platform.IsVirtualPath(destDir) || len(paths) == 0 {
		return
	}
	cleanDest := platform.CleanPath(destDir)
	valid := make([]string, 0, len(paths))
	for _, src := range paths {
		cleanSrc := platform.CleanPath(src)
		if cleanSrc == "" || filepath.Dir(cleanSrc) == cleanDest || isPathSameOrUnder(cleanDest, cleanSrc) {
			continue
		}
		valid = append(valid, cleanSrc)
	}
	if len(valid) == 0 {
		return
	}
	s.startTransferAsync(destPaneID, cleanDest, valid, move, false, true)
}

// ResolveTransferConflict 按用户在冲突汇总弹窗中选择的策略（替换 / 保留两者 / 跳过）继续执行异步复制或移动。
func (s *AppState) ResolveTransferConflict(policy fsops.ConflictPolicy) {
	if !s.TransferConflict.Open {
		return
	}
	sess := s.TransferConflict
	s.TransferConflict = TransferConflictState{}
	s.executeTransferAsync(sess.DestPaneID, sess.DestDir, sess.Sources, sess.Move, sess.ClearClip, sess.IsTransfer, policy)
}

// CancelTransferConflict 取消当前待确认的同名冲突操作并关闭弹窗。
func (s *AppState) CancelTransferConflict() {
	s.TransferConflict = TransferConflictState{}
}

// startTransferAsync 在后台 goroutine 先做跨目录同名冲突预检：无冲突直接执行，有冲突则唤起汇总确认弹窗。
func (s *AppState) startTransferAsync(destPaneID uint64, destDir string, sources []string, move, clearClip, isTransfer bool) {
	if destDir == "" || len(sources) == 0 {
		return
	}
	lang := s.Lang
	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		defer applog.Recover("transfer-detect")
		if conflicts := fsops.DetectNameConflicts(sources, destDir); len(conflicts) > 0 {
			s.enqueueOpResult(opResult{
				conflict: &TransferConflictState{
					Open:       true,
					DestPaneID: destPaneID,
					DestDir:    destDir,
					Sources:    sources,
					Conflicts:  conflicts,
					Move:       move,
					ClearClip:  clearClip,
					IsTransfer: isTransfer,
				},
			})
			return
		}
		s.runTransferWork(destPaneID, destDir, sources, move, clearClip, isTransfer, fsops.ConflictKeepBoth, lang)
	}()
}

// executeTransferAsync 在后台 goroutine 按明确策略执行复制或移动。
func (s *AppState) executeTransferAsync(destPaneID uint64, destDir string, sources []string, move, clearClip, isTransfer bool, policy fsops.ConflictPolicy) {
	if destDir == "" || len(sources) == 0 {
		return
	}
	lang := s.Lang
	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		defer applog.Recover("transfer")
		s.runTransferWork(destPaneID, destDir, sources, move, clearClip, isTransfer, policy, lang)
	}()
}

func (s *AppState) runTransferWork(destPaneID uint64, destDir string, sources []string, move, clearClip, isTransfer bool, policy fsops.ConflictPolicy, lang i18n.Lang) {
	// 收集需要同步刷新的目录（目标目录 + 移动/剪切源目录）
	dirs := []string{destDir}
	if move {
		for _, src := range sources {
			d := filepath.Dir(src)
			if !slices.Contains(dirs, d) {
				dirs = append(dirs, d)
			}
		}
	}

	// 日志动作名：移动 / 跨栏与拖放复制 / 应用内粘贴，三者语义不同，便于用户回看时区分。
	logKind := applog.KindCopy
	switch {
	case move:
		logKind = applog.KindMove
	case !isTransfer:
		logKind = applog.KindPaste
	}
	srcDir := ""
	if len(sources) > 0 {
		srcDir = filepath.Dir(sources[0])
	}

	taskID, ctx, finishTask := s.beginTransferTask(sources, destDir, move)
	defer finishTask()

	// 传输期间暂停受影响目录的监听静默刷新：大批量复制/移动会持续产生上万次目录写入事件，
	// 若每秒全量 ReadDir + Lstat + 排序既与拷贝争抢目录锁/I/O，又会让列表反复重排抖动；
	// 传输结束后释放持有并由最终一次静默刷新统一校准视图。
	for _, d := range dirs {
		s.holdWatchDir(d)
	}
	watchReleased := false
	releaseWatch := func() {
		if watchReleased {
			return
		}
		watchReleased = true
		for _, d := range dirs {
			s.releaseWatchDir(d)
		}
	}
	defer releaseWatch()

	speedTracker := newTransferSpeedTracker()
	created, err := fsops.CopyOrMoveWithProgress(ctx, sources, destDir, move, policy, func(prog fsops.TransferProgress) {
		var speed float64
		if prog.Phase == fsops.TransferPhaseRunning {
			speed = speedTracker.Sample(prog.DoneBytes)
		}
		s.updateTransferTask(taskID, prog, speed)
	})
	releaseWatch()
	finishTask()

	if err != nil {
		if errors.Is(err, context.Canceled) {
			logOpSummary(logKind, len(sources), len(created), srcDir, destDir, created, err)
			s.enqueueOpResult(opResult{
				paneID:        destPaneID,
				refreshDirs:   dirs,
				refreshSilent: true,
				selectPaths:   created,
				toast:         &ToastNotice{Title: i18n.T(lang, i18n.ToastTransferCanceled), Desc: formatCountDesc(lang, sources)},
			})
			return
		}
		logOpSummary(logKind, len(sources), len(created), srcDir, destDir, created, err)
		s.enqueueOpResult(opResult{
			paneID:        destPaneID,
			refreshDirs:   dirs,
			refreshSilent: true,
			selectPaths:   created,
			toast:         &ToastNotice{Title: i18n.T(lang, i18n.ToastOpFailed), Desc: err.Error(), IsError: true},
		})
		return
	}

	if len(created) == 0 {
		logOpSummary(logKind, len(sources), 0, srcDir, destDir, sources, nil)
		s.enqueueOpResult(opResult{
			toast: &ToastNotice{Title: i18n.T(lang, i18n.ToastSkipped), Desc: formatCountDesc(lang, sources)},
		})
		return
	}

	var titleKey i18n.Key
	switch {
	case move:
		titleKey = i18n.ToastMoved
	case isTransfer:
		titleKey = i18n.ToastCopied
	default:
		titleKey = i18n.ToastPasted
	}

	var movedPairs [][2]string
	if move && len(created) > 0 && len(created) == len(sources) {
		movedPairs = make([][2]string, len(sources))
		for i := range sources {
			movedPairs[i] = [2]string{sources[i], created[i]}
		}
	}

	logOpSummary(logKind, len(sources), len(created), srcDir, destDir, created, nil)
	s.enqueueOpResult(opResult{
		paneID:        destPaneID,
		refreshDirs:   dirs,
		refreshSilent: true,
		selectPaths:   created,
		clearClip:     clearClip,
		movedRecent:   movedPairs,
		toast:         &ToastNotice{Title: outcomeTitle(lang, titleKey, formatCountDesc(lang, created))},
	})
}

// TrashPaths 默认删除动作：在后台将指定条目移入系统回收站并刷新目录。
// 若当前面板正位于废纸篓/回收站内，则自动转为弹出永久删除二次确认框。
func (s *AppState) TrashPaths(paths []string) {
	p := s.ActivePane()
	if p == nil || len(paths) == 0 {
		return
	}
	if p.IsTrash() {
		s.RequestPermanentDelete(paths)
		return
	}
	paneID := p.ID
	dir := p.Path
	targets := slices.Clone(paths)
	lang := s.Lang

	refreshDirs := collectAffectedDirs(dir, targets)
	for _, d := range refreshDirs {
		s.holdWatchDir(d)
	}

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		defer applog.Recover("trash")
		defer func() {
			for _, d := range refreshDirs {
				s.releaseWatchDir(d)
			}
		}()
		var firstErr error
		var trashed []string
		done := 0
		for _, target := range targets {
			if err := platform.MoveToTrash(target); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			trashed = append(trashed, target)
			done++
		}
		// 只记录一条概要：永久不可逆操作之外，移入回收站也保留可回看的历史。
		logOpSummary(applog.KindTrash, len(targets), done, dir, "", targets, firstErr)
		if firstErr != nil {
			s.enqueueOpResult(opResult{
				paneID:        paneID,
				refreshDirs:   refreshDirs,
				refreshSilent: true,
				removeRecent:  trashed,
				toast:         &ToastNotice{Title: i18n.T(lang, i18n.ToastOpFailed), Desc: firstErr.Error(), IsError: true},
			})
			return
		}
		s.enqueueOpResult(opResult{
			paneID:        paneID,
			refreshDirs:   refreshDirs,
			refreshSilent: true,
			removeRecent:  trashed,
			toast:         &ToastNotice{Title: outcomeTitle(lang, i18n.ToastMovedTrash, formatCountDesc(lang, targets))},
		})
	}()
}

// RequestPermanentDelete 打开永久删除二次确认弹窗（绝不直接绕过确认彻底删盘）。
func (s *AppState) RequestPermanentDelete(paths []string) {
	if len(paths) == 0 {
		return
	}
	s.DeleteConfirmPaths = slices.Clone(paths)
	s.DeleteConfirmNames = s.resolveDisplayNames(paths)
	s.DeleteConfirmOpen = true
}

func (s *AppState) resolveDisplayNames(paths []string) []string {
	names := make([]string, len(paths))
	p := s.ActivePane()
	// 仅虚拟回收站（如 Windows 跨盘聚合回收站 $R* 还原原名）才存在展示名与 filepath.Base 不一致，
	// 普通目录直接取基名，避免在万级大目录删单项时于主线程按全目录长度分配 map。
	var nameMap map[string]string
	if p != nil && p.IsVirtualTrash() && len(p.Visible) > 0 {
		nameMap = make(map[string]string, len(p.Visible))
		for i := range p.Visible {
			nameMap[p.Visible[i].Path] = p.Visible[i].Name
		}
	}
	for i, target := range paths {
		if nameMap != nil {
			if n, ok := nameMap[target]; ok && n != "" {
				names[i] = n
				continue
			}
		}
		names[i] = filepath.Base(target)
	}
	return names
}

// CancelPermanentDelete 关闭永久删除确认弹窗并清空待删列表。
func (s *AppState) CancelPermanentDelete() {
	s.DeleteConfirmOpen = false
	s.DeleteConfirmPaths = nil
	s.DeleteConfirmNames = nil
}

// deleteProgressMinInterval 控制永久删除进度上报的最小间隔：
// 批量选中上千个条目时避免每删一项就入队一次主线程唤醒，拖慢删除本身。
const deleteProgressMinInterval = 80 * time.Millisecond

// ConfirmPermanentDelete 用户确认后在后台执行永久删除并刷新当前目录。
// 删除期间在状态栏显示「正在永久删除…」任务胶囊；单个条目失败不会中断整批，
// 结束后按成功/失败数量汇总提示，并恢复监听驱动的目录刷新。
func (s *AppState) ConfirmPermanentDelete() {
	if len(s.DeleteConfirmPaths) == 0 {
		s.CancelPermanentDelete()
		return
	}
	p := s.ActivePane()
	var paneID uint64
	var dir string
	if p != nil {
		paneID = p.ID
		dir = p.Path
	}
	// CancelPermanentDelete 随后会把两字段置 nil，此处直接接管所有权避免多余切片克隆
	targets := s.DeleteConfirmPaths
	names := s.DeleteConfirmNames
	lang := s.Lang
	s.CancelPermanentDelete()

	// 先登记任务快照再起协程：底栏胶囊在下一帧起即可感知删除正在进行，
	// 永久删除不可恢复，必须避免「点了没反应」的错觉导致用户重复确认。
	// 显示名与基名不同时（Windows 回收站 $R* 还原原名）才按需建立映射，普通目录零分配。
	var displayByBase map[string]string
	for i, target := range targets {
		base := filepath.Base(target)
		if i < len(names) && names[i] != "" && names[i] != base {
			if displayByBase == nil {
				displayByBase = make(map[string]string, len(targets))
			}
			displayByBase[base] = names[i]
		}
	}
	displayName := filepath.Base(targets[0])
	if len(names) > 0 && names[0] != "" {
		displayName = names[0]
	}

	s.nextDeleteID++
	task := DeleteTask{
		ID:        s.nextDeleteID,
		Count:     len(targets),
		Current:   displayName,
		StartedAt: time.Now(),
	}
	s.Deletes = append(s.Deletes, task)
	s.holdWatchDir(dir)

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		defer applog.Recover("delete")
		defer s.releaseWatchDir(dir)

		var lastEmit time.Time
		onProgress := func(prog fsops.DeleteProgress) {
			now := time.Now()
			if prog.Done < prog.Total && !lastEmit.IsZero() && now.Sub(lastEmit) < deleteProgressMinInterval {
				return
			}
			lastEmit = now
			snapshot := task
			snapshot.Done = prog.Done
			if prog.Current != "" {
				if display, ok := displayByBase[prog.Current]; ok {
					snapshot.Current = display
				} else {
					snapshot.Current = prog.Current
				}
			}
			s.enqueueOpResult(opResult{deleteProgress: &snapshot})
		}

		res := fsops.DeletePermanentWithProgress(context.Background(), targets, onProgress)

		// 永久删除不可恢复，日志除了数量还保留前几个条目名，便于用户事后核对。
		logOpSummary(applog.KindDelete, len(targets), res.Deleted, dir, "", names, res.FirstErr)

		var deletedPaths []string
		if res.Deleted > 0 {
			failedSet := make(map[string]struct{}, len(res.Failed))
			for _, f := range res.Failed {
				failedSet[f] = struct{}{}
			}
			deletedPaths = make([]string, 0, res.Deleted)
			for _, tgt := range targets {
				if _, failed := failedSet[tgt]; !failed {
					deletedPaths = append(deletedPaths, tgt)
				}
			}
		}

		out := opResult{
			paneID:         paneID,
			refreshDirs:    collectAffectedDirs(dir, targets),
			refreshSilent:  true,
			deleteTaskDone: task.ID,
			removeRecent:   deletedPaths,
		}
		switch {
		case len(res.Failed) == 0:
			out.toast = &ToastNotice{Title: outcomeTitle(lang, i18n.ToastDeleted, formatCountNamesDesc(lang, names, targets))}
		case res.Deleted == 0:
			out.toast = &ToastNotice{Title: i18n.T(lang, i18n.ToastOpFailed), Desc: res.FirstErr.Error(), IsError: true}
		default:
			out.toast = &ToastNotice{
				Title:   fmt.Sprintf(i18n.T(lang, i18n.ToastDeletedPartial), res.Deleted, len(res.Failed)),
				Desc:    res.FirstErr.Error(),
				IsError: true,
			}
		}
		s.enqueueOpResult(out)
	}()
}

// CanEmptyTrash 返回当前激活面板是否允许触发「清空废纸篓/回收站」：
// 必须位于系统回收站、列表已加载且非空、无读取错误，并且当前没有进行中的永久删除任务。
func (s *AppState) CanEmptyTrash() bool {
	p := s.ActivePane()
	return p != nil && p.IsTrash() && len(p.Entries) > 0 && !p.Loading && p.ErrMsg == "" && len(s.Deletes) == 0
}

// RequestEmptyTrash 打开「清空废纸篓/回收站」二次确认弹窗。
// 绝不直接删除：用户确认后由 ConfirmEmptyTrash 在后台重新枚举回收站真实内容并执行。
func (s *AppState) RequestEmptyTrash() {
	if !s.CanEmptyTrash() {
		return
	}
	// 确认框展示当前快照中的条目数；真正删除时由 fsops 重新枚举真实内容（含过滤/隐藏项）。
	s.EmptyTrashConfirmCount = len(s.ActivePane().Entries)
	s.EmptyTrashConfirmOpen = true
}

// CancelEmptyTrash 关闭清空回收站确认弹窗并重置计数。
func (s *AppState) CancelEmptyTrash() {
	s.EmptyTrashConfirmOpen = false
	s.EmptyTrashConfirmCount = 0
}

// ConfirmEmptyTrash 用户确认后在后台清空回收站。
// 与永久删除一致：先同步登记任务快照并在状态栏展示进度胶囊，期间暂停监听刷新；
// 删除期间回收站目录被重新枚举，逐项上报真实进度，结束后统一静默刷新所有停在回收站的标签页/分栏，
// 并按成功/失败数量汇总 Toast 与操作日志。
func (s *AppState) ConfirmEmptyTrash() {
	if !s.EmptyTrashConfirmOpen {
		return
	}
	p := s.ActivePane()
	if p == nil || !p.IsTrash() || len(s.Deletes) > 0 {
		s.CancelEmptyTrash()
		return
	}
	paneID := p.ID
	dir := p.Path
	displayCount := s.EmptyTrashConfirmCount
	lang := s.Lang
	s.CancelEmptyTrash()

	s.nextDeleteID++
	task := DeleteTask{
		ID:        s.nextDeleteID,
		Count:     displayCount,
		StartedAt: time.Now(),
	}
	s.Deletes = append(s.Deletes, task)
	s.holdWatchDir(dir)

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		defer applog.Recover("emptytrash")
		defer s.releaseWatchDir(dir)

		var lastEmit time.Time
		onProgress := func(prog fsops.DeleteProgress) {
			now := time.Now()
			// 与永久删除保持同一节流节奏，避免大回收站清空时每项都唤醒主线程。
			if prog.Done < prog.Total && !lastEmit.IsZero() && now.Sub(lastEmit) < deleteProgressMinInterval {
				return
			}
			lastEmit = now
			snapshot := task
			if prog.Total > 0 {
				snapshot.Count = prog.Total
			}
			snapshot.Done = prog.Done
			if prog.Current != "" {
				snapshot.Current = prog.Current
			}
			s.enqueueOpResult(opResult{deleteProgress: &snapshot})
		}

		res := fsops.EmptyTrashWithProgress(context.Background(), onProgress)

		logOpSummary(applog.KindDelete, res.Deleted+len(res.Failed), res.Deleted, dir, "", nil, res.FirstErr)

		out := opResult{
			paneID:         paneID,
			refreshDirs:    []string{dir},
			refreshSilent:  true,
			deleteTaskDone: task.ID,
		}
		switch {
		case res.FirstErr == nil && len(res.Failed) == 0:
			if res.Deleted > 0 {
				countDesc := fmt.Sprintf("%d %s", res.Deleted, i18n.T(lang, i18n.ItemsUnit))
				out.toast = &ToastNotice{Title: outcomeTitle(lang, i18n.ToastDeleted, countDesc)}
			}
		case res.Deleted == 0:
			desc := ""
			if res.FirstErr != nil {
				desc = res.FirstErr.Error()
			}
			out.toast = &ToastNotice{Title: i18n.T(lang, i18n.ToastOpFailed), Desc: desc, IsError: true}
		default:
			desc := ""
			if res.FirstErr != nil {
				desc = res.FirstErr.Error()
			}
			out.toast = &ToastNotice{
				Title:   fmt.Sprintf(i18n.T(lang, i18n.ToastDeletedPartial), res.Deleted, len(res.Failed)),
				Desc:    desc,
				IsError: true,
			}
		}
		s.enqueueOpResult(out)
	}()
}

// EjectVolume 在后台异步弹出指定的磁盘卷/DMG 镜像：
// 若当前有标签页正位于该卷内部目录，先自动将其退回主目录避免句柄占用；完成后刷新侧边栏卷列表。
func (s *AppState) EjectVolume(volumePath string) {
	clean := filepath.Clean(volumePath)
	if clean == "" || clean == platform.RootDir() {
		return
	}
	// 先把停留在目标卷内的所有面板导航回主目录，避免本应用占用导致弹出失败或视图失效
	for _, tb := range s.Tabs {
		for _, p := range tb.Panes {
			if isPathSameOrUnder(p.Path, clean) {
				s.navigatePane(p, s.HomeDir)
			}
		}
	}
	lang := s.Lang

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		err := platform.EjectVolume(clean)
		vols := platform.Volumes()
		if err != nil {
			s.enqueueOpResult(opResult{
				volumes: &vols,
				toast:   &ToastNotice{Title: i18n.T(lang, i18n.ToastEjectFailed), Desc: err.Error(), IsError: true},
			})
			return
		}
		s.enqueueOpResult(opResult{
			volumes: &vols,
		})
	}()
}

// isPathSameOrUnder 判断 target 是否等于 base 或位于 base 子树内。
func isPathSameOrUnder(target, base string) bool {
	target = filepath.Clean(target)
	base = filepath.Clean(base)
	if target == base {
		return true
	}
	sep := string(filepath.Separator)
	if !strings.HasSuffix(base, sep) {
		base += sep
	}
	return strings.HasPrefix(target, base)
}

// OpenTrash 在应用内打开系统废纸篓/回收站：
// macOS 直接导航进入 ~/.Trash；Windows 导航进入虚拟路径 zfm://trash 以聚合浏览各盘 $Recycle.Bin。
func (s *AppState) OpenTrash() {
	if dir := platform.TrashDir(); dir != "" {
		s.NavigateCurrent(dir)
		return
	}
	s.OpenTrashExternal()
}

// OpenTrashInNewTab 在新建标签页中打开系统废纸篓/回收站，语义与 OpenTrash 一致。
func (s *AppState) OpenTrashInNewTab() {
	if dir := platform.TrashDir(); dir != "" {
		s.NewTab(dir)
		return
	}
	s.OpenTrashExternal()
}

// OpenTrashExternal 调用系统自带文件管理器（macOS 访达 / Windows 资源管理器）打开废纸篓/回收站。
func (s *AppState) OpenTrashExternal() {
	lang := s.Lang
	if err := platform.OpenTrashExternal(); err != nil {
		s.pushToast(i18n.T(lang, i18n.ToastOpFailed), err.Error(), true)
	}
}

// OpenFullDiskAccessSettings 跳转至 macOS「系统设置 → 隐私与安全性 → 完全磁盘访问权限」。
func (s *AppState) OpenFullDiskAccessSettings() {
	lang := s.Lang
	if err := platform.OpenFullDiskAccessSettings(); err != nil {
		s.pushToast(i18n.T(lang, i18n.ToastOpFailed), err.Error(), true)
	}
}

// OpenIn 使用指定的外部应用（访达/资源管理器、终端、VS Code、Zed）在后台异步打开目标目录。
// dirPath 为空时默认作用于当前激活面板所在目录。
func (s *AppState) OpenIn(target platform.OpenInTarget, dirPath string) {
	if dirPath == "" {
		p := s.ActivePane()
		if p == nil || p.Path == "" {
			return
		}
		dirPath = p.Path
	}
	lang := s.Lang
	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		if err := platform.OpenDirIn(target, dirPath); err != nil {
			s.pushToast(i18n.T(lang, i18n.ToastOpFailed), err.Error(), true)
		}
	}()
}

// WaitAllAsync 等待所有后台扫描与文件操作（含后续触发的目录刷新）完全落地，供单测精准同步。
func (s *AppState) WaitAllAsync() {
	for {
		s.loadGroup.Wait()
		if !s.DrainAsync() {
			break
		}
	}
}

func (s *AppState) applyOpResult(op opResult) {
	if op.clearClip {
		s.Clipboard = ClipboardState{}
		clear(s.cutSet)
	}
	if op.deleteProgress != nil {
		s.upsertDeleteTask(*op.deleteProgress)
	}
	if op.deleteTaskDone != 0 {
		s.removeDeleteTask(op.deleteTaskDone)
	}
	if op.volumes != nil {
		s.applyVolumes(*op.volumes)
	}
	if op.openInTargets != nil {
		changed := !slices.Equal(s.OpenInTargets, *op.openInTargets) || !maps.Equal(s.OpenInIconPaths, op.openInIconPaths)
		s.OpenInTargets = *op.openInTargets
		s.OpenInIconPaths = op.openInIconPaths
		if changed || (s.MenuAppsVersion == 0 && len(op.openInIconPaths) > 0) {
			s.MenuAppsVersion++
		}
	}
	if op.installedApps != nil {
		changed := !slices.Equal(s.InstalledApps, *op.installedApps)
		s.InstalledApps = *op.installedApps
		if changed || (s.MenuAppsVersion == 0 && len(s.InstalledApps) > 0) {
			s.MenuAppsVersion++
		}
	}
	if op.openWithIconsDirty {
		s.MenuAppsVersion++
	}
	if op.properties != nil {
		s.applyPropertiesResult(*op.properties)
	}
	if op.archiveInspect != nil {
		s.applyArchiveInspectResult(*op.archiveInspect)
	}
	if op.systemFileViewer != nil {
		s.applySystemFileViewer(*op.systemFileViewer)
	}
	if op.externalOpen != nil {
		s.applyExternalOpens(op.externalOpen.targets, false)
		s.toastMissingExternalOpens(op.externalOpen.missing)
	}
	if op.viewerTrash != nil {
		s.applyImageViewerTrashResult(*op.viewerTrash)
	}
	if op.viewerOCR != nil {
		s.applyImageViewerOCRResult(*op.viewerOCR)
	}
	if op.conflict != nil {
		s.TransferConflict = *op.conflict
	}
	if op.bookmarkAvailability != nil {
		for i := range s.Bookmarks {
			if exists, ok := op.bookmarkAvailability[s.Bookmarks[i].ID]; ok {
				s.Bookmarks[i].Missing = !exists
			}
		}
	}
	if op.recordRecent != "" {
		s.RecordRecentFile(op.recordRecent)
	}
	if op.renameRecent != nil {
		s.RenameRecentPath(op.renameRecent[0], op.renameRecent[1])
	}
	for _, pair := range op.movedRecent {
		s.RenameRecentPath(pair[0], pair[1])
	}
	if len(op.removeRecent) > 0 {
		s.removeRecentByDeletedPaths(op.removeRecent)
	}
	if op.toast != nil {
		s.asyncMu.Lock()
		s.toasts = append(s.toasts, *op.toast)
		s.asyncMu.Unlock()
	}
	if p := s.findPane(op.paneID); p != nil {
		if len(op.selectPaths) > 0 {
			p.PendingSelectPaths = op.selectPaths
			p.PendingSelectPath = ""
		} else if op.selectPath != "" {
			p.PendingSelectPath = op.selectPath
			p.PendingSelectPaths = nil
		}
		if op.renamePath != "" {
			p.PendingRenamePath = op.renamePath
		}
		if len(op.refreshDirs) == 0 {
			s.flushDeferredSilent(p)
		}
	}
	// 刷新所有正在浏览受影响目录的标签页，保持多 Tab 视图一致
	for _, dir := range op.refreshDirs {
		if dir == "" {
			continue
		}
		clean := platform.CleanPath(dir)
		for _, tb := range s.Tabs {
			for _, p := range tb.Panes {
				if p.Path == clean {
					// 无进度可展示的收尾刷新走静默路径：不置 Loading、不清空旧快照，
					// 大目录删除结束后不会出现一次全表重绘的突兀感。
					if op.refreshSilent {
						s.triggerSilentLoad(p)
						continue
					}
					s.triggerLoad(p)
				}
			}
		}
	}
}

func (s *AppState) applyPendingFocus(p *PaneState) {
	targetSelect := p.PendingSelectPath
	targetSelects := p.PendingSelectPaths
	targetRename := p.PendingRenamePath
	p.PendingSelectPath = ""
	p.PendingSelectPaths = nil
	p.PendingRenamePath = ""

	if targetSelect == "" && len(targetSelects) == 0 && targetRename == "" {
		return
	}

	var wantSet map[string]struct{}
	if len(targetSelects) > 0 {
		wantSet = make(map[string]struct{}, len(targetSelects))
		for _, tp := range targetSelects {
			if tp != "" {
				wantSet[tp] = struct{}{}
			}
		}
	}

	firstIdx := -1
	var matched []string
	for i, e := range p.Visible {
		isMatch := false
		if targetSelect != "" && e.Path == targetSelect {
			isMatch = true
		}
		if wantSet != nil {
			if _, ok := wantSet[e.Path]; ok {
				isMatch = true
			}
		}
		if isMatch {
			if firstIdx < 0 {
				firstIdx = i
			}
			matched = append(matched, e.Path)
		}
		if targetRename != "" && e.Path == targetRename {
			firstIdx = i
			p.RenamingPath = e.Path
			p.RenameInput = e.Name
			p.FocusRename = true
			if !isMatch {
				matched = append(matched, e.Path)
			}
		}
	}
	if firstIdx >= 0 {
		p.SelectedRow = firstIdx
		p.SelectSyncPaths = matched
	}
}

// toastObjectMaxRunes 限制结果提示中单个文件名的展示长度；超出时保留首尾、
// 中间以「…」代替，避免超长文件名把底部 Toast 横向撑满。
const toastObjectMaxRunes = 32

// outcomeTitle 组装单行结果提示的标题：动作文案 + 对象（文件名或「N 个项目」）。
// MyGo 的 Toast 仅在 Description 非空时排两行，因此这里只填 Title 即可保持单行。
func outcomeTitle(lang i18n.Lang, key i18n.Key, object string) string {
	return fmt.Sprintf(i18n.T(lang, key), object)
}

func formatCountDesc(lang i18n.Lang, paths []string) string {
	if len(paths) == 1 {
		return formatToastName(filepath.Base(paths[0]))
	}
	return fmt.Sprintf("%d %s", len(paths), i18n.T(lang, i18n.ItemsUnit))
}

func formatCountNamesDesc(lang i18n.Lang, names, paths []string) string {
	if len(paths) == 1 {
		if len(names) == 1 && names[0] != "" {
			return formatToastName(names[0])
		}
		return formatToastName(filepath.Base(paths[0]))
	}
	return fmt.Sprintf("%d %s", len(paths), i18n.T(lang, i18n.ItemsUnit))
}

// formatToastName 对过长的文件名做中间省略：保留开头与结尾，扩展名因位于尾部而自然保留。
// 例如 "zfile-2024-annual-report-final-version-very-long-name.jpg"
// 会变成 "zfile-2024-annu…ry-long-name.jpg"。
func formatToastName(name string) string {
	runes := []rune(name)
	if len(runes) <= toastObjectMaxRunes {
		return name
	}
	// 省略号占 1 个字符，剩余宽度由首尾平分。
	head := (toastObjectMaxRunes - 1) / 2
	tail := toastObjectMaxRunes - 1 - head
	return string(runes[:head]) + "…" + string(runes[len(runes)-tail:])
}

// collectAffectedDirs 汇总删除操作后需要刷新的目录列表：
// 普通目录只需刷新当前目录；在「最近打开」等跨目录虚拟视图中删除文件时，
// 还需顺手纳入被删文件的父目录，保证其它分栏或标签页同步更新。
func collectAffectedDirs(currentDir string, targets []string) []string {
	dirs := make([]string, 0, 1+len(targets))
	if currentDir != "" {
		dirs = append(dirs, currentDir)
	}
	if !platform.IsRecentPath(currentDir) {
		return dirs
	}
	for _, tgt := range targets {
		parent := filepath.Dir(platform.CleanPath(tgt))
		if parent == "" || platform.IsVirtualPath(parent) || slices.Contains(dirs, parent) {
			continue
		}
		dirs = append(dirs, parent)
	}
	return dirs
}
