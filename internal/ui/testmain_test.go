package zfmui

import (
	"os"
	"testing"

	"zfm/internal/platform"
)

// noopOpenDefault 是测试期统一的「系统默认程序打开」空实现，避免误触双击等场景拉起本机外部应用。
func noopOpenDefault(string) error { return nil }

// TestMain 为整个 UI 测试包安装外部打开保护，防止任何测试意外调用系统默认应用。
func TestMain(m *testing.M) {
	platform.SetOpenDefaultHandler(noopOpenDefault)
	os.Exit(m.Run())
}
