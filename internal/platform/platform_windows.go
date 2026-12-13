//go:build windows

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

const (
	coinitApartmentThreaded = 0x2 // COINIT_APARTMENTTHREADED
	driveUnknown            = 0   // DRIVE_UNKNOWN
	driveNoRootDir          = 1   // DRIVE_NO_ROOT_DIR
	driveRemovable          = 2   // DRIVE_REMOVABLE
	driveFixed              = 3   // DRIVE_FIXED
	driveRemote             = 4   // DRIVE_REMOTE
	driveCDROM              = 5   // DRIVE_CDROM
)

var (
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	procGetLogicalDrives    = kernel32.NewProc("GetLogicalDrives")
	procGetVolumeInfoW      = kernel32.NewProc("GetVolumeInformationW")
	procGetDriveTypeW       = kernel32.NewProc("GetDriveTypeW")
	procGetDiskFreeSpaceExW = kernel32.NewProc("GetDiskFreeSpaceExW")
	shell32                 = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW       = shell32.NewProc("ShellExecuteW")
	procSHFileOperationW    = shell32.NewProc("SHFileOperationW")
	procSHGetFileInfoW      = shell32.NewProc("SHGetFileInfoW")
	ole32                   = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx      = ole32.NewProc("CoInitializeEx")
	procCoUninitialize      = ole32.NewProc("CoUninitialize")
)

