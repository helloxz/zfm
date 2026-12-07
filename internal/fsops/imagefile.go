package fsops

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/riff"
	"golang.org/x/image/vp8"
	"golang.org/x/image/webp"
)

const (
	// MaxPreviewImageBytes 限制内置图片查看器与缩略图可解码的单文件体积硬上限（15 MiB）。
	MaxPreviewImageBytes int64 = 15 << 20
	// MaxPreviewImageDimension 与 MaxPreviewImagePixels 共同拦截超高分辨率像素内存炸弹。
	MaxPreviewImageDimension       = 6000
	MaxPreviewImagePixels    int64 = 25_000_000
	// MaxViewerRenderSide 限制主图解码后上传至 GPU 纹理的最大边长（2560 px），避免渲染与显存爆炸。
	MaxViewerRenderSide = 2560
)

var (
	// ErrImageUnsupported 表示当前文件格式不在内置图片查看器安全白名单内。
	ErrImageUnsupported = errors.New("unsupported built-in image format")
	// ErrImageTooLarge 表示图片文件体积超过 15 MiB 预览上限。
	ErrImageTooLarge = errors.New("image exceeds 15 MB preview limit")
	// ErrImageTooManyPixels 表示图片像素尺寸超过内置预览上限。
	ErrImageTooManyPixels = errors.New("image pixel dimensions exceed preview limit")
)

// SupportsBuiltInImageExt 判断扩展名是否属于纯 Go 原生安全支持的高频光栅图片格式白名单。
// heic / avif / tiff / raw / psd / svg 等特殊或重型格式不内置解码，交由外部应用处理。
func SupportsBuiltInImageExt(ext string) bool {
	switch strings.ToLower(strings.TrimPrefix(ext, ".")) {
	case "jpg", "jpeg", "png", "webp", "gif", "bmp":
		return true
	default:
		return false
	}
}

// CanPreviewImageEntry 判断目录条目是否应由内置图片查看器打开。
func CanPreviewImageEntry(e Entry) bool {
	return !e.IsDir && e.Kind == KindImage && SupportsBuiltInImageExt(e.Ext)
}

// ImageExif 保存从 JPEG APP1 / PNG eXIf 提取的轻量标准 EXIF 元数据。
// 仅保留最常用拍摄字段，不引入第三方重型 EXIF/XMP 解析库。
type ImageExif struct {
	Make             string
	Model            string
	LensModel        string
	DateTimeOriginal string
	ExposureTime     string
	FNumber          string
	ISO              string
	FocalLength      string
	Software         string
	Orientation      int // 1..8，0 表示未记录
	GPSCoords        string
}

// HasDetails 返回是否包含除默认正向 Orientation 之外的可展示 EXIF 信息。
func (e ImageExif) HasDetails() bool {
	return e.Make != "" ||
		e.Model != "" ||
		e.LensModel != "" ||
		e.DateTimeOriginal != "" ||
		e.ExposureTime != "" ||
		e.FNumber != "" ||
		e.ISO != "" ||
		e.FocalLength != "" ||
		e.Software != "" ||
		e.GPSCoords != "" ||
		(e.Orientation > 1 && e.Orientation <= 8)
}

// ImageMeta 保存预格式化后的只读图片元数据，供 UI 渲染帧直接展示（零帧格式化分配）。
type ImageMeta struct {
	Path            string
	Name            string
	FileSize        int64
	FileSizeText    string
	ModTimeText     string
	Format          string
	MIMEType        string
	Width           int
	Height          int
	RenderedWidth   int
	RenderedHeight  int
	ShortDimsText   string // 精简宽高文案，如 "1376 × 768"
	DimensionsText  string
	AspectRatioText string
	ColorModel      string
	Exif            ImageExif
}

// ImageFileData 封装后台解码完成的主图像素快照（已降采样 <= 2560px 且完成 EXIF 方向校正）与元数据。
type ImageFileData struct {
	Image *image.NRGBA
	Meta  ImageMeta
}

// LoadPreviewImage 在后台安全读取图片元数据并按限流守卫解码主图：
// 1. 先读取文件信息、MIME 嗅探、DecodeConfig 头部与轻量 EXIF（零整图像素内存分配）；
// 2. 即便触发 >15MB 或高像素拦截，仍返回已填充的 Meta 与对应哨兵错误，供界面展示详细提示与 Info 面板；
// 3. 通过校验后解码原图，立即降采样至 <= MaxViewerRenderSide（2560px）并应用 EXIF 方向校正。
func LoadPreviewImage(ctx context.Context, path string) (*ImageFileData, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	meta := ImageMeta{
		Path: path,
		Name: filepath.Base(path),
	}
	if !SupportsBuiltInImageExt(ext) {
		return &ImageFileData{Meta: meta}, ErrImageUnsupported
	}

	f, err := os.Open(path)
	if err != nil {
		return &ImageFileData{Meta: meta}, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return &ImageFileData{Meta: meta}, err
	}
	if info.IsDir() {
		return &ImageFileData{Meta: meta}, ErrImageUnsupported
	}
	meta.FileSize = info.Size()
	meta.FileSizeText = FormatSize(info.Size())
	meta.ModTimeText = info.ModTime().Format("2006-01-02 15:04")

	// 读取前 512 字节探测真实 MIME 类型（不盲信文件扩展名）
	var sniff [512]byte
	n, _ := io.ReadFull(f, sniff[:])
	if n > 0 {
		meta.MIMEType = http.DetectContentType(sniff[:n])
	}

	// 仅解码文件头获取原始分辨率、格式与色彩模型（零像素内存分配，使用小缓冲减少头解析 syscall）
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return &ImageFileData{Meta: meta}, err
	}
	cfg, format, cfgErr := image.DecodeConfig(bufio.NewReaderSize(f, 4096))
	if cfgErr == nil {
		meta.Format = displayImageFormat(format)
		meta.ColorModel = describeColorModel(cfg.ColorModel)
		if meta.MIMEType == "" || meta.MIMEType == "application/octet-stream" {
			meta.MIMEType = mimeForFormat(format)
		}
		meta.Width = cfg.Width
		meta.Height = cfg.Height
	}

	// 轻量提取 EXIF（JPEG APP1 / PNG eXIf），用于方向校正与 Info 面板展示
	exifFormat := format
	if exifFormat == "" {
		exifFormat = ext
	}
	meta.Exif = ReadImageExif(f, exifFormat)

	// 若 EXIF Orientation 表示 90°/270° 旋转，则将展示的原始分辨率宽高同步对调
	if meta.Exif.Orientation >= 5 && meta.Exif.Orientation <= 8 && meta.Width > 0 && meta.Height > 0 {
		meta.Width, meta.Height = meta.Height, meta.Width
	}
	if meta.Width > 0 && meta.Height > 0 {
		meta.ShortDimsText = fmt.Sprintf("%d × %d", meta.Width, meta.Height)
		meta.DimensionsText = formatDimensions(meta.Width, meta.Height)
		meta.AspectRatioText = formatAspectRatio(meta.Width, meta.Height)
	}

	// 守卫 1：单文件体积硬上限（15 MiB）
	if info.Size() > MaxPreviewImageBytes {
		return &ImageFileData{Meta: meta}, ErrImageTooLarge
	}

	if cfgErr != nil {
		return &ImageFileData{Meta: meta}, cfgErr
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return &ImageFileData{Meta: meta}, ErrImageUnsupported
	}

	// 守卫 2：高像素内存炸弹拦截（单边 > 6000px 或总像素 > 2500 万）
	if cfg.Width > MaxPreviewImageDimension ||
		cfg.Height > MaxPreviewImageDimension ||
		int64(cfg.Width)*int64(cfg.Height) > MaxPreviewImagePixels {
		return &ImageFileData{Meta: meta}, ErrImageTooManyPixels
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return &ImageFileData{Meta: meta}, err
	}
	src, err := DecodeImage(f, format)
	if err != nil {
		return &ImageFileData{Meta: meta}, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// 立即按 2560px 最大边降采样（小图快速转换不放大），随后断开原图引用加速 GC
	scaled := ScaleDownArea(src, MaxViewerRenderSide)
	src = nil

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if orient := meta.Exif.Orientation; orient > 1 && orient <= 8 {
		scaled = ApplyOrientation(scaled, orient)
	}
	b := scaled.Bounds()
	meta.RenderedWidth = b.Dx()
	meta.RenderedHeight = b.Dy()

	return &ImageFileData{
		Image: scaled,
		Meta:  meta,
	}, nil
}

