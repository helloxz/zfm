package zfmui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

func writeViewerTestPNG(t *testing.T, path string, w, h int, c color.NRGBA) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestImageViewerModalNavigationInfoAndMemoryRelease(t *testing.T) {
	dir := t.TempDir()
	writeViewerTestPNG(t, filepath.Join(dir, "01_sunset.png"), 320, 200, color.NRGBA{R: 235, G: 110, B: 70, A: 255})
	writeViewerTestPNG(t, filepath.Join(dir, "02_ocean.png"), 240, 360, color.NRGBA{R: 40, G: 130, B: 230, A: 255})
	if err := os.WriteFile(filepath.Join(dir, "03_huge.png"), makeMinimalPNGHeaderOnly(7000, 7000), 0o644); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(dir)
	state.WaitAllAsync()
	// 图片查看器按可见顺序收集可预览项，这里显式按名称升序，保证 01 → 02 → 03 的导航顺序
	state.SetSort(fsops.SortName, true)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1180, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	// 1. 打开第一张图片，验证主图位图渲染且左侧缩略图按需加载
	pane := state.ActivePane()
	if err := state.OpenEntry(pane.Visible[0]); err != nil {
		t.Fatalf("OpenEntry failed: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	v.thumbs.WaitIdle()
	tt.Frame()

	if !state.ImageViewer.Open {
		t.Fatal("expected image viewer modal open")
	}
	if v.imageViewerView.bmp == nil {
		t.Fatal("expected main image bitmap created in UI view state")
	}
	if state.ImageViewer.LoadedImage != nil {
		t.Fatal("expected core LoadedImage cleared after UI consumed it")
	}

	// 2. 右方向键切换到第二张图片
	tt.Key(0, ui.KeyRight)
	state.WaitAllAsync()
	tt.Frame()
	if state.ImageViewer.Index != 1 || v.imageViewerView.bmp == nil {
		t.Fatalf("expected switched to index=1 with bitmap, got idx=%d bmp=%v", state.ImageViewer.Index, v.imageViewerView.bmp)
	}

	// 3. 点击 Info 按钮展开右侧详细信息面板
	if err := tt.Click(i18n.T(state.Lang, i18n.ImgViewerInfo)); err != nil {
		t.Fatalf("click info button: %v", err)
	}
	tt.Frame()
	if !state.ImageViewer.ShowInfo {
		t.Fatal("expected Info panel visible after click")
	}

	// 4. 再按右方向键切到超像素大图，验证弹出超限提示且不持有主图位图
	tt.Key(0, ui.KeyRight)
	state.WaitAllAsync()
	tt.Frame()
	if state.ImageViewer.Index != 2 || state.ImageViewer.BlockReason != core.ImageBlockTooManyPixels {
		t.Fatalf("expected index=2 ImageBlockTooManyPixels, got idx=%d block=%v", state.ImageViewer.Index, state.ImageViewer.BlockReason)
	}
	if v.imageViewerView.bmp != nil {
		t.Fatal("expected previous bitmap released when switching to blocked image")
	}

	// 5. 左方向键切回第二张并验证点击左侧缩略图直接跳回第一张
	tt.Key(0, ui.KeyLeft)
	state.WaitAllAsync()
	tt.Frame()
	if state.ImageViewer.Index != 1 {
		t.Fatalf("expected KeyLeft back to index=1, got %d", state.ImageViewer.Index)
	}
	if err := tt.Click("01_sunset.png"); err != nil {
		t.Fatalf("click thumbnail row 01_sunset.png: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if state.ImageViewer.Index != 0 || v.imageViewerView.bmp == nil {
		t.Fatalf("expected thumbnail click jumped to index=0, got idx=%d", state.ImageViewer.Index)
	}

	// 6. 按 Escape 关闭查看器，验证 core 与 UI 层内存引用全部清零
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if state.ImageViewer.Open {
		t.Fatal("expected image viewer closed on Escape")
	}
	if v.imageViewerView.bmp != nil || v.imageViewerView.imageVersion != 0 {
		t.Fatalf("expected UI imageViewerView fully reset after close: %+v", v.imageViewerView)
	}
	if state.ImageViewer.Items != nil || state.ImageViewer.LoadedImage != nil {
		t.Fatal("expected core ImageViewer memory released after close")
	}
}

// TestImageViewerTrashButtonAndShortcut 验证查看器顶栏删除按钮与快捷键：
// 删除当前图片后立即从缩略图栏移除并切到相邻图片，连续删除至空时关闭查看器。
func TestImageViewerTrashButtonAndShortcut(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "01_red.png")
	second := filepath.Join(dir, "02_green.png")
	third := filepath.Join(dir, "03_blue.png")
	writeViewerTestPNG(t, first, 120, 80, color.NRGBA{R: 220, G: 40, B: 40, A: 255})
	writeViewerTestPNG(t, second, 100, 90, color.NRGBA{R: 40, G: 180, B: 60, A: 255})
	writeViewerTestPNG(t, third, 90, 70, color.NRGBA{R: 40, G: 90, B: 220, A: 255})

	trashDir := filepath.Join(t.TempDir(), "trash")
	if err := os.MkdirAll(trashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	platform.SetTrashHandler(func(path string) error {
		return os.Rename(path, filepath.Join(trashDir, filepath.Base(path)))
	})
	defer platform.SetTrashHandler(nil)

	state := core.NewAppStateWithPath(dir)
	state.WaitAllAsync()
	state.SetSort(fsops.SortName, true)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1180, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	if err := state.OpenEntry(state.ActivePane().Visible[0]); err != nil {
		t.Fatalf("OpenEntry failed: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if !state.ImageViewer.Open || len(state.ImageViewer.Items) != 3 {
		t.Fatalf("unexpected initial viewer state: open=%v items=%d", state.ImageViewer.Open, len(state.ImageViewer.Items))
	}

	// 1. 点击顶栏删除按钮：当前第一张进回收站并自动切到第二张
	if err := tt.Click(i18n.T(state.Lang, i18n.MenuMoveToTrash)); err != nil {
		t.Fatalf("click viewer trash button: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if len(state.ImageViewer.Items) != 2 || state.ImageViewer.Current.Path != second {
		t.Fatalf("expected switch to second image after trash, items=%d current=%q", len(state.ImageViewer.Items), state.ImageViewer.Current.Path)
	}
	if v.imageViewerView.bmp == nil {
		t.Fatal("expected main bitmap reloaded for next image")
	}
	if _, err := os.Stat(filepath.Join(trashDir, filepath.Base(first))); err != nil {
		t.Fatalf("expected first image moved to trash: %v", err)
	}

	// 2. 使用平台删除快捷键再删一张
	mod, key := trashShortcut()
	tt.Key(mod, key)
	state.WaitAllAsync()
	tt.Frame()
	if len(state.ImageViewer.Items) != 1 || state.ImageViewer.Current.Path != third {
		t.Fatalf("expected shortcut trash to leave last image, items=%d current=%q", len(state.ImageViewer.Items), state.ImageViewer.Current.Path)
	}

	// 3. 删除最后一张后查看器自动关闭
	tt.Key(mod, key)
	state.WaitAllAsync()
	tt.Frame()
	if state.ImageViewer.Open || v.imageViewerView.bmp != nil {
		t.Fatalf("expected viewer closed and bitmap released after trashing last image, open=%v bmp=%v", state.ImageViewer.Open, v.imageViewerView.bmp)
	}
}

// TestImageViewerOCRButtonAndDrawer 验证 macOS 图片查看器 OCR 按钮与底部抽屉：
// 点击后展示识别文本，Esc 优先关闭抽屉而不关闭查看器。
func TestImageViewerOCRButtonAndDrawer(t *testing.T) {
	if !platform.SupportsTextRecognition() {
		t.Skip("text recognition is only available on macOS")
	}

	dir := t.TempDir()
	writeViewerTestPNG(t, filepath.Join(dir, "ocr_target.png"), 120, 80, color.NRGBA{R: 200, G: 200, B: 200, A: 255})

	platform.SetTextRecognitionHandler(func(ctx context.Context, path string) (string, error) {
		return "Hello OCR\n第二行文字", nil
	})
	defer platform.SetTextRecognitionHandler(nil)

	state := core.NewAppStateWithPath(dir)
	state.WaitAllAsync()
	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1180, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	if err := state.OpenEntry(state.ActivePane().Visible[0]); err != nil {
		t.Fatalf("OpenEntry failed: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()

	if err := tt.Click(i18n.T(state.Lang, i18n.ImgViewerOCR)); err != nil {
		t.Fatalf("click OCR button: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if !state.ImageViewer.OCROpen || state.ImageViewer.OCRLoading {
		t.Fatalf("expected OCR drawer with finished result, open=%v loading=%v", state.ImageViewer.OCROpen, state.ImageViewer.OCRLoading)
	}
	if !tt.HasText("Hello OCR") || !tt.HasText("第二行文字") {
		t.Fatalf("expected OCR text rendered, got texts: %v", tt.Texts())
	}

	// Esc 优先关闭 OCR 抽屉，查看器保持打开
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if state.ImageViewer.OCROpen {
		t.Fatal("expected Esc to close OCR drawer")
	}
	if !state.ImageViewer.Open {
		t.Fatal("expected viewer still open after closing OCR drawer")
	}

	// 再次 Esc 才关闭查看器
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if state.ImageViewer.Open {
		t.Fatal("expected second Esc to close viewer")
	}
}

func TestFitViewerBitmapClamping(t *testing.T) {
	// 大图严格限制在 stageMaxW×stageMaxH 内，不溢出
	large := ui.NewBitmap(image.NewNRGBA(image.Rect(0, 0, 2560, 1440)))
	w, h := fitViewerBitmap(large, 800, 600)
	if w > 800 || h > 600 || w < 799 {
		t.Fatalf("expected large bitmap clamped within 800x600 (approx 800x450), got %.1fx%.1f", w, h)
	}

	// 小图保持原始尺寸不强制拉伸模糊
	small := ui.NewBitmap(image.NewNRGBA(image.Rect(0, 0, 120, 80)))
	w, h = fitViewerBitmap(small, 800, 600)
	if w != 120 || h != 80 {
		t.Fatalf("expected small bitmap kept at 120x80, got %.1fx%.1f", w, h)
	}
}
