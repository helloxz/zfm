package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestExeCandidatesInCrossProduct 验证候选路径按「根目录 × 相对路径」展开，且空的根目录被跳过。
func TestExeCandidatesInCrossProduct(t *testing.T) {
	roots := []string{"/opt/a", "", "/opt/b"}
	rels := []string{"X/app.exe", "Y/app.exe"}

	got := exeCandidatesIn(roots, rels)
	want := []string{
		filepath.Join("/opt/a", "X/app.exe"),
		filepath.Join("/opt/a", "Y/app.exe"),
		filepath.Join("/opt/b", "X/app.exe"),
		filepath.Join("/opt/b", "Y/app.exe"),
	}
	if len(got) != len(want) {
		t.Fatalf("candidate count = %d (%v), want %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("candidate[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// TestExeCandidatesInEmptyRoots 验证没有任何根目录时不产生候选路径（不应出现相对路径）。
func TestExeCandidatesInEmptyRoots(t *testing.T) {
	if got := exeCandidatesIn(nil, []string{"app.exe"}); len(got) != 0 {
		t.Fatalf("expected no candidates, got %v", got)
	}
}

// TestFirstExistingFile 验证只接受真实文件：普通文件命中，目录与空串跳过。
func TestFirstExistingFile(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "app-dir")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "app.exe")
	if err := os.WriteFile(file, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}

	if got := firstExistingFile("", filepath.Join(dir, "missing"), sub, file); got != file {
		t.Fatalf("firstExistingFile = %q, want %q", got, file)
	}
	if got := firstExistingFile(filepath.Join(dir, "missing"), sub); got != "" {
		t.Fatalf("expected empty result for missing file/dir, got %q", got)
	}
}

// TestPathIsFileRejectsBrokenSymlink 验证失效软链不算可用文件，用于过滤卸载后残留的 code/zed 软链。
func TestPathIsFileRejectsBrokenSymlink(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "stale-editor")
	if err := os.Symlink(filepath.Join(dir, "removed-app"), link); err != nil {
		t.Skipf("symlink unsupported on this host: %v", err)
	}
	if pathIsFile(link) {
		t.Fatal("expected broken symlink to be rejected")
	}
}

// TestLookPathExecutable 验证通过 PATH 能找到真实可执行文件（失效软链由 pathIsFile 单测覆盖）。
func TestLookPathExecutable(t *testing.T) {
	name := "zf-test-editor"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, name)
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	if got := lookPathExecutable(name); got != bin {
		t.Fatalf("lookPathExecutable = %q, want %q", got, bin)
	}
	if got := lookPathExecutable("zf-test-editor-not-installed"); got != "" {
		t.Fatalf("expected missing executable to resolve to empty, got %q", got)
	}
}