// ScaleDownArea 使用区域平均（Box/Area Averaging）将原图等比缩小至最大边不超过 maxSide。
// 当原图尺寸本就不超过 maxSide 时直接快速转换为 *image.NRGBA，避免无谓的缩放计算与模糊。
func ScaleDownArea(src image.Image, maxSide int) *image.NRGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return image.NewNRGBA(image.Rect(0, 0, 1, 1))
	}

	if maxSide <= 0 || (sw <= maxSide && sh <= maxSide) {
		return toNRGBA(src, b, sw, sh)
	}

	var dw, dh int
	if sw >= sh {
		dw = maxSide
		dh = max(sh*maxSide/sw, 1)
	} else {
		dh = maxSide
		dw = max(sw*maxSide/sh, 1)
	}

	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	switch img := src.(type) {
	case *image.YCbCr:
		scaleAreaYCbCr(dst, img, b, sw, sh, dw, dh)
	case *image.NRGBA:
		scaleAreaNRGBA(dst, img, b, sw, sh, dw, dh)
	case *image.RGBA:
		scaleAreaRGBA(dst, img, b, sw, sh, dw, dh)
	default:
		scaleAreaGeneric(dst, src, b, sw, sh, dw, dh)
	}
	return dst
}

// toNRGBA 将不超过目标边长的原图快速转为紧凑 (0,0)-(sw,sh) 的 *image.NRGBA。
func toNRGBA(src image.Image, b image.Rectangle, sw, sh int) *image.NRGBA {
	if img, ok := src.(*image.NRGBA); ok && b.Min.X == 0 && b.Min.Y == 0 && img.Stride == sw*4 {
		return img
	}
	dst := image.NewNRGBA(image.Rect(0, 0, sw, sh))
	switch img := src.(type) {
	case *image.YCbCr:
		if sxShift, syShift, ok := ycbcrSubsampleShifts(img.SubsampleRatio); ok &&
			b.Min.X >= 0 && b.Min.Y >= 0 && img.Rect.Min.X >= 0 && img.Rect.Min.Y >= 0 {
			minCX := img.Rect.Min.X >> sxShift
			minCY := img.Rect.Min.Y >> syShift
			for y := range sh {
				sy := b.Min.Y + y
				yRow := (sy - img.Rect.Min.Y) * img.YStride
				cRow := ((sy >> syShift) - minCY) * img.CStride
				dRow := y * dst.Stride
				for x := range sw {
					sx := b.Min.X + x
					yi := yRow + (sx - img.Rect.Min.X)
					ci := cRow + ((sx >> sxShift) - minCX)
					r, g, bl := color.YCbCrToRGB(img.Y[yi], img.Cb[ci], img.Cr[ci])
					off := dRow + x*4
					dst.Pix[off] = r
					dst.Pix[off+1] = g
					dst.Pix[off+2] = bl
					dst.Pix[off+3] = 255
				}
			}
		} else {
			for y := range sh {
				sy := b.Min.Y + y
				dRow := y * dst.Stride
				for x := range sw {
					sx := b.Min.X + x
					yi := img.YOffset(sx, sy)
					ci := img.COffset(sx, sy)
					r, g, bl := color.YCbCrToRGB(img.Y[yi], img.Cb[ci], img.Cr[ci])
					off := dRow + x*4
					dst.Pix[off] = r
					dst.Pix[off+1] = g
					dst.Pix[off+2] = bl
					dst.Pix[off+3] = 255
				}
			}
		}
	case *image.NRGBA:
		for y := range sh {
			sOff := (y+b.Min.Y-img.Rect.Min.Y)*img.Stride + (b.Min.X-img.Rect.Min.X)*4
			dOff := y * dst.Stride
			copy(dst.Pix[dOff:dOff+sw*4], img.Pix[sOff:sOff+sw*4])
		}
	case *image.RGBA:
		for y := range sh {
			sRow := (y + b.Min.Y - img.Rect.Min.Y) * img.Stride
			dRow := y * dst.Stride
			for x := range sw {
				sOff := sRow + (x+b.Min.X-img.Rect.Min.X)*4
				dOff := dRow + x*4
				a := img.Pix[sOff+3]
				switch a {
				case 0:
					// 全透明保持 0
				case 255:
					dst.Pix[dOff] = img.Pix[sOff]
					dst.Pix[dOff+1] = img.Pix[sOff+1]
					dst.Pix[dOff+2] = img.Pix[sOff+2]
					dst.Pix[dOff+3] = 255
				default:
					a32 := uint32(a)
					dst.Pix[dOff] = uint8(min(uint32(img.Pix[sOff])*255/a32, 255))
					dst.Pix[dOff+1] = uint8(min(uint32(img.Pix[sOff+1])*255/a32, 255))
					dst.Pix[dOff+2] = uint8(min(uint32(img.Pix[sOff+2])*255/a32, 255))
					dst.Pix[dOff+3] = a
				}
			}
		}
	default:
		for y := range sh {
			sy := b.Min.Y + y
			dRow := y * dst.Stride
			for x := range sw {
				r, g, bl, a := src.At(b.Min.X+x, sy).RGBA()
				dOff := dRow + x*4
				if a == 0 {
					continue
				}
				if a == 0xffff {
					dst.Pix[dOff] = uint8(r >> 8)
					dst.Pix[dOff+1] = uint8(g >> 8)
					dst.Pix[dOff+2] = uint8(bl >> 8)
					dst.Pix[dOff+3] = 255
				} else {
					dst.Pix[dOff] = uint8(min((r*255)/a, 255))
					dst.Pix[dOff+1] = uint8(min((g*255)/a, 255))
					dst.Pix[dOff+2] = uint8(min((bl*255)/a, 255))
					dst.Pix[dOff+3] = uint8(a >> 8)
				}
			}
		}
	}
	return dst
}

