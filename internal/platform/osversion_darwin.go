//go:build darwin

package platform

import (
	"strings"
	"syscall"
)

// osVersionPlatform 读取 macOS 产品版本（如 "15.3.1"）并截断到 major.minor。
// 截断是为了与统计看板的 os_version 维度保持一致（其他产品的 dim 形如 darwin|15.7），
// 避免补丁号把版本分布图切得过碎。
func osVersionPlatform() string {
	raw, err := syscall.Sysctl("kern.osproductversion")
	if err != nil {
		return ""
	}
	v := strings.TrimSpace(strings.TrimRight(raw, "\x00"))
	if v == "" {
		return ""
	}
	parts := strings.SplitN(v, ".", 3)
	if len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
		return parts[0] + "." + parts[1]
	}
	return v
}
