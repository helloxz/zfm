//go:build !darwin

package platform

import "image"

func generateImageThumbnailPlatform(_ string, _ int) (*image.RGBA, bool) {
	return nil, false
}
