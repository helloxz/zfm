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

// TestFormatCapacity 校验卷容量的紧凑格式：小数位随量级收减，并去掉末尾多余的 0。
func TestFormatCapacity(t *testing.T) {
	const gib = 1024 * 1024 * 1024
	cases := []struct {
		in   uint64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1536, "1.5 KB"},
		{2 * 1024 * 1024, "2 MB"},
		{3 * gib, "3 GB"},
		{16 * gib, "16 GB"},
		{128 * gib, "128 GB"},
		{1024 * gib, "1 TB"},
		{2 * 1024 * gib, "2 TB"},
	}
	for _, tc := range cases {
		if got := FormatCapacity(tc.in); got != tc.want {
			t.Fatalf("FormatCapacity(%d) = %q, want %q", tc.in, got, tc.want)
		}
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

func TestListSubdirsAndFilter(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"Alpha", "zeta", ".hidden"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 普通文件不应出现在补全候选中
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 指向目录的软链应被视为可进入目录；无权限创建时跳过该断言
	linked := os.Symlink(filepath.Join(dir, "Alpha"), filepath.Join(dir, "Zlink")) == nil

	subdirs, err := ListSubdirs(context.Background(), dir)
	if err != nil {
		t.Fatalf("ListSubdirs failed: %v", err)
	}
	want := []string{".hidden", "Alpha", "zeta"}
	if linked {
		want = []string{".hidden", "Alpha", "zeta", "Zlink"}
	}
	// 按名称不区分大小写排序：.hidden < alpha < zeta < zlink
	if len(subdirs) != len(want) {
		t.Fatalf("expected %d subdirs, got %d (%+v)", len(want), len(subdirs), subdirs)
	}
	for i, name := range want {
		if subdirs[i].Name != name {
			t.Fatalf("subdirs[%d] = %q, want %q (%+v)", i, subdirs[i].Name, name, subdirs)
		}
	}
	if !subdirs[0].Hidden {
		t.Fatalf("expected .hidden marked hidden")
	}
	if subdirs[1].Hidden {
		t.Fatalf("expected Alpha not hidden")
	}

	// 默认隐藏 .hidden，且前缀匹配不区分大小写
	if got := FilterSubdirs(subdirs, "a", false, 10); len(got) != 1 || got[0] != "Alpha" {
		t.Fatalf("expected [Alpha] for prefix a, got %+v", got)
	}
	if got := FilterSubdirs(subdirs, "", false, 2); len(got) != 2 || got[0] != "Alpha" {
		t.Fatalf("expected first 2 visible subdirs, got %+v", got)
	}
	// 空前缀不列点开头目录（避免主目录被点目录占满候选上限）
	all := FilterSubdirs(subdirs, "", true, 50)
	if len(all) != len(want)-1 || all[0] != "Alpha" {
		t.Fatalf("expected non-dot subdirs only, got %+v", all)
	}
	for _, name := range all {
		if name == ".hidden" {
			t.Fatalf("dot-prefixed dir must not be suggested without a dot prefix, got %+v", all)
		}
	}

	// 输入点前缀时点目录重新参与补全
	if got := FilterSubdirs(subdirs, ".", true, 50); len(got) != 1 || got[0] != ".hidden" {
		t.Fatalf("expected [.hidden] for dot prefix, got %+v", got)
	}
	if got := FilterSubdirs(subdirs, ".h", true, 50); len(got) != 1 || got[0] != ".hidden" {
		t.Fatalf("expected [.hidden] for dot prefix .h, got %+v", got)
	}

	// 非点开头的系统隐藏目录（macOS 的 /usr、~/Library）仍按 showHidden 控制
	synthetic := []Subdir{
		{Name: "usr", NameLower: "usr", Hidden: true},
		{Name: ".config", NameLower: ".config", Hidden: true},
		{Name: "Docs", NameLower: "docs"},
	}
	if got := FilterSubdirs(synthetic, "", true, 10); len(got) != 2 || got[0] != "usr" || got[1] != "Docs" {
		t.Fatalf("expected [usr Docs] with hidden allowed, got %+v", got)
	}
	if got := FilterSubdirs(synthetic, "", false, 10); len(got) != 1 || got[0] != "Docs" {
		t.Fatalf("expected [Docs] with hidden filtered, got %+v", got)
	}
	// 点前缀 + showHidden=false：点目录仍受隐藏开关约束
	if got := FilterSubdirs(synthetic, ".", false, 10); len(got) != 0 {
		t.Fatalf("expected no dot dirs when hidden filtered, got %+v", got)
	}

	// CollectSubdirs 与 ListSubdirs 对同一目录应得到一致结果
	entries, err := ReadDir(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	collected := CollectSubdirs(entries)
	if len(collected) != len(subdirs) {
		t.Fatalf("CollectSubdirs mismatch: %+v vs %+v", collected, subdirs)
	}
	for i := range collected {
		if collected[i] != subdirs[i] {
			t.Fatalf("CollectSubdirs[%d] = %+v, want %+v", i, collected[i], subdirs[i])
		}
	}

	// ctx 取消应立即返回
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ListSubdirs(ctx, dir); err == nil {
		t.Fatalf("expected canceled context error")
	}
	if _, err := ListSubdirs(context.Background(), filepath.Join(dir, "missing")); err == nil {
		t.Fatalf("expected error for missing dir")
	}
}