// ycbcrSubsampleShifts 返回常见 YCbCr 子采样格式的色度右移位数，便于热循环消除 COffset 分支。
func ycbcrSubsampleShifts(ratio image.YCbCrSubsampleRatio) (sxShift, syShift uint, ok bool) {
	switch ratio {
	case image.YCbCrSubsampleRatio444:
		return 0, 0, true
	case image.YCbCrSubsampleRatio422:
		return 1, 0, true
	case image.YCbCrSubsampleRatio420:
		return 1, 1, true
	case image.YCbCrSubsampleRatio440:
		return 0, 1, true
	case image.YCbCrSubsampleRatio411:
		return 2, 0, true
	case image.YCbCrSubsampleRatio410:
		return 2, 1, true
	default:
		return 0, 0, false
	}
}

// scaleAreaYCbCr 在 YCbCr 空间先求区域均值，再对每个目标像素执行一次 YCbCrToRGB：
// 相比逐源像素转换（1200 万像素缩略图需转换 1200 万次），将色彩转换次数降至仅目标像素数级别，显著加速相册缩略图与大图预览。
func scaleAreaYCbCr(dst *image.NRGBA, src *image.YCbCr, b image.Rectangle, sw, sh, dw, dh int) {
	sxShift, syShift, fast := ycbcrSubsampleShifts(src.SubsampleRatio)
	fast = fast && b.Min.X >= 0 && b.Min.Y >= 0 && src.Rect.Min.X >= 0 && src.Rect.Min.Y >= 0
	minX, minY := src.Rect.Min.X, src.Rect.Min.Y
	minCX, minCY := minX>>sxShift, minY>>syShift
	yStride, cStride := src.YStride, src.CStride
	srcY, srcCb, srcCr := src.Y, src.Cb, src.Cr

	for dy := range dh {
		y0 := b.Min.Y + dy*sh/dh
		y1 := b.Min.Y + (dy+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		dRow := dy * dst.Stride
		for dx := range dw {
			x0 := b.Min.X + dx*sw/dw
			x1 := b.Min.X + (dx+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sumY, sumCb, sumCr, count uint64
			if fast {
				for sy := y0; sy < y1; sy++ {
					yRow := (sy - minY) * yStride
					cRow := ((sy >> syShift) - minCY) * cStride
					for sx := x0; sx < x1; sx++ {
						yi := yRow + (sx - minX)
						ci := cRow + ((sx >> sxShift) - minCX)
						sumY += uint64(srcY[yi])
						sumCb += uint64(srcCb[ci])
						sumCr += uint64(srcCr[ci])
					}
					count += uint64(x1 - x0)
				}
			} else {
				for sy := y0; sy < y1; sy++ {
					for sx := x0; sx < x1; sx++ {
						yi := src.YOffset(sx, sy)
						ci := src.COffset(sx, sy)
						sumY += uint64(srcY[yi])
						sumCb += uint64(srcCb[ci])
						sumCr += uint64(srcCr[ci])
						count++
					}
				}
			}
			r, g, bl := color.YCbCrToRGB(uint8(sumY/count), uint8(sumCb/count), uint8(sumCr/count))
			off := dRow + dx*4
			dst.Pix[off] = r
			dst.Pix[off+1] = g
			dst.Pix[off+2] = bl
			dst.Pix[off+3] = 255
		}
	}
}

func scaleAreaNRGBA(dst *image.NRGBA, src *image.NRGBA, b image.Rectangle, sw, sh, dw, dh int) {
	for dy := range dh {
		y0 := b.Min.Y + dy*sh/dh
		y1 := b.Min.Y + (dy+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for dx := range dw {
			x0 := b.Min.X + dx*sw/dw
			x1 := b.Min.X + (dx+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sr, sg, sb, sa, count uint32
			for sy := y0; sy < y1; sy++ {
				rowOff := (sy - src.Rect.Min.Y) * src.Stride
				for sx := x0; sx < x1; sx++ {
					off := rowOff + (sx-src.Rect.Min.X)*4
					a := uint32(src.Pix[off+3])
					sr += uint32(src.Pix[off]) * a
					sg += uint32(src.Pix[off+1]) * a
					sb += uint32(src.Pix[off+2]) * a
					sa += a
					count++
				}
			}
			off := dst.PixOffset(dx, dy)
			avgA := sa / count
			if sa > 0 {
				dst.Pix[off] = uint8(sr / sa)
				dst.Pix[off+1] = uint8(sg / sa)
				dst.Pix[off+2] = uint8(sb / sa)
			}
			dst.Pix[off+3] = uint8(avgA)
		}
	}
}

func scaleAreaRGBA(dst *image.NRGBA, src *image.RGBA, b image.Rectangle, sw, sh, dw, dh int) {
	for dy := range dh {
		y0 := b.Min.Y + dy*sh/dh
		y1 := b.Min.Y + (dy+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for dx := range dw {
			x0 := b.Min.X + dx*sw/dw
			x1 := b.Min.X + (dx+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sr, sg, sb, sa, count uint32
			for sy := y0; sy < y1; sy++ {
				rowOff := (sy - src.Rect.Min.Y) * src.Stride
				for sx := x0; sx < x1; sx++ {
					off := rowOff + (sx-src.Rect.Min.X)*4
					sr += uint32(src.Pix[off])
					sg += uint32(src.Pix[off+1])
					sb += uint32(src.Pix[off+2])
					sa += uint32(src.Pix[off+3])
					count++
				}
			}
			off := dst.PixOffset(dx, dy)
			avgA := sa / count
			if sa > 0 {
				dst.Pix[off] = uint8(min(sr*255/sa, 255))
				dst.Pix[off+1] = uint8(min(sg*255/sa, 255))
				dst.Pix[off+2] = uint8(min(sb*255/sa, 255))
			}
			dst.Pix[off+3] = uint8(avgA)
		}
	}
}

func scaleAreaGeneric(dst *image.NRGBA, src image.Image, b image.Rectangle, sw, sh, dw, dh int) {
	for dy := range dh {
		y0 := b.Min.Y + dy*sh/dh
		y1 := b.Min.Y + (dy+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for dx := range dw {
			x0 := b.Min.X + dx*sw/dw
			x1 := b.Min.X + (dx+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sr, sg, sb, sa, count uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					r, g, bl, a := src.At(sx, sy).RGBA()
					sr += uint64(r)
					sg += uint64(g)
					sb += uint64(bl)
					sa += uint64(a)
					count++
				}
			}
			off := dst.PixOffset(dx, dy)
			avgA := sa / count
			if sa > 0 {
				dst.Pix[off] = uint8(min((sr*255)/sa, 255))
				dst.Pix[off+1] = uint8(min((sg*255)/sa, 255))
				dst.Pix[off+2] = uint8(min((sb*255)/sa, 255))
			}
			dst.Pix[off+3] = uint8(avgA >> 8)
		}
	}
}

// ApplyOrientation 根据 EXIF Orientation (2..8) 对像素图执行旋转或翻转校正。
func ApplyOrientation(src *image.NRGBA, orient int) *image.NRGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w <= 0 || h <= 0 || orient <= 1 || orient > 8 {
		return src
	}

	dw, dh := w, h
	if orient >= 5 {
		dw, dh = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))

	for y := range h {
		for x := range w {
			var nx, ny int
			switch orient {
			case 2: // 水平翻转
				nx, ny = w-1-x, y
			case 3: // 旋转 180°
				nx, ny = w-1-x, h-1-y
			case 4: // 垂直翻转
				nx, ny = x, h-1-y
			case 5: // 主对角线转置
				nx, ny = y, x
			case 6: // 顺时针旋转 90°
				nx, ny = h-1-y, x
			case 7: // 副对角线转置
				nx, ny = h-1-y, w-1-x
			case 8: // 逆时针旋转 90°
				nx, ny = y, w-1-x
			}
			sOff := src.PixOffset(x, y)
			dOff := dst.PixOffset(nx, ny)
			copy(dst.Pix[dOff:dOff+4], src.Pix[sOff:sOff+4])
		}
	}
	return dst
}

// ReadJPEGExifOrientation 轻量扫描 JPEG 头部 APP1 EXIF，仅返回 Orientation（1..8），异常返回 1。
func ReadJPEGExifOrientation(r io.Reader) int {
	exif := readJPEGExifFromReader(r)
	if exif.Orientation >= 1 && exif.Orientation <= 8 {
		return exif.Orientation
	}
	return 1
}

// ReadImageExif 轻量提取 JPEG APP1、PNG eXIf 或 WebP EXIF 中的标准 EXIF 信息（仅读取有限头部字节，任何异常安全返回零值）。
func ReadImageExif(r io.ReadSeeker, format string) ImageExif {
	if r == nil {
		return ImageExif{}
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return ImageExif{}
	}
	switch strings.ToLower(format) {
	case "jpeg", "jpg":
		return readJPEGExifFromReader(r)
	case "png":
		return readPNGExifFromReader(r)
	case "webp":
		return readWebPExifFromReader(r)
	default:
		return ImageExif{}
	}
}

// DecodeImage 解码已通过体积与像素上限守卫的图片流。
// 优先走标准库 image.Decode（外包 32KB 缓冲减少 PNG/BMP/WebP 头块与小读取 syscall）；
// 若为 WebP 且标准解码失败（如含 ANMF 帧的动态 WebP 或非严格 VP8X 头），
// 自动抽取首帧有效载荷重新封装后解码，确保主图与缩略图均能稳定预览各类常见 WebP。
func DecodeImage(r io.ReadSeeker, format string) (image.Image, error) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	var decReader io.Reader = r
	if _, isBytes := r.(*bytes.Reader); !isBytes {
		decReader = bufio.NewReaderSize(r, 32*1024)
	}
	src, _, err := image.Decode(decReader)
	if err == nil {
		return src, nil
	}
	if strings.EqualFold(format, "webp") {
		if fb, fbErr := decodeWebPFallback(r); fbErr == nil && fb != nil {
			return fb, nil
		}
	}
	return nil, err
}

var (
	fccWEBP = riff.FourCC{'W', 'E', 'B', 'P'}
	fccVP8X = riff.FourCC{'V', 'P', '8', 'X'}
	fccANMF = riff.FourCC{'A', 'N', 'M', 'F'}
	fccALPH = riff.FourCC{'A', 'L', 'P', 'H'}
	fccVP8  = riff.FourCC{'V', 'P', '8', ' '}
	fccVP8L = riff.FourCC{'V', 'P', '8', 'L'}
	fccEXIF = riff.FourCC{'E', 'X', 'I', 'F'}
)

// decodeWebPFallback 兼容 golang.org/x/image/webp 暂未支持的动态 WebP（VP8X+ANIM+ANMF）
// 及带冗余 alphaBit 标记的非严格静态 WebP，提取首帧子块重组为标准静态 WebP 交由 webp.Decode 解码。
func decodeWebPFallback(r io.ReadSeeker) (image.Image, error) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	formType, rr, err := riff.NewReader(bufio.NewReaderSize(io.LimitReader(r, MaxPreviewImageBytes), 32*1024))
	if err != nil || formType != fccWEBP {
		return nil, errors.New("not a valid webp riff container")
	}

	var (
		canvasW, canvasH int
		topAlpha         []byte
		topPayloadID     riff.FourCC
		topPayload       []byte
	)

	for {
		chunkID, chunkLen, chunkData, err := rr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}

		switch chunkID {
		case fccVP8X:
			if chunkLen == 10 {
				var hdr [10]byte
				if _, err := io.ReadFull(chunkData, hdr[:]); err == nil {
					canvasW = int(uint32(hdr[4])|uint32(hdr[5])<<8|uint32(hdr[6])<<16) + 1
					canvasH = int(uint32(hdr[7])|uint32(hdr[8])<<8|uint32(hdr[9])<<16) + 1
				}
			}

		case fccANMF:
			// 首帧 ANMF：前 16 字节为帧坐标/尺寸/时长/标志，后续为标准 ALPH + VP8/VP8L 子块
			if chunkLen < 24 || int64(chunkLen) > MaxPreviewImageBytes {
				continue
			}
			var fhdr [16]byte
			if _, err := io.ReadFull(chunkData, fhdr[:]); err != nil {
				return nil, err
			}
			frameX := int(uint32(fhdr[0])|uint32(fhdr[1])<<8|uint32(fhdr[2])<<16) * 2
			frameY := int(uint32(fhdr[3])|uint32(fhdr[4])<<8|uint32(fhdr[5])<<16) * 2
			frameW := int(uint32(fhdr[6])|uint32(fhdr[7])<<8|uint32(fhdr[8])<<16) + 1
			frameH := int(uint32(fhdr[9])|uint32(fhdr[10])<<8|uint32(fhdr[11])<<16) + 1
			if frameW <= 0 || frameH <= 0 ||
				frameW > MaxPreviewImageDimension || frameH > MaxPreviewImageDimension ||
				int64(frameW)*int64(frameH) > MaxPreviewImagePixels {
				return nil, ErrImageTooManyPixels
			}

			subData, err := io.ReadAll(io.LimitReader(chunkData, int64(chunkLen-16)))
			if err != nil {
				return nil, err
			}
			alpha, bid, payload := extractWebPFrameSubchunks(subData)
			if payload == nil {
				continue
			}
			frameImg, err := decodeWrappedWebPFrame(frameW, frameH, alpha, bid, payload)
			if err != nil {
				return nil, err
			}
			return placeFrameOnCanvas(frameImg, canvasW, canvasH, frameX, frameY), nil

		case fccALPH:
			if int64(chunkLen) <= MaxPreviewImageBytes {
				if data, err := io.ReadAll(chunkData); err == nil {
					topAlpha = data
				}
			}

		case fccVP8, fccVP8L:
			if int64(chunkLen) <= MaxPreviewImageBytes {
				if data, err := io.ReadAll(chunkData); err == nil {
					topPayloadID = chunkID
					topPayload = data
				}
			}
		}
	}

	if topPayload != nil {
		fw, fh := canvasW, canvasH
		if topPayloadID == fccVP8 {
			d := vp8.NewDecoder()
			d.Init(bytes.NewReader(topPayload), len(topPayload))
			if fhInfo, err := d.DecodeFrameHeader(); err == nil && fhInfo.Width > 0 && fhInfo.Height > 0 {
				fw, fh = fhInfo.Width, fhInfo.Height
			}
		}
		return decodeWrappedWebPFrame(fw, fh, topAlpha, topPayloadID, topPayload)
	}
	return nil, errors.New("webp: no decodable frame found")
}

// extractWebPFrameSubchunks 解析 ANMF 内部串联的 RIFF 子块，提取可选 ALPH 与 VP8/VP8L 负载。
func extractWebPFrameSubchunks(data []byte) (alpha []byte, payloadID riff.FourCC, payload []byte) {
	pos := 0
	for pos+8 <= len(data) {
		id := riff.FourCC{data[pos], data[pos+1], data[pos+2], data[pos+3]}
		n := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		pos += 8
		if n < 0 || pos+n > len(data) {
			break
		}
		body := data[pos : pos+n]
		pos += n
		if n&1 == 1 && pos < len(data) {
			pos++
		}
		switch id {
		case fccALPH:
			alpha = body
		case fccVP8, fccVP8L:
			payloadID = id
			payload = body
			return alpha, payloadID, payload
		}
	}
	return alpha, payloadID, payload
}

// decodeWrappedWebPFrame 将提取出的 ALPH + VP8/VP8L 负载拼装为最小合规静态 WebP 交由 webp.Decode 解码。
func decodeWrappedWebPFrame(w, h int, alpha []byte, payloadID riff.FourCC, payload []byte) (image.Image, error) {
	var body bytes.Buffer
	writeChunk := func(id riff.FourCC, data []byte) {
		body.Write(id[:])
		_ = binary.Write(&body, binary.LittleEndian, uint32(len(data)))
		body.Write(data)
		if len(data)&1 == 1 {
			body.WriteByte(0)
		}
	}

	if len(alpha) > 0 && payloadID == fccVP8 && w > 0 && h > 0 {
		var vp8x [10]byte
		vp8x[0] = 1 << 4 // alphaBit
		wm1 := uint32(w - 1)
		hm1 := uint32(h - 1)
		vp8x[4], vp8x[5], vp8x[6] = byte(wm1), byte(wm1>>8), byte(wm1>>16)
		vp8x[7], vp8x[8], vp8x[9] = byte(hm1), byte(hm1>>8), byte(hm1>>16)
		writeChunk(fccVP8X, vp8x[:])
		writeChunk(fccALPH, alpha)
	}
	writeChunk(payloadID, payload)

	var riffBuf bytes.Buffer
	riffBuf.Grow(12 + body.Len())
	riffBuf.WriteString("RIFF")
	_ = binary.Write(&riffBuf, binary.LittleEndian, uint32(4+body.Len()))
	riffBuf.WriteString("WEBP")
	riffBuf.Write(body.Bytes())

	return webp.Decode(bytes.NewReader(riffBuf.Bytes()))
}

// placeFrameOnCanvas 当 ANMF 首帧尺寸小于或偏移于 VP8X 画布时，将首帧合成到完整画布尺寸上。
func placeFrameOnCanvas(frame image.Image, canvasW, canvasH, offsetX, offsetY int) image.Image {
	fb := frame.Bounds()
	fw, fh := fb.Dx(), fb.Dy()
	if canvasW <= 0 || canvasH <= 0 || (offsetX == 0 && offsetY == 0 && fw == canvasW && fh == canvasH) {
		return frame
	}
	if canvasW > MaxPreviewImageDimension || canvasH > MaxPreviewImageDimension || int64(canvasW)*int64(canvasH) > MaxPreviewImagePixels {
		return frame
	}
	src := toNRGBA(frame, fb, fw, fh)
	dst := image.NewNRGBA(image.Rect(0, 0, canvasW, canvasH))
	for y := range fh {
		dy := offsetY + y
		if dy < 0 || dy >= canvasH {
			continue
		}
		for x := range fw {
			dx := offsetX + x
			if dx < 0 || dx >= canvasW {
				continue
			}
			sOff := src.PixOffset(x, y)
			dOff := dst.PixOffset(dx, dy)
			copy(dst.Pix[dOff:dOff+4], src.Pix[sOff:sOff+4])
		}
	}
	return dst
}

func readWebPExifFromReader(r io.Reader) ImageExif {
	const maxScanBytes = 256 << 10
	formType, rr, err := riff.NewReader(io.LimitReader(r, maxScanBytes))
	if err != nil || formType != fccWEBP {
		return ImageExif{}
	}
	for {
		chunkID, chunkLen, chunkData, err := rr.Next()
		if err != nil {
			return ImageExif{}
		}
		if chunkID == fccEXIF && chunkLen >= 8 && chunkLen <= maxScanBytes {
			raw, err := io.ReadAll(chunkData)
			if err != nil {
				return ImageExif{}
			}
			// 部分编码器会在 WebP EXIF 块头部附带 "Exif\x00\x00" 前缀
			if bytes.HasPrefix(raw, []byte("Exif\x00\x00")) {
				raw = raw[6:]
			}
			return parseTIFFExif(raw)
		}
	}
}

func readJPEGExifFromReader(r io.Reader) ImageExif {
	// 按 JPEG marker 段流式扫描，仅在命中 APP1 EXIF 时分配精确段大小，遇到 SOS/EOI 立即停止，
	// 避免无 EXIF 或 EXIF 靠前的缩略图任务每次预读并扩容 128 KB 临时缓冲。
	const maxHeaderBytes = 128 << 10
	br := bufio.NewReaderSize(io.LimitReader(r, maxHeaderBytes), 4096)

	var soi [2]byte
	if _, err := io.ReadFull(br, soi[:]); err != nil || soi[0] != 0xFF || soi[1] != 0xD8 {
		return ImageExif{}
	}

	var lenBuf [2]byte
	var exifHdr [6]byte
	for {
		b, err := br.ReadByte()
		if err != nil {
			return ImageExif{}
		}
		if b != 0xFF {
			// 非同步字节，继续向后寻找 marker 前导 0xFF
			continue
		}
		// 跳过连续的 0xFF 填充字节
		var marker byte
		for {
			marker, err = br.ReadByte()
			if err != nil {
				return ImageExif{}
			}
			if marker != 0xFF {
				break
			}
		}

		// SOS（0xDA）或 EOI（0xD9）之后为压缩图像数据，停止扫描
		if marker == 0xDA || marker == 0xD9 {
			return ImageExif{}
		}
		// RST0..RST7（0xD0..0xD7）与 TEM（0x01）无长度字段
		if (marker >= 0xD0 && marker <= 0xD7) || marker == 0x01 {
			continue
		}
		if _, err := io.ReadFull(br, lenBuf[:]); err != nil {
			return ImageExif{}
		}
		segLen := int(binary.BigEndian.Uint16(lenBuf[:]))
		if segLen < 2 {
			return ImageExif{}
		}
		payloadLen := segLen - 2

		if marker == 0xE1 && payloadLen >= 14 {
			if _, err := io.ReadFull(br, exifHdr[:]); err != nil {
				return ImageExif{}
			}
			remain := payloadLen - 6
			if bytes.Equal(exifHdr[:], []byte("Exif\x00\x00")) {
				tiff := make([]byte, remain)
				if _, err := io.ReadFull(br, tiff); err != nil {
					return ImageExif{}
				}
				return parseTIFFExif(tiff)
			}
			// 非 EXIF 的 APP1（如 XMP）直接跳过，避免分配大块切片
			if _, err := br.Discard(remain); err != nil {
				return ImageExif{}
			}
			continue
		}

		if payloadLen > 0 {
			if _, err := br.Discard(payloadLen); err != nil {
				return ImageExif{}
			}
		}
	}
}

func readPNGExifFromReader(r io.Reader) ImageExif {
	const maxHeaderBytes = 128 << 10
	buf, err := io.ReadAll(io.LimitReader(r, maxHeaderBytes))
	pngSig := []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}
	if err != nil || len(buf) < 16 || !bytes.HasPrefix(buf, pngSig) {
		return ImageExif{}
	}

	pos := 8
	for pos+12 <= len(buf) {
		chunkLen := int(binary.BigEndian.Uint32(buf[pos : pos+4]))
		chunkType := string(buf[pos+4 : pos+8])
		dataStart := pos + 8
		if chunkLen < 0 || dataStart+chunkLen+4 > len(buf) {
			return ImageExif{}
		}
		if chunkType == "eXIf" && chunkLen >= 8 {
			return parseTIFFExif(buf[dataStart : dataStart+chunkLen])
		}
		if chunkType == "IDAT" || chunkType == "IEND" {
			// 绝大多数 eXIf 位于 IDAT 之前；进入像素流后不再扫描大块数据
			break
		}
		pos = dataStart + chunkLen + 4
	}
	return ImageExif{}
}

