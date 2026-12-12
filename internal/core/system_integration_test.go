package core

import (
	"errors"
	"testing"

	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// TestSystemFileViewerTakeOverFlow 覆盖接管开关的状态回写、系统调用与提示，
// 通过注入假实现避免单测改写真实系统默认打开方式。
func TestSystemFileViewerTakeOverFlow(t *testing.T) {
	var applied []bool
	taken := false
	platform.SetSystemFileViewerHandlers(
		func() bool { return true },
		func(enable bool) error {
			applied = append(applied, enable)
			taken = enable
			return nil
		},
		func() (bool, error) { return taken, nil },
	)
	defer platform.SetSystemFileViewerHandlers(nil, nil, nil)

	s := NewAppStateWithPath(t.TempDir())
	s.WaitAllAsync()

	// 启动时以系统实际状态回读（此时未接管）
	s.RefreshSystemFileViewerAsync()
	s.WaitAllAsync()
	if !s.FinderTakeOverSupported {
		t.Fatal("expected takeover supported with injected handlers")
	}
	if s.FinderTakeOver {
		t.Fatal("expected takeover off initially")
	}

	s.SetSystemFileViewerTakeOver(true)
	s.WaitAllAsync()
	if len(applied) != 1 || !applied[0] {
		t.Fatalf("expected one takeover call, got %v", applied)
	}
	if !s.FinderTakeOver {
		t.Fatal("expected FinderTakeOver=true after enabling")
	}
	if s.FinderTakeOverBusy {
		t.Fatal("expected busy flag cleared")
	}
	toasts := s.DrainToasts()
	if len(toasts) != 1 || toasts[0].IsError {
		t.Fatalf("expected one success toast, got %+v", toasts)
	}

	s.SetSystemFileViewerTakeOver(false)
	s.WaitAllAsync()
	if len(applied) != 2 || applied[1] {
		t.Fatalf("expected one restore call, got %v", applied)
	}
	if s.FinderTakeOver {
		t.Fatal("expected FinderTakeOver=false after restoring")
	}
}

// TestSystemFileViewerTakeOverFailureKeepsState 覆盖改写失败：保持原状态并提示错误。
func TestSystemFileViewerTakeOverFailureKeepsState(t *testing.T) {
	platform.SetSystemFileViewerHandlers(
		func() bool { return true },
		func(bool) error { return errors.New("boom") },
		func() (bool, error) { return false, nil },
	)
	defer platform.SetSystemFileViewerHandlers(nil, nil, nil)

	s := NewAppStateWithPath(t.TempDir())
	s.WaitAllAsync()
	s.RefreshSystemFileViewerAsync()
	s.WaitAllAsync()

	s.SetSystemFileViewerTakeOver(true)
	s.WaitAllAsync()

	if s.FinderTakeOver {
		t.Fatal("expected state unchanged on failure")
	}
	toasts := s.DrainToasts()
	if len(toasts) != 1 || !toasts[0].IsError {
		t.Fatalf("expected one error toast, got %+v", toasts)
	}
}

// TestSystemFileViewerNotInstalledShowsLocalizedHint 覆盖 DMG / App Translocation 临时路径运行时的中文引导提示。
func TestSystemFileViewerNotInstalledShowsLocalizedHint(t *testing.T) {
	platform.SetSystemFileViewerHandlers(
		func() bool { return true },
		func(bool) error { return platform.ErrSystemFileViewerNotInstalled },
		func() (bool, error) { return false, nil },
	)
	defer platform.SetSystemFileViewerHandlers(nil, nil, nil)

	s := NewAppStateWithPath(t.TempDir())
	s.WaitAllAsync()
	s.RefreshSystemFileViewerAsync()
	s.WaitAllAsync()

	s.SetSystemFileViewerTakeOver(true)
	s.WaitAllAsync()

	toasts := s.DrainToasts()
	wantDesc := i18n.T(s.Lang, i18n.ToastTakeOverNotInstalledDesc)
	if len(toasts) != 1 || !toasts[0].IsError || toasts[0].Desc != wantDesc {
		t.Fatalf("expected localized not-installed toast %q, got %+v", wantDesc, toasts)
	}
}

// TestSystemFileViewerCancelledStaysSilent 覆盖用户取消系统授权弹窗：保持原状态且不弹报错提示。
func TestSystemFileViewerCancelledStaysSilent(t *testing.T) {
	platform.SetSystemFileViewerHandlers(
		func() bool { return true },
		func(bool) error { return platform.ErrSystemFileViewerCancelled },
		func() (bool, error) { return false, nil },
	)
	defer platform.SetSystemFileViewerHandlers(nil, nil, nil)

	s := NewAppStateWithPath(t.TempDir())
	s.WaitAllAsync()
	s.RefreshSystemFileViewerAsync()
	s.WaitAllAsync()

	s.SetSystemFileViewerTakeOver(true)
	s.WaitAllAsync()

	if s.FinderTakeOver {
		t.Fatal("expected takeover to remain off after cancel")
	}
	if toasts := s.DrainToasts(); len(toasts) != 0 {
		t.Fatalf("expected no error toast on user cancel, got %+v", toasts)
	}
}
