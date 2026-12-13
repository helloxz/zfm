package platform

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

// VirtualTrashPath 表示跨盘聚合的系统回收站虚拟路径（Windows 下用于应用内浏览 $Recycle.Bin）。
const VirtualTrashPath = "zfm://trash"

// VirtualRecentPath 表示跨平台「最近打开」文件历史虚拟路径。
const VirtualRecentPath = "zfm://recent"

var (
	trashMu        sync.RWMutex
	trashFn        func(path string) error
	trashDirMu     sync.RWMutex
	trashDirFn     func() string
	openTrashExtMu sync.RWMutex
	openTrashExtFn func() error
	openFDAMu      sync.RWMutex
	openFDAFn      func() error
	ejectMu        sync.RWMutex
	ejectFn        func(path string) error
	openDefaultMu  sync.RWMutex
	openDefaultFn  func(path string) error
	volumesMu      sync.RWMutex
	volumesFn      func() []Volume
	fileIconMu     sync.RWMutex
	fileIconFn     func(path string, size int) ([]byte, error)
	typeIconMu     sync.RWMutex
	typeIconFn     func(ext string, size int) ([]byte, error)

	// volumeInfos 缓存「卷根路径 → 展示名与容量」，由 Volumes() 每次枚举后整体替换。
	// 采用不可变 map + atomic 指针，渲染帧查询无需加锁、无分配，也不会触发任何磁盘/系统调用。
	volumeInfos atomic.Pointer[map[string]volumeInfo]
)

// volumeInfo 是卷信息缓存的条目：展示名与容量（0 表示未知）。
type volumeInfo struct {
	name  string
	total uint64
	free  uint64
}

// ErrFileIconUnsupported 表示当前运行环境未注入宿主文件图标处理器。
var ErrFileIconUnsupported = errors.New("file icon handler unavailable")

// ErrTypeIconUnsupported 表示当前运行环境未注入宿主文件类型图标处理器。
var ErrTypeIconUnsupported = errors.New("file type icon handler unavailable")

// SetTrashHandler 允许入口层注入宿主框架的原生回收站实现（例如 mygo.Shell.TrashItem，
// 可在 macOS 上保留 Finder“放回原处”元数据）；未注入时使用平台默认纯 Go 实现，便于单测隔离。
func SetTrashHandler(fn func(path string) error) {
	trashMu.Lock()
	trashFn = fn
	trashMu.Unlock()
}

// MoveToTrash 将单个文件或目录移入系统回收站。
func MoveToTrash(path string) error {
	trashMu.RLock()
	fn := trashFn
	trashMu.RUnlock()
	if fn != nil {
		return fn(path)
	}
	return moveToTrashFallback(path)
}

// SetEjectHandler 允许测试注入自定义卷弹出实现，避免触碰真实挂载卷。
func SetEjectHandler(fn func(path string) error) {
	ejectMu.Lock()
	ejectFn = fn
	ejectMu.Unlock()
}

// EjectVolume 卸载并弹出可移动磁盘或磁盘镜像卷（需在后台 goroutine 调用）。
func EjectVolume(path string) error {
	ejectMu.RLock()
	fn := ejectFn
	ejectMu.RUnlock()
	if fn != nil {
		return fn(path)
	}
	return ejectVolumePlatform(path)
}

// SetVolumesHandler 允许测试注入自定义卷枚举实现，便于隔离真实文件系统。
func SetVolumesHandler(fn func() []Volume) {
	volumesMu.Lock()
	volumesFn = fn
	volumesMu.Unlock()
}

// Volumes 枚举系统中的磁盘卷或盘符（优先使用测试注入实现，否则调用平台原生枚举）。
// 枚举结果会同步写入卷信息缓存，供 VolumeNameForPath / VolumeCapacityAtRoot 在渲染帧内零 I/O 查询。
func Volumes() []Volume {
	volumesMu.RLock()
	fn := volumesFn
	volumesMu.RUnlock()
	var vols []Volume
	if fn != nil {
		vols = fn()
	} else {
		vols = listVolumesPlatform()
	}
	rememberVolumes(vols)
	return vols
}

// rememberVolumes 用最新一次枚举结果整体替换卷信息缓存。
// 卷名与容量只随挂载/弹出/重命名变化，整体替换比逐条更新更简单，也避免了读到半更新状态。
func rememberVolumes(vols []Volume) {
	infos := make(map[string]volumeInfo, len(vols))
	for _, v := range vols {
		if v.Path == "" {
			continue
		}
		infos[volumeKey(v.Path)] = volumeInfo{name: v.Name, total: v.TotalBytes, free: v.FreeBytes}
	}
	volumeInfos.Store(&infos)
}