func parseTIFFExif(tiff []byte) ImageExif {
	if len(tiff) < 8 {
		return ImageExif{}
	}
	var order binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I':
		order = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M':
		order = binary.BigEndian
	default:
		return ImageExif{}
	}
	if order.Uint16(tiff[2:4]) != 0x002A {
		return ImageExif{}
	}
	ifd0Off := int(order.Uint32(tiff[4:8]))
	if ifd0Off < 8 || ifd0Off+2 > len(tiff) {
		return ImageExif{}
	}

	var out ImageExif
	var exifSubOff int
	var gpsSubOff int
	var fallbackDate string

	forEachTIFFEntry(tiff, order, ifd0Off, func(tag, typ uint16, count uint32, valOff int) {
		switch tag {
		case 0x010F: // Make
			out.Make = cleanExifASCII(readTIFFASCII(tiff, typ, count, valOff))
		case 0x0110: // Model
			out.Model = cleanExifASCII(readTIFFASCII(tiff, typ, count, valOff))
		case 0x0112: // Orientation
			if v, ok := readTIFFUint(tiff, order, typ, count, valOff); ok && v >= 1 && v <= 8 {
				out.Orientation = int(v)
			}
		case 0x0131: // Software
			out.Software = cleanExifASCII(readTIFFASCII(tiff, typ, count, valOff))
		case 0x0132: // DateTime
			fallbackDate = formatExifDateTime(readTIFFASCII(tiff, typ, count, valOff))
		case 0x8769: // ExifIFDPointer
			if v, ok := readTIFFUint(tiff, order, typ, count, valOff); ok && int(v) >= 8 && int(v) < len(tiff) {
				exifSubOff = int(v)
			}
		case 0x8825: // GPSInfoIFDPointer
			if v, ok := readTIFFUint(tiff, order, typ, count, valOff); ok && int(v) >= 8 && int(v) < len(tiff) {
				gpsSubOff = int(v)
			}
		}
	})

	if exifSubOff > 0 {
		forEachTIFFEntry(tiff, order, exifSubOff, func(tag, typ uint16, count uint32, valOff int) {
			switch tag {
			case 0x829A: // ExposureTime
				if num, den, ok := readTIFFRational(tiff, order, typ, count, valOff, 0); ok && den > 0 && num > 0 {
					out.ExposureTime = formatExposureTime(num, den)
				}
			case 0x829D: // FNumber
				if num, den, ok := readTIFFRational(tiff, order, typ, count, valOff, 0); ok && den > 0 && num > 0 {
					out.FNumber = formatFNumber(float64(num) / float64(den))
				}
			case 0x8827: // ISOSpeedRatings
				if v, ok := readTIFFUint(tiff, order, typ, count, valOff); ok && v > 0 {
					out.ISO = strconv.FormatUint(uint64(v), 10)
				}
			case 0x9003: // DateTimeOriginal
				if dt := formatExifDateTime(readTIFFASCII(tiff, typ, count, valOff)); dt != "" {
					out.DateTimeOriginal = dt
				}
			case 0x920A: // FocalLength
				if num, den, ok := readTIFFRational(tiff, order, typ, count, valOff, 0); ok && den > 0 && num > 0 {
					out.FocalLength = formatFocalLength(float64(num) / float64(den))
				}
			case 0xA434: // LensModel
				out.LensModel = cleanExifASCII(readTIFFASCII(tiff, typ, count, valOff))
			}
		})
	}

	if out.DateTimeOriginal == "" && fallbackDate != "" {
		out.DateTimeOriginal = fallbackDate
	}

	if gpsSubOff > 0 {
		var latRef, lonRef string
		var latVal, lonVal float64
		var hasLat, hasLon bool

		forEachTIFFEntry(tiff, order, gpsSubOff, func(tag, typ uint16, count uint32, valOff int) {
			switch tag {
			case 0x0001: // GPSLatitudeRef
				latRef = strings.ToUpper(cleanExifASCII(readTIFFASCII(tiff, typ, count, valOff)))
			case 0x0002: // GPSLatitude
				if v, ok := readTIFFGPSCoord(tiff, order, typ, count, valOff); ok {
					latVal, hasLat = v, true
				}
			case 0x0003: // GPSLongitudeRef
				lonRef = strings.ToUpper(cleanExifASCII(readTIFFASCII(tiff, typ, count, valOff)))
			case 0x0004: // GPSLongitude
				if v, ok := readTIFFGPSCoord(tiff, order, typ, count, valOff); ok {
					lonVal, hasLon = v, true
				}
			}
		})

		if hasLat && hasLon {
			if latRef != "S" {
				latRef = "N"
			}
			if lonRef != "W" {
				lonRef = "E"
			}
			out.GPSCoords = fmt.Sprintf("%.4f° %s, %.4f° %s", math.Abs(latVal), latRef, math.Abs(lonVal), lonRef)
		}
	}

	return out
}

