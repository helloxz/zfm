package core

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"zfm/internal/fsops"
	"zfm/internal/platform"
)

// findVisibleEntry 在激活面板的可见快照中按名称定位条目。
func findVisibleEntry(t *testing.T, s *AppState, name string) fsops.Entry {
	t.Helper()
	p := s.ActivePane()
	if p == nil {
		t.Fatalf("no active pane")
	}
	for _, e := range p.Visible {
		if e.Name == name {
			return e
		}
	}
	t.Fatalf("entry %q not found in visible snapshot", name)
	return fsops.Entry{}
}

func TestPropertiesFileMetadata(t *testing.T) {
	root := t.TempDir()
	filePath := filepath.Join(root, "note.txt")
	if err := os.WriteFile(filePath, []byte("hello zfm"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(root)
	s.WaitAsync()

	if s.Properties.Open {
		t.Fatalf("properties should start closed")
	}

	s.OpenProperties(findVisibleEntry(t, s, "note.txt"))
	if !s.Properties.Open {
		t.Fatalf("expected properties open")
	}
	if !s.Properties.Loading {
		t.Fatalf("expected loading state before background result")
	}
	// 首帧即应铺好异步字段的占位符，避免结果返回时弹窗增行跳动
	if platform.SupportsCreatedTime() && s.Properties.CreatedText == "" {
		t.Fatalf("expected created-time placeholder before background result")
	}
	if platform.SupportsPermissions() && s.Properties.PermText == "" {
		t.Fatalf("expected permission placeholder before background result")
	}

	s.WaitAsync()

	if s.Properties.Loading {
		t.Fatalf("expected loading finished")
	}
	if s.Properties.Path != filePath || s.Properties.Name != "note.txt" {
		t.Fatalf("unexpected target: path=%q name=%q", s.Properties.Path, s.Properties.Name)
	}
	if s.Properties.ErrMsg != "" {
		t.Fatalf("unexpected error: %s", s.Properties.ErrMsg)
	}
	if s.Properties.IsDir {
		t.Fatalf("file should not be treated as directory")
	}
	if s.Properties.SizeText != "9 B" {
		t.Fatalf("expected 9 B, got %q", s.Properties.SizeText)
	}
	if s.Properties.ModifiedText == "" {
		t.Fatalf("expected modified time text")
	}
	if platform.SupportsPermissions() && s.Properties.PermText == "" {
		t.Fatalf("expected permission text")
	}

	s.CloseProperties()
	if s.Properties.Open || s.Properties.Path != "" || s.Properties.SizeText != "" {
		t.Fatalf("expected properties session cleared after close")
	}
}

func TestPropertiesFolderStats(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(filepath.Join(sub, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "a.bin"), make([]byte, 1000), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "nested", "b.bin"), make([]byte, 2000), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(root)
	s.WaitAsync()

	s.OpenProperties(findVisibleEntry(t, s, "sub"))
	s.WaitAsync()

	if s.Properties.ErrMsg != "" {
		t.Fatalf("unexpected error: %s", s.Properties.ErrMsg)
	}
	if !s.Properties.IsDir {
		t.Fatalf("folder should be treated as directory")
	}
	if s.Properties.FileCount != 2 || s.Properties.DirCount != 1 {
		t.Fatalf("expected 2 files and 1 dir, got files=%d dirs=%d", s.Properties.FileCount, s.Properties.DirCount)
	}
	if s.Properties.SizeText != "2.9 KB" {
		t.Fatalf("expected 2.9 KB, got %q", s.Properties.SizeText)
	}
	if s.Properties.Truncated {
		t.Fatalf("small folder should not be truncated")
	}
}

func TestPropertiesReopenDropsStaleResult(t *testing.T) {
	root := t.TempDir()
	small := filepath.Join(root, "a.txt")
	large := filepath.Join(root, "b.txt")
	if err := os.WriteFile(small, make([]byte, 10), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(large, make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(root)
	s.WaitAsync()

	s.OpenProperties(findVisibleEntry(t, s, "a.txt"))
	s.OpenProperties(findVisibleEntry(t, s, "b.txt"))
	s.WaitAsync()

	if s.Properties.Path != large {
		t.Fatalf("expected latest target %q, got %q", large, s.Properties.Path)
	}
	if s.Properties.SizeText != "2.0 KB" {
		t.Fatalf("stale result leaked: size=%q", s.Properties.SizeText)
	}
}

func TestPropertiesCloseCancelsPendingResult(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "big")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 32; i++ {
		name := "f" + strconv.Itoa(i) + ".bin"
		if err := os.WriteFile(filepath.Join(sub, name), make([]byte, 128), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	s := NewAppStateWithPath(root)
	s.WaitAsync()

	s.OpenProperties(findVisibleEntry(t, s, "big"))
	s.CloseProperties()
	s.WaitAsync()

	if s.Properties.Open {
		t.Fatalf("expected properties closed")
	}
	if s.Properties.SizeText != "" || s.Properties.FileCount != 0 {
		t.Fatalf("closed session should stay empty, got %+v", s.Properties)
	}
}
