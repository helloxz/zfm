package zfmui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// encodeTestPNG 把测试用图像编码为 PNG 字节流。
func encodeTestPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

// genericDocumentPagePNG 模拟 macOS 对没有专属图标的类型返回的通用空白文档页。
func genericDocumentPagePNG(t *testing.T, size int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	return encodeTestPNG(t, img)
}

// brandedDocumentPagePNG 模拟有专属图形的文档图标（白页 + 中心彩色块）。
func brandedDocumentPagePNG(t *testing.T, size int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	box := size * 4 / 10
	x0, y0 := (size-box)/2, (size-box)/2
	for y := y0; y < y0+box; y++ {
		for x := x0; x < x0+box; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 28, G: 110, B: 220, A: 255})
		}
	}
	return encodeTestPNG(t, img)
}

// TestTypeIconLooksGeneric 校验空白页判定：纯白页判为通用图标，
// 带彩色专属图形的不判定，完全透明或无法解码的字节不误判。
func TestTypeIconLooksGeneric(t *testing.T) {
	if !typeIconLooksGeneric(genericDocumentPagePNG(t, 96)) {
		t.Fatal("expected a blank white document page to be treated as generic")
	}
	if typeIconLooksGeneric(brandedDocumentPagePNG(t, 96)) {
		t.Fatal("expected an icon with a colored glyph to be kept")
	}

	transparent := image.NewNRGBA(image.Rect(0, 0, 96, 96))
	if typeIconLooksGeneric(encodeTestPNG(t, transparent)) {
		t.Fatal("expected a fully transparent icon not to be judged generic")
	}
	if typeIconLooksGeneric([]byte("not a png")) {
		t.Fatal("expected undecodable bytes not to be judged generic")
	}
}