func forEachTIFFEntry(tiff []byte, order binary.ByteOrder, ifdOff int, fn func(tag, typ uint16, count uint32, valOff int)) {
	if ifdOff < 8 || ifdOff+2 > len(tiff) {
		return
	}
	numEntries := int(order.Uint16(tiff[ifdOff : ifdOff+2]))
	// 限制单 IFD 遍历条目上限，防止恶意构造文件消耗 CPU
	if numEntries > 256 {
		numEntries = 256
	}
	pos := ifdOff + 2
	for range numEntries {
		if pos+12 > len(tiff) {
			break
		}
		tag := order.Uint16(tiff[pos : pos+2])
		typ := order.Uint16(tiff[pos+2 : pos+4])
		count := order.Uint32(tiff[pos+4 : pos+8])
		byteSize := tiffTypeSize(typ) * uint64(count)
		var valOff int
		if byteSize <= 4 {
			valOff = pos + 8
		} else {
			off := int(order.Uint32(tiff[pos+8 : pos+12]))
			if off < 0 || uint64(off)+byteSize > uint64(len(tiff)) {
				pos += 12
				continue
			}
			valOff = off
		}
		fn(tag, typ, count, valOff)
		pos += 12
	}
}

func tiffTypeSize(typ uint16) uint64 {
	switch typ {
	case 1, 2, 6, 7: // BYTE, ASCII, SBYTE, UNDEFINED
		return 1
	case 3, 8: // SHORT, SSHORT
		return 2
	case 4, 9, 11: // LONG, SLONG, FLOAT
		return 4
	case 5, 10, 12: // RATIONAL, SRATIONAL, DOUBLE
		return 8
	default:
		return 0
	}
}

