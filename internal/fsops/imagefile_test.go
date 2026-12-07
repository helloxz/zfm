package fsops

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeRichExifJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			if x < w/2 {
				img.SetNRGBA(x, y, color.NRGBA{R: 220, G: 60, B: 50, A: 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 40, G: 120, B: 230, A: 255})
			}
		}
	}
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	jpegBytes := raw.Bytes()

	// 构造带 IFD0 + Exif SubIFD + GPS SubIFD 的标准 LittleEndian TIFF 块
	var tiff bytes.Buffer
	writeU16 := func(v uint16) { _ = binary.Write(&tiff, binary.LittleEndian, v) }
	writeU32 := func(v uint32) { _ = binary.Write(&tiff, binary.LittleEndian, v) }

	// 预计算布局偏移：
	// Header: 0..8
	// IFD0: 8 (2 + 6*12 + 4 = 78 bytes -> ends at 86)
	// Exif SubIFD: 86 (2 + 6*12 + 4 = 78 bytes -> ends at 164)
	// GPS SubIFD: 164 (2 + 4*12 + 4 = 54 bytes -> ends at 218)
	// Extra Data Pool: starts at 218
	const (
		ifd0Off    = 8
		exifSubOff = 86
		gpsSubOff  = 164
		poolStart  = 218
	)

	var pool bytes.Buffer
	allocASCII := func(s string) (uint32, uint32) {
		off := uint32(poolStart + pool.Len())
		b := append([]byte(s), 0)
		pool.Write(b)
		return off, uint32(len(b))
	}
	allocRational := func(pairs ...[2]uint32) uint32 {
		off := uint32(poolStart + pool.Len())
		for _, p := range pairs {
			_ = binary.Write(&pool, binary.LittleEndian, p[0])
			_ = binary.Write(&pool, binary.LittleEndian, p[1])
		}
		return off
	}

	makeOff, makeCnt := allocASCII("Fujifilm")
	modelOff, modelCnt := allocASCII("X-T5")
	lensOff, lensCnt := allocASCII("XF 35mm F1.4")
	dtOff, dtCnt := allocASCII("2026:12:07 10:15:30")
	expOff := allocRational([2]uint32{1, 250})
	fnumOff := allocRational([2]uint32{18, 10})
	focalOff := allocRational([2]uint32{35, 1})
	latOff := allocRational([2]uint32{31, 1}, [2]uint32{13, 1}, [2]uint32{494, 10})
	lonOff := allocRational([2]uint32{121, 1}, [2]uint32{28, 1}, [2]uint32{253, 10})

	// TIFF Header
	tiff.WriteString("II")
	writeU16(0x002A)
	writeU32(ifd0Off)

	writeEntry := func(tag, typ uint16, count, valOrOff uint32) {
		writeU16(tag)
		writeU16(typ)
		writeU32(count)
		writeU32(valOrOff)
	}

	// IFD0 (6 entries)
	writeU16(6)
	writeEntry(0x010F, 2, makeCnt, makeOff)      // Make
	writeEntry(0x0110, 2, modelCnt, modelOff)    // Model
	writeEntry(0x0112, 3, 1, 6)                  // Orientation = 6 (90° CW)
	writeEntry(0x0131, 2, 4, uint32('Z')|'F'<<8|'M'<<16) // Software = "ZFM\x00" (inline <= 4B)
	writeEntry(0x8769, 4, 1, exifSubOff)         // ExifIFDPointer
	writeEntry(0x8825, 4, 1, gpsSubOff)          // GPSInfoIFDPointer
	writeU32(0)                                  // Next IFD

	// Exif SubIFD (6 entries)
	writeU16(6)
	writeEntry(0x829A, 5, 1, expOff)          // ExposureTime 1/250
	writeEntry(0x829D, 5, 1, fnumOff)         // FNumber f/1.8
	writeEntry(0x8827, 3, 1, 400)             // ISO 400
	writeEntry(0x9003, 2, dtCnt, dtOff)       // DateTimeOriginal
	writeEntry(0x920A, 5, 1, focalOff)        // FocalLength 35mm
	writeEntry(0xA434, 2, lensCnt, lensOff)   // LensModel
	writeU32(0)                               // Next IFD

	// GPS SubIFD (4 entries)
	writeU16(4)
	writeEntry(0x0001, 2, 2, uint32('N')) // GPSLatitudeRef = "N\x00"
	writeEntry(0x0002, 5, 3, latOff)      // GPSLatitude
	writeEntry(0x0003, 2, 2, uint32('E')) // GPSLongitudeRef = "E\x00"
	writeEntry(0x0004, 5, 3, lonOff)      // GPSLongitude
	writeU32(0)

	if tiff.Len() != poolStart {
		t.Fatalf("unexpected tiff header layout size: got %d, want %d", tiff.Len(), poolStart)
	}
	tiff.Write(pool.Bytes())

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

