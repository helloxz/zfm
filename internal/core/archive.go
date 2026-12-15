package core

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"zfm/internal/applog"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
)

// ArchivePreviewSession 保存压缩包预览弹窗的纯业务状态（不持有任何 UI 控件）。
// 目录扫描与索引构建均在后台 goroutine 完成，渲染帧仅 O(1) 读取 CurrentNodes 切片。
type ArchivePreviewSession struct {
	Open        bool
	PaneID      uint64 // 发起预览的面板 ID，供解压完成后自动选中产物
	ArchivePath string
	ArchiveName string
	ParentDir   string // 压缩包所在目录
	InTrash     bool   // 位于系统废纸篓内时禁止直接解压到当前目录
	Format      fsops.ArchiveFormat
	ArchiveSize int64
	SizeText    string

	Loading      bool
	ErrMsg       string
	Index        *fsops.ArchiveIndex
	CurrentDir   string              // 当前浏览的包内相对路径（"" 表示根目录）
	Breadcrumbs  []string            // CurrentDir 拆分后的路径段，供面包屑直接渲染
	CurrentNodes []fsops.ArchiveNode // 当前层级的预排序节点切片
	// Selected 保存当前目录下用户勾选的包内相对路径集合；切换目录或关闭弹窗时立即清空，避免误提取。
	Selected map[string]struct{}

	// Version 每次打开、加载完成或切换目录时递增，供 UI 复位列表滚动偏移。
	Version uint64

	seq    uint64
	cancel context.CancelFunc
}

// SelectedCount 返回当前目录下已勾选的条目数量。
func (sess *ArchivePreviewSession) SelectedCount() int {
	return len(sess.Selected)
}

// IsSelected 返回指定包内相对路径是否处于勾选态。
func (sess *ArchivePreviewSession) IsSelected(relPath string) bool {
	if len(sess.Selected) == 0 {
		return false
	}
	_, ok := sess.Selected[relPath]
	return ok
}

// AllCurrentSelected 返回当前目录是否非空且所有条目均已被勾选。
func (sess *ArchivePreviewSession) AllCurrentSelected() bool {
	if len(sess.CurrentNodes) == 0 || len(sess.Selected) < len(sess.CurrentNodes) {
		return false
	}
	for i := range sess.CurrentNodes {
		if _, ok := sess.Selected[sess.CurrentNodes[i].Path]; !ok {
			return false
		}
	}
	return true
}

// CanExtract 返回当前弹窗状态下是否允许触发解压操作。
// 当流式压缩包超过 256 MB 预览上限（Index.TooLarge）时仍返回 true，保证用户可直接解压。
func (sess *ArchivePreviewSession) CanExtract() bool {
	if !sess.Open || sess.ArchivePath == "" || sess.InTrash || sess.Loading || sess.ErrMsg != "" {
		return false
	}
	if sess.Index != nil && sess.Index.Encrypted {
		return false
	}
	return true
}

// archiveInspectResult 是后台压缩包目录扫描完成的一次快照。
type archiveInspectResult struct {
	seq   uint64
	index *fsops.ArchiveIndex
	err   error
}

// OpenArchivePreview 打开压缩包预览弹窗并在后台扫描其目录结构（不解压正文）。
func (s *AppState) OpenArchivePreview(pane *PaneState, entry fsops.Entry) {
	if !fsops.CanPreviewArchiveEntry(entry) {
		return
	}
	if pane != nil && pane.IsVirtualTrash() {
		return
	}

	s.CloseArchivePreview()

	sess := &s.ArchivePreview
	sess.Open = true
	if pane != nil {
		sess.PaneID = pane.ID
		sess.InTrash = pane.IsTrash()
	}
	sess.ArchivePath = entry.Path
	sess.ArchiveName = entry.Name
	if sess.ArchiveName == "" {
		sess.ArchiveName = filepath.Base(entry.Path)
	}
	sess.ParentDir = filepath.Dir(entry.Path)
	sess.Format = fsops.DetectArchiveFormat(sess.ArchiveName)
	sess.ArchiveSize = entry.Size
	if entry.SizeText != "" && entry.SizeText != "--" {
		sess.SizeText = entry.SizeText
	} else {
		sess.SizeText = fsops.FormatSize(entry.Size)
	}
	sess.Loading = true
	sess.Version++

	sess.seq++
	seq := sess.seq
	target := entry.Path
	ctx, cancel := context.WithCancel(context.Background())
	sess.cancel = cancel

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		idx, err := fsops.InspectArchive(ctx, target)
		if ctx.Err() != nil {
			// 弹窗已关闭或切换了目标，放弃结果，不再唤醒主线程。
			return
		}
		s.enqueueOpResult(opResult{
			archiveInspect: &archiveInspectResult{
				seq:   seq,
				index: idx,
				err:   err,
			},
		})
	}()
}

