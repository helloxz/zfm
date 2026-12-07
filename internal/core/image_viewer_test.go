package core

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"zfm/internal/fsops"
	"zfm/internal/platform"
)

func writeSolidPNG(t *testing.T, path string, w, h int, c color.NRGBA) {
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

func writeHugePNGHeader(t *testing.T, path string, w, h uint32) {
	t.Helper()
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
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestImageViewerOpenNavigateAndClose(t *testing.T) {
	dir := t.TempDir()
	writeSolidPNG(t, filepath.Join(dir, "01_red.png"), 120, 80, color.NRGBA{R: 220, G: 40, B: 40, A: 255})
	writeSolidPNG(t, filepath.Join(dir, "02_blue.png"), 200, 100, color.NRGBA{R: 40, G: 90, B: 220, A: 255})
	writeHugePNGHeader(t, filepath.Join(dir, "03_huge.png"), 7000, 7000)
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "vector.svg"), []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(dir)
	s.WaitAsync()
	// 图片查看器按可见顺序收集可预览项，这里显式按名称升序，保证 01 → 02 → 03 的导航顺序
	s.SetSort(fsops.SortName, true)
	s.WaitAsync()

	pane := s.ActivePane()
	if pane == nil || len(pane.Visible) != 5 {
		t.Fatalf("expected 5 files in dir, got %d", len(pane.Visible))
	}

	// 通过 OpenEntry 打开第一张图片，自动收集同目录支持内置预览的全部 3 张图片
	if err := s.OpenEntry(pane.Visible[0]); err != nil {
		t.Fatalf("OpenEntry failed: %v", err)
	}
	s.WaitAsync()

	if !s.ImageViewer.Open {
		t.Fatal("expected ImageViewer open")
	}
	if len(s.ImageViewer.Items) != 3 {
		t.Fatalf("expected 3 previewable images, got %d", len(s.ImageViewer.Items))
	}
	if s.ImageViewer.Index != 0 || !s.ImageViewer.ShowSidebar {
		t.Fatalf("unexpected initial state: idx=%d sidebar=%v", s.ImageViewer.Index, s.ImageViewer.ShowSidebar)
	}
	if s.ImageViewer.BlockReason != ImageBlockNone || s.ImageViewer.LoadedImage == nil {
		t.Fatalf("expected first image decoded, block=%v img=%v", s.ImageViewer.BlockReason, s.ImageViewer.LoadedImage)
	}

	// 消费后 core 侧立即释放像素引用
	ver, img := s.ConsumeImageViewerLoaded()
	if ver == 0 || img == nil || img.Bounds().Dx() != 120 {
		t.Fatalf("unexpected consumed image: ver=%d img=%v", ver, img)
	}
	if s.ImageViewer.LoadedImage != nil {
		t.Fatal("expected LoadedImage cleared immediately after consume")
	}

	// 切换到下一张（02_blue.png）
	s.ImageViewerNext()
	s.WaitAsync()
	if s.ImageViewer.Index != 1 || s.ImageViewer.Meta.Width != 200 {
		t.Fatalf("expected index=1 width=200, got idx=%d w=%d", s.ImageViewer.Index, s.ImageViewer.Meta.Width)
	}

	// 再切换到超像素大图（03_huge.png），必须进入提示态而非解码像素
	s.ImageViewerNext()
	s.WaitAsync()
	if s.ImageViewer.Index != 2 || s.ImageViewer.BlockReason != ImageBlockTooManyPixels {
		t.Fatalf("expected index=2 ImageBlockTooManyPixels, got idx=%d block=%v", s.ImageViewer.Index, s.ImageViewer.BlockReason)
	}
	if s.ImageViewer.LoadedImage != nil {
		t.Fatal("expected no decoded pixels for high-pixel image")
	}
	if s.ImageViewer.Meta.Width != 7000 {
		t.Fatalf("expected header width 7000 preserved, got %d", s.ImageViewer.Meta.Width)
	}

	// 切回上一张并切换 Info / Sidebar 状态
	s.ImageViewerPrev()
	s.WaitAsync()
	if s.ImageViewer.Index != 1 || s.ImageViewer.BlockReason != ImageBlockNone {
		t.Fatalf("expected back to index=1, got idx=%d block=%v", s.ImageViewer.Index, s.ImageViewer.BlockReason)
	}
	s.ToggleImageViewerInfo()
	s.ToggleImageViewerSidebar()
	if !s.ImageViewer.ShowInfo || s.ImageViewer.ShowSidebar {
		t.Fatalf("unexpected toggle states: info=%v sidebar=%v", s.ImageViewer.ShowInfo, s.ImageViewer.ShowSidebar)
	}

	// 关闭后必须彻底清空所有列表、元数据与像素引用
	s.CloseImageViewer()
	if s.ImageViewer.Open || s.ImageViewer.Items != nil || s.ImageViewer.LoadedImage != nil || s.ImageViewer.Meta != (fsops.ImageMeta{}) {
		t.Fatalf("expected viewer memory fully released on close: %+v", s.ImageViewer)
	}
}

// TestTrashCurrentImageViewerImage 覆盖查看器内删除当前图片：
// 移入回收站后自动切到相邻图片、列表清空时关闭查看器，并阻止废纸篓内重复移动。
func TestTrashCurrentImageViewerImage(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "01_red.png")
	second := filepath.Join(dir, "02_green.png")
	third := filepath.Join(dir, "03_blue.png")
	writeSolidPNG(t, first, 40, 30, color.NRGBA{R: 220, G: 40, B: 40, A: 255})
	writeSolidPNG(t, second, 60, 40, color.NRGBA{R: 40, G: 180, B: 60, A: 255})
	writeSolidPNG(t, third, 80, 50, color.NRGBA{R: 40, G: 90, B: 220, A: 255})

	trashDir := filepath.Join(t.TempDir(), "trash")
	if err := os.MkdirAll(trashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	platform.SetTrashHandler(func(path string) error {
		return os.Rename(path, filepath.Join(trashDir, filepath.Base(path)))
	})
	defer platform.SetTrashHandler(nil)

	s := NewAppStateWithPath(dir)
	s.WaitAsync()
	s.SetSort(fsops.SortName, true)
	s.WaitAsync()

	if err := s.OpenEntry(s.ActivePane().Visible[0]); err != nil {
		t.Fatalf("OpenEntry failed: %v", err)
	}
	s.WaitAsync()
	if !s.ImageViewer.Open || len(s.ImageViewer.Items) != 3 || s.ImageViewer.Current.Path != first {
		t.Fatalf("unexpected initial viewer state: open=%v items=%d current=%q", s.ImageViewer.Open, len(s.ImageViewer.Items), s.ImageViewer.Current.Path)
	}

	// 1. 删除当前第一张：列表立即缩短并自动切到原位置的下一张
	s.TrashCurrentImageViewerImage()
	if s.ImageViewer.TrashingPath != first {
		t.Fatalf("expected in-flight trashing marker %q, got %q", first, s.ImageViewer.TrashingPath)
	}
	s.WaitAllAsync()
	if s.ImageViewer.TrashingPath != "" {
		t.Fatalf("expected trashing marker cleared, got %q", s.ImageViewer.TrashingPath)
	}
	if len(s.ImageViewer.Items) != 2 || s.ImageViewer.Items[0].Path != second || s.ImageViewer.Items[1].Path != third {
		t.Fatalf("unexpected items after trash: %+v", s.ImageViewer.Items)
	}
	if s.ImageViewer.Current.Path != second || s.ImageViewer.Index != 0 {
		t.Fatalf("expected switch to second image, got current=%q idx=%d", s.ImageViewer.Current.Path, s.ImageViewer.Index)
	}
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatalf("expected source image moved away, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(trashDir, filepath.Base(first))); err != nil {
		t.Fatalf("expected image present in trash dir: %v", err)
	}

	// 2. 再删一张后只剩 1 张，缩略图栏状态自动收起
	s.TrashCurrentImageViewerImage()
	s.WaitAllAsync()
	if len(s.ImageViewer.Items) != 1 || s.ImageViewer.Current.Path != third {
		t.Fatalf("unexpected viewer state after second trash: items=%d current=%q", len(s.ImageViewer.Items), s.ImageViewer.Current.Path)
	}
	if s.ImageViewer.ShowSidebar {
		t.Fatal("expected sidebar hidden when only one image remains")
	}

	// 3. 删除最后一张：查看器关闭并彻底释放列表
	s.TrashCurrentImageViewerImage()
	s.WaitAllAsync()
	if s.ImageViewer.Open || s.ImageViewer.Items != nil {
		t.Fatalf("expected viewer closed after last image removed, got open=%v items=%v", s.ImageViewer.Open, s.ImageViewer.Items)
	}
	if got := len(s.ActivePane().Visible); got != 0 {
		t.Fatalf("expected pane refreshed to empty dir, got %d entries", got)
	}
}

// TestTrashCurrentImageViewerImageNoopInTrash 验证在废纸篓/回收站内查看图片时不会再次触发移入回收站。
func TestTrashCurrentImageViewerImageNoopInTrash(t *testing.T) {
	trashRoot := filepath.Join(t.TempDir(), ".Trash")
	if err := os.MkdirAll(trashRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSolidPNG(t, filepath.Join(trashRoot, "trashed.png"), 40, 30, color.NRGBA{R: 100, G: 100, B: 100, A: 255})

	platform.SetTrashDirHandler(func() string { return trashRoot })
	defer platform.SetTrashDirHandler(nil)
	called := false
	platform.SetTrashHandler(func(string) error {
		called = true
		return nil
	})
	defer platform.SetTrashHandler(nil)

	s := NewAppStateWithPath(trashRoot)
	s.WaitAsync()
	if !s.ActivePane().IsTrash() {
		t.Fatalf("expected pane recognized as trash, got path=%q", s.ActivePane().Path)
	}
	if err := s.OpenEntry(s.ActivePane().Visible[0]); err != nil {
		t.Fatalf("OpenEntry failed: %v", err)
	}
	s.WaitAsync()
	if !s.ImageViewer.Open || len(s.ImageViewer.Items) != 1 {
		t.Fatalf("unexpected viewer state: open=%v items=%d", s.ImageViewer.Open, len(s.ImageViewer.Items))
	}

	s.TrashCurrentImageViewerImage()
	s.WaitAllAsync()
	if called {
		t.Fatal("expected no move-to-trash call while browsing trash")
	}
	if !s.ImageViewer.Open || len(s.ImageViewer.Items) != 1 {
		t.Fatalf("expected viewer untouched in trash, open=%v items=%d", s.ImageViewer.Open, len(s.ImageViewer.Items))
	}
}

// TestImageViewerOCRFlow 覆盖手动 OCR：后台结果回填、复制、切图自动关闭清空与关闭查看器取消。
func TestImageViewerOCRFlow(t *testing.T) {
	dir := t.TempDir()
	writeSolidPNG(t, filepath.Join(dir, "01_red.png"), 40, 30, color.NRGBA{R: 220, G: 40, B: 40, A: 255})
	writeSolidPNG(t, filepath.Join(dir, "02_blue.png"), 50, 40, color.NRGBA{R: 40, G: 90, B: 220, A: 255})

	platform.SetTextRecognitionHandler(func(ctx context.Context, path string) (string, error) {
		if filepath.Base(path) == "01_red.png" {
			return "  hello OCR\n第二行  ", nil
		}
		return "blue image text", nil
	})
	defer platform.SetTextRecognitionHandler(nil)

	var copiedText string
	platform.SetClipboardTextHandler(func(text string) error {
		copiedText = text
		return nil
	})
	defer platform.SetClipboardTextHandler(nil)

	s := NewAppStateWithPath(dir)
	s.WaitAsync()
	s.SetSort(fsops.SortName, true)
	s.WaitAsync()
	if err := s.OpenEntry(s.ActivePane().Visible[0]); err != nil {
		t.Fatalf("OpenEntry failed: %v", err)
	}
	s.WaitAsync()

	// 1. 启动 OCR：立即进入抽屉加载态
	s.StartImageViewerOCR()
	if !s.ImageViewer.OCROpen || !s.ImageViewer.OCRLoading {
		t.Fatalf("expected OCR drawer loading, open=%v loading=%v", s.ImageViewer.OCROpen, s.ImageViewer.OCRLoading)
	}
	s.WaitAllAsync()
	if s.ImageViewer.OCRLoading || s.ImageViewer.OCRText != "hello OCR\n第二行" {
		t.Fatalf("unexpected OCR result: loading=%v text=%q err=%q", s.ImageViewer.OCRLoading, s.ImageViewer.OCRText, s.ImageViewer.OCRErrMsg)
	}

	// 2. 复制 OCR 文本
	s.CopyImageViewerOCRText()
	if copiedText != "hello OCR\n第二行" {
		t.Fatalf("copied OCR text = %q", copiedText)
	}

	// 3. 切换图片后 OCR 抽屉自动关闭并清空，需重新点击
	s.ImageViewerNext()
	s.WaitAsync()
	if s.ImageViewer.OCROpen || s.ImageViewer.OCRText != "" || s.ImageViewer.OCRLoading || s.ImageViewer.OCRErrMsg != "" {
		t.Fatalf("expected OCR state cleared after image switch: %+v", s.ImageViewer)
	}

	// 4. 再次识别后关闭查看器，任务取消且状态清空
	s.StartImageViewerOCR()
	if !s.ImageViewer.OCRLoading {
		t.Fatal("expected OCR loading before closing viewer")
	}
	s.CloseImageViewer()
	s.WaitAllAsync()
	if s.ImageViewer.Open || s.ImageViewer.OCROpen || s.ImageViewer.OCRLoading || s.ImageViewer.OCRText != "" {
		t.Fatalf("expected viewer and OCR state fully cleared, %+v", s.ImageViewer)
	}
}

// TestImageViewerOCRCancelOnClose 验证识别尚未完成时关闭查看器会取消后台任务并丢弃结果。
func TestImageViewerOCRCancelOnClose(t *testing.T) {
	dir := t.TempDir()
	writeSolidPNG(t, filepath.Join(dir, "01_red.png"), 40, 30, color.NRGBA{R: 220, G: 40, B: 40, A: 255})

	platform.SetTextRecognitionHandler(func(ctx context.Context, path string) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	})
	defer platform.SetTextRecognitionHandler(nil)

	s := NewAppStateWithPath(dir)
	s.WaitAsync()
	if err := s.OpenEntry(s.ActivePane().Visible[0]); err != nil {
		t.Fatalf("OpenEntry failed: %v", err)
	}
	s.WaitAsync()

	s.StartImageViewerOCR()
	s.CloseImageViewer()
	s.WaitAllAsync()

	if s.ImageViewer.Open || s.ImageViewer.OCROpen || s.ImageViewer.OCRText != "" || s.ImageViewer.OCRLoading {
		t.Fatalf("expected canceled OCR dropped, %+v", s.ImageViewer)
	}
}
