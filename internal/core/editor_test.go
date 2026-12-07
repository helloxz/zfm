package core

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"zfm/internal/fsops"
	"zfm/internal/i18n"
)

func TestAppStateTextEditorLifecycleAndEncodings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hello.txt")
	gbBytes, err := fsops.EncodeText("第一行\r\n你好ZFM", fsops.EncodingGB18030)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, gbBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(dir)
	s.WaitAllAsync()

	entry := fsops.Entry{Name: "hello.txt", NameLower: "hello.txt", Path: path, Ext: "txt", Size: int64(len(gbBytes))}
	s.OpenTextEditor(entry, false)
	s.WaitAllAsync()

	if !s.Editor.Open || s.Editor.Loading {
		t.Fatalf("expected editor open and loaded, got open=%v loading=%v", s.Editor.Open, s.Editor.Loading)
	}
	if s.Editor.Encoding != fsops.EncodingGB18030 || s.Editor.DiskEncoding != fsops.EncodingGB18030 {
		t.Fatalf("expected GB18030 detected, got enc=%s disk=%s", s.Editor.Encoding.Label(), s.Editor.DiskEncoding.Label())
	}
	ver, txt := s.ConsumeEditorLoadedText()
	if ver == 0 || txt != "第一行\r\n你好ZFM" {
		t.Fatalf("unexpected loaded text: ver=%d txt=%q", ver, txt)
	}
	if s.Editor.LoadedText != "" {
		t.Fatal("ConsumeEditorLoadedText should clear LoadedText to avoid duplicate memory")
	}

	// 1. 切换为“以编码保存”UTF-8 with BOM，触发 EncodingDirty
	s.SetEditorSaveEncoding(fsops.EncodingUTF8BOM)
	if !s.Editor.EncodingDirty() {
		t.Fatal("expected EncodingDirty=true after changing save encoding")
	}

	// 2. 后台原子保存，验证写盘内容、编码同步与目录刷新
	s.SaveTextEditor("已更新\n第二行", false)
	s.WaitAllAsync()

	if s.Editor.Saving || s.Editor.EncodingDirty() {
		t.Fatalf("expected clean state after save, saving=%v encDirty=%v", s.Editor.Saving, s.Editor.EncodingDirty())
	}
	savedBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(savedBytes, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("expected UTF-8 BOM on disk, got %x", savedBytes[:min(4, len(savedBytes))])
	}

	// 3. 以编码重新打开（使用缓存的 Raw 字节）
	s.ReopenEditorWithEncoding(fsops.EncodingUTF8)
	s.WaitAllAsync()
	ver2, _ := s.ConsumeEditorLoadedText()
	if ver2 <= ver {
		t.Fatalf("expected ContentVersion to increment on reopen, got %d <= %d", ver2, ver)
	}

	// 4. 关闭后释放 Raw 字节与状态
	s.CloseTextEditor()
	if s.Editor.Open || s.Editor.Raw != nil || s.Editor.Path != "" {
		t.Fatalf("expected editor memory released on close")
	}
}