// CloseArchivePreview 关闭压缩包预览弹窗，立即取消在途扫描并释放目录索引内存。
func (s *AppState) CloseArchivePreview() {
	sess := &s.ArchivePreview
	if !sess.Open && sess.cancel == nil && sess.Index == nil && sess.ArchivePath == "" {
		return
	}
	if sess.cancel != nil {
		sess.cancel()
		sess.cancel = nil
	}
	sess.seq++
	sess.Open = false
	sess.PaneID = 0
	sess.ArchivePath = ""
	sess.ArchiveName = ""
	sess.ParentDir = ""
	sess.InTrash = false
	sess.Format = fsops.ArchiveFormatNone
	sess.ArchiveSize = 0
	sess.SizeText = ""
	sess.Loading = false
	sess.ErrMsg = ""
	sess.Index = nil
	sess.CurrentDir = ""
	sess.Breadcrumbs = nil
	sess.CurrentNodes = nil
	sess.Selected = nil
	sess.Version++
}

// applyArchiveInspectResult 在主 UI 线程应用后台压缩包扫描结果；过期结果静默丢弃。
func (s *AppState) applyArchiveInspectResult(res archiveInspectResult) {
	sess := &s.ArchivePreview
	if !sess.Open || res.seq != sess.seq {
		return
	}
	sess.Loading = false
	sess.cancel = nil
	if res.err != nil {
		sess.ErrMsg = res.err.Error()
		sess.Index = nil
		sess.CurrentDir = ""
		sess.Breadcrumbs = nil
		sess.CurrentNodes = nil
		sess.Version++
		return
	}
	sess.ErrMsg = ""
	sess.Index = res.index
	if res.index != nil {
		sess.ArchiveSize = res.index.ArchiveSize
		sess.SizeText = fsops.FormatSize(res.index.ArchiveSize)
		sess.CurrentDir = ""
		sess.Breadcrumbs = nil
		if !res.index.TooLarge {
			sess.CurrentNodes = res.index.Children[""]
		} else {
			sess.CurrentNodes = nil
		}
	}
	sess.Version++
	// 扫描成功才算真正打开压缩包，与文本编辑器“加载成功后才记录”保持一致：
	// 损坏/无法读取而停在错误态的不污染「最近打开」；超预览上限与加密包仍算成功预览。
	// RecordRecentFile 内部已过滤废纸篓与虚拟路径，并负责去重置顶与刷新最近打开视图。
	s.RecordRecentFile(sess.ArchivePath)
}

// ArchiveNavigateDir 将预览弹窗切换到压缩包内指定相对目录（空字符串表示根目录）。
func (s *AppState) ArchiveNavigateDir(relPath string) {
	sess := &s.ArchivePreview
	if !sess.Open || sess.Index == nil || sess.Index.TooLarge {
		return
	}
	clean := strings.Trim(relPath, "/")
	if clean == sess.CurrentDir {
		return
	}
	sess.CurrentDir = clean
	if clean == "" {
		sess.Breadcrumbs = nil
	} else {
		sess.Breadcrumbs = strings.Split(clean, "/")
	}
	sess.CurrentNodes = sess.Index.Children[clean]
	// 切换包内目录时自动清空勾选，保证所见即所得，防止遗忘其它层级勾选项而误提取。
	sess.Selected = nil
	sess.Version++
}

