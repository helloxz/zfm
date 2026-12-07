//go:build windows

package platform

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procGetLogicalDrives = kernel32.NewProc("GetLogicalDrives")
	procGetVolumeInfoW   = kernel32.NewProc("GetVolumeInformationW")
	shell32              = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW    = shell32.NewProc("ShellExecuteW")
	procSHFileOperationW = shell32.NewProc("SHFileOperationW")
)

// RootDir 返回 Windows 默认系统盘根目录。
func RootDir() string {
	return `C:\`
}

// listVolumesPlatform 通过纯 Go 调用 Win32 GetLogicalDrives / GetVolumeInformationW 枚举可用盘符（无 CGO）。
func listVolumesPlatform() []Volume {
	mask, _, _ := procGetLogicalDrives.Call()
	if mask == 0 {
		return []Volume{{ID: "vol-C", Name: "Local Disk (C:)", Path: `C:\`}}
	}

	var out []Volume
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		letter := byte('A' + i)
		root := fmt.Sprintf(`%c:\`, letter)
		label := volumeLabel(root)
		display := fmt.Sprintf("%c:", letter)
		if label != "" {
			display = fmt.Sprintf("%s (%c:)", label, letter)
		}
		out = append(out, Volume{
			ID:   fmt.Sprintf("vol-%c", letter),
			Name: display,
			Path: root,
		})
	}
	return out
}

// ejectVolumePlatform Windows 一期暂未开启侧边栏弹出，保留占位实现以保障跨平台编译。
func ejectVolumePlatform(path string) error {
	return fmt.Errorf("eject volume is not supported on windows: %s", path)
}

func volumeLabel(root string) string {
	rootPtr, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return ""
	}
	var buf [261]uint16
	r1, _, _ := procGetVolumeInfoW.Call(
		uintptr(unsafe.Pointer(rootPtr)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		0, 0, 0, 0, 0,
	)
	if r1 == 0 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf[:]))
}

// IsHidden 在 Windows 下同时识别 FILE_ATTRIBUTE_HIDDEN 与以 "." 开头的隐藏文件。
func IsHidden(name, fullPath string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	p, err := syscall.UTF16PtrFromString(fullPath)
	if err != nil {
		return false
	}
	attrs, err := syscall.GetFileAttributes(p)
	if err != nil {
		return false
	}
	const fileAttributeHidden = 0x2
	return attrs&fileAttributeHidden != 0
}

// IsAppBundle 在 Windows 下恒为 false（macOS .app 专属概念）。
func IsAppBundle(_ string, _ bool) bool {
	return false
}

// OpenDefault 调用 Windows ShellExecuteW 以系统默认程序异步打开文件。
func OpenDefault(path string) error {
	verb, _ := syscall.UTF16PtrFromString("open")
	target, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	const swShowNormal = 1
	r1, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(target)),
		0,
		0,
		swShowNormal,
	)
	if r1 <= 32 {
		// 回退到 rundll32，避免部分特殊路径触发 ShellExecute 错误码
		if fallbackErr := exec.Command("rundll32", "url.dll,FileProtocolHandler", path).Start(); fallbackErr == nil {
			return nil
		}
		return callErr
	}
	return nil
}

// trashDirPlatform 在 Windows 下返回虚拟回收站路径，由应用内聚合各盘 $Recycle.Bin\<SID> 展示。
func trashDirPlatform() string {
	return VirtualTrashPath
}

// SupportsFullDiskAccessSettings Windows 无需类似 macOS TCC 的完全磁盘访问权限开关。
func SupportsFullDiskAccessSettings() bool {
	return false
}

func openFullDiskAccessPlatform() error {
	return nil
}

// openTrashExternalPlatform 调用 Windows 资源管理器打开系统回收站壳目录。
func openTrashExternalPlatform() error {
	return OpenDefault("shell:RecycleBinFolder")
}

// shFileOpStructW 对应 Win32 SHFILEOPSTRUCTW，用于无 CGO 将文件送入系统回收站。
type shFileOpStructW struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

func moveToTrashFallback(path string) error {
	utf16, err := syscall.UTF16FromString(path)
	if err != nil {
		return err
	}
	// SHFileOperationW 要求 pFrom 以双 NUL 结尾
	utf16 = append(utf16, 0)
	const (
		foDelete          = 0x0003
		fofSilent         = 0x0004
		fofNoConfirmation = 0x0010
		fofAllowUndo      = 0x0040
		fofNoErrorUI      = 0x0400
	)
	op := shFileOpStructW{
		wFunc:  foDelete,
		pFrom:  &utf16[0],
		fFlags: fofAllowUndo | fofNoConfirmation | fofSilent | fofNoErrorUI,
	}
	r1, _, callErr := procSHFileOperationW.Call(uintptr(unsafe.Pointer(&op)))
	if r1 != 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return callErr
		}
		return fmt.Errorf("SHFileOperationW failed with code %d", r1)
	}
	return nil
}
