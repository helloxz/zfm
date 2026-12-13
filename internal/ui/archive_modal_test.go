package zfmui

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/ulikunitz/xz"

	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
)

func writeUITestZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeUITestTarGz(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{
			Name:     name,
			Typeflag: tar.TypeReg,
			Mode:     0o644,
			Size:     int64(len(body)),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSpacePreviewArchiveNavigateAndClose(t *testing.T) {
	dir := t.TempDir()
	writeUITestZip(t, filepath.Join(dir, "project.zip"), map[string]string{
		"README.md":       "# Project",
		"docs/guide.txt":  "guide body",
		"src/app/main.go": "package main",
	})
	if err := os.WriteFile(filepath.Join(dir, "unsupported.7z"), []byte("7z"), 0o644); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(dir)
	defer state.Close()
	state.WaitAllAsync()
	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1000, 680)
	tt.SetDark(true)
	tt.Frame()

	// .7z 按空格不打开压缩包预览
	clickRow(t, tt, "unsupported.7z")
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if state.ArchivePreview.Open {
		t.Fatal("unsupported .7z must not open archive preview")
	}

	// .zip 按空格打开预览弹窗并加载出顶层目录
	clickRow(t, tt, "project.zip")
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()

	if !state.ArchivePreview.Open {
		t.Fatal("expected archive preview modal opened by Space")
	}
	if state.ArchivePreview.Loading {
		t.Fatal("expected archive preview finished loading")
	}

	// 点击顶层子目录 "docs" 进入下一层级
	if err := tt.Click("docs"); err != nil {
		t.Fatalf("click subdir docs: %v", err)
	}
	tt.Frame()
	if state.ArchivePreview.CurrentDir != "docs" {
		t.Fatalf("expected CurrentDir=docs, got %q", state.ArchivePreview.CurrentDir)
	}

	// 按 Backspace 返回根目录
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if state.ArchivePreview.CurrentDir != "" {
		t.Fatalf("expected Backspace to return to root, got %q", state.ArchivePreview.CurrentDir)
	}

	// 再按空格关闭预览弹窗并释放索引
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if state.ArchivePreview.Open || state.ArchivePreview.Index != nil {
		t.Fatal("expected Space to close archive preview modal and release index")
	}
}

func TestArchiveModalExtractToFolderAndTooLargePrompt(t *testing.T) {
	dir := t.TempDir()
	tgzPath := filepath.Join(dir, "assets.tar.gz")
	writeUITestTarGz(t, tgzPath, map[string]string{
		"logo.txt": "svg-data",
	})

	state := core.NewAppStateWithPath(dir)
	defer state.Close()
	state.WaitAllAsync()
	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1000, 680)
	tt.SetDark(true)
	tt.Frame()

	// 1. 正常空格打开 tar.gz 预览并点击「解压到同名文件夹」
	clickRow(t, tt, "assets.tar.gz")
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()

	if !state.ArchivePreview.Open {
		t.Fatal("expected tar.gz preview opened")
	}

	extractLabel := i18n.T(state.Lang, i18n.ArchiveExtractToFolder)
	if err := tt.Click(extractLabel); err != nil {
		t.Fatalf("click extract button %q: %v", extractLabel, err)
	}
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()

	if state.ArchivePreview.Open {
		t.Fatal("expected archive modal closed after clicking extract")
	}
	got, err := os.ReadFile(filepath.Join(dir, "assets", "logo.txt"))
	if err != nil || string(got) != "svg-data" {
		t.Fatalf("extracted tar.gz content mismatch: %q, err=%v", string(got), err)
	}

	// 2. 模拟流式压缩包超过 256 MB 预览上限：弹窗仍正常渲染提示，且点击「解压到当前目录」可正常执行
	state.ArchivePreview = core.ArchivePreviewSession{
		Open:        true,
		PaneID:      state.ActivePane().ID,
		ArchivePath: tgzPath,
		ArchiveName: "assets.tar.gz",
		ParentDir:   dir,
		Format:      fsops.ArchiveFormatTarGz,
		ArchiveSize: 300 << 20,
		SizeText:    fsops.FormatSize(300 << 20),
		Index: &fsops.ArchiveIndex{
			Format:      fsops.ArchiveFormatTarGz,
			ArchiveSize: 300 << 20,
			TooLarge:    true,
		},
		Version: 99,
	}
	tt.Frame()

	extractHereLabel := i18n.T(state.Lang, i18n.ArchiveExtractHere)
	if err := tt.Click(extractHereLabel); err != nil {
		t.Fatalf("click extract here on TooLarge modal: %v", err)
	}
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()

	if state.ArchivePreview.Open {
		t.Fatal("expected modal closed after extracting TooLarge archive")
	}
	gotHere, err := os.ReadFile(filepath.Join(dir, "logo.txt"))
	if err != nil || string(gotHere) != "svg-data" {
		t.Fatalf("expected logo.txt extracted to current dir, got %q, err=%v", string(gotHere), err)
	}
}

