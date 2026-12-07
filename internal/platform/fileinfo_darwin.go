//go:build darwin

package platform

import (
	"os"
	"syscall"
	"time"
)

// createdTime 从 macOS Stat_t 的 Birthtimespec 读取真实创建时间。
func createdTime(info os.FileInfo) (time.Time, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return time.Time{}, false
	}
	return time.Unix(st.Birthtimespec.Sec, st.Birthtimespec.Nsec), true
}

// SupportsPermissions 表示当前平台是否能提供有意义的 Unix 权限位。
func SupportsPermissions() bool {
	return true
}

// SupportsCreatedTime 表示当前平台是否能读取文件创建时间。
func SupportsCreatedTime() bool {
	return true
}