// ArchiveToggleSelect 切换当前目录下单个条目的勾选状态。
func (s *AppState) ArchiveToggleSelect(relPath string) {
	sess := &s.ArchivePreview
	if !sess.Open || sess.Index == nil || sess.Index.TooLarge || relPath == "" {
		return
	}
	if sess.Selected == nil {
		sess.Selected = make(map[string]struct{}, 4)
	}
	if _, ok := sess.Selected[relPath]; ok {
		delete(sess.Selected, relPath)
		if len(sess.Selected) == 0 {
			sess.Selected = nil
		}
	} else {
		sess.Selected[relPath] = struct{}{}
	}
}

// ArchiveToggleSelectAll 在当前目录全选与清空勾选之间切换。
func (s *AppState) ArchiveToggleSelectAll() {
	sess := &s.ArchivePreview
	if !sess.Open || sess.Index == nil || sess.Index.TooLarge || len(sess.CurrentNodes) == 0 {
		return
	}
	if sess.AllCurrentSelected() {
		sess.Selected = nil
		return
	}
	next := make(map[string]struct{}, len(sess.CurrentNodes))
	for i := range sess.CurrentNodes {
		next[sess.CurrentNodes[i].Path] = struct{}{}
	}
	sess.Selected = next
}

// ArchiveClearSelection 清空当前目录已勾选的压缩包条目。
func (s *AppState) ArchiveClearSelection() {
	s.ArchivePreview.Selected = nil
}

// ArchiveGoUp 从当前包内子目录返回上一级目录；已在根目录时返回 false。
func (s *AppState) ArchiveGoUp() bool {
	sess := &s.ArchivePreview
	if !sess.Open || sess.CurrentDir == "" {
		return false
	}
	idx := strings.LastIndexByte(sess.CurrentDir, '/')
	if idx < 0 {
		s.ArchiveNavigateDir("")
	} else {
		s.ArchiveNavigateDir(sess.CurrentDir[:idx])
	}
	return true
}

// ExtractCurrentArchive 触发当前预览压缩包的整包后台解压任务，并立即关闭预览弹窗释放索引内存。
// intoSubfolder=true 时在压缩包所在目录新建不冲突的同名文件夹；false 时直接解压到当前目录。
func (s *AppState) ExtractCurrentArchive(intoSubfolder bool) {
	sess := &s.ArchivePreview
	if !sess.Open || sess.ArchivePath == "" {
		return
	}
	if sess.Index != nil && sess.Index.Encrypted {
		s.pushToast(i18n.T(s.Lang, i18n.ToastExtractEncrypted), "", true)
		return
	}
	if !sess.CanExtract() {
		return
	}

	archivePath := sess.ArchivePath
	archiveName := sess.ArchiveName
	destDir := sess.ParentDir
	paneID := sess.PaneID
	lang := s.Lang

	// 立即关闭弹窗并释放目录树内存，解压交由后台协程与底部状态栏进度胶囊接管。
	s.CloseArchivePreview()
	s.extractArchiveAsync(paneID, archivePath, archiveName, destDir, intoSubfolder, nil, "", lang)
}

