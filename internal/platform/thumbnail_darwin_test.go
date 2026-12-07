//go:build darwin

package platform

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func makeExifTestJPEG(t *testing.T, w, h, orient int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	// 上半纯红、下半纯蓝，便于同时验证上下方向是否正立与 EXIF 90° 旋转方向是否准确。
	for y := range h {
		for x := range w {
			if y < h/2 {
				img.SetNRGBA(x, y, color.NRGBA{R: 230, G: 30, B: 30, A: 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 30, G: 90, B: 230, A: 255})
			}
		}
	}
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	jpegBytes := raw.Bytes()
	if orient <= 1 {
		return jpegBytes
	}

	var tiff bytes.Buffer
	tiff.WriteString("II")
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x002A))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(8))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0112))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(3))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(orient))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0))

	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var app1 bytes.Buffer
	app1.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&app1, binary.BigEndian, uint16(len(payload)+2))
	app1.Write(payload)

	out := make([]byte, 0, len(jpegBytes)+app1.Len())
	out = append(out, jpegBytes[:2]...)
	out = append(out, app1.Bytes()...)
	out = append(out, jpegBytes[2:]...)
	return out
}

func TestGenerateImageThumbnailDarwin(t *testing.T) {
	dir := t.TempDir()

	// 1. 400x200 含透明通道的 PNG（上半纯红不透明，下半全透明）
	pngPath := filepath.Join(dir, "alpha.png")
	{
		img := image.NewNRGBA(image.Rect(0, 0, 400, 200))
		for y := range 100 {
			for x := range 400 {
				img.SetNRGBA(x, y, color.NRGBA{R: 220, G: 40, B: 40, A: 255})
			}
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(pngPath, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	gotPNG, ok := GenerateImageThumbnail(pngPath, 176)
	if !ok || gotPNG == nil {
		t.Fatalf("expected macOS ImageIO thumbnail for PNG")
	}
	if w, h := gotPNG.Bounds().Dx(), gotPNG.Bounds().Dy(); w != 176 || h != 88 {
		t.Fatalf("expected 176x88 PNG thumb, got %dx%d", w, h)
	}
	// 验证顶部行确实为红色不透明、底部行确实全透明（未上下颠倒且保留 alpha）
	topPx := gotPNG.RGBAAt(88, 10)
	if topPx.R < 180 || topPx.A != 255 {
		t.Fatalf("expected opaque red at top, got %+v", topPx)
	}
	botPx := gotPNG.RGBAAt(88, 78)
	if botPx.A != 0 {
		t.Fatalf("expected transparent at bottom, got %+v", botPx)
	}

	// 2. 320x160 带 EXIF Orientation=6（顺时针 90°）JPEG -> 应变为 88x176，且原上半红转到右侧、原下半蓝转到左侧
	exifPath := filepath.Join(dir, "exif6.jpg")
	if err := os.WriteFile(exifPath, makeExifTestJPEG(t, 320, 160, 6), 0o644); err != nil {
		t.Fatal(err)
	}
	gotExif, ok := GenerateImageThumbnail(exifPath, 176)
	if !ok || gotExif == nil {
		t.Fatalf("expected macOS ImageIO thumbnail for EXIF JPEG")
	}
	if w, h := gotExif.Bounds().Dx(), gotExif.Bounds().Dy(); w != 88 || h != 176 {
		t.Fatalf("expected 88x176 rotated thumb, got %dx%d", w, h)
	}
	rightPx := gotExif.RGBAAt(75, 88)
	leftPx := gotExif.RGBAAt(12, 88)
	if rightPx.R < 180 || rightPx.B > 80 {
		t.Fatalf("expected red on right after CW90 rotation, got %+v", rightPx)
	}
	if leftPx.B < 180 || leftPx.R > 80 {
		t.Fatalf("expected blue on left after CW90 rotation, got %+v", leftPx)
	}

	// 3. 损坏或不存在的文件应安全返回 (nil, false)
	badPath := filepath.Join(dir, "corrupt.jpg")
	_ = os.WriteFile(badPath, []byte("not-an-image"), 0o644)
	if img, ok := GenerateImageThumbnail(badPath, 176); ok || img != nil {
		t.Fatalf("expected false for corrupt image")
	}
	if img, ok := GenerateImageThumbnail(filepath.Join(dir, "missing.jpg"), 176); ok || img != nil {
		t.Fatalf("expected false for missing file")
	}
}
