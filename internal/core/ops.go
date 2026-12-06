package core

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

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

type opResult struct {
	paneID      uint64
	refreshDirs []string
	selectPath  string
	renamePath  string
	clearClip   bool
	toast       *ToastNotice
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
	s.asyncMu.Lock()
	s.toasts = append(s.toasts, ToastNotice{Title: title, Desc: desc, IsError: isErr})
	wake := s.onWake
	s.asyncMu.Unlock()
	if wake != nil {
		wake()
	}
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
	if p == nil {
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
	if p == nil {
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
	if p == nil || path == "" {
		return
	}
	p.EditingPath = false
	p.RenamingPath = path
	p.RenameInput = currentName
	p.FocusRename = true
}

// CancelRename 取消当前面板的行内重命名。
func (s *AppState) CancelRename() {
	if p := s.ActivePane(); p != nil {
		p.RenamingPath = ""
		p.RenameInput = ""
		p.FocusRename = false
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
			paneID:      paneID,
			refreshDirs: []string{dir},
			selectPath:  newPath,
			toast:       &ToastNotice{Title: i18n.T(lang, i18n.ToastRenamed), Desc: filepath.Base(newPath)},
		})
	}()
}

// CopyPaths 将选中路径写入应用剪贴板（复制模式）。
func (s *AppState) CopyPaths(paths []string) {
	if len(paths) == 0 {
		return
	}
	s.Clipboard = ClipboardState{
		Paths: slices.Clone(paths),
		Cut:   false,
	}
	s.pushToast(i18n.T(s.Lang, i18n.ToastCopied), formatCountDesc(s.Lang, paths), false)
}

// CutPaths 将选中路径写入应用剪贴板（剪切模式）。
func (s *AppState) CutPaths(paths []string) {
	if len(paths) == 0 {
		return
	}
	s.Clipboard = ClipboardState{
		Paths: slices.Clone(paths),
		Cut:   true,
	}
	s.pushToast(i18n.T(s.Lang, i18n.ToastCut), formatCountDesc(s.Lang, paths), false)
}

// PasteIntoCurrent 将剪贴板条目异步复制或移动到当前激活面板所在目录。
func (s *AppState) PasteIntoCurrent() {
	p := s.ActivePane()
	if p == nil || !s.Clipboard.HasItems() {
		return
	}
	paneID := p.ID
	destDir := p.Path
	sources := slices.Clone(s.Clipboard.Paths)
	cut := s.Clipboard.Cut
	lang := s.Lang

	// 收集需要同步刷新的目录（目标目录 + 剪切源目录）
	dirs := []string{destDir}
	if cut {
		for _, src := range sources {
			d := filepath.Dir(src)
			if !slices.Contains(dirs, d) {
				dirs = append(dirs, d)
			}
		}
	}

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		created, err := fsops.CopyOrMove(context.Background(), sources, destDir, cut)
		if err != nil {
			s.enqueueOpResult(opResult{
				paneID:      paneID,
				refreshDirs: dirs,
				toast:       &ToastNotice{Title: i18n.T(lang, i18n.ToastOpFailed), Desc: err.Error(), IsError: true},
			})
			return
		}
		var first string
		if len(created) > 0 {
			first = created[0]
		}
		s.enqueueOpResult(opResult{
			paneID:      paneID,
			refreshDirs: dirs,
			selectPath:  first,
			clearClip:   cut,
			toast:       &ToastNotice{Title: i18n.T(lang, i18n.ToastPasted), Desc: formatCountDesc(lang, created)},
		})
	}()
}