func readTIFFASCII(tiff []byte, typ uint16, count uint32, valOff int) string {
	if typ != 2 || count == 0 || count > 256 {
		return ""
	}
	end := valOff + int(count)
	if valOff < 0 || end > len(tiff) {
		return ""
	}
	raw := tiff[valOff:end]
	if idx := bytes.IndexByte(raw, 0); idx >= 0 {
		raw = raw[:idx]
	}
	return string(raw)
}

func readTIFFUint(tiff []byte, order binary.ByteOrder, typ uint16, count uint32, valOff int) (uint32, bool) {
	if count == 0 || valOff < 0 {
		return 0, false
	}
	switch typ {
	case 3: // SHORT
		if valOff+2 > len(tiff) {
			return 0, false
		}
		return uint32(order.Uint16(tiff[valOff : valOff+2])), true
	case 4: // LONG
		if valOff+4 > len(tiff) {
			return 0, false
		}
		return order.Uint32(tiff[valOff : valOff+4]), true
	default:
		return 0, false
	}
}

func readTIFFRational(tiff []byte, order binary.ByteOrder, typ uint16, count uint32, valOff int, idx int) (uint32, uint32, bool) {
	if typ != 5 || uint32(idx) >= count {
		return 0, 0, false
	}
	off := valOff + idx*8
	if off < 0 || off+8 > len(tiff) {
		return 0, 0, false
	}
	return order.Uint32(tiff[off : off+4]), order.Uint32(tiff[off+4 : off+8]), true
}