func makeMinimalPNGHeader(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'})
	var ihdr bytes.Buffer
	ihdr.WriteString("IHDR")
	_ = binary.Write(&ihdr, binary.BigEndian, w)
	_ = binary.Write(&ihdr, binary.BigEndian, h)
	ihdr.Write([]byte{8, 2, 0, 0, 0})

	_ = binary.Write(&buf, binary.BigEndian, uint32(13))
	buf.Write(ihdr.Bytes())
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(ihdr.Bytes()))
	return buf.Bytes()
}

func TestLoadPreviewImageDownscaleAndMeta(t *testing.T) {
	dir := t.TempDir()
	pngPath := filepath.Join(dir, "wide.png")

	// 3200x1600 超过主图最大渲染边长 2560px，但在安全像素上限（6000 / 25MP）内 -> 应降采样到 2560x1280
	src := image.NewNRGBA(image.Rect(0, 0, 3200, 1600))
	for y := range 1600 {
		for x := range 3200 {
			src.SetNRGBA(x, y, color.NRGBA{R: 120, G: 180, B: 240, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pngPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	data, err := LoadPreviewImage(context.Background(), pngPath)
	if err != nil {
		t.Fatalf("LoadPreviewImage failed: %v", err)
	}
	if data == nil || data.Image == nil {
		t.Fatal("expected decoded image")
	}
	if data.Meta.Width != 3200 || data.Meta.Height != 1600 {
		t.Fatalf("unexpected original dims: %dx%d", data.Meta.Width, data.Meta.Height)
	}
	if data.Meta.RenderedWidth != MaxViewerRenderSide || data.Meta.RenderedHeight != 1280 {
		t.Fatalf("expected rendered dims %dx1280, got %dx%d", MaxViewerRenderSide, data.Meta.RenderedWidth, data.Meta.RenderedHeight)
	}
	if data.Meta.MIMEType != "image/png" || data.Meta.Format != "PNG" {
		t.Fatalf("unexpected mime/format: %q / %q", data.Meta.MIMEType, data.Meta.Format)
	}
	if data.Meta.AspectRatioText != "2:1" {
		t.Fatalf("expected aspect ratio 2:1, got %q", data.Meta.AspectRatioText)
	}
}

func TestLoadPreviewImageJPEGExifAndOrientation(t *testing.T) {
	dir := t.TempDir()
	jpgPath := filepath.Join(dir, "photo.jpg")
	if err := os.WriteFile(jpgPath, makeRichExifJPEG(t, 400, 200), 0o644); err != nil {
		t.Fatal(err)
	}

	data, err := LoadPreviewImage(context.Background(), jpgPath)
	if err != nil {
		t.Fatalf("LoadPreviewImage failed: %v", err)
	}
	// Orientation=6 顺时针旋转 90°，400x200 应校正为 200x400
	if data.Meta.Width != 200 || data.Meta.Height != 400 {
		t.Fatalf("expected rotated meta dims 200x400, got %dx%d", data.Meta.Width, data.Meta.Height)
	}
	if b := data.Image.Bounds(); b.Dx() != 200 || b.Dy() != 400 {
		t.Fatalf("expected rotated image bounds 200x400, got %v", b)
	}
	if data.Meta.MIMEType != "image/jpeg" {
		t.Fatalf("expected image/jpeg MIME, got %q", data.Meta.MIMEType)
	}

	ex := data.Meta.Exif
	if !ex.HasDetails() {
		t.Fatal("expected EXIF details parsed")
	}
	if ex.Make != "Fujifilm" || ex.Model != "X-T5" || ex.LensModel != "XF 35mm F1.4" {
		t.Fatalf("unexpected camera/lens: %+v", ex)
	}
	if ex.DateTimeOriginal != "2026-12-07 10:15:30" {
		t.Fatalf("unexpected date: %q", ex.DateTimeOriginal)
	}
	if ex.ExposureTime != "1/250 s" || ex.FNumber != "f/1.8" || ex.ISO != "400" || ex.FocalLength != "35 mm" {
		t.Fatalf("unexpected exposure params: %+v", ex)
	}
	if ex.Software != "ZFM" || ex.Orientation != 6 {
		t.Fatalf("unexpected software/orientation: %+v", ex)
	}
	if !strings.Contains(ex.GPSCoords, "31.2304° N") || !strings.Contains(ex.GPSCoords, "121.4737° E") {
		t.Fatalf("unexpected GPS coords: %q", ex.GPSCoords)
	}
}

func TestLoadPreviewImageGuards(t *testing.T) {
	dir := t.TempDir()

	// 1. 高像素炸弹 PNG 头（7000x7000，仅 33 字节）-> 必须拦截且仍返回头部解析出的分辨率元数据
	bombPath := filepath.Join(dir, "huge.png")
	if err := os.WriteFile(bombPath, makeMinimalPNGHeader(7000, 7000), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := LoadPreviewImage(context.Background(), bombPath)
	if !errors.Is(err, ErrImageTooManyPixels) {
		t.Fatalf("expected ErrImageTooManyPixels, got %v", err)
	}
	if data == nil || data.Image != nil {
		t.Fatal("expected nil decoded image for pixel bomb")
	}
	if data.Meta.Width != 7000 || data.Meta.Height != 7000 || data.Meta.MIMEType != "image/png" {
		t.Fatalf("expected header metadata preserved on pixel bomb, got %+v", data.Meta)
	}

	// 2. 超过 15 MiB 文件体积 -> 必须拦截且不解码像素
	oversizePath := filepath.Join(dir, "oversize.png")
	f, err := os.Create(oversizePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(makeMinimalPNGHeader(400, 300)); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Truncate(MaxPreviewImageBytes + 1024); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	data, err = LoadPreviewImage(context.Background(), oversizePath)
	if !errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("expected ErrImageTooLarge, got %v", err)
	}
	if data == nil || data.Image != nil {
		t.Fatal("expected nil decoded image for oversize file")
	}
	if data.Meta.Width != 400 || data.Meta.Height != 300 || data.Meta.FileSize <= MaxPreviewImageBytes {
		t.Fatalf("expected header metadata preserved on oversize file, got %+v", data.Meta)
	}

	// 3. 不在白名单内的图片后缀 -> 返回 ErrImageUnsupported
	svgPath := filepath.Join(dir, "icon.svg")
	if err := os.WriteFile(svgPath, []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPreviewImage(context.Background(), svgPath); !errors.Is(err, ErrImageUnsupported) {
		t.Fatalf("expected ErrImageUnsupported for svg, got %v", err)
	}
}

func makeRIFFWebP(chunks ...struct {
	id   [4]byte
	data []byte
}) []byte {
	var body bytes.Buffer
	for _, ch := range chunks {
		body.Write(ch.id[:])
		_ = binary.Write(&body, binary.LittleEndian, uint32(len(ch.data)))
		body.Write(ch.data)
		if len(ch.data)&1 == 1 {
			body.WriteByte(0)
		}
	}
	var out bytes.Buffer
	out.WriteString("RIFF")
	_ = binary.Write(&out, binary.LittleEndian, uint32(4+body.Len()))
	out.WriteString("WEBP")
	out.Write(body.Bytes())
	return out.Bytes()
}

func TestLoadPreviewImageWebPAnimatedAndLenientVP8X(t *testing.T) {
	// 从合法的 1x1 静态 WebP 提取标准 VP8 帧载荷
	staticWebP, err := base64.StdEncoding.DecodeString("UklGRiQAAABXRUJQVlA4IBgAAAAwAQCdASoBAAEAAwA0JaQAA3AA/vuUAAA=")
	if err != nil {
		t.Fatal(err)
	}
	// RIFF(4) + size(4) + WEBP(4) + "VP8 "(4) + len(4) = 20 字节偏移之后为 VP8 载荷
	vp8Payload := staticWebP[20:]

	dir := t.TempDir()

	// 1. 动态 WebP（VP8X + ANIM + ANMF）-> 标准 golang.org/x/image/webp 不支持，需走首帧兜底成功解码
	var vp8xAnim [10]byte
	vp8xAnim[0] = 1 << 1 // animationBit
	// canvas 4x4 (widthMinusOne=3, heightMinusOne=3)
	vp8xAnim[4] = 3
	vp8xAnim[7] = 3

	var anim [6]byte // bg color + loop count
	var anmf bytes.Buffer
	// 16 字节 ANMF 帧头：x=0, y=0, frameW=1 (0), frameH=1 (0), duration=100ms, flags=0
	var fhdr [16]byte
	fhdr[12] = 100
	anmf.Write(fhdr[:])
	anmf.WriteString("VP8 ")
	_ = binary.Write(&anmf, binary.LittleEndian, uint32(len(vp8Payload)))
	anmf.Write(vp8Payload)
	if len(vp8Payload)&1 == 1 {
		anmf.WriteByte(0)
	}

	animWebP := makeRIFFWebP(
		struct {
			id   [4]byte
			data []byte
		}{[4]byte{'V', 'P', '8', 'X'}, vp8xAnim[:]},
		struct {
			id   [4]byte
			data []byte
		}{[4]byte{'A', 'N', 'I', 'M'}, anim[:]},
		struct {
			id   [4]byte
			data []byte
		}{[4]byte{'A', 'N', 'M', 'F'}, anmf.Bytes()},
	)

	animPath := filepath.Join(dir, "sticker.webp")
	if err := os.WriteFile(animPath, animWebP, 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := LoadPreviewImage(context.Background(), animPath)
	if err != nil {
		t.Fatalf("expected animated ANMF webp decoded via fallback, got error: %v", err)
	}
	if data.Image == nil || data.Image.Bounds().Dx() != 4 || data.Image.Bounds().Dy() != 4 {
		t.Fatalf("expected 4x4 composited canvas for animated webp, got %v", data.Image)
	}
	if data.Meta.MIMEType != "image/webp" || data.Meta.Format != "WebP" {
		t.Fatalf("unexpected webp meta: %+v", data.Meta)
	}

	// 2. 非严格 VP8X（错误置位 alphaBit 但没有 ALPH 块）-> 兜底剥离冗余标志后成功解码
	var vp8xBogus [10]byte
	vp8xBogus[0] = 1 << 4 // alphaBit set without ALPH chunk
	lenientWebP := makeRIFFWebP(
		struct {
			id   [4]byte
			data []byte
		}{[4]byte{'V', 'P', '8', 'X'}, vp8xBogus[:]},
		struct {
			id   [4]byte
			data []byte
		}{[4]byte{'V', 'P', '8', ' '}, vp8Payload},
	)
	lenientPath := filepath.Join(dir, "lenient.webp")
	if err := os.WriteFile(lenientPath, lenientWebP, 0o644); err != nil {
		t.Fatal(err)
	}
	data, err = LoadPreviewImage(context.Background(), lenientPath)
	if err != nil {
		t.Fatalf("expected lenient VP8X webp decoded via fallback, got error: %v", err)
	}
	if data.Image == nil || data.Image.Bounds().Dx() != 1 || data.Image.Bounds().Dy() != 1 {
		t.Fatalf("expected 1x1 decoded lenient webp, got %v", data.Image)
	}
}

func TestScaleDownAreaYCbCrRatiosAndStreamingExif(t *testing.T) {
	// 1. 验证常见 YCbCr 子采样格式降采样后尺寸与左右半区色彩准确
	ratios := []image.YCbCrSubsampleRatio{
		image.YCbCrSubsampleRatio420,
		image.YCbCrSubsampleRatio422,
		image.YCbCrSubsampleRatio444,
	}
	for _, ratio := range ratios {
		src := image.NewYCbCr(image.Rect(0, 0, 320, 160), ratio)
		redY, redCb, redCr := color.RGBToYCbCr(220, 50, 40)
		blueY, blueCb, blueCr := color.RGBToYCbCr(40, 110, 220)
		for y := range 160 {
			for x := range 320 {
				yi := src.YOffset(x, y)
				ci := src.COffset(x, y)
				if x < 160 {
					src.Y[yi], src.Cb[ci], src.Cr[ci] = redY, redCb, redCr
				} else {
					src.Y[yi], src.Cb[ci], src.Cr[ci] = blueY, blueCb, blueCr
				}
			}
		}
		scaled := ScaleDownArea(src, 80)
		if b := scaled.Bounds(); b.Dx() != 80 || b.Dy() != 40 {
			t.Fatalf("ratio=%v expected 80x40, got %v", ratio, b)
		}
		left := scaled.NRGBAAt(10, 20)
		right := scaled.NRGBAAt(70, 20)
		if left.R < 180 || left.B > 80 {
			t.Fatalf("ratio=%v expected red left pixel, got %+v", ratio, left)
		}
		if right.B < 180 || right.R > 80 {
			t.Fatalf("ratio=%v expected blue right pixel, got %+v", ratio, right)
		}
	}

	// 2. 在 EXIF APP1 之前插入一段 XMP APP1（非 Exif 头），验证流式解析正确跳过并定位真正的 EXIF 段
	rich := makeRichExifJPEG(t, 120, 80)
	xmpPayload := append([]byte("http://ns.adobe.com/xap/1.0/\x00"), bytes.Repeat([]byte("x"), 2048)...)
	var xmpSeg bytes.Buffer
	xmpSeg.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&xmpSeg, binary.BigEndian, uint16(len(xmpPayload)+2))
	xmpSeg.Write(xmpPayload)

	mixed := make([]byte, 0, len(rich)+xmpSeg.Len())
	mixed = append(mixed, rich[:2]...)
	mixed = append(mixed, xmpSeg.Bytes()...)
	mixed = append(mixed, rich[2:]...)

	if got := ReadJPEGExifOrientation(bytes.NewReader(mixed)); got != 6 {
		t.Fatalf("expected orientation 6 after skipping XMP APP1, got %d", got)
	}
}
