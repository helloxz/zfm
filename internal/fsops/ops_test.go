package fsops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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

func TestDetectNameConflictsAndPolicies(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	dstDir := filepath.Join(root, "dst")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}

	srcA := filepath.Join(srcDir, "dup.txt")
	srcB := filepath.Join(srcDir, "fresh.txt")
	dstA := filepath.Join(dstDir, "dup.txt")
	if err := os.WriteFile(srcA, []byte("new-version"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srcB, []byte("fresh-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dstA, []byte("old-version"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 同目录不算冲突
	if c := DetectNameConflicts([]string{srcA}, srcDir); len(c) != 0 {
		t.Fatalf("same-dir copy should not report conflict, got %v", c)
	}
	// 跨目录仅检出已存在同名项
	conflicts := DetectNameConflicts([]string{srcA, srcB}, dstDir)
	if len(conflicts) != 1 || conflicts[0] != "dup.txt" {
		t.Fatalf("expected [dup.txt], got %v", conflicts)
	}

	// 1. 跳过冲突：旧文件保留原内容，仅拷贝无冲突的新文件
	created, err := CopyOrMoveWithPolicy(context.Background(), []string{srcA, srcB}, dstDir, false, ConflictSkip)
	if err != nil {
		t.Fatalf("ConflictSkip failed: %v", err)
	}
	if len(created) != 1 || filepath.Base(created[0]) != "fresh.txt" {
		t.Fatalf("expected only fresh.txt created, got %v", created)
	}
	if data, _ := os.ReadFile(dstA); string(data) != "old-version" {
		t.Fatalf("expected existing file untouched on skip, got %q", string(data))
	}

	// 2. 保留两者：自动追加编号生成 dup 2.txt
	created, err = CopyOrMoveWithPolicy(context.Background(), []string{srcA}, dstDir, false, ConflictKeepBoth)
	if err != nil || len(created) != 1 || filepath.Base(created[0]) != "dup 2.txt" {
		t.Fatalf("expected dup 2.txt on KeepBoth, got created=%v err=%v", created, err)
	}

	// 3. 安全替换（复制）：覆盖 dstA 且不遗留临时备份文件
	created, err = CopyOrMoveWithPolicy(context.Background(), []string{srcA}, dstDir, false, ConflictReplace)
	if err != nil || len(created) != 1 || created[0] != dstA {
		t.Fatalf("expected dstA replaced, got created=%v err=%v", created, err)
	}
	if data, _ := os.ReadFile(dstA); string(data) != "new-version" {
		t.Fatalf("expected replaced content, got %q", string(data))
	}

	// 4. 安全替换（移动目录）：整个旧目录被替换为新目录内容且源文件已移走
	srcSub := filepath.Join(srcDir, "pkg")
	dstSub := filepath.Join(dstDir, "pkg")
	if err := os.MkdirAll(srcSub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dstSub, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(srcSub, "v2.txt"), []byte("v2"), 0o644)
	_ = os.WriteFile(filepath.Join(dstSub, "v1.txt"), []byte("v1"), 0o644)

	created, err = CopyOrMoveWithPolicy(context.Background(), []string{srcSub}, dstDir, true, ConflictReplace)
	if err != nil || len(created) != 1 || created[0] != dstSub {
		t.Fatalf("move replace dir failed: created=%v err=%v", created, err)
	}
	if _, err := os.Stat(srcSub); !os.IsNotExist(err) {
		t.Fatalf("expected source dir moved away")
	}
	if _, err := os.Stat(filepath.Join(dstSub, "v2.txt")); err != nil {
		t.Fatalf("expected new dir contents present: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dstSub, "v1.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected old dir contents replaced")
	}
	// 验证目标目录内无残留 .zfm-replace / .zfm-copy 临时文件
	entries, err := os.ReadDir(dstDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, de := range entries {
		if len(de.Name()) >= 5 && de.Name()[:5] == ".zfm-" {
			t.Fatalf("unexpected leftover temp entry: %s", de.Name())
		}
	}
}

func TestCopyOrMoveWithProgress(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	dstDir := filepath.Join(root, "dst")
	if err := os.MkdirAll(filepath.Join(srcDir, "bundle", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}

	payloadA := make([]byte, 128*1024+13)
	payloadB := make([]byte, 96*1024+7)
	for i := range payloadA {
		payloadA[i] = byte(i % 251)
	}
	for i := range payloadB {
		payloadB[i] = byte((i * 7) % 251)
	}
	fileA := filepath.Join(srcDir, "bundle", "a.bin")
	fileB := filepath.Join(srcDir, "bundle", "sub", "b.bin")
	if err := os.WriteFile(fileA, payloadA, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fileB, payloadB, 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. 目录复制：应上报 Preparing -> Running 阶段，并在结束时达到精确的总字节与总文件数
	var events []TransferProgress
	copied, err := CopyOrMoveWithProgress(
		context.Background(),
		[]string{filepath.Join(srcDir, "bundle")},
		dstDir,
		false,
		ConflictKeepBoth,
		func(p TransferProgress) {
			events = append(events, p)
		},
	)
	if err != nil || len(copied) != 1 {
		t.Fatalf("CopyOrMoveWithProgress dir failed: copied=%v err=%v", copied, err)
	}
	if len(events) < 2 {
		t.Fatalf("expected at least 2 progress events, got %d", len(events))
	}
	if events[0].Phase != TransferPhasePreparing {
		t.Fatalf("expected first phase TransferPhasePreparing for dir copy, got %v", events[0].Phase)
	}
	last := events[len(events)-1]
	wantBytes := int64(len(payloadA) + len(payloadB))
	if last.Phase != TransferPhaseRunning || last.TotalBytes != wantBytes || last.DoneBytes != wantBytes {
		t.Fatalf("unexpected final byte progress: got %+v, want %d/%d", last, wantBytes, wantBytes)
	}
	if last.TotalItems != 2 || last.DoneItems != 2 {
		t.Fatalf("unexpected final item progress: got %d/%d, want 2/2", last.DoneItems, last.TotalItems)
	}

	// 2. 同卷移动目录：走 os.Rename 瞬时完成，不得多余触发目录预统计遍历
	var moveEvents []TransferProgress
	moved, err := CopyOrMoveWithProgress(
		context.Background(),
		[]string{filepath.Join(srcDir, "bundle")},
		filepath.Join(root, "moved_dst"),
		true,
		ConflictKeepBoth,
		func(p TransferProgress) {
			moveEvents = append(moveEvents, p)
		},
	)
	if err != nil {
		// 先创建目标目录再重试
		if mkErr := os.MkdirAll(filepath.Join(root, "moved_dst"), 0o755); mkErr != nil {
			t.Fatal(mkErr)
		}
		moveEvents = nil
		moved, err = CopyOrMoveWithProgress(
			context.Background(),
			[]string{filepath.Join(srcDir, "bundle")},
			filepath.Join(root, "moved_dst"),
			true,
			ConflictKeepBoth,
			func(p TransferProgress) {
				moveEvents = append(moveEvents, p)
			},
		)
	}
	if err != nil || len(moved) != 1 {
		t.Fatalf("same-volume move failed: moved=%v err=%v", moved, err)
	}
	if len(moveEvents) != 0 {
		t.Fatalf("expected same-volume os.Rename move to skip directory walk, got %d events", len(moveEvents))
	}
}

func TestCopyOrMoveWithProgressCancelCleansUpPartialFile(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	dstDir := filepath.Join(root, "dst")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}

	bigSrc := filepath.Join(srcDir, "big.bin")
	if err := os.WriteFile(bigSrc, make([]byte, 512*1024), 0o644); err != nil {
		t.Fatal(err)
	}

	// 预置同名旧目标文件，验证安全替换中途取消时原文件完好还原
	existingDst := filepath.Join(dstDir, "big.bin")
	if err := os.WriteFile(existingDst, []byte("original-intact"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	_, err := CopyOrMoveWithProgress(ctx, []string{bigSrc}, dstDir, false, ConflictReplace, func(p TransferProgress) {
		cancel()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	got, readErr := os.ReadFile(existingDst)
	if readErr != nil || string(got) != "original-intact" {
		t.Fatalf("expected original target intact after cancel, got %q err=%v", string(got), readErr)
	}
}

func TestDeletePermanentContinuesAfterFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 上只读目录仍允许删除子项，无法稳定构造失败场景")
	}
	root := t.TempDir()

	okFile := filepath.Join(root, "ok.txt")
	if err := os.WriteFile(okFile, []byte("delete me"), 0o644); err != nil {
		t.Fatal(err)
	}
	blockedDir := filepath.Join(root, "blocked")
	if err := os.MkdirAll(blockedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blockedDir, "child.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 去掉目录写权限，使其中的 child.txt 无法被 unlink
	if err := os.Chmod(blockedDir, 0o555); err != nil {
		t.Fatal(err)
	}
	// t.Cleanup 后进先出：先恢复权限，再让 t.TempDir 清理
	t.Cleanup(func() { _ = os.Chmod(blockedDir, 0o755) })

	var lastProgress DeleteProgress
	calls := 0
	res := DeletePermanentWithProgress(context.Background(), []string{okFile, blockedDir}, func(p DeleteProgress) {
		calls++
		lastProgress = p
	})

	if res.Deleted != 1 {
		t.Fatalf("expected 1 deleted item, got %d", res.Deleted)
	}
	if len(res.Failed) != 1 || res.Failed[0] != blockedDir {
		t.Fatalf("expected blocked dir reported as failed, got %+v", res.Failed)
	}
	if res.Err() == nil {
		t.Fatalf("expected first error to be kept")
	}
	// 单项失败不得中断后续条目：前面的 ok.txt 必须已被删除
	if _, err := os.Stat(okFile); !os.IsNotExist(err) {
		t.Fatalf("expected preceding item deleted despite later failure, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(blockedDir, "child.txt")); err != nil {
		t.Fatalf("expected blocked content preserved, err=%v", err)
	}
	if calls == 0 || lastProgress.Total != 2 || lastProgress.Done != 2 {
		t.Fatalf("unexpected final progress: calls=%d progress=%+v", calls, lastProgress)
	}
}
