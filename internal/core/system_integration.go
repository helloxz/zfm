package core

import (
	"errors"

	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// systemFileViewerResult 汇总一次「系统文件查看器接管」状态读取或改写的结果，回传主线程应用。
type systemFileViewerResult struct {
	supported bool
	enabled   bool
	silent    bool // 静默同步（启动时读取），不弹提示
	err       error
}

// RefreshSystemFileViewerAsync 在后台读取系统当前的文件查看器接管状态。
// 以系统实际状态为准：用户可能在访达「显示简介 → 打开方式」里改回访达，因此不落盘缓存。
func (s *AppState) RefreshSystemFileViewerAsync() {
	s.asyncMu.Lock()
	if s.finderLoading {
		s.asyncMu.Unlock()
		return
	}
	s.finderLoading = true
	s.asyncMu.Unlock()

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		res := systemFileViewerResult{
			supported: platform.SystemFileViewerSupported(),
			silent:    true,
		}
		if enabled, err := platform.IsSystemFileViewerTakenOver(); err == nil {
			res.enabled = enabled
		}
		s.enqueueSystemFileViewer(res)
	}()
}

// SetSystemFileViewerTakeOver 接管或还原系统「打开文件夹 / 在访达中显示」的默认目标。
// 改写系统偏好属于阻塞型系统调用，因此在后台 goroutine 执行，零阻塞 UI 线程。
func (s *AppState) SetSystemFileViewerTakeOver(enable bool) {
	if s.FinderTakeOverBusy || !s.FinderTakeOverSupported {
		return
	}
	s.asyncMu.Lock()
	if s.finderLoading {
		s.asyncMu.Unlock()
		return
	}
	s.finderLoading = true
	s.asyncMu.Unlock()
	s.FinderTakeOverBusy = true

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		err := platform.SetSystemFileViewerTakenOver(enable)
		s.enqueueSystemFileViewer(systemFileViewerResult{
			supported: platform.SystemFileViewerSupported(),
			enabled:   enable && err == nil,
			err:       err,
		})
	}()
}

// enqueueSystemFileViewer 将结果投递回主线程队列并唤醒重绘。
func (s *AppState) enqueueSystemFileViewer(res systemFileViewerResult) {
	s.asyncMu.Lock()
	s.pendingOps = append(s.pendingOps, opResult{systemFileViewer: &res})
	wake := s.onWake
	s.asyncMu.Unlock()
	if wake != nil {
		wake()
	}
}

// applySystemFileViewer 在主线程应用接管状态结果，成功/失败均给出轻量提示。
func (s *AppState) applySystemFileViewer(res systemFileViewerResult) {
	s.asyncMu.Lock()
	s.finderLoading = false
	s.asyncMu.Unlock()
	s.FinderTakeOverBusy = false
	s.FinderTakeOverSupported = res.supported

	if res.err != nil {
		if !res.silent && !errors.Is(res.err, platform.ErrSystemFileViewerUnsupported) && !errors.Is(res.err, platform.ErrSystemFileViewerCancelled) {
			desc := res.err.Error()
			if errors.Is(res.err, platform.ErrSystemFileViewerNotInstalled) {
				desc = i18n.T(s.Lang, i18n.ToastTakeOverNotInstalledDesc)
			}
			s.pushToast(i18n.T(s.Lang, i18n.ToastOpFailed), desc, true)
		}
		return
	}
	s.FinderTakeOver = res.enabled
	if res.silent {
		return
	}
	lang := s.Lang
	if res.enabled {
		s.pushToast(i18n.T(lang, i18n.ToastTakeOverEnabled), i18n.T(lang, i18n.ToastTakeOverEnabledDesc), false)
		return
	}
	s.pushToast(i18n.T(lang, i18n.ToastTakeOverRestored), i18n.T(lang, i18n.ToastTakeOverRestoredDesc), false)
}
