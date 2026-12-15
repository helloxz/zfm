package core

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"zfm/internal/applog"
	"zfm/internal/fsops"
)

func writeCoreTestZip(t *testing.T, path string, files map[string]string) {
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

func TestArchivePreviewSessionNavigateAndExtract(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "bundle.zip")
	writeCoreTestZip(t, zipPath, map[string]string{
		"README.md":       "hello",
		"src/app/main.go": "package main",
	})

	s := NewAppStateWithPath(dir)
	defer s.Close()
	s.WaitAllAsync()

	pane := s.ActivePane()
	if pane == nil || len(pane.Visible) == 0 {
		t.Fatal("expected archive entry in pane")
	}
	var target fsops.Entry
	for _, e := range pane.Visible {
		if e.Name == "bundle.zip" {
			target = e
			break
		}
	}
	if target.Path == "" {
		t.Fatal("bundle.zip not found in pane")
	}

	s.OpenArchivePreview(pane, target)
	if !s.ArchivePreview.Open || !s.ArchivePreview.Loading {
		t.Fatal("expected archive preview opened in loading state")
	}
	s.WaitAllAsync()

	if s.ArchivePreview.Loading || s.ArchivePreview.ErrMsg != "" {
		t.Fatalf("unexpected load state: loading=%v err=%q", s.ArchivePreview.Loading, s.ArchivePreview.ErrMsg)
	}
	if len(s.ArchivePreview.CurrentNodes) != 2 {
		t.Fatalf("expected 2 root nodes, got %d", len(s.ArchivePreview.CurrentNodes))
	}

	// 进入子目录与返回上一级
	s.ArchiveNavigateDir("src")
	if s.ArchivePreview.CurrentDir != "src" || len(s.ArchivePreview.Breadcrumbs) != 1 {
		t.Fatalf("unexpected subdir state: dir=%q crumbs=%v", s.ArchivePreview.CurrentDir, s.ArchivePreview.Breadcrumbs)
	}
	s.ArchiveNavigateDir("src/app")
	if len(s.ArchivePreview.CurrentNodes) != 1 || s.ArchivePreview.CurrentNodes[0].Name != "main.go" {
		t.Fatalf("unexpected nested nodes: %+v", s.ArchivePreview.CurrentNodes)
	}
	if !s.ArchiveGoUp() || s.ArchivePreview.CurrentDir != "src" {
		t.Fatalf("expected ArchiveGoUp to return to src, got %q", s.ArchivePreview.CurrentDir)
	}
	if !s.ArchiveGoUp() || s.ArchivePreview.CurrentDir != "" {
		t.Fatalf("expected ArchiveGoUp to return to root, got %q", s.ArchivePreview.CurrentDir)
	}
	if s.ArchiveGoUp() {
		t.Fatal("ArchiveGoUp at root should return false")
	}

	// 触发解压到同名文件夹：弹窗应立即关闭，后台完成后生成目录并写入日志
	s.ExtractCurrentArchive(true)
	if s.ArchivePreview.Open || s.ArchivePreview.Index != nil {
		t.Fatal("expected preview closed and index released when extraction starts")
	}
	s.WaitAllAsync()

	extractedFile := filepath.Join(dir, "bundle", "src", "app", "main.go")
	data, err := os.ReadFile(extractedFile)
	if err != nil || string(data) != "package main" {
		t.Fatalf("extracted file missing or mismatch: %q, err=%v", string(data), err)
	}

	recent := applog.Recent(5)
	foundLog := false
	for _, e := range recent {
		if e.Kind == applog.KindExtract && e.Level == applog.LevelInfo {
			foundLog = true
			break
		}
	}
	if !foundLog {
		t.Fatalf("expected KindExtract log entry, recent=%+v", recent)
	}
}

// TestArchivePreviewRecordsRecentOnSuccessOnly 验证压缩包预览成功扫描后进入「最近打开」，
// 损坏压缩包停留在读取失败态时不产生最近打开记录。
func TestArchivePreviewRecordsRecentOnSuccessOnly(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "bundle.zip")
	writeCoreTestZip(t, zipPath, map[string]string{"README.md": "hello"})
	badPath := filepath.Join(dir, "broken.zip")
	if err := os.WriteFile(badPath, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(dir)
	defer s.Close()
	s.WaitAllAsync()

	pane := s.ActivePane()
	entryByName := func(name string) fsops.Entry {
		for _, e := range pane.Visible {
			if e.Name == name {
				return e
			}
		}
		t.Fatalf("%s not found in pane", name)
		return fsops.Entry{}
	}

	// 成功预览：扫描完成后记入最近打开
	s.OpenArchivePreview(pane, entryByName("bundle.zip"))
	s.WaitAllAsync()
	if s.ArchivePreview.ErrMsg != "" {
		t.Fatalf("unexpected preview error: %q", s.ArchivePreview.ErrMsg)
	}
	snap := s.RecentSnapshot()
	if len(snap) != 1 || snap[0].Path != zipPath {
		t.Fatalf("expected successful preview recorded in recent, got %+v", snap)
	}
	s.CloseArchivePreview()

	// 损坏压缩包：读取失败不记录
	s.OpenArchivePreview(pane, entryByName("broken.zip"))
	s.WaitAllAsync()
	if s.ArchivePreview.ErrMsg == "" {
		t.Fatal("expected broken archive preview to fail")
	}
	if s.RecentCount() != 1 || s.RecentSnapshot()[0].Path != zipPath {
		t.Fatalf("failed preview must not change recent list, got %+v", s.RecentSnapshot())
	}
}

