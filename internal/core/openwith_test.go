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
