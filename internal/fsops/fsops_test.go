package fsops

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestReadDirAndFilterSort(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "beta_dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "alpha_dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite("main.go", []byte("package main\n"))
	mustWrite("README.md", make([]byte, 2048))
	mustWrite(".env", []byte("SECRET=1"))

	entries, err := ReadDir(context.Background(), dir)
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	if len(entries) != 5 {
		t.Fatalf("expected 5 entries, got %d", len(entries))
	}

	// 默认隐藏点文件、文件夹置顶且按名称升序
	vis := FilterAndSort(entries, false, "", SortName, true)
	if len(vis) != 4 {
		t.Fatalf("expected 4 visible entries without hidden, got %d", len(vis))
	}
	if vis[0].Name != "alpha_dir" || vis[1].Name != "beta_dir" {
		t.Fatalf("expected folders pinned and sorted first, got %q, %q", vis[0].Name, vis[1].Name)
	}
	if vis[2].Name != "main.go" || vis[3].Name != "README.md" {
		t.Fatalf("expected files sorted case-insensitively, got %q, %q", vis[2].Name, vis[3].Name)
	}

	// 开启隐藏文件 + 关键字过滤
	visHidden := FilterAndSort(entries, true, "ENV", SortName, true)
	if len(visHidden) != 1 || visHidden[0].Name != ".env" {
		t.Fatalf("expected .env match, got %+v", visHidden)
	}

	// 按大小降序：文件夹仍置顶，大文件在前
	visSize := FilterAndSort(entries, false, "", SortSize, false)
	if !visSize[0].IsDir || !visSize[1].IsDir || visSize[2].Name != "README.md" {
		t.Fatalf("expected folders first then largest file README.md, got %q", visSize[2].Name)
	}
}

func TestReadDirCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := ReadDir(ctx, t.TempDir())
	if err == nil {
		t.Fatalf("expected error on canceled context")
	}
}

func TestFormatSize(t *testing.T) {
	if got := FormatSize(512); got != "512 B" {
		t.Fatalf("got %q", got)
	}
	if got := FormatSize(1536); got != "1.5 KB" {
		t.Fatalf("got %q", got)
	}
	if got := FormatSize(2 * 1024 * 1024); got != "2.0 MB" {
		t.Fatalf("got %q", got)
	}
}
