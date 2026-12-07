//go:build darwin

package platform

import (
	"os"
	"testing"
)

// TestLaunchServicesReadFolders 验证 purego 动态绑定 CoreFoundation / LaunchServices 可用，
// 并打印 public.folder 当前的默认处理器（只读，不改写系统设置）。
// 该用例依赖真实 macOS 环境，默认跳过：
//
//	ZFM_LS_PROBE=1 go test ./internal/platform -run TestLaunchServicesReadFolders -v
func TestLaunchServicesReadFolders(t *testing.T) {
	if os.Getenv("ZFM_LS_PROBE") != "1" {
		t.Skip("set ZFM_LS_PROBE=1 to probe LaunchServices")
	}
	api, err := launchServicesOnce()
	if err != nil {
		t.Fatalf("bind LaunchServices: %v", err)
	}
	handler, err := api.defaultHandler(folderContentType)
	if err != nil {
		t.Fatalf("read default handler: %v", err)
	}
	t.Logf("public.folder 默认处理器: %q", handler)
	t.Logf("全局 NSFileViewer: %q", globalFileViewer())
	if handler == "" {
		t.Fatal("expected a default handler for public.folder")
	}
}