// ExtractSelectedArchive 提取当前目录下已勾选的条目，并立即关闭预览弹窗转交后台执行。
// 若当前未勾选任何项，自动回退为整包解压。
func (s *AppState) ExtractSelectedArchive(intoSubfolder bool) {
	sess := &s.ArchivePreview
	if !sess.Open || sess.ArchivePath == "" {
		return
	}
	if len(sess.Selected) == 0 {
		s.ExtractCurrentArchive(intoSubfolder)
		return
	}
	if sess.Index != nil && sess.Index.Encrypted {
		s.pushToast(i18n.T(s.Lang, i18n.ToastExtractEncrypted), "", true)
		return
	}
	if !sess.CanExtract() {
		return
	}

	paths := make([]string, 0, len(sess.Selected))
	for i := range sess.CurrentNodes {
		p := sess.CurrentNodes[i].Path
		if _, ok := sess.Selected[p]; ok {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return
	}

	archivePath := sess.ArchivePath
	archiveName := sess.ArchiveName
	destDir := sess.ParentDir
	paneID := sess.PaneID
	lang := s.Lang
	itemLabel := ""
	if len(paths) == 1 {
		itemLabel = filepath.Base(paths[0])
	}

	s.CloseArchivePreview()
	s.extractArchiveAsync(paneID, archivePath, archiveName, destDir, intoSubfolder, &fsops.ExtractFilter{
		Paths: paths,
	}, itemLabel, lang)
}

// ExtractSingleArchiveEntry 右键提取压缩包内单个文件或文件夹到当前目录（保持压缩包内原有目录结构）。
// 提取时保持预览弹窗打开，方便用户继续查看并按需提取其它条目。
func (s *AppState) ExtractSingleArchiveEntry(relPath string) {
	sess := &s.ArchivePreview
	if !sess.Open || sess.ArchivePath == "" || relPath == "" {
		return
	}
	if sess.Index != nil && sess.Index.Encrypted {
		s.pushToast(i18n.T(s.Lang, i18n.ToastExtractEncrypted), "", true)
		return
	}
	if !sess.CanExtract() {
		return
	}

	itemName := filepath.Base(relPath)
	s.extractArchiveAsync(
		sess.PaneID,
		sess.ArchivePath,
		sess.ArchiveName,
		sess.ParentDir,
		false,
		&fsops.ExtractFilter{
			Paths: []string{relPath},
		},
		itemName,
		s.Lang,
	)
}

func (s *AppState) extractArchiveAsync(
	paneID uint64,
	archivePath, archiveName, destDir string,
	intoSubfolder bool,
	filter *fsops.ExtractFilter,
	itemLabel string,
	lang i18n.Lang,
) {
	taskTitle := archivePath
	if itemLabel != "" {
		taskTitle = itemLabel
	}
	taskID, ctx, finish := s.beginExtractTask(taskTitle, destDir)
	speed := newTransferSpeedTracker()

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		defer finish()

		res, err := fsops.ExtractArchiveWithFilter(ctx, archivePath, destDir, intoSubfolder, filter, func(prog fsops.TransferProgress) {
			bps := speed.Sample(prog.DoneBytes)
			s.updateTransferTask(taskID, prog, bps)
		})

		srcDir := filepath.Dir(archivePath)
		logDest := destDir
		if res.DestDir != "" {
			logDest = res.DestDir
		}
		logName := archiveName
		if itemLabel != "" {
			logName = itemLabel
		}

		switch {
		case errors.Is(err, context.Canceled):
			applog.Op(applog.KindExtract, 1, 0, srcDir, logDest, []string{logName}, err)
			s.enqueueOpResult(opResult{
				paneID:        paneID,
				refreshDirs:   []string{destDir},
				refreshSilent: true,
				toast: &ToastNotice{
					Title: i18n.T(lang, i18n.ToastExtractCanceled),
					Desc:  logName,
				},
			})

		case errors.Is(err, fsops.ErrArchiveEncrypted):
			applog.Op(applog.KindExtract, 1, 0, srcDir, logDest, []string{logName}, err)
			s.enqueueOpResult(opResult{
				paneID:        paneID,
				refreshDirs:   []string{destDir},
				refreshSilent: true,
				toast: &ToastNotice{
					Title:   i18n.T(lang, i18n.ToastExtractEncrypted),
					Desc:    logName,
					IsError: true,
				},
			})

		case err != nil:
			applog.Op(applog.KindExtract, 1, 0, srcDir, logDest, []string{logName}, err)
			s.enqueueOpResult(opResult{
				paneID:        paneID,
				refreshDirs:   []string{destDir},
				refreshSilent: true,
				toast: &ToastNotice{
					Title:   i18n.T(lang, i18n.ToastExtractFailed),
					Desc:    err.Error(),
					IsError: true,
				},
			})

		default:
			applog.Op(applog.KindExtract, 1, 1, srcDir, logDest, []string{logName}, nil)
			desc := filepath.Base(logDest)
			toastTitle := fmt.Sprintf(i18n.T(lang, i18n.ToastExtracted), archiveName)
			if itemLabel != "" {
				toastTitle = fmt.Sprintf(i18n.T(lang, i18n.ToastExtractedItem), itemLabel)
			}
			s.enqueueOpResult(opResult{
				paneID:        paneID,
				refreshDirs:   []string{destDir},
				refreshSilent: true,
				selectPaths:   res.CreatedPaths,
				toast: &ToastNotice{
					Title: toastTitle,
					Desc:  desc,
				},
			})
		}
	}()
}
