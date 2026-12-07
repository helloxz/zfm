//go:build darwin

package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// ocrJXAScript 通过 macOS 自带 JavaScript for Automation 的 ObjC 桥接调用 Vision 框架：
// 1. ImageIO 读取原图并按 EXIF 方向生成缩略图（同时限制长边，规避旋转照片文字横躺）；
// 2. VNRecognizeTextRequest 使用 accurate 模式 + 语言纠正 + macOS 13 自动语言检测，接近 Live Text；
// 3. performRequests:error: 为同步调用，结束后直接读取 results，无需注册 block 回调；
// 4. 任何失败都返回 {error} JSON，由 Go 侧转换为普通错误，避免子进程异常影响主程序。
const ocrJXAScript = `function run(argv) {
  try {
    ObjC.import("Foundation");
    ObjC.import("ImageIO");
    ObjC.import("Vision");

    const path = argv[0];
    const url = $.NSURL.fileURLWithPath(path);
    const source = $.CGImageSourceCreateWithURL(url, $());
    if (!source) return JSON.stringify({ error: "cannot open image" });

    const options = $.NSDictionary.dictionaryWithObjectsForKeys(
      [true, true, 4096],
      [
        $.kCGImageSourceCreateThumbnailFromImageAlways,
        $.kCGImageSourceCreateThumbnailWithTransform,
        $.kCGImageSourceThumbnailMaxPixelSize
      ]
    );
    let image = $.CGImageSourceCreateThumbnailAtIndex(source, 0, options);
    if (!image) image = $.CGImageSourceCreateImageAtIndex(source, 0, $());
    if (!image) return JSON.stringify({ error: "cannot decode image" });

    const request = $.VNRecognizeTextRequest.alloc.init;
    // Vision 枚举：VNRequestTextRecognitionLevelAccurate = 0，Fast = 1。
    // 必须使用 Accurate：Fast 模式会把中文按拉丁字母形状误识别成乱码。
    request.recognitionLevel = 0;
    request.usesLanguageCorrection = true;
    try { request.automaticallyDetectsLanguage = true; } catch (e) {}
    // 自动语言检测之外再显式兜底简繁中文与英文，避免系统偏好语言缺少中文时退回英文模型
    request.recognitionLanguages = ["zh-Hans", "zh-Hant", "en-US"];

    const handler = $.VNImageRequestHandler.alloc.initWithCGImageOptions(image, $());
    if (!handler.performRequestsError($.NSArray.arrayWithObject(request), $())) {
      return JSON.stringify({ error: "vision request failed" });
    }

    const results = request.results;
    const lines = [];
    for (let i = 0; i < (results ? results.count : 0); i++) {
      const candidates = results.objectAtIndex(i).topCandidates(1);
      if (candidates && candidates.count > 0) {
        lines.push(ObjC.unwrap(candidates.objectAtIndex(0).string));
      }
    }
    return JSON.stringify({ text: lines.join("\n") });
  } catch (e) {
    return JSON.stringify({ error: String(e) });
  }
}`

type ocrJXAOutput struct {
	Text  string `json:"text"`
	Error string `json:"error"`
}

func supportsTextRecognitionPlatform() bool {
	return true
}

// recognizeTextPlatform 在后台启动 osascript 子进程调用系统 Vision OCR。
// 使用独立进程可让 Vision 模型与内存随进程退出立即释放，主程序常驻内存几乎不受影响；
// ctx 取消时 CommandContext 会直接终止子进程，切图/关闭查看器不会留下后台任务。
func recognizeTextPlatform(ctx context.Context, path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("text recognition: empty image path")
	}

	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", ocrJXAScript, "--", path)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("text recognition failed: %s", msg)
		}
		return "", fmt.Errorf("text recognition failed: %w", err)
	}

	return decodeOCRResult(stdout.Bytes())
}

// decodeOCRResult 解析 JXA 输出的 JSON 结果，统一换行并裁剪首尾空白。
func decodeOCRResult(raw []byte) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", errors.New("text recognition: empty response")
	}

	var out ocrJXAOutput
	if err := json.Unmarshal(trimmed, &out); err != nil {
		return "", fmt.Errorf("text recognition: invalid response: %w", err)
	}
	if out.Error != "" {
		return "", fmt.Errorf("text recognition: %s", out.Error)
	}
	return strings.TrimSpace(strings.ReplaceAll(out.Text, "\r\n", "\n")), nil
}
