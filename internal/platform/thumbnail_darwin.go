//go:build darwin

package platform

import (
	"fmt"
	"image"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	imageIOPath      = "/System/Library/Frameworks/ImageIO.framework/ImageIO"
	coreGraphicsPath = "/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics"

	// CoreFoundation / CoreGraphics 常量（与 macOS SDK 头文件定义保持一致）。
	cfNumberSInt32Type          = 3
	cgImageAlphaPremultiplied   = 1       // kCGImageAlphaPremultipliedLast
	cgBitmapByteOrder32Big      = 4 << 12 // kCGBitmapByteOrder32Big
	cgInterpolationHigh         = 3       // kCGInterpolationHigh
)

type cgPoint struct {
	X, Y float64
}

type cgSize struct {
	Width, Height float64
}

type cgRect struct {
	Origin cgPoint
	Size   cgSize
}

// imageIOThumbAPI 通过 purego 动态绑定 CoreFoundation / ImageIO / CoreGraphics 少量 C 接口：
// 利用苹果硬件/DCT 降采样在解码阶段直接输出缩略图，避免将数千万像素原图全量解压进 Go 堆，
// 且仍保持「纯 Go、零 CGO」架构约束。
type imageIOThumbAPI struct {
	cfURLCreateFromFS      func(allocator uintptr, buffer *byte, bufLen int64, isDir bool) uintptr
	cfDictionaryCreate     func(allocator uintptr, keys, values *uintptr, numValues int64, keyCB, valCB uintptr) uintptr
	cfNumberCreate         func(allocator uintptr, theType int64, valuePtr unsafe.Pointer) uintptr
	cfRelease              func(ref uintptr)
	cgImageSourceCreateURL func(url, options uintptr) uintptr
	cgImageSourceThumb     func(isrc uintptr, index uintptr, options uintptr) uintptr
	cgImageGetWidth        func(img uintptr) uintptr
	cgImageGetHeight       func(img uintptr) uintptr
	cgImageRelease         func(img uintptr)
	cgColorSpaceCreateName func(name uintptr) uintptr
	cgColorSpaceCreateDev  func() uintptr
	cgBitmapContextCreate  func(data unsafe.Pointer, width, height, bitsPerComponent, bytesPerRow, space uintptr, bitmapInfo uint32) uintptr
	cgContextSetInterp     func(ctx uintptr, quality int32)
	cgContextDrawImage     func(ctx uintptr, rect cgRect, img uintptr)
	cgContextRelease       func(ctx uintptr)

	boolTrue             uintptr
	boolFalse            uintptr
	dictKeyCallbacks     uintptr
	dictValueCallbacks   uintptr
	keyThumbAlways       uintptr
	keyThumbTransform    uintptr
	keyThumbMaxPixelSize uintptr
	keyShouldCache       uintptr
	keyShouldCacheImm    uintptr
	srgbColorSpace       uintptr
	sourceNoCacheOpts    uintptr // 只读可并发复用的 {kCGImageSourceShouldCache: false} 字典
}

func loadCFConstPtr(lib uintptr, name string) (uintptr, error) {
	sym, err := purego.Dlsym(lib, name)
	if err != nil {
		return 0, fmt.Errorf("dlsym %s: %w", name, err)
	}
	if sym == 0 {
		return 0, fmt.Errorf("dlsym %s: nil symbol", name)
	}
	return **(**uintptr)(unsafe.Pointer(&sym)), nil
}

