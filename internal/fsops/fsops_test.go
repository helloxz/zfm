package fsops

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadDirAndFilterSort(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "beta_dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "alpha_dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite("main.go", []byte("package main\n"))
	mustWrite("README.md", make([]byte, 2048))
	mustWrite(".env", []byte("SECRET=1"))

	entries, err := ReadDir(context.Background(), dir)
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	if len(entries) != 5 {
		t.Fatalf("expected 5 entries, got %d", len(entries))
	}

	// 1. 文件夹置顶（foldersFirst=true）且按名称升序
	vis := FilterAndSort(entries, false, "", SortName, true, true)
	if len(vis) != 4 {
		t.Fatalf("expected 4 visible entries without hidden, got %d", len(vis))
	}
	if vis[0].Name != "alpha_dir" || vis[1].Name != "beta_dir" {
		t.Fatalf("expected folders pinned and sorted first, got %q, %q", vis[0].Name, vis[1].Name)
	}
	if vis[2].Name != "main.go" || vis[3].Name != "README.md" {
		t.Fatalf("expected files sorted case-insensitively, got %q, %q", vis[2].Name, vis[3].Name)
	}

	// 2. 混合排序（foldersFirst=false）按修改日期降序：文件夹与文件按时间穿插排列
	t1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	t4 := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	_ = os.Chtimes(filepath.Join(dir, "README.md"), t4, t4)
	_ = os.Chtimes(filepath.Join(dir, "beta_dir"), t3, t3)
	_ = os.Chtimes(filepath.Join(dir, "main.go"), t2, t2)
	_ = os.Chtimes(filepath.Join(dir, "alpha_dir"), t1, t1)

	entriesTimed, err := ReadDir(context.Background(), dir)
	if err != nil {
		t.Fatalf("ReadDir after Chtimes: %v", err)
	}
	visMixed := FilterAndSort(entriesTimed, false, "", SortModTime, false, false)
	wantMixed := []string{"README.md", "beta_dir", "main.go", "alpha_dir"}
	for i, want := range wantMixed {
		if visMixed[i].Name != want {
			t.Fatalf("mixed modtime[%d] = %q, want %q (all=%+v)", i, visMixed[i].Name, want, visMixed)
		}
	}

	// 3. 开启隐藏文件 + 关键字过滤
	visHidden := FilterAndSort(entries, true, "ENV", SortName, true, false)
	if len(visHidden) != 1 || visHidden[0].Name != ".env" {
		t.Fatalf("expected .env match, got %+v", visHidden)
	}

	// 4. 按大小降序：文件夹置顶模式下大文件紧随文件夹之后
	visSize := FilterAndSort(entries, false, "", SortSize, false, true)
	if !visSize[0].IsDir || !visSize[1].IsDir || visSize[2].Name != "README.md" {
		t.Fatalf("expected folders first then largest file README.md, got %q", visSize[2].Name)
	}
}

func TestReadDirCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := ReadDir(ctx, t.TempDir())
	if err == nil {
		t.Fatalf("expected error on canceled context")
	}
}

func TestFormatSize(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{-1, "--"},
		{0, "0 B"},
		{512, "512 B"},
		{1536, "1.5 KB"},
		{2 * 1024 * 1024, "2.0 MB"},
		{3 * 1024 * 1024 * 1024, "3.00 GB"},
		{2 * 1024 * 1024 * 1024 * 1024, "2.00 TB"},
	}
	for _, tc := range cases {
		if got := FormatSize(tc.in); got != tc.want {
			t.Fatalf("FormatSize(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}

	ts := time.Date(2026, 12, 7, 9, 5, 42, 0, time.UTC)
	if got := formatModTime(ts); got != "2026-12-07 09:05" {
		t.Fatalf("formatModTime = %q, want 2026-12-07 09:05", got)
	}

	if got := dirJoinPrefix(".") + "a.txt"; got != filepath.Join(".", "a.txt") {
		t.Fatalf("dirJoinPrefix(\".\") mismatch: got %q", got)
	}
	root := string(filepath.Separator)
	if got := dirJoinPrefix(root) + "tmp"; got != filepath.Join(root, "tmp") {
		t.Fatalf("dirJoinPrefix(root) mismatch: got %q", got)
	}
}

func TestClassifyFileAndBadge(t *testing.T) {
	cases := []struct {
		name      string
		wantKind  EntryKind
		wantBadge string
	}{
		{"report.pdf", KindPDF, "PDF"},
		{"contract.docx", KindDoc, "DOCX"},
		{"legacy.doc", KindDoc, "DOC"},
		{"budget.xlsx", KindSpreadsheet, "XLSX"},
		{"export.csv", KindSpreadsheet, "CSV"},
		{"deck.pptx", KindPresentation, "PPTX"},
		{"README.md", KindMarkdown, "MD"},
		{"guide.markdown", KindMarkdown, "MD"},
		{"notes.txt", KindText, "TXT"},
		{"server.log", KindText, "LOG"},
		{"LICENSE", KindText, ""},
		{"main.go", KindCode, "GO"},
		{"Makefile", KindCode, ""},
		{"config.yaml", KindConfig, "YAML"},
		{"settings.json", KindConfig, "JSON"},
		{"tsconfig.jsonc", KindConfig, "JSON"},
		{".env", KindConfig, "ENV"},
		{".env.local", KindConfig, "ENV"},
		{".gitignore", KindConfig, ""},
		{"photo.jpeg", KindImage, "JPG"},
		{"clip.mp4", KindVideo, "MP4"},
		{"song.flac", KindAudio, "FLAC"},
		{"backup.tar.gz", KindArchive, "GZ"},
		{"installer.dmg", KindDiskImage, "DMG"},
		{"ubuntu.iso", KindDiskImage, "ISO"},
		{"setup.exe", KindExecutable, "EXE"},
		{"tool.AppImage", KindExecutable, ""},
		{"archive.unknownext", KindFile, ""},
		{"plain", KindFile, ""},
	}

	dir := t.TempDir()
	for _, tc := range cases {
		if err := os.WriteFile(filepath.Join(dir, tc.name), []byte("x"), 0o644); err != nil {
			t.Fatalf("write %s: %v", tc.name, err)
		}
	}

	entries, err := ReadDir(context.Background(), dir)
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	byName := make(map[string]Entry, len(entries))
	for _, e := range entries {
		byName[e.Name] = e
	}

	for _, tc := range cases {
		got, ok := byName[tc.name]
		if !ok {
			t.Fatalf("missing entry %q", tc.name)
		}
		if got.Kind != tc.wantKind {
			t.Errorf("%s: Kind = %v, want %v", tc.name, got.Kind, tc.wantKind)
		}
		if got.Badge != tc.wantBadge {
			t.Errorf("%s: Badge = %q, want %q", tc.name, got.Badge, tc.wantBadge)
		}
	}
}