func readTIFFGPSCoord(tiff []byte, order binary.ByteOrder, typ uint16, count uint32, valOff int) (float64, bool) {
	if typ != 5 || count < 3 {
		return 0, false
	}
	dNum, dDen, ok0 := readTIFFRational(tiff, order, typ, count, valOff, 0)
	mNum, mDen, ok1 := readTIFFRational(tiff, order, typ, count, valOff, 1)
	sNum, sDen, ok2 := readTIFFRational(tiff, order, typ, count, valOff, 2)
	if !ok0 || !ok1 || !ok2 || dDen == 0 || mDen == 0 || sDen == 0 {
		return 0, false
	}
	val := float64(dNum)/float64(dDen) + float64(mNum)/float64(mDen)/60.0 + float64(sNum)/float64(sDen)/3600.0
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, false
	}
	return val, true
}

func cleanExifASCII(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := range len(s) {
		ch := s[i]
		if ch >= 0x20 && ch != 0x7F {
			b.WriteByte(ch)
		}
	}
	return strings.TrimSpace(b.String())
}

func formatExifDateTime(raw string) string {
	s := cleanExifASCII(raw)
	// 标准 EXIF 日期形如 "2026:12:07 10:15:30" -> "2026-12-07 10:15:30"
	if len(s) >= 10 && s[4] == ':' && s[7] == ':' {
		return s[:4] + "-" + s[5:7] + "-" + s[8:]
	}
	return s
}