var imageIOThumbOnce = sync.OnceValues(func() (*imageIOThumbAPI, error) {
	cf, err := purego.Dlopen(coreFoundationPath, purego.RTLD_LAZY)
	if err != nil {
		return nil, fmt.Errorf("load CoreFoundation: %w", err)
	}
	iio, err := purego.Dlopen(imageIOPath, purego.RTLD_LAZY)
	if err != nil {
		return nil, fmt.Errorf("load ImageIO: %w", err)
	}
	cg, err := purego.Dlopen(coreGraphicsPath, purego.RTLD_LAZY)
	if err != nil {
		return nil, fmt.Errorf("load CoreGraphics: %w", err)
	}

	var api imageIOThumbAPI
	purego.RegisterLibFunc(&api.cfURLCreateFromFS, cf, "CFURLCreateFromFileSystemRepresentation")
	purego.RegisterLibFunc(&api.cfDictionaryCreate, cf, "CFDictionaryCreate")
	purego.RegisterLibFunc(&api.cfNumberCreate, cf, "CFNumberCreate")
	purego.RegisterLibFunc(&api.cfRelease, cf, "CFRelease")

	purego.RegisterLibFunc(&api.cgImageSourceCreateURL, iio, "CGImageSourceCreateWithURL")
	purego.RegisterLibFunc(&api.cgImageSourceThumb, iio, "CGImageSourceCreateThumbnailAtIndex")

	purego.RegisterLibFunc(&api.cgImageGetWidth, cg, "CGImageGetWidth")
	purego.RegisterLibFunc(&api.cgImageGetHeight, cg, "CGImageGetHeight")
	purego.RegisterLibFunc(&api.cgImageRelease, cg, "CGImageRelease")
	purego.RegisterLibFunc(&api.cgColorSpaceCreateName, cg, "CGColorSpaceCreateWithName")
	purego.RegisterLibFunc(&api.cgColorSpaceCreateDev, cg, "CGColorSpaceCreateDeviceRGB")
	purego.RegisterLibFunc(&api.cgBitmapContextCreate, cg, "CGBitmapContextCreate")
	purego.RegisterLibFunc(&api.cgContextSetInterp, cg, "CGContextSetInterpolationQuality")
	purego.RegisterLibFunc(&api.cgContextDrawImage, cg, "CGContextDrawImage")
	purego.RegisterLibFunc(&api.cgContextRelease, cg, "CGContextRelease")

	if api.boolTrue, err = loadCFConstPtr(cf, "kCFBooleanTrue"); err != nil {
		return nil, err
	}
	if api.boolFalse, err = loadCFConstPtr(cf, "kCFBooleanFalse"); err != nil {
		return nil, err
	}
	if api.dictKeyCallbacks, err = purego.Dlsym(cf, "kCFTypeDictionaryKeyCallBacks"); err != nil {
		return nil, err
	}
	if api.dictValueCallbacks, err = purego.Dlsym(cf, "kCFTypeDictionaryValueCallBacks"); err != nil {
		return nil, err
	}

	if api.keyThumbAlways, err = loadCFConstPtr(iio, "kCGImageSourceCreateThumbnailFromImageAlways"); err != nil {
		return nil, err
	}
	if api.keyThumbTransform, err = loadCFConstPtr(iio, "kCGImageSourceCreateThumbnailWithTransform"); err != nil {
		return nil, err
	}
	if api.keyThumbMaxPixelSize, err = loadCFConstPtr(iio, "kCGImageSourceThumbnailMaxPixelSize"); err != nil {
		return nil, err
	}
	if api.keyShouldCache, err = loadCFConstPtr(iio, "kCGImageSourceShouldCache"); err != nil {
		return nil, err
	}
	if api.keyShouldCacheImm, err = loadCFConstPtr(iio, "kCGImageSourceShouldCacheImmediately"); err != nil {
		return nil, err
	}

	// 优先使用 sRGB 色彩空间，使 Display P3 等广色域照片缩略图颜色与系统一致。
	if srgbName, nameErr := loadCFConstPtr(cg, "kCGColorSpaceSRGB"); nameErr == nil && srgbName != 0 {
		api.srgbColorSpace = api.cgColorSpaceCreateName(srgbName)
	}
	if api.srgbColorSpace == 0 {
		api.srgbColorSpace = api.cgColorSpaceCreateDev()
	}
	if api.srgbColorSpace == 0 {
		return nil, fmt.Errorf("create RGB color space failed")
	}

	// 进程级只读选项字典：关闭 ImageIO 内部大图缓存，避免连续浏览相册时原生层堆积大图像。
	keys := [1]uintptr{api.keyShouldCache}
	vals := [1]uintptr{api.boolFalse}
	api.sourceNoCacheOpts = api.cfDictionaryCreate(0, &keys[0], &vals[0], 1, api.dictKeyCallbacks, api.dictValueCallbacks)
	runtime.KeepAlive(keys)
	runtime.KeepAlive(vals)
	return &api, nil
})

