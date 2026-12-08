package zfmui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/theme"
)

// 颜色子菜单里的圆点图标：菜单是系统原生控件，只能通过注入的 MenuIcon 构造器渲染图片。
// 7 个小图标在首次打开菜单时生成一次并复用，绝不在渲染帧内重新编码 PNG。
var (
	bookmarkDotOnce  sync.Once
	bookmarkDotIcons [core.BookmarkColorGray + 1]ui.MenuIcon
)

// bookmarkDotMenuIcon 返回指定颜色的菜单圆点图标；未注入构造器（如无头测试）时返回 nil，
// 菜单退化为纯文字选项，功能不受影响。
func bookmarkDotMenuIcon(c core.BookmarkColor) ui.MenuIcon {
	if c == core.BookmarkColorNone || c > core.BookmarkColorGray {
		return nil
	}
	build := getMenuIconBuilder()
	if build == nil {
		return nil
	}
	bookmarkDotOnce.Do(func() {
		for v := core.BookmarkColorRed; v <= core.BookmarkColorGray; v++ {
			if icon, err := build(bookmarkDotPNG(v)); err == nil {
				bookmarkDotIcons[v] = icon
			}
		}
	})
	return bookmarkDotIcons[c]
}

// bookmarkDotPNG 生成 32×32 的实心圆点（原生菜单 16pt 图标在 2x 屏的像素尺寸），
// 边缘按到圆心的距离做一像素抗锯齿，避免在原生菜单里出现锯齿。
func bookmarkDotPNG(c core.BookmarkColor) []byte {
	const (
		size   = 32
		radius = 15.0
	)
	col := theme.BookmarkTagColors[int(c)-1]
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	center := float64(size) / 2
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx := float64(x) + 0.5 - center
			dy := float64(y) + 0.5 - center
			dist := math.Hypot(dx, dy)
			if dist >= radius+0.5 {
				continue
			}
			alpha := 1.0
			if dist > radius-0.5 {
				alpha = radius + 0.5 - dist
			}
			img.SetNRGBA(x, y, color.NRGBA{
				R: col.R,
				G: col.G,
				B: col.B,
				A: uint8(math.Round(clamp01(alpha) * 255)),
			})
		}
	}
	var buf bytes.Buffer
	// 写入内存 Buffer 不会失败；即使失败也返回空字节，由构造器返回错误，菜单只是少了图标。
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func clamp01(v float64) float64 {
	switch {
	case v < 0:
		return 0
	case v > 1:
		return 1
	default:
		return v
	}
}
