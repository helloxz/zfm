package platform

import "image"

// GenerateImageThumbnail 尝试调用平台原生图像引擎直接生成最大边不超过 maxSide 的缩略图（已自动校正 EXIF 方向）。
// 返回 (nil, false) 表示当前平台未提供原生实现或无法解码该文件，调用方应无缝回退至纯 Go 解码流水线。
func GenerateImageThumbnail(path string, maxSide int) (*image.RGBA, bool) {
	if path == "" || maxSide <= 0 {
		return nil, false
	}
	return generateImageThumbnailPlatform(path, maxSide)
}
