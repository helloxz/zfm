package fsops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCreateRenameAndConflict(t *testing.T) {
	dir := t.TempDir()

	// 新建文件夹自动递增避让重名
	d1, err := CreateFolder(dir, "新建文件夹")
	if err != nil {
		t.Fatalf("CreateFolder 1: %v", err)
	}
	d2, err := CreateFolder(dir, "新建文件夹")
	if err != nil {
		t.Fatalf("CreateFolder 2: %v", err)
	}
	if filepath.Base(d1) != "新建文件夹" || filepath.Base(d2) != "新建文件夹 2" {
		t.Fatalf("unexpected folder names: %q, %q", filepath.Base(d1), filepath.Base(d2))
	}

	// 新建文件自动保留扩展名递增
	f1, err := CreateFile(dir, "note.txt")
	if err != nil {
		t.Fatalf("CreateFile 1: %v", err)
	}
	f2, err := CreateFile(dir, "note.txt")
	if err != nil {
		t.Fatalf("CreateFile 2: %v", err)
	}
	if filepath.Base(f1) != "note.txt" || filepath.Base(f2) != "note 2.txt" {
		t.Fatalf("unexpected file names: %q, %q", filepath.Base(f1), filepath.Base(f2))
	}

	// 重命名非法字符与冲突校验
	if _, err := Rename(f1, "bad/name.txt"); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("expected ErrInvalidName, got %v", err)
	}
	if _, err := Rename(f1, "note 2.txt"); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists, got %v", err)
	}
	renamed, err := Rename(f1, "renamed.txt")
	if err != nil || filepath.Base(renamed) != "renamed.txt" {
		t.Fatalf("expected renamed.txt, got %q err=%v", renamed, err)
	}
}

func TestCopyMoveAndDeletePermanent(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	dstDir := filepath.Join(root, "dst")
	if err := os.MkdirAll(filepath.Join(srcDir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	srcFile := filepath.Join(srcDir, "nested", "hello.txt")
	if err := os.WriteFile(srcFile, []byte("hello zfm"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 禁止把目录复制到自身子目录
	if _, err := CopyOrMove(context.Background(), []string{srcDir}, filepath.Join(srcDir, "nested"), false); !errors.Is(err, ErrCopyIntoSelf) {
		t.Fatalf("expected ErrCopyIntoSelf, got %v", err)
	}

	// 递归复制目录
	copied, err := CopyOrMove(context.Background(), []string{srcDir}, dstDir, false)
	if err != nil || len(copied) != 1 {
		t.Fatalf("copy folder failed: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(copied[0], "nested", "hello.txt"))
	if err != nil || string(data) != "hello zfm" {
		t.Fatalf("copied content mismatch: %q err=%v", string(data), err)
	}

	// 剪切移动文件
	moved, err := CopyOrMove(context.Background(), []string{srcFile}, dstDir, true)
	if err != nil || len(moved) != 1 {
		t.Fatalf("move file failed: %v", err)
	}
	if _, err := os.Stat(srcFile); !os.IsNotExist(err) {
		t.Fatalf("expected source file removed after cut+paste")
	}

	// 永久删除
	if err := DeletePermanent(context.Background(), moved); err != nil {
		t.Fatalf("DeletePermanent failed: %v", err)
	}
	if _, err := os.Stat(moved[0]); !os.IsNotExist(err) {
		t.Fatalf("expected file permanently deleted")
	}
}