// VolumeNameForPath 返回根路径所属卷的展示名（如 macOS 的 "Macintosh HD"、
// Windows 的 "本地磁盘 (C:)"）；非卷根路径、卷名为空或缓存未就绪时返回 false。
// 仅做内存查表，可直接在渲染帧调用。
func VolumeNameForPath(path string) (string, bool) {
	infos := volumeInfos.Load()
	if infos == nil {
		return "", false
	}
	info, ok := (*infos)[volumeKey(path)]
	if !ok || info.name == "" {
		return "", false
	}
	return info.name, true
}

// VolumeCapacityAtRoot 返回卷根目录的可用空间与总容量；只有 path 正好是某个卷根、
// 且容量已知（本地卷）时才返回 true。子目录、网络卷、光驱与缓存未就绪一律返回 false，
// 避免用户误以为容量属于当前目录。仅做内存查表，可直接在渲染帧调用。
func VolumeCapacityAtRoot(path string) (free, total uint64, ok bool) {
	infos := volumeInfos.Load()
	if infos == nil || path == "" {
		return 0, 0, false
	}
	info, ok := (*infos)[volumeKey(path)]
	if !ok || info.total == 0 {
		return 0, 0, false
	}
	return info.free, info.total, true
}

// volumeKey 归一化卷根路径作为缓存键：
// Windows 盘符统一为大写并保留分隔符，使用户手输的 "c:\" 与枚举到的 "C:\" 命中同一条缓存；
// 其他平台 filepath.VolumeName 为空，等价于仅做 CleanPath。
func volumeKey(path string) string {
	clean := CleanPath(path)
	if vol := filepath.VolumeName(clean); vol != "" {
		return strings.ToUpper(vol) + strings.TrimPrefix(clean, vol)
	}
	return clean
}

// SetFileIconHandler 允许入口层注入宿主框架原生文件图标实现（如 mygo.Shell.FileIcon）。
// Windows 下注入的函数会被包装：调用线程会临时锁定并初始化 COM STA，
// 使 IShellItemImageFactory 等 Shell 图标接口可安全地在后台 worker 中使用。
func SetFileIconHandler(fn func(path string, size int) ([]byte, error)) {
	fileIconMu.Lock()
	fileIconFn = wrapFileIcon(fn)
	fileIconMu.Unlock()
}

// UsesNativeExecutableIcon 返回当前平台是否应使用系统原生图标展示该扩展名。
// Windows 下 .exe/.msi 由 Shell 提供内嵌图标；其他平台保持应用内的语义图标。
func UsesNativeExecutableIcon(ext string) bool {
	return usesNativeExecutableIconPlatform(ext)
}

// HasFileIconHandler 返回是否已注册原生文件图标处理器，便于渲染层快速跳过无效异步请求。
func HasFileIconHandler() bool {
	fileIconMu.RLock()
	ok := fileIconFn != nil
	fileIconMu.RUnlock()
	return ok
}

// FileIcon 获取指定路径（如 macOS .app 应用包、Windows .exe/.msi）的原生 PNG 图标字节流，
// 应在后台 worker 中调用。Windows 下网络盘/UNC 共享会直接返回错误，由调用方回退应用内图标。
func FileIcon(path string, size int) ([]byte, error) {
	fileIconMu.RLock()
	fn := fileIconFn
	fileIconMu.RUnlock()
	if fn == nil {
		return nil, ErrFileIconUnsupported
	}
	return fn(path, size)
}

// SetTypeIconHandler 允许入口层注入宿主框架的「按扩展名取图标」实现（如 mygo.Shell.TypeIcon）。
// 该通道不依赖真实文件：macOS 由 LaunchServices 解析该类型的默认打开程序并返回其文档图标，
// 因此按扩展名缓存一次即可让同类型文件复用，避免大目录逐文件调用。
// Windows 下同样需要 COM STA，复用 wrapFileIcon 相同的线程包装。
func SetTypeIconHandler(fn func(ext string, size int) ([]byte, error)) {
	typeIconMu.Lock()
	typeIconFn = wrapTypeIcon(fn)
	typeIconMu.Unlock()
}

// HasTypeIconHandler 返回是否已注册按扩展名取图标的处理器。
func HasTypeIconHandler() bool {
	typeIconMu.RLock()
	ok := typeIconFn != nil
	typeIconMu.RUnlock()
	return ok
}

// HasIconHandler 返回是否至少注入了文件图标或类型图标处理器，
// 便于渲染层一次性快速跳过无效的异步图标请求。
func HasIconHandler() bool {
	return HasFileIconHandler() || HasTypeIconHandler()
}

// TypeIcon 获取指定扩展名（不含点）对应的原生 PNG 文档图标字节流，
// 不含真实文件路径，可在后台 worker 中安全调用。
func TypeIcon(ext string, size int) ([]byte, error) {
	typeIconMu.RLock()
	fn := typeIconFn
	typeIconMu.RUnlock()
	if fn == nil {
		return nil, ErrTypeIconUnsupported
	}
	return fn(ext, size)
}