// RootDir 返回 Windows 默认系统盘根目录。
func RootDir() string {
	return `C:\`
}

// listVolumesPlatform 通过纯 Go 调用 Win32 GetLogicalDrives / GetVolumeInformationW 枚举可用盘符（无 CGO）。
// 本地盘同时读取总容量与可用空间；网络盘、光驱、未就绪介质只给出名称，不发起容量查询。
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
		dt := driveTypeOf(root)
		v := Volume{
			ID:   fmt.Sprintf("vol-%c", letter),
			Name: volumeDisplayName(root, letter, dt),
			Path: root,
		}
		if total, free, ok := volumeSpace(root, dt); ok {
			v.TotalBytes = total
			v.FreeBytes = free
		}
		out = append(out, v)
	}
	return out
}

// volumeDisplayName 生成盘符的友好展示名（与资源管理器一致，如「本地磁盘 (C:)」「数据 (D:)」）。
// 优先走 Shell 的 SHGFI_DISPLAYNAME（自带本地化与卷标），失败时回退「卷标 (C:)」，最后回退「C:」。
// 网络盘与光驱跳过 Shell 与卷标查询，避免断线共享或空光驱在启动枚举时长时间阻塞。
func volumeDisplayName(root string, letter byte, dt uintptr) string {
	if dt == driveRemote || dt == driveCDROM {
		return fmt.Sprintf("%c:", letter)
	}
	if name := volumeShellDisplayName(root); name != "" {
		return name
	}
	if label := volumeLabel(root); label != "" {
		return fmt.Sprintf("%s (%c:)", label, letter)
	}
	return fmt.Sprintf("%c:", letter)
}

// volumeSpace 读取本地盘符的总容量与当前用户可用空间（GetDiskFreeSpaceExW，无 CGO）。
// 网络盘、光驱、无根目录与未就绪介质一律返回 ok=false：断线共享或空驱动器上的
// 容量查询可能长时间阻塞，不能让它拖住侧边栏的后台枚举。
// 返回值与资源管理器同源：TotalBytes 是配额感知的总量，FreeBytes 是调用者可用字节。
func volumeSpace(root string, dt uintptr) (total, free uint64, ok bool) {
	switch dt {
	case driveUnknown, driveNoRootDir, driveRemote, driveCDROM:
		return 0, 0, false
	}
	rootPtr, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return 0, 0, false
	}
	var freeToCaller, totalBytes, totalFree uint64
	r1, _, _ := procGetDiskFreeSpaceExW.Call(
		uintptr(unsafe.Pointer(rootPtr)),
		uintptr(unsafe.Pointer(&freeToCaller)),
		uintptr(unsafe.Pointer(&totalBytes)),
		uintptr(unsafe.Pointer(&totalFree)),
	)
	if r1 == 0 || totalBytes == 0 {
		return 0, 0, false
	}
	return totalBytes, freeToCaller, true
}

// driveTypeOf 返回盘符根目录对应的 GetDriveTypeW 类型值。
func driveTypeOf(root string) uintptr {
	rootPtr, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return 0
	}
	t, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(rootPtr)))
	return t
}

// volumeShellDisplayName 调用 Shell 的 SHGetFileInfoW(SHGFI_DISPLAYNAME) 读取盘符展示名；
// 返回值与资源管理器显示的驱动器名称一致（含系统本地化名称）。
func volumeShellDisplayName(root string) string {
	rootPtr, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return ""
	}
	const shgfiDisplayName = 0x000000200 // SHGFI_DISPLAYNAME
	var info shFileInfoW
	r1, _, _ := procSHGetFileInfoW.Call(
		uintptr(unsafe.Pointer(rootPtr)),
		0,
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
		shgfiDisplayName,
	)
	if r1 == 0 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(info.szDisplayName[:]))
}

// shFileInfoW 对应 Win32 SHFILEINFOW，仅使用其中的 szDisplayName 字段。
type shFileInfoW struct {
	hIcon         syscall.Handle
	iIcon         int32
	dwAttributes  uint32
	szDisplayName [260]uint16
	szTypeName    [80]uint16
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
	return IsHiddenWithInfo(name, fullPath, nil)
}

// IsHiddenWithInfo 优先复用 ReadDir/Stat 已缓存的 Win32FileAttributeData.FileAttributes，
// 避免遍历大目录时对每个文件重复执行 GetFileAttributes syscall 与 UTF-16 转换；无 info 时安全回退。
// 除「隐藏」外同时识别「系统」属性（FILE_ATTRIBUTE_SYSTEM），与资源管理器默认的
// 「隐藏受保护的操作系统文件」保持一致；Windows / Program Files 等普通目录不受影响。
func IsHiddenWithInfo(name, fullPath string, info os.FileInfo) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	const (
		fileAttributeHidden = 0x2
		fileAttributeSystem = 0x4
	)
	isHiddenAttr := func(attrs uint32) bool {
		return attrs&(fileAttributeHidden|fileAttributeSystem) != 0
	}
	if info != nil {
		if fad, ok := info.Sys().(*syscall.Win32FileAttributeData); ok && fad != nil {
			return isHiddenAttr(fad.FileAttributes)
		}
	}
	p, err := syscall.UTF16PtrFromString(fullPath)
	if err != nil {
		return false
	}
	attrs, err := syscall.GetFileAttributes(p)
	if err != nil {
		return false
	}
	return isHiddenAttr(attrs)
}

// IsAppBundle 在 Windows 下恒为 false（macOS .app 专属概念）。
func IsAppBundle(_ string, _ bool) bool {
	return false
}

// usesNativeExecutableIconPlatform 在 Windows 下为 .exe/.msi 启用 Shell 原生图标；
// .lnk 暂不纳入，避免与后续快捷方式语义扩展耦合。
func usesNativeExecutableIconPlatform(ext string) bool {
	return ext == "exe" || ext == "msi"
}

// wrapFileIcon 让注入的 Shell/COM 图标实现可在后台 goroutine 安全调用：
// Windows 的 IShellItemImageFactory 要求调用线程已初始化 COM，而 Go 的普通
// goroutine 不保证线程亲和；这里临时锁定 OS 线程并进入 STA 单元。
// S_OK/S_FALSE 都表示本线程已可用，返回前成对释放，避免破坏调用方已有的 COM 状态。
//
// 网络盘/UNC 共享的 Shell 图标提取可能因网络抖动长时间阻塞唯一的 worker，
// 因此一期直接跳过，由调用方回退应用内图标，保证本地目录的图标加载不被拖住。
func wrapFileIcon(fn func(path string, size int) ([]byte, error)) func(path string, size int) ([]byte, error) {
	if fn == nil {
		return nil
	}
	return func(path string, size int) ([]byte, error) {
		if isRemotePath(path) {
			return nil, fmt.Errorf("mygo: skip native icon on a remote path: %s", path)
		}
		restore := enterSTA()
		defer restore()
		return fn(path, size)
	}
}

// wrapTypeIcon 与 wrapFileIcon 走同一套 COM STA 包装：TypeIcon 内部通过临时路径构造
// SHSimpleIDListFromPath，同样要求调用线程已初始化 COM。
func wrapTypeIcon(fn func(ext string, size int) ([]byte, error)) func(ext string, size int) ([]byte, error) {
	if fn == nil {
		return nil
	}
	return func(ext string, size int) ([]byte, error) {
		restore := enterSTA()
		defer restore()
		return fn(ext, size)
	}
}

// enterSTA 锁定当前 OS 线程并进入 STA 单元，返回成对恢复的函数。
// Go 的普通 goroutine 不保证线程亲和，而 Shell 图标接口要求调用线程已初始化 COM。
func enterSTA() func() {
	runtime.LockOSThread()
	r, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
	initialized := r == 0 || r == 1 // S_OK / S_FALSE
	return func() {
		if initialized {
			procCoUninitialize.Call()
		}
		runtime.UnlockOSThread()
	}
}

// isRemotePath 判断路径是否位于网络盘或 UNC 共享。
func isRemotePath(path string) bool {
	p := path
	// 去掉 Windows 扩展长度/设备命名空间前缀，避免把本地 \\?\C:\... 误判为 UNC。
	for _, prefix := range []string{`\\?\`, `\\.\`, `//?/`, `//./`} {
		if strings.HasPrefix(p, prefix) {
			p = p[len(prefix):]
			break
		}
	}
	if strings.HasPrefix(p, `UNC\`) || strings.HasPrefix(p, `UNC/`) {
		return true
	}
	if strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//") {
		return true
	}
	vol := filepath.VolumeName(p)
	if vol == "" {
		return false
	}
	return driveTypeOf(vol+`\`) == driveRemote
}

// openDefaultPlatform 调用 Windows ShellExecuteW 以系统默认程序异步打开文件。
func openDefaultPlatform(path string) error {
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

// VolumeKey 返回 path 所在磁盘卷的规范化标识（盘符或 UNC 共享前缀，大写），用于判断拖拽是否同卷。
func VolumeKey(path string) string {
	if path == "" || IsVirtualPath(path) {
		return ""
	}
	return strings.ToUpper(filepath.VolumeName(filepath.Clean(path)))
}