// TrashPaths 默认删除动作：在后台将指定条目移入系统回收站并刷新目录。
func (s *AppState) TrashPaths(paths []string) {
	p := s.ActivePane()
	if p == nil || len(paths) == 0 {
		return
	}
	paneID := p.ID
	dir := p.Path
	targets := slices.Clone(paths)
	lang := s.Lang

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		var firstErr error
		for _, target := range targets {
			if err := platform.MoveToTrash(target); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if firstErr != nil {
			s.enqueueOpResult(opResult{
				paneID:      paneID,
				refreshDirs: []string{dir},
				toast:       &ToastNotice{Title: i18n.T(lang, i18n.ToastOpFailed), Desc: firstErr.Error(), IsError: true},
			})
			return
		}
		s.enqueueOpResult(opResult{
			paneID:      paneID,
			refreshDirs: []string{dir},
			toast:       &ToastNotice{Title: i18n.T(lang, i18n.ToastMovedTrash), Desc: formatCountDesc(lang, targets)},
		})
	}()
}

// RequestPermanentDelete 打开永久删除二次确认弹窗（绝不直接绕过确认彻底删盘）。
func (s *AppState) RequestPermanentDelete(paths []string) {
	if len(paths) == 0 {
		return
	}
	s.DeleteConfirmPaths = slices.Clone(paths)
	s.DeleteConfirmOpen = true
}

// CancelPermanentDelete 关闭永久删除确认弹窗并清空待删列表。
func (s *AppState) CancelPermanentDelete() {
	s.DeleteConfirmOpen = false
	s.DeleteConfirmPaths = nil
}

// ConfirmPermanentDelete 用户确认后在后台执行永久删除并刷新当前目录。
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
	targets := slices.Clone(s.DeleteConfirmPaths)
	lang := s.Lang
	s.CancelPermanentDelete()

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		if err := fsops.DeletePermanent(context.Background(), targets); err != nil {
			s.enqueueOpResult(opResult{
				paneID:      paneID,
				refreshDirs: []string{dir},
				toast:       &ToastNotice{Title: i18n.T(lang, i18n.ToastOpFailed), Desc: err.Error(), IsError: true},
			})
			return
		}
		s.enqueueOpResult(opResult{
			paneID:      paneID,
			refreshDirs: []string{dir},
			toast:       &ToastNotice{Title: i18n.T(lang, i18n.ToastDeleted), Desc: formatCountDesc(lang, targets)},
		})
	}()
}

// OpenTrash 打开系统废纸篓：macOS 直接导航进入 ~/.Trash，Windows 调用系统回收站壳目录。
func (s *AppState) OpenTrash() {
	if dir := platform.TrashDir(); dir != "" {
		s.NavigateCurrent(dir)
		return
	}
	_ = platform.OpenDefault("shell:RecycleBinFolder")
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
	}
	if op.toast != nil {
		s.asyncMu.Lock()
		s.toasts = append(s.toasts, *op.toast)
		s.asyncMu.Unlock()
	}
	if p := s.findPane(op.paneID); p != nil {
		if op.selectPath != "" {
			p.PendingSelectPath = op.selectPath
		}
		if op.renamePath != "" {
			p.PendingRenamePath = op.renamePath
		}
	}
	// 刷新所有正在浏览受影响目录的标签页，保持多 Tab 视图一致
	for _, dir := range op.refreshDirs {
		if dir == "" {
			continue
		}
		clean := filepath.Clean(dir)
		for _, tb := range s.Tabs {
			for _, p := range tb.Panes {
				if p.Path == clean {
					s.triggerLoad(p)
				}
			}
		}
	}
}

func (s *AppState) applyPendingFocus(p *PaneState) {
	targetSelect := p.PendingSelectPath
	targetRename := p.PendingRenamePath
	p.PendingSelectPath = ""
	p.PendingRenamePath = ""

	if targetSelect == "" && targetRename == "" {
		return
	}
	for i, e := range p.Visible {
		if targetSelect != "" && e.Path == targetSelect {
			p.SelectedRow = i
		}
		if targetRename != "" && e.Path == targetRename {
			p.SelectedRow = i
			p.RenamingPath = e.Path
			p.RenameInput = e.Name
			p.FocusRename = true
		}
	}
}

func formatCountDesc(lang i18n.Lang, paths []string) string {
	if len(paths) == 1 {
		return filepath.Base(paths[0])
	}
	return fmt.Sprintf("%d %s", len(paths), i18n.T(lang, i18n.ItemsUnit))
}
