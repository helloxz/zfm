//go:build !darwin && !windows && !linux

package platform

import "fmt"

// listVolumesPlatform 返回基础根卷；Linux 使用 volumes_linux.go 的原生枚举实现。
func listVolumesPlatform() []Volume {
	return []Volume{{ID: "vol-root", Name: "/", Path: "/"}}
}

// ejectVolumePlatform 在暂不支持卷弹出的类 Unix 平台上直接报错；
// 支持弹出的平台（darwin / windows / linux）各自提供实现。
func ejectVolumePlatform(path string) error {
	return fmt.Errorf("eject volume is not supported on this platform: %s", path)
}
