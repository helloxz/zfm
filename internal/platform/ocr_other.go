//go:build !darwin

package platform

import "context"

func supportsTextRecognitionPlatform() bool {
	return false
}

func recognizeTextPlatform(context.Context, string) (string, error) {
	return "", ErrTextRecognitionUnsupported
}
