package zfmui

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/fsops"
)

// makeTestJPEGWithExifOrientation 生成一张带指定 EXIF Orientation 的合法 JPEG，
// 左半部分为纯红、右半部分为纯蓝，便于验证旋转校正后的实际像素尺寸与方向。
func makeTestJPEGWithExifOrientation(t *testing.T, w, h, orient int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			if x < w/2 {
				img.SetNRGBA(x, y, color.NRGBA{R: 230, G: 40, B: 40, A: 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 40, G: 110, B: 230, A: 255})
			}
		}
	}
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	jpegBytes := raw.Bytes()
	if orient <= 1 {
		return jpegBytes
	}

	// 构造标准 APP1 EXIF 段（LittleEndian TIFF + 1 条 IFD0 Orientation Tag 0x0112）
	var tiff bytes.Buffer
	tiff.WriteString("II")                                   // LittleEndian
	binary.Write(&tiff, binary.LittleEndian, uint16(0x002A)) // TIFF magic
	binary.Write(&tiff, binary.LittleEndian, uint32(8))      // IFD0 offset
	binary.Write(&tiff, binary.LittleEndian, uint16(1))      // 1 IFD entry
	binary.Write(&tiff, binary.LittleEndian, uint16(0x0112)) // Tag: Orientation
	binary.Write(&tiff, binary.LittleEndian, uint16(3))      // Type: SHORT
	binary.Write(&tiff, binary.LittleEndian, uint32(1))      // Count: 1
	binary.Write(&tiff, binary.LittleEndian, uint16(orient)) // Value
	binary.Write(&tiff, binary.LittleEndian, uint16(0))      // Padding
	binary.Write(&tiff, binary.LittleEndian, uint32(0))      // Next IFD offset

	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var app1 bytes.Buffer
	app1.Write([]byte{0xFF, 0xE1})
	binary.Write(&app1, binary.BigEndian, uint16(len(payload)+2))
	app1.Write(payload)

	// 插入到 SOI (0xFF 0xD8) 之后
	out := make([]byte, 0, len(jpegBytes)+app1.Len())
	out = append(out, jpegBytes[:2]...)
	out = append(out, app1.Bytes()...)
	out = append(out, jpegBytes[2:]...)
	return out
}

// makeMinimalPNGHeaderOnly 构造极小体积但 IHDR 声明超大分辨率的 PNG 文件头，用于验证 DecodeConfig 拦截。
func makeMinimalPNGHeaderOnly(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'})
	var ihdr bytes.Buffer
	ihdr.WriteString("IHDR")
	binary.Write(&ihdr, binary.BigEndian, w)
	binary.Write(&ihdr, binary.BigEndian, h)
	ihdr.Write([]byte{8, 2, 0, 0, 0}) // 8-bit RGB

	binary.Write(&buf, binary.BigEndian, uint32(13))
	buf.Write(ihdr.Bytes())
	binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(ihdr.Bytes()))
	return buf.Bytes()
}

