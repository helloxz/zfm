package core

import (
	"os"
	"testing"

	"zfm/internal/platform"
)

// TestMain 为整个核心测试包安装外部打开保护，防止任何测试拉起本机系统应用。
func TestMain(m *testing.M) {
	platform.SetOpenDefaultHandler(func(string) error { return nil })
	os.Exit(m.Run())
}