func TestArchiveModalCheckboxSelectionAndRightClickExtract(t *testing.T) {
	dir := t.TempDir()
	writeUITestZip(t, filepath.Join(dir, "project.zip"), map[string]string{
		"README.md":       "# Project",
		"docs/guide.txt":  "guide body",
		"docs/spec.txt":   "spec body",
		"src/app/main.go": "package main",
	})

	state := core.NewAppStateWithPath(dir)
	defer state.Close()
	state.WaitAllAsync()
	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1000, 680)
	tt.SetDark(true)
	tt.Frame()

	// 打开压缩包预览并进入 docs/
	clickRow(t, tt, "project.zip")
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()

	// 先在根目录勾选 README.md，再点进 docs/ 验证勾选被自动清空
	if err := tt.Click("select README.md"); err != nil {
		t.Fatalf("click checkbox for README.md: %v", err)
	}
	tt.Frame()
	if state.ArchivePreview.SelectedCount() != 1 {
		t.Fatalf("expected 1 selected in root, got %d", state.ArchivePreview.SelectedCount())
	}

	if err := tt.Click("docs"); err != nil {
		t.Fatalf("enter docs dir: %v", err)
	}
	tt.Frame()
	if state.ArchivePreview.CurrentDir != "docs" || state.ArchivePreview.SelectedCount() != 0 {
		t.Fatalf("expected subdir docs with cleared selection, dir=%q sel=%d", state.ArchivePreview.CurrentDir, state.ArchivePreview.SelectedCount())
	}

	// 右键 guide.txt 菜单选择「提取到当前目录」：弹窗应保持打开并保持 docs/guide.txt 原目录结构
	if err := tt.RightClick("guide.txt"); err != nil {
		t.Fatalf("right click guide.txt: %v", err)
	}
	if err := tt.ChooseMenuItem(i18n.T(state.Lang, i18n.ArchiveMenuExtractHere)); err != nil {
		t.Fatalf("choose context menu extract here (menu=%v): %v", tt.Menu(), err)
	}
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()

	if !state.ArchivePreview.Open {
		t.Fatal("right-click single extract must keep modal open")
	}
	gotGuide, err := os.ReadFile(filepath.Join(dir, "docs", "guide.txt"))
	if err != nil || string(gotGuide) != "guide body" {
		t.Fatalf("expected preserved docs/guide.txt, got %q err=%v", string(gotGuide), err)
	}

	// 勾选 spec.txt 后，底栏主按钮变为「提取选中到同名文件夹 (1)」，点击后关闭弹窗并仅提取该文件
	if err := tt.Click("select spec.txt"); err != nil {
		t.Fatalf("check spec.txt: %v", err)
	}
	tt.Frame()
	if state.ArchivePreview.SelectedCount() != 1 {
		t.Fatalf("expected 1 selected in docs, got %d", state.ArchivePreview.SelectedCount())
	}

	// 验证勾选后按清空按钮还原
	if err := tt.Click(i18n.T(state.Lang, i18n.ArchiveClearSelection)); err != nil {
		t.Fatalf("click clear selection: %v", err)
	}
	tt.Frame()
	if state.ArchivePreview.SelectedCount() != 0 {
		t.Fatalf("expected 0 selected after clear, got %d", state.ArchivePreview.SelectedCount())
	}

	// 再次勾选 spec.txt 并点底栏「提取选中到同名文件夹 (1)」
	if err := tt.Click("select spec.txt"); err != nil {
		t.Fatalf("re-check spec.txt: %v", err)
	}
	tt.Frame()
	btnLabel := fmt.Sprintf(i18n.T(state.Lang, i18n.ArchiveExtractSelectedFolder), 1)
	if err := tt.Click(btnLabel); err != nil {
		t.Fatalf("click %q: %v", btnLabel, err)
	}
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()

	if state.ArchivePreview.Open {
		t.Fatal("expected modal closed after extracting selected entries")
	}
	gotSpec, err := os.ReadFile(filepath.Join(dir, "project", "docs", "spec.txt"))
	if err != nil || string(gotSpec) != "spec body" {
		t.Fatalf("expected project/docs/spec.txt, got %q err=%v", string(gotSpec), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "project", "src")); !os.IsNotExist(err) {
		t.Fatal("unselected src must not be extracted")
	}
}

