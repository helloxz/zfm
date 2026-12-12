package platform

import (
	"runtime"
	"strings"
	"testing"
)

// TestOSVersion 校验统计上报所需的系统版本字符串在当前平台可用。
// macOS / Windows / Linux 必须返回非空值；其他平台允许为空（os_version 是可选字段）。
func TestOSVersion(t *testing.T) {
	got := OSVersion()
	switch runtime.GOOS {
	case "darwin", "windows", "linux":
		if got == "" {
			t.Fatalf("OSVersion() must not be empty on %s", runtime.GOOS)
		}
	default:
		if got != "" {
			t.Fatalf("OSVersion() = %q, want empty on unsupported platform", got)
		}
	}
	// 上报字段不得包含换行或首尾空白，避免污染看板分组。
	if got != "" && got != strings.TrimSpace(got) {
		t.Fatalf("OSVersion() = %q contains surrounding whitespace", got)
	}
}
