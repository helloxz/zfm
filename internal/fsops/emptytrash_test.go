package fsops

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"zfm/internal/platform"
)

// TestEmptyTrashPhysicalDirectory 校验清空物理废纸篓会删除全部直接子项（含隐藏文件与目录），
// 保留废纸篓目录本身，并正确上报顶层条目进度。
func TestEmptyTrashPhysicalDirectory(t *testing.T) {
	root := t.TempDir()
	trashDir := filepath.Join(root, ".Trash")
	if err := os.MkdirAll(filepath.Join(trashDir, "old-folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		filepath.Join(trashDir, "note.txt"),
		filepath.Join(trashDir, ".hidden"),
		filepath.Join(trashDir, "old-folder", "child.txt"),
	} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	platform.SetTrashDirHandler(func() string { return trashDir })
	defer platform.SetTrashDirHandler(nil)

	var last DeleteProgress
	res := EmptyTrashWithProgress(context.Background(), func(p DeleteProgress) { last = p })
	if res.FirstErr != nil || len(res.Failed) != 0 {
		t.Fatalf("expected clean empty trash result, got %+v", res)
	}
	if res.Deleted != 3 {
		t.Fatalf("expected 3 deleted top-level entries, got %d", res.Deleted)
	}
	if last.Total != 3 || last.Done != 3 {
		t.Fatalf("expected final progress 3/3, got %+v", last)
	}
	if _, err := os.Stat(trashDir); err != nil {
		t.Fatalf("expected trash directory itself preserved, err=%v", err)
	}
	entries, err := os.ReadDir(trashDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected trash directory emptied, got %d entries", len(entries))
	}

	// 已不存在的废纸篓目录应视为空并返回成功，而不是报错。
	platform.SetTrashDirHandler(func() string { return filepath.Join(root, "missing-trash") })
	res = EmptyTrashWithProgress(context.Background(), nil)
	if res.FirstErr != nil || len(res.Failed) != 0 || res.Deleted != 0 {
		t.Fatalf("expected empty result for missing trash dir, got %+v", res)
	}
}

// TestEmptyTrashXDGCleansTrashInfo 校验 Linux XDG 布局（Trash/files + Trash/info）下清空 files
// 时会同步清理对应 .trashinfo（含原名与 URL 转义两种命名），且保留目录结构。
func TestEmptyTrashXDGCleansTrashInfo(t *testing.T) {
	root := t.TempDir()
	trashRoot := filepath.Join(root, "Trash")
	filesDir := filepath.Join(trashRoot, "files")
	infoDir := filepath.Join(trashRoot, "info")
	if err := os.MkdirAll(filepath.Join(filesDir, "dir with space"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(infoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "note 1.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	infoFiles := []string{
		"note 1.txt.trashinfo",
		"note%201.txt.trashinfo",
		"dir with space.trashinfo",
	}
	for _, name := range infoFiles {
		if err := os.WriteFile(filepath.Join(infoDir, name), []byte("[Trash Info]"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	platform.SetTrashDirHandler(func() string { return filesDir })
	defer platform.SetTrashDirHandler(nil)

	res := EmptyTrashWithProgress(context.Background(), nil)
	if res.FirstErr != nil || len(res.Failed) != 0 || res.Deleted != 2 {
		t.Fatalf("unexpected result: %+v", res)
	}
	for _, dir := range []string{filesDir, infoDir} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		if len(entries) != 0 {
			t.Fatalf("expected %s emptied, got %d entries", dir, len(entries))
		}
	}
}

// TestEmptyTrashVirtualRecycleBin 校验清空 Windows 聚合回收站会删除全部 $R* 数据项、
// 配对的 $I* 元数据以及无对应 $R* 的孤立 $I*，同时保留 desktop.ini。
func TestEmptyTrashVirtualRecycleBin(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "$Recycle.Bin", "S-1-5-21-1001")
	if err := os.MkdirAll(filepath.Join(binDir, "$RDIR"), 0o755); err != nil {
		t.Fatal(err)
	}
	rFile := filepath.Join(binDir, "$RFILE.md")
	iFile := filepath.Join(binDir, "$IFILE.md")
	iDir := filepath.Join(binDir, "$IDIR")
	orphanInfo := filepath.Join(binDir, "$IORPHAN.md")
	desktopIni := filepath.Join(binDir, "desktop.ini")
	if err := os.WriteFile(filepath.Join(binDir, "$RDIR", "child.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{rFile, iFile, iDir, orphanInfo, desktopIni} {
		if err := os.WriteFile(p, []byte("meta"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	platform.SetTrashDirHandler(func() string { return platform.VirtualTrashPath })
	defer platform.SetTrashDirHandler(nil)
	SetRecycleBinDirsHandler(func() []string { return []string{binDir} })
	defer SetRecycleBinDirsHandler(nil)

	var last DeleteProgress
	res := EmptyTrashWithProgress(context.Background(), func(p DeleteProgress) { last = p })
	if res.FirstErr != nil || len(res.Failed) != 0 || res.Deleted != 2 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if last.Total != 2 || last.Done != 2 {
		t.Fatalf("expected final progress 2/2, got %+v", last)
	}
	for _, gone := range []string{
		rFile, iFile,
		filepath.Join(binDir, "$RDIR"), iDir,
		orphanInfo,
	} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("expected %s removed, err=%v", gone, err)
		}
	}
	if _, err := os.Stat(desktopIni); err != nil {
		t.Fatalf("expected desktop.ini preserved, err=%v", err)
	}
}
