//go:build darwin

package fsops

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

// TestReadDirMarksUFHiddenEntries 验证 macOS 系统隐藏标志在扫描阶段进入 Entry.Hidden，
// 从而与访达一致地默认隐藏 /usr、~/Library 等目录，并可通过「隐藏文件」开关查看。
func TestReadDirMarksUFHiddenEntries(t *testing.T) {
	dir := t.TempDir()
	hiddenDir := filepath.Join(dir, "Library")
	visibleDir := filepath.Join(dir, "Applications")
	for _, p := range []string{hiddenDir, visibleDir} {
		if err := os.Mkdir(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Chflags(hiddenDir, 0x8000); err != nil {
		t.Skipf("chflags UF_HIDDEN unsupported: %v", err)
	}

	entries, err := ReadDir(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]Entry, len(entries))
	for _, e := range entries {
		byName[e.Name] = e
	}
	if !byName["Library"].Hidden {
		t.Fatal("expected UF_HIDDEN directory to be marked hidden")
	}
	if byName["Applications"].Hidden {
		t.Fatal("expected plain directory to stay visible")
	}

	visible := FilterAndSort(entries, false, "", SortName, true, false)
	if len(visible) != 1 || visible[0].Name != "Applications" {
		t.Fatalf("expected only Applications visible by default, got %+v", visible)
	}
	all := FilterAndSort(entries, true, "", SortName, true, false)
	if len(all) != 2 {
		t.Fatalf("expected 2 entries when hidden files shown, got %+v", all)
	}
}

// TestReadDirUsesSymlinkOwnHiddenFlag 验证软链的隐藏判定取链接自身标志：
// macOS 的 /etc、/var、/tmp 是带 hidden 的软链，目标目录通常没有该标志；
// 反过来，普通软链即使指向隐藏目录也不应被连带隐藏。
func TestReadDirUsesSymlinkOwnHiddenFlag(t *testing.T) {
	dir := t.TempDir()
	hiddenTarget := filepath.Join(dir, "hidden-target")
	plainTarget := filepath.Join(dir, "plain-target")
	for _, p := range []string{hiddenTarget, plainTarget} {
		if err := os.Mkdir(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Chflags(hiddenTarget, 0x8000); err != nil {
		t.Skipf("chflags UF_HIDDEN unsupported: %v", err)
	}

	// 指向隐藏目录的普通软链：自身无标志，应与访达一致保持可见。
	plainLink := filepath.Join(dir, "plain-link")
	if err := os.Symlink(hiddenTarget, plainLink); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	// 自身带隐藏标志、指向普通目录的软链（对应 /etc 的形态）。
	selfHiddenLink := filepath.Join(dir, "self-hidden-link")
	if err := os.Symlink(plainTarget, selfHiddenLink); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if err := exec.Command("chflags", "-h", "hidden", selfHiddenLink).Run(); err != nil {
		t.Skipf("chflags -h on symlink unsupported: %v", err)
	}

	entries, err := ReadDir(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]Entry, len(entries))
	for _, e := range entries {
		byName[e.Name] = e
	}
	if byName["plain-link"].Hidden {
		t.Fatal("expected symlink without its own hidden flag to stay visible")
	}
	if !byName["self-hidden-link"].Hidden {
		t.Fatal("expected symlink's own hidden flag to be honored")
	}
}
