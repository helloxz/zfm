package core

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"zfm/internal/fsops"
	"zfm/internal/platform"
)

func TestRecommendOpenWithAppsAndCopyPathText(t *testing.T) {
	root := t.TempDir()

	mockApps := []platform.InstalledApp{
		{Name: "Visual Studio Code", ID: "com.microsoft.VSCode", Path: "/Applications/Visual Studio Code.app"},
		{Name: "Zed", ID: "dev.zed.Zed", Path: "/Applications/Zed.app"},
		{Name: "文本编辑", ID: "com.apple.TextEdit", Path: "/System/Applications/TextEdit.app"},
		{Name: "预览", ID: "com.apple.Preview", Path: "/System/Applications/Preview.app"},
		{Name: "Safari 浏览器", ID: "com.apple.Safari", Path: "/System/Volumes/Preboot/Cryptexes/App/System/Applications/Safari.app"},
		{Name: "计算器", ID: "com.apple.calculator", Path: "/System/Applications/Calculator.app"},
	}
	platform.SetInstalledAppsHandler(func() ([]platform.InstalledApp, error) {
		return mockApps, nil
	})
	defer platform.SetInstalledAppsHandler(nil)
	// 本测试验证跨平台规则推荐回退分支，显式屏蔽宿主按文件查询，避免受运行环境本机 Launch Services 影响。
	platform.SetOpenWithAppsForFileHandler(func(string) ([]platform.InstalledApp, bool, error) {
		return nil, false, nil
	})
	defer platform.SetOpenWithAppsForFileHandler(nil)

	s := NewAppStateWithPath(root)
	s.WaitAllAsync()
	s.InstalledApps = mockApps

	// 1. 代码文件应推荐 VS Code / Zed / 文本编辑，不应混入计算器
	codeApps := s.RecommendOpenWithApps(fsops.Entry{Name: "main.go", Ext: "go", Kind: fsops.KindCode})
	if len(codeApps) < 3 {
		t.Fatalf("expected >=3 recommended apps for .go, got %+v", codeApps)
	}
	for _, a := range codeApps {
		if a.Name == "计算器" {
			t.Fatalf("unexpected unrelated app Calculator in code recommendations")
		}
	}
	if codeApps[0].Name != "Visual Studio Code" {
		t.Fatalf("expected VS Code ranked first for .go, got %+v", codeApps)
	}

	// 2. 图片文件应优先推荐预览
	imgApps := s.RecommendOpenWithApps(fsops.Entry{Name: "pic.png", Ext: "png", Kind: fsops.KindImage})
	if len(imgApps) == 0 || imgApps[0].Name != "预览" {
		t.Fatalf("expected Preview ranked first for .png, got %+v", imgApps)
	}

	// 3. 目录与 .app 包不返回打开方式推荐
	if apps := s.RecommendOpenWithApps(fsops.Entry{Name: "dir", IsDir: true, Kind: fsops.KindFolder}); len(apps) != 0 {
		t.Fatalf("expected no open-with recommendations for folder, got %+v", apps)
	}
	if apps := s.RecommendOpenWithApps(fsops.Entry{Name: "Demo.app", Ext: "app", Kind: fsops.KindApp}); len(apps) != 0 {
		t.Fatalf("expected no open-with recommendations for .app bundle, got %+v", apps)
	}

	// 4. CopyPathText 写入单条与多条完整绝对路径，成功保持静默不弹 Toast，失败时弹错误 Toast
	var copied string
	var clipErr error
	platform.SetClipboardTextHandler(func(text string) error {
		if clipErr != nil {
			return clipErr
		}
		copied = text
		return nil
	})
	defer platform.SetClipboardTextHandler(nil)

	p1 := filepath.Join(root, "a.txt")
	p2 := filepath.Join(root, "b.txt")
	s.CopyPathText([]string{p1})
	if copied != p1 {
		t.Fatalf("single CopyPathText = %q, want %q", copied, p1)
	}
	if toasts := s.DrainToasts(); len(toasts) != 0 {
		t.Fatalf("expected silent CopyPathText on success, got toasts: %+v", toasts)
	}
	s.CopyPathText([]string{p1, p2})
	if copied != strings.Join([]string{p1, p2}, "\n") {
		t.Fatalf("multi CopyPathText = %q, want newline-joined paths", copied)
	}
	if toasts := s.DrainToasts(); len(toasts) != 0 {
		t.Fatalf("expected silent multi CopyPathText on success, got toasts: %+v", toasts)
	}
	copied = ""
	s.CopyPathText([]string{platform.VirtualTrashPath})
	if copied != "" {
		t.Fatalf("expected virtual trash path ignored by CopyPathText, got %q", copied)
	}

	clipErr = errors.New("clipboard busy")
	s.CopyPathText([]string{p1})
	if toasts := s.DrainToasts(); len(toasts) != 1 || !toasts[0].IsError {
		t.Fatalf("expected 1 error toast on clipboard failure, got %+v", toasts)
	}

	// 5. 重复异步刷新本机应用但结果未变化时，不递增 MenuAppsVersion（避免无效图标预热与重绘）
	verBefore := s.MenuAppsVersion
	s.RefreshInstalledAppsAsync()
	s.WaitAllAsync()
	if s.MenuAppsVersion != verBefore {
		t.Fatalf("expected MenuAppsVersion unchanged on identical installed apps, got %d -> %d", verBefore, s.MenuAppsVersion)
	}
}

