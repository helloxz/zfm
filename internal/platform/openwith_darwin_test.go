//go:build darwin

package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestDarwinOpenWithAPIInit(t *testing.T) {
	api, err := darwinOpenWithOnce()
	if err != nil {
		t.Fatalf("darwinOpenWithOnce failed: %v", err)
	}
	if api.clsWorkspace == 0 || api.clsOpenPanel == 0 || api.clsOpQueue == 0 || api.clsApp == 0 {
		t.Fatalf("expected AppKit / Foundation classes resolved: %+v", api)
	}
	if api.clsUTType == 0 {
		t.Fatalf("expected UniformTypeIdentifiers UTType class available on macOS 11+")
	}
}

func TestWithAutoreleasePoolConcurrentAndOpenWithNoCrash(t *testing.T) {
	dir := t.TempDir()
	pdf := filepath.Join(dir, "sample.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	const workers = 8
	const iters = 40
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				// 主动触发调度与系统调用，回归验证锁定 OS 线程后 push/pop 绝不会跨线程崩在 AutoreleasePoolPage::pop。
				withAutoreleasePool(func() {
					runtime.Gosched()
					_, _ = os.Stat(pdf)
				})
				if _, supported, err := openWithAppsForFilePlatform(pdf); err != nil || !supported {
					t.Errorf("openWithAppsForFilePlatform failed: supported=%v err=%v", supported, err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestNormalizeDarwinOpenWithApps(t *testing.T) {
	home := "/Users/tester"
	symlinks := map[string]string{
		"/Applications/Safari.app": "/System/Volumes/Preboot/Cryptexes/App/System/Applications/Safari.app",
	}
	missing := map[string]bool{
		"/Applications/Ghost.app": true,
	}

	raw := []InstalledApp{
		{Name: "UPDF.app", ID: "com.superace.updf.mac", Path: "/Applications/UPDF.app"},
		{Name: "预览", ID: "com.apple.Preview", Path: "/System/Applications/Preview.app"},
		{Name: "Safari 浏览器", ID: "com.apple.Safari", Path: "/System/Volumes/Preboot/Cryptexes/App/System/Applications/Safari.app"},
		{Name: "Safari 浏览器", ID: "com.apple.Safari", Path: "/Applications/Safari.app"},
		{Name: "WPS Office", ID: "com.kingsoft.wpsoffice.mac", Path: "/Volumes/Backup/WPS Office.app"},
		{Name: "WPS Office", ID: "com.kingsoft.wpsoffice.mac", Path: "/Applications/WPS Office.app"},
		{Name: "Brave Browser", ID: "com.brave.Browser", Path: "/Applications/Brave Browser.app"},
		{Name: "ZFM", ID: "org.xiaoz.zfm", Path: "/Applications/ZFM.app"},
		{Name: "ZFM Dev", ID: "org.xiaoz.zfm.dev", Path: "/tmp/ZFM.app"},
		{Name: "Trashed", ID: "com.example.trash", Path: "/Users/tester/.Trash/Trashed.app"},
		{Name: "BuildApp", ID: "com.example.build", Path: "/Users/tester/Library/Developer/Xcode/DerivedData/Demo/BuildApp.app"},
		{Name: "Ghost", ID: "com.example.ghost", Path: "/Applications/Ghost.app"},
		{Name: "NotAnApp", ID: "com.example.bin", Path: "/usr/local/bin/tool"},
	}

	got := normalizeDarwinOpenWithApps(
		raw,
		"/Applications/WPS Office.app",
		"org.xiaoz.zfm",
		"/Applications/ZFM.app",
		darwinAppPathChecks{
			homeDir: home,
			evalSym: func(p string) (string, error) {
				if target, ok := symlinks[p]; ok {
					return target, nil
				}
				return p, nil
			},
			exists: func(p string) bool {
				return !missing[p]
			},
		},
	)

	// 期望结果：WPS Office 置顶且 IsDefault=true，其余按名称不区分大小写排序；
	// Safari 去重后保留 /Applications/Safari.app；ZFM、回收站、DerivedData、不存在路径和非 .app 全部过滤。
	wantNames := []string{"WPS Office", "Brave Browser", "Safari 浏览器", "UPDF", "预览"}
	if len(got) != len(wantNames) {
		t.Fatalf("got %d apps (%+v), want %d (%v)", len(got), got, len(wantNames), wantNames)
	}
	for i, want := range wantNames {
		if got[i].Name != want {
			t.Fatalf("apps[%d].Name = %q, want %q (all=%+v)", i, got[i].Name, want, got)
		}
	}
	if !got[0].IsDefault || got[0].Path != "/Applications/WPS Office.app" {
		t.Fatalf("expected default WPS Office from /Applications ranked first, got %+v", got[0])
	}
	for i := 1; i < len(got); i++ {
		if got[i].IsDefault {
			t.Fatalf("unexpected non-first default app: %+v", got[i])
		}
	}
	if got[2].Path != "/Applications/Safari.app" {
		t.Fatalf("expected /Applications/Safari.app preferred over Preboot target, got %q", got[2].Path)
	}
}

func TestTrimAppSuffix(t *testing.T) {
	cases := map[string]string{
		"Preview.app":    "Preview",
		"UPDF.APP":       "UPDF",
		"WPS Office":     "WPS Office",
		"Safari 浏览器.app": "Safari 浏览器",
	}
	for in, want := range cases {
		if got := trimAppSuffix(in); got != want {
			t.Errorf("trimAppSuffix(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestDarwinOpenWithProbe 是只读本机自查工具：
// 运行 `ZFM_OPENWITH_PROBE=/path/to/file.pdf go test ./internal/platform -run TestDarwinOpenWithProbe -v`
// 可打印当前系统 Launch Services 为目标文件返回的真实「打开方式」列表。
func TestDarwinOpenWithProbe(t *testing.T) {
	target := strings.TrimSpace(os.Getenv("ZFM_OPENWITH_PROBE"))
	if target == "" {
		t.Skip("set ZFM_OPENWITH_PROBE=/path/to/file to inspect real Launch Services results")
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		t.Fatal(err)
	}
	apps, supported, err := openWithAppsForFilePlatform(abs)
	if err != nil {
		t.Fatalf("openWithAppsForFilePlatform(%q): %v", abs, err)
	}
	t.Logf("supported=%v count=%d", supported, len(apps))
	for i, a := range apps {
		t.Logf("  [%02d] default=%v name=%q id=%q path=%q", i, a.IsDefault, a.Name, a.ID, a.Path)
	}
}
