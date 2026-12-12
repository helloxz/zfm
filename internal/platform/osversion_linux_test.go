//go:build linux

package platform

import (
	"os"
	"testing"
)

// TestOSVersionMatchesOSRelease 在真实 Linux 环境校验读取结果与 /etc/os-release 一致，
// 避免解析逻辑与文件位置假设出现偏差。
func TestOSVersionMatchesOSRelease(t *testing.T) {
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		data, err = os.ReadFile("/usr/lib/os-release")
	}
	if err != nil {
		t.Skip("os-release unavailable")
	}
	want := parseOSRelease(data)
	if want == "" {
		t.Skip("os-release has no NAME/VERSION_ID/PRETTY_NAME")
	}
	if got := OSVersion(); got != want {
		t.Fatalf("OSVersion() = %q, want %q", got, want)
	}
}