func TestRecommendOpenWithAppsSystemLookupAndCache(t *testing.T) {
	root := t.TempDir()
	pdfPath := filepath.Join(root, "contract.pdf")

	calls := 0
	mockSysApps := []platform.InstalledApp{
		{Name: "WPS Office", ID: "com.kingsoft.wpsoffice.mac", Path: "/Applications/WPS Office.app", IsDefault: true},
		{Name: "Brave Browser", ID: "com.brave.Browser", Path: "/Applications/Brave Browser.app"},
		{Name: "Firefox", ID: "org.mozilla.firefox", Path: "/Applications/Firefox.app"},
		{Name: "Google Chrome", ID: "com.google.Chrome", Path: "/Applications/Google Chrome.app"},
		{Name: "Helium", ID: "net.imput.helium", Path: "/Applications/Helium.app"},
		{Name: "Microsoft Edge", ID: "com.microsoft.edgemac", Path: "/Applications/Microsoft Edge.app"},
		{Name: "Orion", ID: "com.kagi.kagimacOS", Path: "/Applications/Orion.app"},
		{Name: "Safari 浏览器", ID: "com.apple.Safari", Path: "/Applications/Safari.app"},
		{Name: "UPDF", ID: "com.superace.updf.mac", Path: "/Applications/UPDF.app"},
		{Name: "Zen", ID: "app.zen-browser.zen", Path: "/Applications/Zen.app"},
		{Name: "图书", ID: "com.apple.iBooksX", Path: "/System/Applications/Books.app"},
		{Name: "预览", ID: "com.apple.Preview", Path: "/System/Applications/Preview.app"},
	}
	platform.SetOpenWithAppsForFileHandler(func(p string) ([]platform.InstalledApp, bool, error) {
		if p == pdfPath {
			calls++
			return mockSysApps, true, nil
		}
		return nil, true, nil
	})
	defer platform.SetOpenWithAppsForFileHandler(nil)

	s := NewAppStateWithPath(root)
	s.WaitAllAsync()

	entry := fsops.Entry{Name: "contract.pdf", Path: pdfPath, Ext: "pdf", Kind: fsops.KindPDF}

	// 1. 系统返回 12 个应用应完整透传（不受静态规则 10 条上限截断），且保留默认应用标记
	got := s.RecommendOpenWithApps(entry)
	if len(got) != len(mockSysApps) {
		t.Fatalf("expected all %d system open-with apps, got %d", len(mockSysApps), len(got))
	}
	if !got[0].IsDefault || got[0].Name != "WPS Office" {
		t.Fatalf("expected default WPS Office first, got %+v", got[0])
	}
	if calls != 1 {
		t.Fatalf("expected 1 lookup call, got %d", calls)
	}

	// 2. 再次查询同一路径应命中内存缓存
	got2 := s.RecommendOpenWithApps(entry)
	if len(got2) != len(mockSysApps) || calls != 1 {
		t.Fatalf("expected cache hit (calls=1), got len=%d calls=%d", len(got2), calls)
	}

	// 3. 清空缓存后通过后台预查询可刷新结果并通知 UI 预热新发现的应用图标
	s.ClearOpenWithCache()
	verBefore := s.MenuAppsVersion
	s.PrefetchOpenWithForPathAsync(pdfPath)
	s.WaitAllAsync()
	s.DrainAsync()
	if calls != 2 {
		t.Fatalf("expected 2nd lookup after ClearOpenWithCache, got %d", calls)
	}
	// 第二次发现同一批应用路径时不再重复递增 MenuAppsVersion；新路径才触发图标预热。
	if s.MenuAppsVersion != verBefore {
		t.Fatalf("expected MenuAppsVersion unchanged when discovered paths already recorded, got %d -> %d", verBefore, s.MenuAppsVersion)
	}
	cands := s.OpenWithCandidateAppPaths()
	foundUPDF := false
	for _, p := range cands {
		if p == "/Applications/UPDF.app" {
			foundUPDF = true
			break
		}
	}
	if !foundUPDF {
		t.Fatalf("expected newly discovered UPDF.app in OpenWithCandidateAppPaths, got %v", cands)
	}

	// 4. 首次通过 Prefetch 发现全新应用时应递增 MenuAppsVersion 触发 UI 预热图标
	newPath := filepath.Join(root, "doc.epub")
	platform.SetOpenWithAppsForFileHandler(func(p string) ([]platform.InstalledApp, bool, error) {
		if p == newPath {
			return []platform.InstalledApp{{Name: "Calibre", Path: "/Applications/calibre.app", IsDefault: true}}, true, nil
		}
		return nil, true, nil
	})
	verBefore = s.MenuAppsVersion
	s.PrefetchOpenWithForPathAsync(newPath)
	s.WaitAllAsync()
	s.DrainAsync()
	if s.MenuAppsVersion <= verBefore {
		t.Fatalf("expected MenuAppsVersion incremented when prefetch discovers new app icons")
	}
}
