package core

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"zfm/internal/fsops"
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
