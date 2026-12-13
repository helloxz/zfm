package core

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"zfm/internal/platform"
)

// TestCopyCutSyncSystemClipboardAndExternalPaste 覆盖方案 B 的双向文件剪贴板：
// zfm 复制/剪切写入系统剪贴板；系统剪贴板被外部应用改写后，粘贴以系统为准并退化为复制。
func TestCopyCutSyncSystemClipboardAndExternalPaste(t *testing.T) {
	root := t.TempDir()
	srcFile := filepath.Join(root, "alpha.txt")
	if err := os.WriteFile(srcFile, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(root, "dest")
	if err := os.Mkdir(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	externalFile := filepath.Join(root, "from-finder.txt")
	if err := os.WriteFile(externalFile, []byte("external"), 0o644); err != nil {
		t.Fatal(err)
	}

	var written []string
	systemFiles := []string(nil)
	platform.SetClipboardFilesHandler(
		func(paths []string) error {
			written = slices.Clone(paths)
			return nil
		},
		func() ([]string, error) {
			return slices.Clone(systemFiles), nil
		},
	)
	defer platform.SetClipboardFilesHandler(nil, nil)

	s := NewAppStateWithPath(root)
	s.WaitAllAsync()

	// 1. 复制：过滤虚拟回收站路径，把真实绝对路径写入系统剪贴板，成功保持静默
	s.CopyPaths([]string{srcFile, platform.VirtualTrashPath})
	if !slices.Equal(written, []string{srcFile}) {
		t.Fatalf("copy wrote %v, want %v", written, []string{srcFile})
	}
	if s.Clipboard.Cut {
		t.Fatal("expected copy mode after CopyPaths")
	}
	if toasts := s.DrainToasts(); len(toasts) != 0 {
		t.Fatalf("expected silent copy, got toasts %+v", toasts)
	}

	// 2. 剪切：同样写入系统剪贴板（外部按复制落盘），内部保留移动语义
	s.CutPaths([]string{srcFile})
	if !slices.Equal(written, []string{srcFile}) {
		t.Fatalf("cut wrote %v, want %v", written, []string{srcFile})
	}
	if !s.Clipboard.Cut || !s.IsCutPath(srcFile) {
		t.Fatal("expected internal cut state after CutPaths")
	}

	// 3. 系统剪贴板仍是同一批文件：沿用内部剪切状态，粘贴应执行移动
	systemFiles = []string{srcFile}
	s.NavigateCurrent(dest)
	s.WaitAllAsync()
	s.PasteIntoCurrent()
	s.WaitAllAsync()
	if _, err := os.Stat(filepath.Join(dest, "alpha.txt")); err != nil {
		t.Fatalf("expected cut-paste to move file into dest: %v", err)
	}
	if _, err := os.Stat(srcFile); !os.IsNotExist(err) {
		t.Fatalf("expected source file moved away, stat err = %v", err)
	}
	if s.Clipboard.HasItems() || s.IsCutPath(srcFile) {
		t.Fatal("expected clipboard cleared after cut-paste move")
	}
	_ = s.DrainToasts()

	// 4. 外部应用复制的文件：内部剪贴板为空时 CanPaste 应识别系统剪贴板
	systemFiles = []string{externalFile}
	if !s.CanPaste() {
		t.Fatal("expected CanPaste=true for files copied by an external app")
	}

	// 5. 粘贴外部文件：以系统为准按复制落盘，并同步内部状态
	s.PasteIntoCurrent()
	s.WaitAllAsync()
	if _, err := os.Stat(filepath.Join(dest, "from-finder.txt")); err != nil {
		t.Fatalf("expected external file pasted into dest: %v", err)
	}
	if !slices.Equal(s.Clipboard.Paths, []string{externalFile}) || s.Clipboard.Cut {
		t.Fatalf("expected clipboard adopted from system as copy, got %+v", s.Clipboard)
	}
	if toasts := s.DrainToasts(); len(toasts) != 1 || toasts[0].IsError {
		t.Fatalf("expected paste success toast, got %+v", toasts)
	}

	// 6. 宿主未注入文件剪贴板时静默降级，不因系统剪贴板不可用打断应用内复制
	platform.SetClipboardFilesHandler(nil, nil)
	s.CopyPaths([]string{externalFile})
	if toasts := s.DrainToasts(); len(toasts) != 0 {
		t.Fatalf("expected silent degrade without clipboard host, got %+v", toasts)
	}
}

// TestPasteSkipsSystemClipboardReadWhenUnchanged 验证 O(1) 系统剪贴板未变更探针生效时，
// 应用内直接粘贴不再调用 ReadClipboardFiles 反序列化与排序；外部改写后探针转 false 则自动回读系统剪贴板。
func TestPasteSkipsSystemClipboardReadWhenUnchanged(t *testing.T) {
	root := t.TempDir()
	srcFile := filepath.Join(root, "local.txt")
	extFile := filepath.Join(root, "external.txt")
	dest := filepath.Join(root, "dest")
	if err := os.WriteFile(srcFile, []byte("local"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extFile, []byte("ext"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dest, 0o755); err != nil {
		t.Fatal(err)
	}

	readCalls := 0
	unchanged := true
	platform.SetClipboardFilesHandler(
		func(paths []string) error { return nil },
		func() ([]string, error) {
			readCalls++
			return []string{extFile}, nil
		},
	)
	platform.SetClipboardFilesUnchangedProbe(func() bool { return unchanged })
	defer platform.SetClipboardFilesHandler(nil, nil)

	s := NewAppStateWithPath(root)
	s.WaitAllAsync()

	s.CopyPaths([]string{srcFile})
	s.NavigateCurrent(dest)
	s.WaitAllAsync()

	// 系统剪贴板未变更：应直接复用应用内路径，零次调用 ReadClipboardFiles
	s.PasteIntoCurrent()
	s.WaitAllAsync()
	if readCalls != 0 {
		t.Fatalf("expected 0 ReadClipboardFiles calls when unchanged, got %d", readCalls)
	}
	if _, err := os.Stat(filepath.Join(dest, "local.txt")); err != nil {
		t.Fatalf("expected local.txt pasted: %v", err)
	}

	// 模拟外部应用覆盖系统剪贴板：探针返回 false，粘贴应回读并采纳外部文件
	unchanged = false
	s.PasteIntoCurrent()
	s.WaitAllAsync()
	if readCalls != 1 {
		t.Fatalf("expected 1 ReadClipboardFiles call after external change, got %d", readCalls)
	}
	if _, err := os.Stat(filepath.Join(dest, "external.txt")); err != nil {
		t.Fatalf("expected external.txt pasted after change: %v", err)
	}
}