func TestArchivePreviewTooLargeStillAllowsExtract(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "large.zip")
	writeCoreTestZip(t, zipPath, map[string]string{"a.txt": "ok"})

	s := NewAppStateWithPath(dir)
	defer s.Close()
	s.WaitAllAsync()

	// 模拟流式压缩包超限跳过扫描后的会话态，验证 CanExtract 依然为 true
	s.ArchivePreview = ArchivePreviewSession{
		Open:        true,
		PaneID:      s.ActivePane().ID,
		ArchivePath: zipPath,
		ArchiveName: "large.zip",
		ParentDir:   dir,
		Format:      fsops.ArchiveFormatTarGz,
		Index: &fsops.ArchiveIndex{
			Format:      fsops.ArchiveFormatTarGz,
			ArchiveSize: 300 << 20,
			TooLarge:    true,
		},
	}
	if !s.ArchivePreview.CanExtract() {
		t.Fatal("TooLarge preview should still allow extraction")
	}

	// 处于废纸篓时禁止直接解压
	s.ArchivePreview.InTrash = true
	if s.ArchivePreview.CanExtract() {
		t.Fatal("trash archive preview must disable direct extraction")
	}
}

func TestArchivePartialSelectionAndSingleExtract(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "pack.zip")
	writeCoreTestZip(t, zipPath, map[string]string{
		"docs/guide.txt":  "hello-guide",
		"docs/notes.txt":  "hello-notes",
		"src/app/main.go": "package main",
	})

	s := NewAppStateWithPath(dir)
	defer s.Close()
	s.WaitAllAsync()

	pane := s.ActivePane()
	var target fsops.Entry
	for _, e := range pane.Visible {
		if e.Name == "pack.zip" {
			target = e
			break
		}
	}
	s.OpenArchivePreview(pane, target)
	s.WaitAllAsync()

	// 全选与切换目录清空校验
	s.ArchiveToggleSelectAll()
	if s.ArchivePreview.SelectedCount() != 2 || !s.ArchivePreview.AllCurrentSelected() {
		t.Fatalf("expected all 2 root dirs selected, got %d", s.ArchivePreview.SelectedCount())
	}
	s.ArchiveNavigateDir("docs")
	if s.ArchivePreview.SelectedCount() != 0 {
		t.Fatalf("expected selection cleared on subdir navigation, got %d", s.ArchivePreview.SelectedCount())
	}

	// 右键提取单个文件：弹窗保持打开，并保持压缩包内原有的 docs/guide.txt 目录结构
	s.ExtractSingleArchiveEntry("docs/guide.txt")
	if !s.ArchivePreview.Open {
		t.Fatal("single entry extract should keep archive preview modal open")
	}
	s.WaitAllAsync()

	gotGuide, err := os.ReadFile(filepath.Join(dir, "docs", "guide.txt"))
	if err != nil || string(gotGuide) != "hello-guide" {
		t.Fatalf("expected preserved docs/guide.txt, got %q err=%v", string(gotGuide), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "docs", "notes.txt")); !os.IsNotExist(err) {
		t.Fatal("unselected sibling notes.txt must not be extracted")
	}

	// 勾选 notes.txt 后点击提取选中到同名文件夹：弹窗关闭，只提取 pack/docs/notes.txt
	s.ArchiveToggleSelect("docs/notes.txt")
	if s.ArchivePreview.SelectedCount() != 1 {
		t.Fatalf("expected 1 selected, got %d", s.ArchivePreview.SelectedCount())
	}
	s.ExtractSelectedArchive(true)
	if s.ArchivePreview.Open {
		t.Fatal("ExtractSelectedArchive should close archive modal")
	}
	s.WaitAllAsync()

	gotNotes, err := os.ReadFile(filepath.Join(dir, "pack", "docs", "notes.txt"))
	if err != nil || string(gotNotes) != "hello-notes" {
		t.Fatalf("expected pack/docs/notes.txt, got %q err=%v", string(gotNotes), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pack", "src")); !os.IsNotExist(err) {
		t.Fatal("unselected src must not be extracted into pack/")
	}
}
