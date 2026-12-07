package platform

import (
	"context"
	"errors"
	"sync"
)

// ErrTextRecognitionUnsupported 表示当前平台未提供系统内置文字识别能力。
var ErrTextRecognitionUnsupported = errors.New("platform: text recognition unsupported")

var (
	textRecognitionMu sync.RWMutex
	textRecognitionFn func(ctx context.Context, path string) (string, error)
)

// SetTextRecognitionHandler 允许测试注入 OCR 实现，避免单测真实启动 Vision 子进程。
func SetTextRecognitionHandler(fn func(ctx context.Context, path string) (string, error)) {
	textRecognitionMu.Lock()
	textRecognitionFn = fn
	textRecognitionMu.Unlock()
}

// SupportsTextRecognition 返回当前平台是否支持系统内置 OCR（仅 macOS 提供）。
func SupportsTextRecognition() bool {
	return supportsTextRecognitionPlatform()
}

// RecognizeText 调用系统内置 OCR 引擎提取图片中的文字。
// 实现必须支持 context 取消：查看器切图或关闭时直接终止未完成的识别。
func RecognizeText(ctx context.Context, path string) (string, error) {
	textRecognitionMu.RLock()
	fn := textRecognitionFn
	textRecognitionMu.RUnlock()
	if fn != nil {
		return fn(ctx, path)
	}
	return recognizeTextPlatform(ctx, path)
}
