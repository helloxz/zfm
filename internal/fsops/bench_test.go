package fsops

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"testing"
)

func makeSyntheticEntries(n int) []Entry {
	out := make([]Entry, n)
	for i := range n {
		isDir := i%10 == 0
		name := fmt.Sprintf("file_%05d.go", i)
		kind := KindCode
		size := int64((i + 1) * 512)
		sizeText := FormatSize(size)
		if isDir {
			name = fmt.Sprintf("folder_%05d", i)
			kind = KindFolder
			size = 0
			sizeText = "--"
		}
		out[i] = Entry{
			Name:        name,
			NameLower:   name,
			Path:        "/bench/" + name,
			Ext:         "go",
			Kind:        kind,
			Size:        size,
			ModTime:     int64(1700000000 + i),
			SizeText:    sizeText,
			ModTimeText: "2026-12-06 20:00",
			IsDir:       isDir,
		}
	}
	return out
}

// BenchmarkFilterAndSort10k 验证万级条目下复用切片缓冲区的过滤与排序耗时及分配表现。
func BenchmarkFilterAndSort10k(b *testing.B) {
	all := makeSyntheticEntries(10000)
	var reusable []Entry
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		reusable, _ = FilterAndSortInto(reusable, all, false, "file_005", SortName, true, false)
	}
	if len(reusable) == 0 {
		b.Fatal("expected matches")
	}
}

// BenchmarkScaleDownAreaYCbCr12MPToThumb 基准测试 4000×3000 手机照片降采样至 176px 缩略图的性能。
func BenchmarkScaleDownAreaYCbCr12MPToThumb(b *testing.B) {
	src := image.NewYCbCr(image.Rect(0, 0, 4000, 3000), image.YCbCrSubsampleRatio420)
	for i := range src.Y {
		src.Y[i] = uint8(i)
	}
	for i := range src.Cb {
		src.Cb[i] = 128
		src.Cr[i] = 128
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = ScaleDownArea(src, 176)
	}
}

// BenchmarkReadJPEGExifNoExif 基准测试普通无 EXIF JPEG 的流式头部扫描开销。
func BenchmarkReadJPEGExifNoExif(b *testing.B) {
	img := image.NewYCbCr(image.Rect(0, 0, 1200, 900), image.YCbCrSubsampleRatio420)
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, img, &jpeg.Options{Quality: 85}); err != nil {
		b.Fatal(err)
	}
	data := raw.Bytes()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = ReadJPEGExifOrientation(bytes.NewReader(data))
	}
}

// BenchmarkFormatSize 基准测试大目录扫描热路径中的文件大小格式化开销。
func BenchmarkFormatSize(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		_ = FormatSize(int64(i)*1024 + 512)
	}
}
