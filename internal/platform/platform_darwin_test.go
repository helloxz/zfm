//go:build darwin

package platform

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// TestIsHiddenWithInfoReadsUFHidden 验证 macOS 的 UF_HIDDEN 标志被识别：
// 访达正是据此默认隐藏 /usr、/etc、~/Library 等系统目录。
func TestIsHiddenWithInfoReadsUFHidden(t *testing.T) {
	dir := t.TempDir()

	hiddenDir := filepath.Join(dir, "Library")
	if err := os.Mkdir(hiddenDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Chflags(hiddenDir, ufHidden); err != nil {
		t.Skipf("chflags UF_HIDDEN unsupported: %v", err)
	}
	hiddenInfo, err := os.Stat(hiddenDir)
	if err != nil {
		t.Fatal(err)
	}
	if !IsHiddenWithInfo("Library", hiddenDir, hiddenInfo) {
		t.Fatal("expected UF_HIDDEN directory to be reported as hidden")
	}

	visibleDir := filepath.Join(dir, "Applications")
	if err := os.Mkdir(visibleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	visibleInfo, err := os.Stat(visibleDir)
	if err != nil {
		t.Fatal(err)
	}
	if IsHiddenWithInfo("Applications", visibleDir, visibleInfo) {
		t.Fatal("expected a plain directory to stay visible")
	}

	// 无 info 时仍按 "." 前缀判定，未知情况一律回退为可见，避免误伤。
	if !IsHiddenWithInfo(".hidden", visibleDir, nil) {
		t.Fatal("expected dot-prefixed name to stay hidden without info")
	}
	if IsHiddenWithInfo("visible", visibleDir, nil) {
		t.Fatal("expected nil info to fall back to visible")
	}
}
