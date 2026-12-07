package zfmui

import (
	"bytes"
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