func TestImageThumbCacheGuardsAndExif(t *testing.T) {
	dir := t.TempDir()

	// 1. 正常横向 PNG（400x200）-> 应缩放为 176x88
	pngPath := filepath.Join(dir, "landscape.png")
	{
		img := image.NewNRGBA(image.Rect(0, 0, 400, 200))
		for y := range 200 {
			for x := range 400 {
				img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 255 / 400), G: uint8(y * 255 / 200), B: 200, A: 255})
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

	// 2. 带 EXIF Orientation=6（顺时针 90°）的 320x160 横向 JPEG -> 校正后应变为 88x176 竖图
	exifPath := filepath.Join(dir, "portrait_exif.jpg")
	if err := os.WriteFile(exifPath, makeTestJPEGWithExifOrientation(t, 320, 160, 6), 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. 高像素炸弹 PNG 头（7000x7000，仅几十字节）-> 必须被 DecodeConfig 拦截跳过
	bombPath := filepath.Join(dir, "huge_pixels.png")
	if err := os.WriteFile(bombPath, makeMinimalPNGHeaderOnly(7000, 7000), 0o644); err != nil {
		t.Fatal(err)
	}

	// 4. 不支持的特殊格式（svg / heic）-> 直接跳过
	svgPath := filepath.Join(dir, "vector.svg")
	if err := os.WriteFile(svgPath, []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}

	woke := 0
	cache := newImageThumbCache(func() { woke++ })

	// 校验正常 PNG 缩略图
	infoPNG, _ := os.Stat(pngPath)
	ePNG := fsops.Entry{Path: pngPath, Ext: "png", Kind: fsops.KindImage, Size: infoPNG.Size(), ModTime: infoPNG.ModTime().Unix()}
	if bmp := cache.Get(ePNG); bmp != nil {
		t.Fatalf("expected async nil on first miss")
	}
	cache.WaitIdle()
	bmpPNG := cache.Get(ePNG)
	if bmpPNG == nil {
		t.Fatalf("expected cached png thumbnail after WaitIdle")
	}
	if w, h := bmpPNG.Size(); w != thumbMaxSide || h != thumbMaxSide/2 {
		t.Fatalf("expected 176x88 scaled landscape thumb, got %dx%d", w, h)
	}

	// 校验 EXIF Orientation=6 旋转后变为竖图（88x176）
	infoExif, _ := os.Stat(exifPath)
	eExif := fsops.Entry{Path: exifPath, Ext: "jpg", Kind: fsops.KindImage, Size: infoExif.Size(), ModTime: infoExif.ModTime().Unix()}
	cache.Get(eExif)
	cache.WaitIdle()
	bmpExif := cache.Get(eExif)
	if bmpExif == nil {
		t.Fatalf("expected cached EXIF jpeg thumbnail")
	}
	if w, h := bmpExif.Size(); w != thumbMaxSide/2 || h != thumbMaxSide {
		t.Fatalf("expected 88x176 rotated portrait thumb after EXIF=6, got %dx%d", w, h)
	}

	// 校验高像素头拦截（返回 nil 且不崩溃不爆内存）
	infoBomb, _ := os.Stat(bombPath)
	eBomb := fsops.Entry{Path: bombPath, Ext: "png", Kind: fsops.KindImage, Size: infoBomb.Size(), ModTime: infoBomb.ModTime().Unix()}
	cache.Get(eBomb)
	cache.WaitIdle()
	if bmp := cache.Get(eBomb); bmp != nil {
		t.Fatalf("expected huge-pixel PNG blocked by DecodeConfig guard")
	}

	// 校验超 15MB 大文件体积守卫直接零 IO 拦截
	eOversize := fsops.Entry{Path: pngPath, Ext: "png", Kind: fsops.KindImage, Size: maxThumbFileBytes + 1, ModTime: infoPNG.ModTime().Unix()}
	if bmp := cache.Get(eOversize); bmp != nil {
		t.Fatalf("expected >15MB image rejected immediately")
	}
	cache.WaitIdle()
	if bmp := cache.Get(eOversize); bmp != nil {
		t.Fatalf("expected >15MB image never decoded")
	}

	// 校验特殊格式白名单过滤
	infoSVG, _ := os.Stat(svgPath)
	eSVG := fsops.Entry{Path: svgPath, Ext: "svg", Kind: fsops.KindImage, Size: infoSVG.Size(), ModTime: infoSVG.ModTime().Unix()}
	if bmp := cache.Get(eSVG); bmp != nil {
		t.Fatalf("expected svg skipped by whitelist")
	}

	// 验证 EXIF Orientation=3 (180°) 与 Orientation=8 (逆时针 90°) 像素位置准确
	src := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	src.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 0, B: 0, A: 255}) // 左上红点
	rot3 := fsops.ApplyOrientation(src, 3)
	if got := rot3.NRGBAAt(3, 1); got.R != 255 {
		t.Fatalf("expected orient=3 moves (0,0) to (3,1), got %+v", got)
	}
	rot8 := fsops.ApplyOrientation(src, 8)
	if rot8.Bounds().Dx() != 2 || rot8.Bounds().Dy() != 4 {
		t.Fatalf("expected orient=8 swaps 4x2 -> 2x4, got %v", rot8.Bounds())
	}
	if got := rot8.NRGBAAt(0, 3); got.R != 255 {
		t.Fatalf("expected orient=8 moves (0,0) to (0,3), got %+v", got)
	}
	if woke == 0 {
		t.Fatalf("expected onReady callback triggered when thumbs finished")
	}
}

