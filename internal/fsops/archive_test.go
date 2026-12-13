package fsops

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ulikunitz/xz"
	"golang.org/x/text/encoding/simplifiedchinese"
)

func createTestZip(t *testing.T, path string, entries []struct {
	name      string
	content   string
	isDir     bool
	nonUTF8   bool
	encrypted bool
}) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create zip: %v", err)
	}
	zw := zip.NewWriter(f)
	for _, e := range entries {
		hdr := &zip.FileHeader{
			Name:     e.name,
			Method:   zip.Deflate,
			Modified: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
			NonUTF8:  e.nonUTF8,
		}
		if e.isDir {
			hdr.SetMode(os.ModeDir | 0o755)
		} else {
			hdr.SetMode(0o644)
		}
		if e.encrypted {
			hdr.Flags |= 0x1
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("zip create header %q: %v", e.name, err)
		}
		if !e.isDir && e.content != "" {
			if _, err := w.Write([]byte(e.content)); err != nil {
				t.Fatalf("zip write %q: %v", e.name, err)
			}
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip writer: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close zip file: %v", err)
	}
}

func createTestTar(t *testing.T, path string, gzipped bool, entries []struct {
	name     string
	content  string
	typeflag byte
	linkname string
}) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create tar: %v", err)
	}
	defer f.Close()

	var tw *tar.Writer
	var gw *gzip.Writer
	if gzipped {
		gw = gzip.NewWriter(f)
		tw = tar.NewWriter(gw)
	} else {
		tw = tar.NewWriter(f)
	}

	for _, e := range entries {
		tf := e.typeflag
		if tf == 0 {
			tf = tar.TypeReg
		}
		hdr := &tar.Header{
			Name:     e.name,
			Typeflag: tf,
			Mode:     0o644,
			ModTime:  time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
			Linkname: e.linkname,
		}
		if tf == tar.TypeDir {
			hdr.Mode = 0o755
		} else if tf == tar.TypeReg {
			hdr.Size = int64(len(e.content))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar write header %q: %v", e.name, err)
		}
		if tf == tar.TypeReg && e.content != "" {
			if _, err := tw.Write([]byte(e.content)); err != nil {
				t.Fatalf("tar write %q: %v", e.name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar writer: %v", err)
	}
	if gw != nil {
		if err := gw.Close(); err != nil {
			t.Fatalf("close gzip writer: %v", err)
		}
	}
}

func TestArchiveFormatDetectionAndBaseName(t *testing.T) {
	cases := []struct {
		name     string
		wantFmt  ArchiveFormat
		wantBase string
	}{
		{"release.zip", ArchiveFormatZip, "release"},
		{"backup.TAR.GZ", ArchiveFormatTarGz, "backup"},
		{"pkg.tgz", ArchiveFormatTarGz, "pkg"},
		{"logs.tar.bz2", ArchiveFormatTarBz2, "logs"},
		{"logs.tbz2", ArchiveFormatTarBz2, "logs"},
		{"kernel.tar.xz", ArchiveFormatTarXz, "kernel"},
		{"pkg.txz", ArchiveFormatTarXz, "pkg"},
		{"access.log.gz", ArchiveFormatGz, "access.log"},
		{"data.tar", ArchiveFormatTar, "data"},
		{"bundle.7z", ArchiveFormatNone, "bundle.7z_extracted"},
		{"movie.rar", ArchiveFormatNone, "movie.rar_extracted"},
	}
	for _, tc := range cases {
		if got := DetectArchiveFormat(tc.name); got != tc.wantFmt {
			t.Errorf("DetectArchiveFormat(%q) = %v, want %v", tc.name, got, tc.wantFmt)
		}
		if got := ArchiveBaseDirName(tc.name); got != tc.wantBase {
			t.Errorf("ArchiveBaseDirName(%q) = %q, want %q", tc.name, got, tc.wantBase)
		}
	}

	if ArchiveFormatTarXz.StreamPreviewLimit() != ArchiveXZPreviewMaxBytes {
		t.Fatalf("tar.xz limit = %d, want %d", ArchiveFormatTarXz.StreamPreviewLimit(), ArchiveXZPreviewMaxBytes)
	}
	if ArchiveFormatTarGz.StreamPreviewLimit() != ArchiveStreamPreviewMaxBytes {
		t.Fatalf("tar.gz limit = %d, want %d", ArchiveFormatTarGz.StreamPreviewLimit(), ArchiveStreamPreviewMaxBytes)
	}
	if ArchiveFormatGz.StreamPreviewLimit() != 0 || ArchiveFormatZip.StreamPreviewLimit() != 0 {
		t.Fatal("single .gz and .zip should not have stream preview size limit")
	}

	if CanPreviewArchiveEntry(Entry{Name: "foo.7z", Path: "/tmp/foo.7z"}) {
		t.Fatal("7z should not be previewable")
	}
	if CanPreviewArchiveEntry(Entry{Name: "foo.rar", Path: "/tmp/foo.rar"}) {
		t.Fatal("rar should not be previewable")
	}
	if CanPreviewArchiveEntry(Entry{Name: "dir.zip", Path: "/tmp/dir.zip", IsDir: true}) {
		t.Fatal("directory named .zip must not be previewable")
	}
	if !CanPreviewArchiveEntry(Entry{Name: "app.tar.gz", Path: "/tmp/app.tar.gz"}) {
		t.Fatal("tar.gz file should be previewable")
	}
}

func TestInspectZipHierarchySortingAndGBKName(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "sample.zip")

	gbkName, err := simplifiedchinese.GB18030.NewEncoder().String("文档/中文说明.txt")
	if err != nil {
		t.Fatalf("encode gbk: %v", err)
	}

	createTestZip(t, zipPath, []struct {
		name      string
		content   string
		isDir     bool
		nonUTF8   bool
		encrypted bool
	}{
		{name: "README.md", content: "# Hello"},
		{name: "src/ui/view.go", content: "package ui"},
		{name: "src/main.go", content: "package main"},
		{name: gbkName, content: "你好世界", nonUTF8: true},
	})

	idx, err := InspectArchive(context.Background(), zipPath)
	if err != nil {
		t.Fatalf("InspectArchive: %v", err)
	}
	if idx.Format != ArchiveFormatZip {
		t.Fatalf("format = %v, want zip", idx.Format)
	}
	if idx.TotalFiles != 4 {
		t.Fatalf("TotalFiles = %d, want 4", idx.TotalFiles)
	}
	// 自动补齐的隐式父目录：src、src/ui、文档
	if idx.TotalDirs != 3 {
		t.Fatalf("TotalDirs = %d, want 3", idx.TotalDirs)
	}
	root := idx.Children[""]
	if len(root) != 3 {
		t.Fatalf("root len = %d, want 3 (%+v)", len(root), root)
	}
	// 文件夹置顶（src / 文档），普通文件在后（README.md）
	if !root[0].IsDir || !root[1].IsDir || root[2].IsDir || root[2].Name != "README.md" {
		t.Fatalf("unexpected root sort order: %+v", root)
	}
	docChildren := idx.Children["文档"]
	if len(docChildren) != 1 || docChildren[0].Name != "中文说明.txt" {
		t.Fatalf("GB18030 decoding failed: %+v", docChildren)
	}
	uiChildren := idx.Children["src/ui"]
	if len(uiChildren) != 1 || uiChildren[0].Name != "view.go" {
		t.Fatalf("nested subdir mismatch: %+v", uiChildren)
	}
}

func TestInspectLimitsStreamVsIndexedAndTruncation(t *testing.T) {
	dir := t.TempDir()
	tgzPath := filepath.Join(dir, "big.tar.gz")
	zipPath := filepath.Join(dir, "many.zip")
	tarPath := filepath.Join(dir, "plain.tar")

	payload := string(make([]byte, 2048))
	createTestTar(t, tgzPath, true, []struct {
		name     string
		content  string
		typeflag byte
		linkname string
	}{
		{name: "a.txt", content: payload},
	})
	createTestTar(t, tarPath, false, []struct {
		name     string
		content  string
		typeflag byte
		linkname string
	}{
		{name: "a.txt", content: payload},
	})
	createTestZip(t, zipPath, []struct {
		name      string
		content   string
		isDir     bool
		nonUTF8   bool
		encrypted bool
	}{
		{name: "f1.txt", content: "111"},
		{name: "f2.txt", content: "222"},
		{name: "f3.txt", content: "333"},
	})

	// 流式 tar.gz 超过体积上限：返回 TooLarge=true 且跳过扫描
	tgzIdx, err := inspectArchiveWithLimits(context.Background(), tgzPath, 10, 100)
	if err != nil {
		t.Fatalf("inspect tgz: %v", err)
	}
	if !tgzIdx.TooLarge {
		t.Fatalf("expected TooLarge=true for stream tar.gz over limit")
	}
	if len(tgzIdx.Children) != 0 {
		t.Fatalf("expected empty Children when TooLarge=true")
	}

	// 未压缩 .tar 与 .zip 不受流式体积上限约束，照常扫描
	tarIdx, err := inspectArchiveWithLimits(context.Background(), tarPath, 10, 100)
	if err != nil {
		t.Fatalf("inspect tar: %v", err)
	}
	if tarIdx.TooLarge || tarIdx.TotalFiles != 1 {
		t.Fatalf("plain tar should not be blocked by stream size limit: %+v", tarIdx)
	}

	zipIdx, err := inspectArchiveWithLimits(context.Background(), zipPath, 10, 2)
	if err != nil {
		t.Fatalf("inspect zip: %v", err)
	}
	if zipIdx.TooLarge {
		t.Fatalf("zip should not be blocked by stream size limit")
	}
	if !zipIdx.Truncated || zipIdx.TotalFiles != 2 {
		t.Fatalf("expected Truncated=true and TotalFiles=2, got truncated=%v files=%d", zipIdx.Truncated, zipIdx.TotalFiles)
	}
}

func TestExtractArchiveSubfolderHereCollisionAndSafety(t *testing.T) {
	dir := t.TempDir()
	tgzPath := filepath.Join(dir, "demo.tar.gz")

	createTestTar(t, tgzPath, true, []struct {
		name     string
		content  string
		typeflag byte
		linkname string
	}{
		{name: "hello.txt", content: "from-archive"},
		{name: "sub/nested.txt", content: "nested-body"},
		{name: "../escape.txt", content: "malicious"},
		{name: "badlink", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"},
	})

	// 1. 解压到同名文件夹
	res1, err := ExtractArchive(context.Background(), tgzPath, dir, true, nil)
	if err != nil {
		t.Fatalf("extract subfolder: %v", err)
	}
	if res1.DestDir != filepath.Join(dir, "demo") {
		t.Fatalf("DestDir = %q, want demo", res1.DestDir)
	}
	if res1.FilesExtracted != 2 || res1.SkippedLinks != 2 {
		t.Fatalf("unexpected counts: %+v", res1)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.txt")); !os.IsNotExist(err) {
		t.Fatal("zip slip file must not be written outside destDir")
	}
	if _, err := os.Lstat(filepath.Join(res1.DestDir, "badlink")); !os.IsNotExist(err) {
		t.Fatal("symlink entry must be skipped")
	}
	gotBody, err := os.ReadFile(filepath.Join(res1.DestDir, "sub", "nested.txt"))
	if err != nil || string(gotBody) != "nested-body" {
		t.Fatalf("nested file content = %q, err=%v", string(gotBody), err)
	}

	// 2. 再次解压到同名文件夹：自动递增避让为 "demo 2"
	res2, err := ExtractArchive(context.Background(), tgzPath, dir, true, nil)
	if err != nil {
		t.Fatalf("extract subfolder collision: %v", err)
	}
	if filepath.Base(res2.DestDir) != "demo 2" {
		t.Fatalf("expected unique folder 'demo 2', got %q", res2.DestDir)
	}

	// 3. 解压到当前目录且已有同名 hello.txt：保留原文件、新文件递增避让
	existing := filepath.Join(dir, "hello.txt")
	if err := os.WriteFile(existing, []byte("original-user-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	res3, err := ExtractArchive(context.Background(), tgzPath, dir, false, nil)
	if err != nil {
		t.Fatalf("extract here: %v", err)
	}
	origBytes, err := os.ReadFile(existing)
	if err != nil || string(origBytes) != "original-user-data" {
		t.Fatalf("existing file was overwritten: %q, err=%v", string(origBytes), err)
	}
	altBytes, err := os.ReadFile(filepath.Join(dir, "hello 2.txt"))
	if err != nil || string(altBytes) != "from-archive" {
		t.Fatalf("expected non-colliding 'hello 2.txt', got %q, err=%v", string(altBytes), err)
	}
	if len(res3.CreatedPaths) == 0 {
		t.Fatal("expected CreatedPaths populated")
	}
}

func TestEncryptedZipDetectedAndRejectedOnExtract(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "secret.zip")
	createTestZip(t, zipPath, []struct {
		name      string
		content   string
		isDir     bool
		nonUTF8   bool
		encrypted bool
	}{
		{name: "secret.txt", content: "cipher", encrypted: true},
	})

	idx, err := InspectArchive(context.Background(), zipPath)
	if err != nil {
		t.Fatalf("InspectArchive encrypted zip: %v", err)
	}
	if !idx.Encrypted {
		t.Fatal("expected Encrypted=true")
	}

	_, err = ExtractArchive(context.Background(), zipPath, dir, true, nil)
	if !errors.Is(err, ErrArchiveEncrypted) {
		t.Fatalf("expected ErrArchiveEncrypted, got %v", err)
	}
}

func TestExtractArchiveCancel(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "cancel.zip")
	createTestZip(t, zipPath, []struct {
		name      string
		content   string
		isDir     bool
		nonUTF8   bool
		encrypted bool
	}{
		{name: "a.txt", content: "abc"},
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := ExtractArchive(ctx, zipPath, dir, true, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestExtractArchiveWithFilterPreservesPaths(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "bundle.zip")
	tgzPath := filepath.Join(dir, "bundle.tar.gz")

	createTestZip(t, zipPath, []struct {
		name      string
		content   string
		isDir     bool
		nonUTF8   bool
		encrypted bool
	}{
		{name: "project/docs/images/logo.png", content: "png-bytes"},
		{name: "project/docs/guide.txt", content: "guide-text"},
		{name: "project/src/main.go", content: "package main"},
	})
	createTestTar(t, tgzPath, true, []struct {
		name     string
		content  string
		typeflag byte
		linkname string
	}{
		{name: "project/docs/images/logo.png", content: "png-bytes"},
		{name: "project/docs/guide.txt", content: "guide-text"},
		{name: "project/src/main.go", content: "package main"},
	})

	for _, archivePath := range []string{zipPath, tgzPath} {
		// 1. 仅提取深层单个文件：完整保持压缩包内原有目录结构
		out1 := t.TempDir()
		res1, err := ExtractArchiveWithFilter(context.Background(), archivePath, out1, false, &ExtractFilter{
			Paths: []string{"project/docs/images/logo.png"},
		}, nil)
		if err != nil {
			t.Fatalf("%s single file extract: %v", filepath.Base(archivePath), err)
		}
		if res1.FilesExtracted != 1 {
			t.Fatalf("%s FilesExtracted = %d, want 1", filepath.Base(archivePath), res1.FilesExtracted)
		}
		got, err := os.ReadFile(filepath.Join(out1, "project", "docs", "images", "logo.png"))
		if err != nil || string(got) != "png-bytes" {
			t.Fatalf("%s expected preserved project/docs/images/logo.png, got %q err=%v", filepath.Base(archivePath), string(got), err)
		}
		if _, err := os.Stat(filepath.Join(out1, "project", "docs", "guide.txt")); !os.IsNotExist(err) {
			t.Fatalf("%s unselected sibling file must not be extracted", filepath.Base(archivePath))
		}

		// 2. 仅提取子目录 project/docs：完整保持 project/docs/... 结构，不提取 project/src
		out2 := t.TempDir()
		res2, err := ExtractArchiveWithFilter(context.Background(), archivePath, out2, false, &ExtractFilter{
			Paths: []string{"project/docs"},
		}, nil)
		if err != nil {
			t.Fatalf("%s subdir extract: %v", filepath.Base(archivePath), err)
		}
		if res2.FilesExtracted != 2 {
			t.Fatalf("%s subdir FilesExtracted = %d, want 2", filepath.Base(archivePath), res2.FilesExtracted)
		}
		if _, err := os.Stat(filepath.Join(out2, "project", "docs", "images", "logo.png")); err != nil {
			t.Fatalf("%s missing extracted project/docs/images/logo.png: %v", filepath.Base(archivePath), err)
		}
		if _, err := os.Stat(filepath.Join(out2, "project", "src")); !os.IsNotExist(err) {
			t.Fatalf("%s unselected src dir must not be extracted", filepath.Base(archivePath))
		}
	}
}

func createTestGz(t *testing.T, path, headerName, content string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create gz: %v", err)
	}
	gw := gzip.NewWriter(f)
	gw.Header.Name = headerName
	gw.Header.ModTime = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	if _, err := gw.Write([]byte(content)); err != nil {
		t.Fatalf("write gz: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("close gz writer: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close gz file: %v", err)
	}
}

func createTestTarXz(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create tar.xz: %v", err)
	}
	xw, err := xz.NewWriter(f)
	if err != nil {
		t.Fatalf("xz writer: %v", err)
	}
	tw := tar.NewWriter(xw)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{
			Name:     name,
			Typeflag: tar.TypeReg,
			Mode:     0o644,
			Size:     int64(len(body)),
			ModTime:  time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
		}); err != nil {
			t.Fatalf("tar header %q: %v", name, err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatalf("tar write %q: %v", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar writer: %v", err)
	}
	if err := xw.Close(); err != nil {
		t.Fatalf("close xz writer: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close tar.xz file: %v", err)
	}
}

func TestInspectAndExtractSingleGz(t *testing.T) {
	dir := t.TempDir()
	gzWithHeader := filepath.Join(dir, "server.gz")
	gzNoHeader := filepath.Join(dir, "access.log.gz")

	createTestGz(t, gzWithHeader, "dir/original.sql", "SELECT 1;\n")
	createTestGz(t, gzNoHeader, "", "200 OK\n")

	// 单文件 .gz 不受流式体积上限约束，且优先取 header 基名
	idx1, err := inspectArchiveWithLimits(context.Background(), gzWithHeader, 1, 100)
	if err != nil {
		t.Fatalf("inspect gz with header: %v", err)
	}
	if idx1.TooLarge || idx1.Format != ArchiveFormatGz || idx1.TotalFiles != 1 {
		t.Fatalf("unexpected gz index: %+v", idx1)
	}
	if root := idx1.Children[""]; len(root) != 1 || root[0].Name != "original.sql" || root[0].Size != int64(len("SELECT 1;\n")) {
		t.Fatalf("unexpected gz header entry: %+v", root)
	}

	// header 无名时剥离 .gz 后缀
	idx2, err := InspectArchive(context.Background(), gzNoHeader)
	if err != nil {
		t.Fatalf("inspect gz without header: %v", err)
	}
	if root := idx2.Children[""]; len(root) != 1 || root[0].Name != "access.log" {
		t.Fatalf("unexpected fallback gz entry: %+v", root)
	}

	// 解压到当前目录与同名避让
	outDir := t.TempDir()
	res1, err := ExtractArchive(context.Background(), gzNoHeader, outDir, false, nil)
	if err != nil || res1.FilesExtracted != 1 {
		t.Fatalf("extract gz here: res=%+v err=%v", res1, err)
	}
	got, err := os.ReadFile(filepath.Join(outDir, "access.log"))
	if err != nil || string(got) != "200 OK\n" {
		t.Fatalf("extracted gz content = %q, err=%v", string(got), err)
	}
	res2, err := ExtractArchive(context.Background(), gzNoHeader, outDir, false, nil)
	if err != nil || res2.FilesExtracted != 1 {
		t.Fatalf("extract gz collision: res=%+v err=%v", res2, err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "access 2.log")); err != nil {
		t.Fatalf("expected non-colliding access 2.log: %v", err)
	}
}

func TestInspectAndExtractTarXzAndLimit(t *testing.T) {
	dir := t.TempDir()
	txzPath := filepath.Join(dir, "release.tar.xz")
	createTestTarXz(t, txzPath, map[string]string{
		"app/README.md":  "# App",
		"app/bin/run.sh": "#!/bin/sh\necho hi\n",
	})

	// 1. 超过 64MB（单测传 10 字节模拟）预览上限：返回 TooLarge=true 并记录 PreviewLimit
	limited, err := inspectArchiveWithLimits(context.Background(), txzPath, 10, 100)
	if err != nil {
		t.Fatalf("inspect limited tar.xz: %v", err)
	}
	if !limited.TooLarge || limited.PreviewLimit != 10 {
		t.Fatalf("expected TooLarge=true PreviewLimit=10, got %+v", limited)
	}

	// 2. 正常预览与保持原目录结构局部提取
	idx, err := InspectArchive(context.Background(), txzPath)
	if err != nil {
		t.Fatalf("InspectArchive tar.xz: %v", err)
	}
	if idx.Format != ArchiveFormatTarXz || idx.TotalFiles != 2 || idx.TotalDirs != 2 {
		t.Fatalf("unexpected tar.xz index: %+v", idx)
	}

	outDir := t.TempDir()
	res, err := ExtractArchiveWithFilter(context.Background(), txzPath, outDir, false, &ExtractFilter{
		Paths: []string{"app/bin/run.sh"},
	}, nil)
	if err != nil || res.FilesExtracted != 1 {
		t.Fatalf("extract filtered tar.xz: res=%+v err=%v", res, err)
	}
	got, err := os.ReadFile(filepath.Join(outDir, "app", "bin", "run.sh"))
	if err != nil || string(got) != "#!/bin/sh\necho hi\n" {
		t.Fatalf("extracted tar.xz content = %q err=%v", string(got), err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "app", "README.md")); !os.IsNotExist(err) {
		t.Fatal("unselected README.md must not be extracted")
	}
}
