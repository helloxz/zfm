//go:build !darwin && !windows

package platform

import (
	"os"
	"time"
)

// createdTime 在其他 Unix 平台上没有可移植的创建时间 API，交由 UI 隐藏该行。
func createdTime(os.FileInfo) (time.Time, bool) {
	return time.Time{}, false
}

// SupportsPermissions 表示当前平台是否能提供有意义的 Unix 权限位。
func SupportsPermissions() bool {
	return true
}

// SupportsCreatedTime 在其他 Unix 平台上没有可移植的创建时间 API。
func SupportsCreatedTime() bool {
	return false
}