func formatExposureTime(num, den uint32) string {
	sec := float64(num) / float64(den)
	if sec >= 1.0 {
		if math.Abs(sec-math.Round(sec)) < 0.05 {
			return fmt.Sprintf("%.0f s", sec)
		}
		return fmt.Sprintf("%.1f s", sec)
	}
	inv := math.Round(float64(den) / float64(num))
	if inv >= 1 {
		return fmt.Sprintf("1/%.0f s", inv)
	}
	return fmt.Sprintf("%d/%d s", num, den)
}

func formatFNumber(f float64) string {
	if math.Abs(f-math.Round(f)) < 0.05 {
		return fmt.Sprintf("f/%.0f", f)
	}
	return fmt.Sprintf("f/%.1f", f)
}

func formatFocalLength(mm float64) string {
	if math.Abs(mm-math.Round(mm)) < 0.05 {
		return fmt.Sprintf("%.0f mm", mm)
	}
	return fmt.Sprintf("%.1f mm", mm)
}

func displayImageFormat(format string) string {
	switch strings.ToLower(format) {
	case "jpeg", "jpg":
		return "JPEG"
	case "png":
		return "PNG"
	case "webp":
		return "WebP"
	case "gif":
		return "GIF"
	case "bmp":
		return "BMP"
	default:
		return strings.ToUpper(format)
	}
}

func mimeForFormat(format string) string {
	switch strings.ToLower(format) {
	case "jpeg", "jpg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "webp":
		return "image/webp"
	case "gif":
		return "image/gif"
	case "bmp":
		return "image/bmp"
	default:
		return ""
	}
}

func describeColorModel(m color.Model) string {
	switch m {
	case color.YCbCrModel:
		return "YCbCr"
	case color.NRGBAModel:
		return "NRGBA (8-bit)"
	case color.RGBAModel:
		return "RGBA (8-bit)"
	case color.NRGBA64Model:
		return "NRGBA (16-bit)"
	case color.RGBA64Model:
		return "RGBA (16-bit)"
	case color.GrayModel:
		return "Grayscale (8-bit)"
	case color.Gray16Model:
		return "Grayscale (16-bit)"
	case color.CMYKModel:
		return "CMYK"
	case color.NYCbCrAModel:
		return "NYCbCrA"
	default:
		if _, ok := m.(color.Palette); ok {
			return "Indexed"
		}
		return ""
	}
}

func formatDimensions(w, h int) string {
	pixels := int64(w) * int64(h)
	if pixels >= 1_000_000 {
		mp := float64(pixels) / 1_000_000.0
		return fmt.Sprintf("%d × %d (%.1f MP)", w, h, mp)
	}
	return fmt.Sprintf("%d × %d", w, h)
}

func formatAspectRatio(w, h int) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	g := gcdInt(w, h)
	rw, rh := w/g, h/g
	if rw <= 32 && rh <= 32 {
		return fmt.Sprintf("%d:%d", rw, rh)
	}
	if w >= h {
		return fmt.Sprintf("%.2f:1", float64(w)/float64(h))
	}
	return fmt.Sprintf("1:%.2f", float64(h)/float64(w))
}

func gcdInt(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	if a <= 0 {
		return 1
	}
	return a
}
