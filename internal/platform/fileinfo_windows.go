//go:build windows

package platform

import (
	"os"
	"syscall"
	"time"
)

// createdTime 从 Windows Win32FileAttributeData 的 CreationTime 读取创建时间。
func createdTime(info os.FileInfo) (time.Time, bool) {
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return time.Time{}, false
	}
	return time.Unix(0, data.CreationTime.Nanoseconds()), true
}

// SupportsPermissions 在 Windows 上关闭 Unix 权限行展示：
// os.FileMode 只能反映只读属性，展示成 rwx 串容易误导用户。
func SupportsPermissions() bool {
	return false
}

// SupportsCreatedTime 表示当前平台是否能读取文件创建时间。
func SupportsCreatedTime() bool {
	return true
}
