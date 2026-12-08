//go:build windows

package platform

import (
	"syscall"
	"unsafe"
)

// osVersionInfoW 对应 Win32 OSVERSIONINFOW，必须与系统结构体布局完全一致。
type osVersionInfoW struct {
	Size         uint32
	MajorVersion uint32
	MinorVersion uint32
	BuildNumber  uint32
	PlatformID   uint32
	CSDVersion   [128]uint16
}

var (
	ntdll             = syscall.NewLazyDLL("ntdll.dll")
	procRtlGetVersion = ntdll.NewProc("RtlGetVersion")
)

// windowsBuildNames 把内核 build 号映射为看板可读的营销版本（如 "11 23H2"）。
// 只按基础 build 号匹配，补丁号（UBR）不参与；新版本发布后需要人工补一行，
// 未命中时回退到 "11"/"10"，保证永远不会上报空值或错误的具体版本。
var windowsBuildNames = map[uint32]string{
	// Windows 10
	10240: "10 1507",
	10586: "10 1511",
	14393: "10 1607",
	15063: "10 1703",
	16299: "10 1709",
	17134: "10 1803",
	17763: "10 1809",
	18362: "10 1903",
	18363: "10 1909",
	19041: "10 2004",
	19042: "10 20H2",
	19043: "10 21H1",
	19044: "10 21H2",
	19045: "10 22H2",
	// Windows 11
	22000: "11 21H2",
	22621: "11 22H2",
	22631: "11 23H2",
	26100: "11 24H2",
	26200: "11 25H2",
}

// osVersionPlatform 通过 ntdll!RtlGetVersion 读取真实版本号。
// 不用 GetVersionEx：后者在未声明兼容性的进程里会谎报 Windows 8。
func osVersionPlatform() string {
	info := osVersionInfoW{Size: uint32(unsafe.Sizeof(osVersionInfoW{}))}
	if ret, _, _ := procRtlGetVersion.Call(uintptr(unsafe.Pointer(&info))); ret != 0 {
		return ""
	}
	if name, ok := windowsBuildNames[info.BuildNumber]; ok {
		return name
	}
	if info.BuildNumber >= 22000 {
		return "11"
	}
	return "10"
}
