//go:build linux

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
)

// listVolumesPlatform 枚举 Linux 上的真实挂载卷：
// 根卷恒在首位，其余按挂载点排序；卷标优先取 /dev/disk/by-label，缺失时回退挂载点目录名。
// 只读取 /proc/self/mounts 与 /dev/disk/by-label，不做任何阻塞式系统调用。
func listVolumesPlatform() []Volume {
	entries, err := readMountEntries()
	if err != nil || len(entries) == 0 {
		// 读不到挂载表时至少保证根目录可用，避免侧边栏整组消失。
		return []Volume{{ID: "vol-root", Path: "/"}}
	}
	vols := volumesFromMounts(entries)
	deviceByPath := make(map[string]string, len(entries))
	for _, e := range entries {
		if e.Device != "" {
			deviceByPath[e.Path] = e.Device
		}
	}
	labels := diskLabelByDevice()
	canEject := hasEjectTool()
	for i := range vols {
		if label := labels[deviceByPath[vols[i].Path]]; label != "" {
			vols[i].Name = label
		}
		// 「弹出」只对移动介质目录展示，且系统里必须存在可用的卸载工具，
		// 否则宁可不显示按钮，也不让用户点出一个必然失败的入口。
		vols[i].Ejectable = canEject && deviceByPath[vols[i].Path] != "" && ejectableMountPath(vols[i].Path)
	}
	return vols
}

// ejectVolumePlatform 卸载并弹出移动介质：优先 udisks2 的 udisksctl，其次 GVfs 的 gio。
// 需在后台 goroutine 调用；ui 只会在 Ejectable 为 true 时触发。
func ejectVolumePlatform(path string) error {
	clean := CleanPath(path)
	device := ""
	if entries, err := readMountEntries(); err == nil {
		for _, e := range entries {
			if e.Path == clean {
				device = e.Device
				break
			}
		}
	}
	if device == "" {
		return fmt.Errorf("cannot find the device of %s", path)
	}
	if bin, err := exec.LookPath("udisksctl"); err == nil {
		return exec.Command(bin, "unmount", "-b", device).Run()
	}
	if bin, err := exec.LookPath("gio"); err == nil {
		return exec.Command(bin, "mount", "-e", clean).Run()
	}
	return fmt.Errorf("no unmount tool available: install udisks2 (udisksctl)")
}

var (
	ejectToolOnce      sync.Once
	ejectToolAvailable bool
)

// hasEjectTool 判断系统里是否存在可用的卸载工具，用于决定是否展示「弹出」入口。
// PATH 在进程生命周期内不变，因此只探测一次，避免每次窗口聚焦刷新都重复 stat。
func hasEjectTool() bool {
	ejectToolOnce.Do(func() {
		for _, name := range []string{"udisksctl", "gio"} {
			if _, err := exec.LookPath(name); err == nil {
				ejectToolAvailable = true
				return
			}
		}
	})
	return ejectToolAvailable
}

// readMountEntries 读取并解析 /proc/self/mounts（进程自身命名空间内的挂载表）。
func readMountEntries() ([]mountEntry, error) {
	data, err := os.ReadFile("/proc/self/mounts")
	if err != nil {
		return nil, err
	}
	return parseMountTable(data), nil
}

// diskLabelByDevice 读取 /dev/disk/by-label 下的软链，返回「设备绝对路径 → 卷标」。
// 目录不存在（无 udev 或精简系统）时返回空映射，由调用方回退挂载点目录名。
func diskLabelByDevice() map[string]string {
	const dir = "/dev/disk/by-label"
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make(map[string]string, len(items))
	for _, item := range items {
		target, err := os.Readlink(filepath.Join(dir, item.Name()))
		if err != nil {
			continue
		}
		// 软链通常是相对 /dev/disk 的 ../sdb1 形式；少数系统给出绝对路径，原样使用。
		device := target
		if !filepath.IsAbs(device) {
			device = filepath.Clean(filepath.Join("/dev/disk", target))
		}
		out[device] = decodeUdevEscape(item.Name())
	}
	return out
}