func TestSpacePreviewSingleGzAndTarXz(t *testing.T) {
	dir := t.TempDir()

	// 创建单文件 .gz
	gzPath := filepath.Join(dir, "app.log.gz")
	gf, err := os.Create(gzPath)
	if err != nil {
		t.Fatal(err)
	}
	gw := gzip.NewWriter(gf)
	if _, err := gw.Write([]byte("log-line-1\n")); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gf.Close(); err != nil {
		t.Fatal(err)
	}

	// 创建 .tar.xz
	txzPath := filepath.Join(dir, "pkg.tar.xz")
	xf, err := os.Create(txzPath)
	if err != nil {
		t.Fatal(err)
	}
	xw, err := xz.NewWriter(xf)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(xw)
	body := "xz-payload"
	if err := tw.WriteHeader(&tar.Header{
		Name:     "pkg/info.txt",
		Typeflag: tar.TypeReg,
		Mode:     0o644,
		Size:     int64(len(body)),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := xw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := xf.Close(); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(dir)
	defer state.Close()
	state.WaitAllAsync()
	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1000, 680)
	tt.SetDark(true)
	tt.Frame()

	// 1. 空格预览 .gz 并解压到当前目录
	clickRow(t, tt, "app.log.gz")
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()
	if !state.ArchivePreview.Open || len(state.ArchivePreview.CurrentNodes) != 1 || state.ArchivePreview.CurrentNodes[0].Name != "app.log" {
		t.Fatalf("unexpected .gz preview state: open=%v nodes=%+v", state.ArchivePreview.Open, state.ArchivePreview.CurrentNodes)
	}
	if err := tt.Click(i18n.T(state.Lang, i18n.ArchiveExtractHere)); err != nil {
		t.Fatalf("click extract here for .gz: %v", err)
	}
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()
	if got, err := os.ReadFile(filepath.Join(dir, "app.log")); err != nil || string(got) != "log-line-1\n" {
		t.Fatalf("extracted .gz mismatch: %q err=%v", string(got), err)
	}

	// 2. 空格预览 .tar.xz 并解压到当前目录
	clickRow(t, tt, "pkg.tar.xz")
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()
	if !state.ArchivePreview.Open || state.ArchivePreview.Format != fsops.ArchiveFormatTarXz {
		t.Fatalf("unexpected .tar.xz preview state: open=%v fmt=%v", state.ArchivePreview.Open, state.ArchivePreview.Format)
	}
	if err := tt.Click(i18n.T(state.Lang, i18n.ArchiveExtractHere)); err != nil {
		t.Fatalf("click extract here for .tar.xz: %v", err)
	}
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()
	if got, err := os.ReadFile(filepath.Join(dir, "pkg", "info.txt")); err != nil || string(got) != "xz-payload" {
		t.Fatalf("extracted .tar.xz mismatch: %q err=%v", string(got), err)
	}
}
