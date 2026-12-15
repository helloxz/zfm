//go:build !windows

package platform

// listOneDriveRoots 在非 Windows 平台不提供 OneDrive 侧边栏入口。
func listOneDriveRoots() []OneDriveRoot {
	return nil
}
