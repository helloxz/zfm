package fsops

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCanEditEntry(t *testing.T) {
	cases := []struct {
		name  string
		entry Entry
		want  bool
	}{
		{"go source", Entry{Name: "main.go", NameLower: "main.go", Ext: "go", Kind: KindCode}, true},
		{"plain txt", Entry{Name: "notes.txt", NameLower: "notes.txt", Ext: "txt", Kind: KindDoc}, true},
		{"no extension", Entry{Name: "hosts", NameLower: "hosts", Ext: "", Kind: KindFile}, true},
		{"makefile", Entry{Name: "Makefile", NameLower: "makefile", Ext: "", Kind: KindFile}, true},
		{"dotfile env", Entry{Name: ".env", NameLower: ".env", Ext: "env", Kind: KindFile}, true},
		{"env local", Entry{Name: ".env.local", NameLower: ".env.local", Ext: "local", Kind: KindFile}, true},
		{"directory", Entry{Name: "src", NameLower: "src", IsDir: true, Kind: KindFolder}, false},
		{"mac app", Entry{Name: "Safari.app", NameLower: "safari.app", Ext: "app", Kind: KindApp}, false},
		{"png image", Entry{Name: "pic.png", NameLower: "pic.png", Ext: "png", Kind: KindImage}, false},
		{"zip archive", Entry{Name: "pack.zip", NameLower: "pack.zip", Ext: "zip", Kind: KindArchive}, false},
		{"ds_store", Entry{Name: ".DS_Store", NameLower: ".ds_store", Ext: "ds_store", Kind: KindFile}, false},
		{"pdf doc", Entry{Name: "manual.pdf", NameLower: "manual.pdf", Ext: "pdf", Kind: KindDoc}, false},
	}

	for _, tc := range cases {
		if got := CanEditEntry(tc.entry); got != tc.want {
			t.Errorf("%s: CanEditEntry(%+v) = %v, want %v", tc.name, tc.entry, got, tc.want)
		}
	}
}

func TestIsLikelyBinary(t *testing.T) {
	if IsLikelyBinary(nil) {
		t.Fatal("empty file should not be binary")
	}
	if IsLikelyBinary([]byte("hello world\n你好世界\t123\r\n")) {
		t.Fatal("utf-8 text should not be binary")
	}
	if !IsLikelyBinary([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00}) {
		t.Fatal("PNG header should be detected as binary")
	}
	// UTF-16 LE BOM 含大量 0x00 但必须放行
	utf16le, err := EncodeText("Hello 你好\n", EncodingUTF16LE)
	if err != nil {
		t.Fatalf("encode utf16le: %v", err)
	}
	if IsLikelyBinary(utf16le) {
		t.Fatal("UTF-16 LE with BOM should not be treated as binary")
	}
	// UTF-16 BE BOM 同样放行
	utf16be, err := EncodeText("Hello 你好\n", EncodingUTF16BE)
	if err != nil {
		t.Fatalf("encode utf16be: %v", err)
	}
	if IsLikelyBinary(utf16be) {
		t.Fatal("UTF-16 BE with BOM should not be treated as binary")
	}
}

func TestDetectAndRoundTripEncodings(t *testing.T) {
	text := "Hello ZFM!\n你好，原生文件管理器。\r\nLine 3"

	for _, enc := range []TextEncoding{
		EncodingUTF8,
		EncodingUTF8BOM,
		EncodingGB18030,
		EncodingUTF16LE,
		EncodingUTF16BE,
	} {
		raw, err := EncodeText(text, enc)
		if err != nil {
			t.Fatalf("EncodeText(%s) err: %v", enc.Label(), err)
		}
		detected := DetectEncoding(raw)
		if detected != enc {
			t.Errorf("DetectEncoding(%s) = %s, want %s", enc.Label(), detected.Label(), enc.Label())
		}
		decoded, err := DecodeText(raw, detected)
		if err != nil {
			t.Fatalf("DecodeText(%s) err: %v", enc.Label(), err)
		}
		if decoded != text {
			t.Errorf("round-trip %s mismatch:\ngot:  %q\nwant: %q", enc.Label(), decoded, text)
		}
	}

	// 验证 Latin-1 无法编码中文时会返回错误而非静默写乱码
	if _, err := EncodeText("你好", EncodingWindows1252); err == nil {
		t.Error("expected error encoding CJK into Windows-1252, got nil")
	}
}

func TestReadAndWriteTextFile(t *testing.T) {
	dir := t.TempDir()

	// 1. GB18030 文件自动识别与读写往返
	gbPath := filepath.Join(dir, "gb.txt")
	gbRaw, err := EncodeText("第一行\r\n中文测试", EncodingGB18030)
	if err != nil {
		t.Fatalf("encode gb18030: %v", err)
	}
	if err := os.WriteFile(gbPath, gbRaw, 0o644); err != nil {
		t.Fatal(err)
	}

	data, err := ReadTextFile(context.Background(), gbPath)
	if err != nil {
		t.Fatalf("ReadTextFile gb.txt: %v", err)
	}
	if data.Encoding != EncodingGB18030 {
		t.Errorf("encoding = %s, want GB18030", data.Encoding.Label())
	}
	if data.Text != "第一行\r\n中文测试" {
		t.Errorf("text = %q", data.Text)
	}
	if data.ReadOnly {
		t.Errorf("expected writable file, got ReadOnly=true")
	}

	// 保存为 UTF-8 with BOM
	encoded, size, _, err := WriteTextFile(context.Background(), gbPath, "更新内容\n", EncodingUTF8BOM)
	if err != nil {
		t.Fatalf("WriteTextFile: %v", err)
	}
	if !bytes.HasPrefix(encoded, []byte{0xEF, 0xBB, 0xBF}) {
		t.Errorf("expected UTF-8 BOM prefix")
	}
	if size != int64(len(encoded)) {
		t.Errorf("size = %d, want %d", size, len(encoded))
	}

	// 2. 超过 10 MiB 拒绝读取
	bigPath := filepath.Join(dir, "big.log")
	f, err := os.Create(bigPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxEditableFileSize + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	if _, err := ReadTextFile(context.Background(), bigPath); !errors.Is(err, ErrFileTooLarge) {
		t.Errorf("expected ErrFileTooLarge, got %v", err)
	}

	// 3. 伪装无后缀的二进制文件应被嗅探拦截
	binPath := filepath.Join(dir, "unknown_bin")
	if err := os.WriteFile(binPath, []byte{0x7F, 'E', 'L', 'F', 0x02, 0x01, 0x01, 0x00, 0x00}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadTextFile(context.Background(), binPath); !errors.Is(err, ErrBinaryFile) {
		t.Errorf("expected ErrBinaryFile, got %v", err)
	}

	// 4. 只读文件检测（Unix 权限位；root 用户跳过写权限位检查）
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		roPath := filepath.Join(dir, "readonly.txt")
		if err := os.WriteFile(roPath, []byte("read only"), 0o444); err != nil {
			t.Fatal(err)
		}
		roData, err := ReadTextFile(context.Background(), roPath)
		if err != nil {
			t.Fatalf("ReadTextFile readonly: %v", err)
		}
		if !roData.ReadOnly {
			t.Errorf("expected ReadOnly=true for 0444 file")
		}
	}
}
