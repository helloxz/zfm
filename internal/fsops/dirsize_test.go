package fsops

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWalkSizeCountsAndSkipsSymlink(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.bin"), make([]byte, 1000), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(filepath.Join(sub, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "b.bin"), make([]byte, 2000), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "nested", "c.bin"), make([]byte, 3000), 0o644); err != nil {
		t.Fatal(err)
	}

	// 符号链接不应被跟随，其目标大小也不计入
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(root, "a.bin"), filepath.Join(root, "link.bin")); err != nil {
			t.Fatalf("create symlink: %v", err)
		}
	}

	st := WalkSize(context.Background(), root, DefaultSizeWalkLimits)
	if st.Err != nil {
		t.Fatalf("WalkSize error: %v", st.Err)
	}
	if st.Bytes != 6000 {
		t.Fatalf("expected 6000 bytes, got %d", st.Bytes)
	}
	wantFiles := int64(3)
	if runtime.GOOS != "windows" {
		wantFiles = 4 // 符号链接按文件计数，但不计大小
	}
	if st.Files != wantFiles {
		t.Fatalf("expected %d files, got %d", wantFiles, st.Files)
	}
	if st.Dirs != 2 {
		t.Fatalf("expected 2 directories, got %d", st.Dirs)
	}
	if st.Truncated || st.Partial {
		t.Fatalf("unexpected truncated/partial flags: %+v", st)
	}
}

func TestWalkSizeLimitsAndCancellation(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 10; i++ {
		if err := os.WriteFile(filepath.Join(root, "f"+string(rune('a'+i))+".txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// 条目预算：超过即截断，但仍返回已统计部分
	st := WalkSize(context.Background(), root, SizeWalkLimits{MaxEntries: 3, Timeout: 0})
	if !st.Truncated {
		t.Fatalf("expected truncated result when exceeding MaxEntries")
	}
	if st.Files != 3 {
		t.Fatalf("expected 3 counted files before truncation, got %d", st.Files)
	}

	// 已取消的上下文应立即停止，不返回错误
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	st = WalkSize(ctx, root, DefaultSizeWalkLimits)
	if !st.Truncated {
		t.Fatalf("expected truncated result for canceled context")
	}
	if st.Err != nil {
		t.Fatalf("canceled walk should not report root error, got %v", st.Err)
	}
}

func TestWalkSizeMissingRoot(t *testing.T) {
	st := WalkSize(context.Background(), filepath.Join(t.TempDir(), "missing"), DefaultSizeWalkLimits)
	if st.Err == nil {
		t.Fatalf("expected error for missing root")
	}
}
