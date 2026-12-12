//go:build !darwin && !windows && !linux

package platform

// osVersionPlatform 在暂未支持的平台上返回空值：统计接口的 os_version 为可选字段，
// 空值会被上报层直接省略，不会产生误导性数据。
func osVersionPlatform() string {
	return ""
}
