package platform

import (
	"errors"
	"slices"
	"testing"
)

// TestClipboardFilesHandlerInjection 覆盖文件剪贴板读写注入点与未注入时的降级返回，
// 确保单测不会读写真实系统剪贴板。
func TestClipboardFilesHandlerInjection(t *testing.T) {
	var written []string
	SetClipboardFilesHandler(
		func(paths []string) error {
			written = slices.Clone(paths)
			return nil
		},
		func() ([]string, error) {
			return []string{"/tmp/from-finder.txt"}, nil
		},
	)
	defer SetClipboardFilesHandler(nil, nil)

	input := []string{"/tmp/a.txt", "/tmp/b.txt"}
	if err := WriteClipboardFiles(input); err != nil {
		t.Fatalf("WriteClipboardFiles: %v", err)
	}
	if !slices.Equal(written, input) {
		t.Fatalf("written = %v, want %v", written, input)
	}

	paths, err := ReadClipboardFiles()
	if err != nil {
		t.Fatalf("ReadClipboardFiles: %v", err)
	}
	if !slices.Equal(paths, []string{"/tmp/from-finder.txt"}) {
		t.Fatalf("read paths = %v", paths)
	}
}

// TestClipboardFilesUnsupported 验证未注入宿主实现时返回可识别的降级错误。
func TestClipboardFilesUnsupported(t *testing.T) {
	SetClipboardFilesHandler(nil, nil)

	if err := WriteClipboardFiles([]string{"/tmp/a.txt"}); !errors.Is(err, ErrClipboardFilesUnsupported) {
		t.Fatalf("WriteClipboardFiles error = %v, want ErrClipboardFilesUnsupported", err)
	}
	if _, err := ReadClipboardFiles(); !errors.Is(err, ErrClipboardFilesUnsupported) {
		t.Fatalf("ReadClipboardFiles error = %v, want ErrClipboardFilesUnsupported", err)
	}
}