func generateImageThumbnailPlatform(path string, maxSide int) (*image.RGBA, bool) {
	api, err := imageIOThumbOnce()
	if err != nil || api == nil {
		return nil, false
	}

	pathBytes := []byte(path)
	if len(pathBytes) == 0 {
		return nil, false
	}
	urlRef := api.cfURLCreateFromFS(0, &pathBytes[0], int64(len(pathBytes)), false)
	runtime.KeepAlive(pathBytes)
	if urlRef == 0 {
		return nil, false
	}
	defer api.cfRelease(urlRef)

	src := api.cgImageSourceCreateURL(urlRef, api.sourceNoCacheOpts)
	if src == 0 {
		return nil, false
	}
	defer api.cfRelease(src)

	maxPx := int32(maxSide)
	numRef := api.cfNumberCreate(0, cfNumberSInt32Type, unsafe.Pointer(&maxPx))
	runtime.KeepAlive(&maxPx)
	if numRef == 0 {
		return nil, false
	}
	defer api.cfRelease(numRef)

	// 组合 5 个选项：强制生成缩略图、应用 EXIF 旋转、限定最大边长、禁用框架大图缓存、立即在当前后台线程解码。
	keys := [5]uintptr{
		api.keyThumbAlways,
		api.keyThumbTransform,
		api.keyThumbMaxPixelSize,
		api.keyShouldCache,
		api.keyShouldCacheImm,
	}
	vals := [5]uintptr{
		api.boolTrue,
		api.boolTrue,
		numRef,
		api.boolFalse,
		api.boolTrue,
	}
	thumbOpts := api.cfDictionaryCreate(0, &keys[0], &vals[0], int64(len(keys)), api.dictKeyCallbacks, api.dictValueCallbacks)
	runtime.KeepAlive(keys)
	runtime.KeepAlive(vals)
	if thumbOpts == 0 {
		return nil, false
	}
	defer api.cfRelease(thumbOpts)

	cgImg := api.cgImageSourceThumb(src, 0, thumbOpts)
	if cgImg == 0 {
		return nil, false
	}
	defer api.cgImageRelease(cgImg)

	bw := int(api.cgImageGetWidth(cgImg))
	bh := int(api.cgImageGetHeight(cgImg))
	if bw <= 0 || bh <= 0 {
		return nil, false
	}

	// 防御性收口：极少数容器的缩略图尺寸可能略超 maxSide，绘制进位图上下文时同步收敛到目标尺寸。
	dw, dh := bw, bh
	if dw > maxSide || dh > maxSide {
		if dw >= dh {
			dh = max(dh*maxSide/dw, 1)
			dw = maxSide
		} else {
			dw = max(dw*maxSide/dh, 1)
			dh = maxSide
		}
	}

	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	ctx := api.cgBitmapContextCreate(
		unsafe.Pointer(&dst.Pix[0]),
		uintptr(dw),
		uintptr(dh),
		8,
		uintptr(dst.Stride),
		api.srgbColorSpace,
		cgImageAlphaPremultiplied|cgBitmapByteOrder32Big,
	)
	if ctx == 0 {
		return nil, false
	}
	defer api.cgContextRelease(ctx)

	api.cgContextSetInterp(ctx, cgInterpolationHigh)
	api.cgContextDrawImage(ctx, cgRect{Size: cgSize{Width: float64(dw), Height: float64(dh)}}, cgImg)
	runtime.KeepAlive(dst)
	return dst, true
}
