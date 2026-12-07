package fsops

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unicode/utf16"

	"zfm/internal/platform"
)

func buildRecycleInfoV1(origSize int64, deletedAt time.Time, origPath string) []byte {
	buf := make([]byte, 24+520)
	binary.LittleEndian.PutUint64(buf[0:8], 1)
	binary.LittleEndian.PutUint64(buf[8:16], uint64(origSize))
	ft := (deletedAt.Unix() + windowsEpochDiffSec) * windowsTicksPerSec
	binary.LittleEndian.PutUint64(buf[16:24], uint64(ft))
	u16 := utf16.Encode([]rune(origPath))
	for i, v := range u16 {
		if i >= 259 {
			break
		}
		binary.LittleEndian.PutUint16(buf[24+i*2:24+i*2+2], v)
	}
	return buf
}

func buildRecycleInfoV2(origSize int64, deletedAt time.Time, origPath string) []byte {
	u16 := append(utf16.Encode([]rune(origPath)), 0)
	buf := make([]byte, 28+len(u16)*2)
	binary.LittleEndian.PutUint64(buf[0:8], 2)
	binary.LittleEndian.PutUint64(buf[8:16], uint64(origSize))
	ft := (deletedAt.Unix() + windowsEpochDiffSec) * windowsTicksPerSec
	binary.LittleEndian.PutUint64(buf[16:24], uint64(ft))
	binary.LittleEndian.PutUint32(buf[24:28], uint32(len(u16)))
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(buf[28+i*2:28+i*2+2], v)
	}
	return buf
}

func TestParseRecycleBinInfoV1AndV2(t *testing.T) {
	ts := time.Date(2026, 6, 15, 10, 30, 0, 0, time.UTC)

	v1 := buildRecycleInfoV1(2048, ts, `C:\Users\xiaoz\Desktop\old_report.docx`)
	info1, ok := ParseRecycleBinInfo(v1)
	if !ok {
		t.Fatalf("expected v1 parse success")
	}
	if info1.OriginalName != "old_report.docx" || info1.OriginalSize != 2048 || info1.DeletedAt.Unix() != ts.Unix() {
		t.Fatalf("unexpected v1 info: %+v", info1)
	}

	v2 := buildRecycleInfoV2(40960, ts, `D:\工作资料\财务报表.pdf`)
	info2, ok := ParseRecycleBinInfo(v2)
	if !ok {
		t.Fatalf("expected v2 parse success")
	}
	if info2.OriginalName != "财务报表.pdf" || info2.OriginalSize != 40960 || info2.DeletedAt.Unix() != ts.Unix() {
		t.Fatalf("unexpected v2 info: %+v", info2)
	}
}

func TestReadVirtualTrashAndCompanionDelete(t *testing.T) {
	root := t.TempDir()
	binC := filepath.Join(root, "C", "$Recycle.Bin", "S-1-5-21-1001")
	binD := filepath.Join(root, "D", "$Recycle.Bin", "S-1-5-21-1001")
	if err := os.MkdirAll(binC, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(binD, 0o755); err != nil {
		t.Fatal(err)
	}

	ts := time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC)

	// C 盘：一个带 $I 的已删除文件 + desktop.ini（应被忽略）
	rFile := filepath.Join(binC, "$RA1B2C3.pdf")
	iFile := filepath.Join(binC, "$IA1B2C3.pdf")
	if err := os.WriteFile(rFile, []byte("pdf-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(iFile, buildRecycleInfoV2(8192, ts, `C:\Docs\季度总结.pdf`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binC, "desktop.ini"), []byte("[.ShellClassInfo]"), 0o644); err != nil {
		t.Fatal(err)
	}

	// D 盘：一个带 $I 的已删除目录
	rDir := filepath.Join(binD, "$RX9Y8Z7")
	iDir := filepath.Join(binD, "$IX9Y8Z7")
	if err := os.Mkdir(rDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(iDir, buildRecycleInfoV2(0, ts, `D:\Projects\OldDemo`), 0o644); err != nil {
		t.Fatal(err)
	}

	SetRecycleBinDirsHandler(func() []string { return []string{binC, binD} })
	defer SetRecycleBinDirsHandler(nil)

	entries, err := ReadDir(context.Background(), platform.VirtualTrashPath)
	if err != nil {
		t.Fatalf("ReadDir(VirtualTrashPath) error: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 recycled items, got %d: %+v", len(entries), entries)
	}

	byName := make(map[string]Entry, len(entries))
	for _, e := range entries {
		byName[e.Name] = e
	}
	pdf, ok := byName["季度总结.pdf"]
	if !ok || pdf.Path != rFile || pdf.IsDir || pdf.Kind != KindPDF || pdf.Badge != "PDF" || pdf.Size != 8192 {
		t.Fatalf("unexpected pdf entry: %+v", pdf)
	}
	dir, ok := byName["OldDemo"]
	if !ok || dir.Path != rDir || !dir.IsDir || dir.Kind != KindFolder {
		t.Fatalf("unexpected dir entry: %+v", dir)
	}

	// 永久删除 $R* 时应同步清理对应的 $I* 元数据文件
	if err := DeletePermanent(context.Background(), []string{rFile}); err != nil {
		t.Fatalf("DeletePermanent recycled file: %v", err)
	}
	if _, err := os.Stat(rFile); !os.IsNotExist(err) {
		t.Fatalf("expected $R file deleted")
	}
	if _, err := os.Stat(iFile); !os.IsNotExist(err) {
		t.Fatalf("expected companion $I metadata file deleted")
	}
}