func TestAppStateTextEditorRejectsLargeAndBinaryFiles(t *testing.T) {
	dir := t.TempDir()

	// 超过 10 MiB 的文件应直接拦截提示且不弹窗
	bigPath := filepath.Join(dir, "huge.log")
	if err := os.WriteFile(bigPath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(dir)
	s.WaitAllAsync()

	s.OpenTextEditor(fsops.Entry{
		Name: "huge.log",
		Path: bigPath,
		Ext:  "log",
		Size: fsops.MaxEditableFileSize + 1,
	}, false)
	if s.Editor.Open {
		t.Fatal("file > 10MB should not open editor")
	}
	toasts := s.DrainToasts()
	if len(toasts) != 1 || !toasts[0].IsError || toasts[0].Title != i18n.T(s.Lang, i18n.EditorTooLarge) {
		t.Fatalf("expected too-large error toast, got %+v", toasts)
	}

	// 无后缀二进制文件应由头部嗅探拦截并关闭弹窗
	binPath := filepath.Join(dir, "rawbin")
	if err := os.WriteFile(binPath, []byte{0x00, 0x01, 0x02, 0x03, 0x7F, 'E', 'L', 'F'}, 0o644); err != nil {
		t.Fatal(err)
	}
	s.OpenTextEditor(fsops.Entry{Name: "rawbin", Path: binPath, Size: 8}, false)
	s.WaitAllAsync()
	if s.Editor.Open {
		t.Fatal("binary file should close editor modal after sniffing")
	}
	toasts = s.DrainToasts()
	if len(toasts) == 0 || !toasts[len(toasts)-1].IsError || toasts[len(toasts)-1].Title != i18n.T(s.Lang, i18n.EditorBinaryFile) {
		t.Fatalf("expected binary file error toast, got %+v", toasts)
	}
}

func TestAppStateTextEditorForceReadOnlyAndSaveClose(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.md")
	if err := os.WriteFile(path, []byte("# Title\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(dir)
	s.WaitAllAsync()

	// 废纸篓等只读场景强制 ReadOnly，Save 应为空操作
	s.OpenTextEditor(fsops.Entry{Name: "note.md", Path: path, Ext: "md", Size: 8}, true)
	s.WaitAllAsync()
	if !s.Editor.ReadOnly {
		t.Fatal("expected forced ReadOnly=true")
	}
	s.SaveTextEditor("hacked", false)
	s.WaitAllAsync()
	got, _ := os.ReadFile(path)
	if string(got) != "# Title\n" {
		t.Fatalf("read-only editor must not overwrite file, got %q", string(got))
	}

	// 可写模式保存并自动关闭
	s.OpenTextEditor(fsops.Entry{Name: "note.md", Path: path, Ext: "md", Size: 8}, false)
	s.WaitAllAsync()
	s.SaveTextEditor("# Updated\n", true)
	s.WaitAllAsync()
	if s.Editor.Open {
		t.Fatal("expected editor closed after SaveTextEditor(..., closeAfter=true)")
	}
	got, _ = os.ReadFile(path)
	if string(got) != "# Updated\n" {
		t.Fatalf("expected updated content, got %q", string(got))
	}
}

func TestAppStateTextEditorLargeFileDropsRawAndReopensFromDisk(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "large.log")

	// 构造超过 maxCachedEditorRawBytes（512 KiB）的 GB18030 文件，验证：
	// 1. 打开后 s.Editor.Raw 为 nil（避免双份大缓冲常驻内存）；
	// 2. “以其他编码重新打开”按需从磁盘读取并成功解码；
	// 3. 保存后 s.Editor.Raw 依然保持 nil。
	line, err := fsops.EncodeText("日志行内容 hello world 1234567890\n", fsops.EncodingGB18030)
	if err != nil {
		t.Fatal(err)
	}
	repeat := (maxCachedEditorRawBytes / len(line)) + 16
	largeBytes := bytes.Repeat(line, repeat)
	if len(largeBytes) <= maxCachedEditorRawBytes {
		t.Fatalf("test fixture too small: %d", len(largeBytes))
	}
	if err := os.WriteFile(path, largeBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(dir)
	s.WaitAllAsync()

	s.OpenTextEditor(fsops.Entry{
		Name: "large.log",
		Path: path,
		Ext:  "log",
		Size: int64(len(largeBytes)),
	}, false)
	s.WaitAllAsync()

	if !s.Editor.Open || s.Editor.Loading {
		t.Fatalf("expected large file open and loaded, open=%v loading=%v", s.Editor.Open, s.Editor.Loading)
	}
	if s.Editor.Raw != nil {
		t.Fatalf("expected Raw dropped for >512KiB file, got len=%d", len(s.Editor.Raw))
	}
	ver1, txt1 := s.ConsumeEditorLoadedText()
	if ver1 == 0 || !bytes.Contains([]byte(txt1), []byte("日志行内容")) {
		t.Fatalf("unexpected decoded large text: ver=%d len=%d", ver1, len(txt1))
	}

	// 按需从磁盘重新以 Windows-1252 解码
	s.ReopenEditorWithEncoding(fsops.EncodingWindows1252)
	s.WaitAllAsync()
	if s.Editor.Raw != nil {
		t.Fatalf("expected Raw still nil after reopening large file from disk")
	}
	ver2, txt2 := s.ConsumeEditorLoadedText()
	if ver2 <= ver1 || len(txt2) == 0 {
		t.Fatalf("expected disk reopen to succeed, ver2=%d ver1=%d len=%d", ver2, ver1, len(txt2))
	}

	// 保存大文件后同样不常驻 Raw
	s.SetEditorSaveEncoding(fsops.EncodingUTF8)
	s.SaveTextEditor(txt1, false)
	s.WaitAllAsync()
	if s.Editor.Raw != nil {
		t.Fatalf("expected Raw still nil after saving large file, got len=%d", len(s.Editor.Raw))
	}
}
