//go:build linux

package platform

import "os"

// osVersionPlatform 读取 Linux 发行版标识（如 "Ubuntu 26.04"、"Debian GNU/Linux 12"）。
//
// 优先 /etc/os-release，缺失时回退 /usr/lib/os-release（os-release(5) 规定的备用位置），
// 两者都读不到时返回 "Linux"，保证匿名统计的 os_version 不为空。
// 只读取本地文件，应在启动阶段的后台 goroutine 调用一次并缓存。
func osVersionPlatform() string {
	for _, path := range []string{"/etc/os-release", "/usr/lib/os-release"} {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if name := parseOSRelease(data); name != "" {
			return name
		}
	}
	return "Linux"
}