// Volume 描述系统中的一个磁盘卷或盘符（macOS 卷 / Windows 盘符）。
type Volume struct {
	ID        string
	Name      string
	Path      string
	Ejectable bool // 是否支持弹出（如 macOS 挂载的 DMG 镜像、U 盘或外置磁盘）
	// TotalBytes / FreeBytes 是卷的总容量与当前用户可用空间；0 表示未知。
	// 只有本地文件系统会填充（网络卷、光驱、未就绪介质一律留 0），
	// 侧边栏据此决定是否显示容量，避免对可能失联的网络盘发起阻塞查询。
	TotalBytes uint64
	FreeBytes  uint64
}

// HomeDir 返回当前用户主目录；获取失败时回退至系统根目录。
func HomeDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return RootDir()
	}
	return filepath.Clean(home)
}

// SetTrashDirHandler 允许测试注入自定义废纸篓目录路径（如临时目录或 VirtualTrashPath），避免触碰真实 ~/.Trash。
func SetTrashDirHandler(fn func() string) {
	trashDirMu.Lock()
	trashDirFn = fn
	trashDirMu.Unlock()
}

// TrashDir 返回当前平台的系统废纸篓/回收站入口路径（macOS 为 ~/.Trash，Windows 为 VirtualTrashPath）。
func TrashDir() string {
	trashDirMu.RLock()
	fn := trashDirFn
	trashDirMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return trashDirPlatform()
}

// IsVirtualTrash 判断路径是否为应用内虚拟回收站路径（如 Windows 跨盘聚合回收站）。
func IsVirtualTrash(path string) bool {
	return strings.TrimSpace(path) == VirtualTrashPath
}

// IsRecentPath 判断路径是否为应用内「最近打开」虚拟视图路径。
func IsRecentPath(path string) bool {
	return strings.TrimSpace(path) == VirtualRecentPath
}

// IsVirtualPath 判断路径是否为应用内虚拟协议路径（如虚拟回收站、最近打开）。
func IsVirtualPath(path string) bool {
	s := strings.TrimSpace(path)
	return s == VirtualTrashPath || s == VirtualRecentPath
}

// IsTrashPath 判断路径是否对应当前平台的系统废纸篓/回收站。
func IsTrashPath(path string) bool {
	if IsVirtualTrash(path) {
		return true
	}
	dir := TrashDir()
	if dir == "" || IsVirtualTrash(dir) {
		return false
	}
	return CleanPath(path) == CleanPath(dir)
}

// SetOpenTrashExternalHandler 允许测试注入外部系统废纸篓/回收站打开处理器。
func SetOpenTrashExternalHandler(fn func() error) {
	openTrashExtMu.Lock()
	openTrashExtFn = fn
	openTrashExtMu.Unlock()
}

// OpenTrashExternal 调用系统文件管理器（macOS 访达 / Windows 资源管理器）打开废纸篓/回收站。
func OpenTrashExternal() error {
	openTrashExtMu.RLock()
	fn := openTrashExtFn
	openTrashExtMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return openTrashExternalPlatform()
}

// SetOpenFullDiskAccessHandler 允许测试注入系统「完全磁盘访问权限」设置跳转处理器。
func SetOpenFullDiskAccessHandler(fn func() error) {
	openFDAMu.Lock()
	openFDAFn = fn
	openFDAMu.Unlock()
}

// OpenFullDiskAccessSettings 打开系统「隐私与安全性 → 完全磁盘访问权限」设置页（仅 macOS 生效）。
func OpenFullDiskAccessSettings() error {
	openFDAMu.RLock()
	fn := openFDAFn
	openFDAMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return openFullDiskAccessPlatform()
}

// SetOpenDefaultHandler 允许测试注入「系统默认程序打开」处理器，避免单测真正拉起外部应用。
func SetOpenDefaultHandler(fn func(path string) error) {
	openDefaultMu.Lock()
	openDefaultFn = fn
	openDefaultMu.Unlock()
}

// OpenDefault 使用当前操作系统的默认关联程序打开指定文件或目录。
func OpenDefault(path string) error {
	openDefaultMu.RLock()
	fn := openDefaultFn
	openDefaultMu.RUnlock()
	if fn != nil {
		return fn(path)
	}
	return openDefaultPlatform(path)
}

// CleanPath 规范化路径，同时保护应用内虚拟协议路径不被 filepath.Clean 破坏协议双斜杠。
func CleanPath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if s == VirtualTrashPath || s == VirtualRecentPath {
		return s
	}
	return filepath.Clean(s)
}

// ExpandPath 规范化用户输入路径，支持 "~" 与 "~/..." 展开为主目录，并保留应用内虚拟协议路径。
func ExpandPath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if s == VirtualTrashPath || s == VirtualRecentPath {
		return s
	}
	if s == "~" {
		return HomeDir()
	}
	if strings.HasPrefix(s, "~/") || strings.HasPrefix(s, `~\`) {
		return filepath.Clean(filepath.Join(HomeDir(), s[2:]))
	}
	return filepath.Clean(s)
}
