//go:build darwin

package platform

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDecodeOCRResult(t *testing.T) {
	text, err := decodeOCRResult([]byte(`{"text":" hello\n第二行 \n"}`))
	if err != nil {
		t.Fatalf("decodeOCRResult: %v", err)
	}
	if text != "hello\n第二行" {
		t.Fatalf("text = %q, want trimmed multi-line text", text)
	}

	if _, err := decodeOCRResult([]byte(`{"error":"cannot decode image"}`)); err == nil || !strings.Contains(err.Error(), "cannot decode image") {
		t.Fatalf("expected error result, got %v", err)
	}
	if _, err := decodeOCRResult(nil); err == nil {
		t.Fatal("expected error for empty response")
	}
	if _, err := decodeOCRResult([]byte("not json")); err == nil {
		t.Fatal("expected error for invalid JSON")
	}

	crlf, err := decodeOCRResult([]byte(`{"text":"a\r\nb"}`))
	if err != nil || crlf != "a\nb" {
		t.Fatalf("expected CRLF normalized, got %q err=%v", crlf, err)
	}
}

// TestRecognizeTextDarwinChinese 验证 Accurate 模式能正确识别中文：
// 一旦误用 Fast 模式（recognitionLevel=1），中文会退化成拉丁字母乱码，此测试会直接失败。
func TestRecognizeTextDarwinChinese(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	text, err := RecognizeText(ctx, "testdata/ocr_zh.png")
	if err != nil {
		t.Fatalf("RecognizeText: %v", err)
	}
	for _, want := range []string{"打开的文件", "自己平时经常使用的文件", "最近基于", "Applications"} {
		if !strings.Contains(text, want) {
			t.Fatalf("OCR text missing %q, got: %q", want, text)
		}
	}
	t.Logf("Chinese OCR result: %q", text)
}

// TestRecognizeTextDarwinProbe 真实调用系统 Vision OCR 的探针测试，默认跳过，避免 CI 环境差异。
// 运行方式：ZFM_OCR_PROBE=1 go test ./internal/platform -run TestRecognizeTextDarwinProbe -v
func TestRecognizeTextDarwinProbe(t *testing.T) {
	if os.Getenv("ZFM_OCR_PROBE") != "1" {
		t.Skip("set ZFM_OCR_PROBE=1 to run the macOS Vision OCR probe")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	text, err := RecognizeText(ctx, "../../assets/icon.png")
	if err != nil {
		t.Fatalf("RecognizeText: %v", err)
	}
	if strings.TrimSpace(text) == "" {
		t.Fatal("expected non-empty OCR text from assets/icon.png")
	}
	t.Logf("OCR result: %q", text)
}