func TestGridViewImageThumbnailsRendering(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "Photos"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("# doc"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 横图（渐变彩虹）、竖图（EXIF=6）、方图，以及不生成缩略图的 SVG
	if err := os.WriteFile(filepath.Join(dir, "sunset_wide.jpg"), makeTestJPEGWithExifOrientation(t, 480, 270, 1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "portrait_phone.jpg"), makeTestJPEGWithExifOrientation(t, 400, 240, 6), 0o644); err != nil {
		t.Fatal(err)
	}
	{
		sq := image.NewNRGBA(image.Rect(0, 0, 240, 240))
		for y := range 240 {
			for x := range 240 {
				sq.SetNRGBA(x, y, color.NRGBA{R: 50, G: uint8(120 + y/2), B: uint8(100 + x/2), A: 255})
			}
		}
		var b bytes.Buffer
		_ = png.Encode(&b, sq)
		if err := os.WriteFile(filepath.Join(dir, "avatar_square.png"), b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "diagram.svg"), []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(dir)
	state.SetViewMode(core.ViewGrid)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(false)
	tt.Frame()

	// 等待后台缩略图全部解码完成并重绘
	v.thumbs.WaitIdle()
	tt.Frame()

	for _, name := range []string{"sunset_wide.jpg", "portrait_phone.jpg", "avatar_square.png"} {
		found := false
		for _, e := range state.ActivePane().Visible {
			if e.Name == name {
				found = true
				if v.thumbs.Get(e) == nil {
					t.Fatalf("expected thumbnail ready for %s", name)
				}
			}
		}
		if !found {
			t.Fatalf("expected entry %s in visible list", name)
		}
	}
	saveSnapshot(t, tt, "grid_image_thumbnails_light.png")

	state.SetThemeMode(2) // ModeDark
	tt.Frame()
	saveSnapshot(t, tt, "grid_image_thumbnails_dark.png")
}

// TestListViewImageThumbnailsRendering 校验详细列表视图同样按需加载并渲染图片缩略图：
// 白名单光栅图片应产出位图，SVG 等不支持格式回退为语义图标，且列表行高与前导槽宽度保持稳定。
func TestListViewImageThumbnailsRendering(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "Photos"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("# doc"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sunset_wide.jpg"), makeTestJPEGWithExifOrientation(t, 480, 270, 1), 0o644); err != nil {
		t.Fatal(err)
	}
	{
		sq := image.NewNRGBA(image.Rect(0, 0, 200, 200))
		for y := range 200 {
			for x := range 200 {
				sq.SetNRGBA(x, y, color.NRGBA{R: 60, G: uint8(90 + y/3), B: uint8(140 + x/3), A: 255})
			}
		}
		var b bytes.Buffer
		_ = png.Encode(&b, sq)
		if err := os.WriteFile(filepath.Join(dir, "avatar_square.png"), b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "diagram.svg"), []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(dir)
	state.SetViewMode(core.ViewList)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(false)
	tt.Frame()

	// 列表模式下同样需要后台解码与重绘，验证 SetScope 不再只作用于网格视图
	v.thumbs.WaitIdle()
	tt.Frame()

	for _, name := range []string{"sunset_wide.jpg", "avatar_square.png"} {
		found := false
		for _, e := range state.ActivePane().Visible {
			if e.Name == name {
				found = true
				if v.thumbs.Get(e) == nil {
					t.Fatalf("expected list-view thumbnail ready for %s", name)
				}
			}
		}
		if !found {
			t.Fatalf("expected entry %s in visible list", name)
		}
	}
	// 不支持的 SVG 不生成缩略图，渲染时应回退语义图标
	for _, e := range state.ActivePane().Visible {
		if e.Name == "diagram.svg" && v.thumbs.Get(e) != nil {
			t.Fatalf("expected svg entry to have no thumbnail")
		}
	}
	saveSnapshot(t, tt, "list_image_thumbnails_light.png")

	state.SetThemeMode(2) // ModeDark
	tt.Frame()
	saveSnapshot(t, tt, "list_image_thumbnails_dark.png")
}

func TestImageThumbCacheSetScopesStableAcrossDualPane(t *testing.T) {
	c := newImageThumbCache(nil)
	c.SetScopes("/tmp/left", "/tmp/right")
	g1 := c.gen.Load()

	// 同屏双栏每帧重复传入相同两目录，不应递增代际号导致互相取消解码
	c.SetScopes("/tmp/left", "/tmp/right")
	if g2 := c.gen.Load(); g2 != g1 {
		t.Fatalf("expected stable gen for identical dual scopes, got %d -> %d", g1, g2)
	}

	// 两栏指向同一目录时去重，切换为单栏同目录同样不触发多余代际递增
	c.SetScopes("/tmp/left", "/tmp/left")
	g3 := c.gen.Load()
	c.SetScopes("/tmp/left")
	if g4 := c.gen.Load(); g4 != g3 {
		t.Fatalf("expected deduplicated single scope to keep gen, got %d -> %d", g3, g4)
	}

	// 任一目录切换时应递增代际号跳过过期队列任务
	c.SetScopes("/tmp/left", "/tmp/other")
	if g5 := c.gen.Load(); g5 <= g3 {
		t.Fatalf("expected gen increment when a pane directory changes, got %d -> %d", g3, g5)
	}
}
