//go:build darwin

package platform

import (
	"os"
	"testing"
)

func TestIsTranslocatedBundlePath(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/private/var/folders/xx/yy/T/AppTranslocation/1234-5678/d/ZFM.app", true},
		{"/Applications/ZFM.app", false},
		{"/Users/demo/Applications/ZFM.app", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := isTranslocatedBundlePath(tc.path); got != tc.want {
			t.Errorf("isTranslocatedBundlePath(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestAppBundlePathFromExecutable(t *testing.T) {
	if got := appBundlePathFromExecutable("/Applications/ZFM.app/Contents/MacOS/ZFM"); got != "/Applications/ZFM.app" {
		t.Fatalf("got %q, want /Applications/ZFM.app", got)
	}
	if got := appBundlePathFromExecutable("/usr/local/bin/zfm"); got != "" {
		t.Fatalf("expected empty for non-bundle binary, got %q", got)
	}
}

// TestLaunchServicesReadFolders 验证 purego 动态绑定 CoreFoundation / LaunchServices / NSWorkspace 可用，
// 并打印 public.folder 当前的默认处理器（只读，不改写系统设置）。
// 该用例依赖真实 macOS 环境，默认跳过：
//
//	ZFM_LS_PROBE=1 go test ./internal/platform -run TestLaunchServicesReadFolders -v
func TestLaunchServicesReadFolders(t *testing.T) {
	if os.Getenv("ZFM_LS_PROBE") != "1" {
		t.Skip("set ZFM_LS_PROBE=1 to probe LaunchServices")
	}
	ls, err := launchServicesOnce()
	if err != nil {
		t.Fatalf("bind LaunchServices: %v", err)
	}
	ws, err := workspaceTakeOverOnce()
	if err != nil {
		t.Fatalf("bind NSWorkspace: %v", err)
	}
	wsHandler, err := ws.defaultHandler(ls, folderContentType)
	if err != nil {
		t.Fatalf("NSWorkspace read default handler: %v", err)
	}
	lsHandler, err := ls.defaultHandler(folderContentType)
	if err != nil {
		t.Fatalf("LaunchServices read default handler: %v", err)
	}
	t.Logf("NSWorkspace public.folder 默认处理器: %q", wsHandler)
	t.Logf("LaunchServices public.folder 默认处理器: %q", lsHandler)
	t.Logf("全局 NSFileViewer: %q", globalFileViewer())
	if wsHandler == "" && lsHandler == "" {
		t.Fatal("expected a default handler for public.folder")
	}
}
