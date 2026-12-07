package platform

import (
	"errors"
	"testing"
)

// TestSystemFileViewerHandlerInjection 覆盖接管能力的注入点与默认降级路径，
// 确保单测不会真的改写系统默认打开方式。
func TestSystemFileViewerHandlerInjection(t *testing.T) {
	var applied []bool
	SetSystemFileViewerHandlers(
		func() bool { return true },
		func(enable bool) error {
			applied = append(applied, enable)
			return nil
		},
		func() (bool, error) { return true, nil },
	)
	defer SetSystemFileViewerHandlers(nil, nil, nil)

	if !SystemFileViewerSupported() {
		t.Fatal("expected supported with injected handlers")
	}
	if err := SetSystemFileViewerTakenOver(true); err != nil {
		t.Fatalf("take over: %v", err)
	}
	if len(applied) != 1 || !applied[0] {
		t.Fatalf("expected one takeover call, got %v", applied)
	}
	taken, err := IsSystemFileViewerTakenOver()
	if err != nil || !taken {
		t.Fatalf("expected taken over, got %v err=%v", taken, err)
	}
}

// TestSystemFileViewerUnsupported 覆盖平台不支持时的统一错误，供上层静默隐藏入口。
func TestSystemFileViewerUnsupported(t *testing.T) {
	SetSystemFileViewerHandlers(func() bool { return false }, nil, nil)
	defer SetSystemFileViewerHandlers(nil, nil, nil)

	if SystemFileViewerSupported() {
		t.Fatal("expected unsupported")
	}
	if err := SetSystemFileViewerTakenOver(true); !errors.Is(err, ErrSystemFileViewerUnsupported) {
		t.Fatalf("expected ErrSystemFileViewerUnsupported, got %v", err)
	}
	if _, err := IsSystemFileViewerTakenOver(); !errors.Is(err, ErrSystemFileViewerUnsupported) {
		t.Fatalf("expected ErrSystemFileViewerUnsupported, got %v", err)
	}
}
