//go:build darwin

package platform

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// macOS 接管访达打开的两个系统开关：
//  1. 默认文件夹处理器（public.folder）：优先通过 macOS 12+ 的
//     NSWorkspace.setDefaultApplicationAtURL:toOpenContentType:completionHandler: 写入
//     （失败时回退到旧 LaunchServices C API LSSetDefaultRoleHandlerForContentType）——
//     覆盖 `open <dir>`、双击文件夹、解压后打开等「打开文件夹」路径；
//  2. 全局偏好 NSFileViewer —— 覆盖多数应用「在访达中显示 / Reveal in Finder」所走的
//     NSWorkspace 文件查看器 API（需配合 Info.plist 的 AllFiles 通配声明才能接收非目录文件），
//     需重启相关应用后生效。
//
// 两者缺一不可：只设默认文件夹处理器时 Reveal 仍进访达，只设 NSFileViewer 时打开文件夹仍进访达。
const (
	folderContentType = "public.folder"
	finderBundleID    = "com.apple.finder"
	finderAppPath     = "/System/Library/CoreServices/Finder.app"
	nsFileViewerKey   = "NSFileViewer"

	// CoreFoundation 的 CFStringEncoding 与 LaunchServices 的角色掩码常量。
	cfStringEncodingUTF8 = 0x08000100
	lsRolesAll           = 0xFFFFFFFF

	// macOS NSUserCancelledError（NSCocoaErrorDomain code 3072）与只读挂载标记 MNT_RDONLY。
	nsCocoaErrorDomain   = "NSCocoaErrorDomain"
	nsUserCancelledError = 3072
	mntReadOnly          = 0x00000001

	// NSWorkspace 异步设置默认应用等待超时（需留足用户点击系统授权弹窗的时间）。
	workspaceSetDefaultTimeout = 2 * time.Minute

	coreFoundationPath = "/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation"
	launchServicesPath = "/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/LaunchServices"
	appKitPath         = "/System/Library/Frameworks/AppKit.framework/AppKit"
	utTypePath         = "/System/Library/Frameworks/UniformTypeIdentifiers.framework/UniformTypeIdentifiers"
	libObjcPath        = "/usr/lib/libobjc.A.dylib"
	lsRegisterPath     = "/System/Library/Frameworks/CoreServices.framework/Versions/A/Frameworks/LaunchServices.framework/Versions/A/Support/lsregister"
	defaultsBinPath    = "/usr/bin/defaults"
)

type objcAutoreleasePoolAPI struct {
	push    func() uintptr
	pop     func(pool uintptr)
	clsPool objc.Class
	selNew  objc.SEL
	selDrn  objc.SEL
}

var objcAutoreleasePoolOnce = sync.OnceValue(func() *objcAutoreleasePoolAPI {
	api := &objcAutoreleasePoolAPI{}
	if lib, err := purego.Dlopen(libObjcPath, purego.RTLD_LAZY); err == nil {
		if _, err1 := purego.Dlsym(lib, "objc_autoreleasePoolPush"); err1 == nil {
			if _, err2 := purego.Dlsym(lib, "objc_autoreleasePoolPop"); err2 == nil {
				purego.RegisterLibFunc(&api.push, lib, "objc_autoreleasePoolPush")
				purego.RegisterLibFunc(&api.pop, lib, "objc_autoreleasePoolPop")
				return api
			}
		}
	}
	api.clsPool = objc.GetClass("NSAutoreleasePool")
	api.selNew = objc.RegisterName("new")
	api.selDrn = objc.RegisterName("drain")
	return api
})

// withAutoreleasePool 在锁定当前 OS 线程的前提下建立并销毁 Objective-C 自动释放池。
// macOS 的 AutoreleasePoolPage 严格绑定在线程局部存储（TLS）上，Go 协程在未 LockOSThread 时
// 若在 push/pop 之间因系统调用或调度切换了 OS 线程，会触发 libobjc AutoreleasePoolPage::pop 段错误。
// 调用方应保持 fn 尽量短小，只包含纯 ObjC 调用，避免在锁线程期间做阻塞等待或 Go 文件 I/O。
func withAutoreleasePool(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	api := objcAutoreleasePoolOnce()
	if api.push != nil && api.pop != nil {
		pool := api.push()
		defer api.pop(pool)
		fn()
		return
	}
	if api.clsPool != 0 {
		pool := objc.ID(api.clsPool).Send(api.selNew)
		defer pool.Send(api.selDrn)
	}
	fn()
}

var errNotAppBundle = errors.New("not running inside an .app bundle")

// launchServicesAPI 通过 purego 动态绑定 CoreFoundation / LaunchServices 的少量 C 接口，
// 保持「纯 Go、零 CGO」约束（purego 已在 MyGo 依赖树中，无新增运行时依赖）。
type launchServicesAPI struct {
	createString func(allocator uintptr, cString *byte, encoding uint32) uintptr
	releaseRef   func(ref uintptr)
	getCString   func(ref uintptr, buffer *byte, bufferSize int64, encoding uint32) uint8
	setRole      func(contentType uintptr, roles uint32, handler uintptr) int32
	copyRole     func(contentType uintptr, roles uint32) uintptr
}

var launchServicesOnce = sync.OnceValues(func() (*launchServicesAPI, error) {
	cf, err := purego.Dlopen(coreFoundationPath, purego.RTLD_LAZY)
	if err != nil {
		return nil, fmt.Errorf("load CoreFoundation: %w", err)
	}
	ls, err := purego.Dlopen(launchServicesPath, purego.RTLD_LAZY)
	if err != nil {
		return nil, fmt.Errorf("load LaunchServices: %w", err)
	}
	var api launchServicesAPI
	purego.RegisterLibFunc(&api.createString, cf, "CFStringCreateWithCString")
	purego.RegisterLibFunc(&api.releaseRef, cf, "CFRelease")
	purego.RegisterLibFunc(&api.getCString, cf, "CFStringGetCString")
	purego.RegisterLibFunc(&api.setRole, ls, "LSSetDefaultRoleHandlerForContentType")
	purego.RegisterLibFunc(&api.copyRole, ls, "LSCopyDefaultRoleHandlerForContentType")
	return &api, nil
})

// cfString 创建 UTF-8 的 CFStringRef（与 NSString toll-free bridged），调用方负责通过 releaseRef 释放。
func (api *launchServicesAPI) cfString(s string) (uintptr, error) {
	cStr, err := syscall.BytePtrFromString(s)
	if err != nil {
		return 0, err
	}
	ref := api.createString(0, cStr, cfStringEncodingUTF8)
	if ref == 0 {
		return 0, fmt.Errorf("CFStringCreateWithCString(%q) failed", s)
	}
	return ref, nil
}

// goString 读取 CFStringRef / NSString（toll-free bridged）为 UTF-8 字符串，无需 unsafe 指针操作。
func (api *launchServicesAPI) goString(ref uintptr) string {
	if ref == 0 {
		return ""
	}
	buf := make([]byte, 1024)
	if api.getCString(ref, &buf[0], int64(len(buf)), cfStringEncodingUTF8) == 0 {
		return ""
	}
	if i := bytes.IndexByte(buf, 0); i >= 0 {
		buf = buf[:i]
	}
	return string(buf)
}

// setDefaultHandler 通过旧 LaunchServices C 接口切换 contentType 的默认处理器（OSStatus 为 0 表示成功）。
func (api *launchServicesAPI) setDefaultHandler(contentType, bundleID string) error {
	uti, err := api.cfString(contentType)
	if err != nil {
		return err
	}
	defer api.releaseRef(uti)
	handler, err := api.cfString(bundleID)
	if err != nil {
		return err
	}
	defer api.releaseRef(handler)
	if status := api.setRole(uti, lsRolesAll, handler); status != 0 {
		return fmt.Errorf("LSSetDefaultRoleHandlerForContentType(%s): OSStatus %d", contentType, status)
	}
	return nil
}

// defaultHandler 通过旧 LaunchServices C 接口读取 contentType 当前的默认处理器 bundle ID。
func (api *launchServicesAPI) defaultHandler(contentType string) (string, error) {
	uti, err := api.cfString(contentType)
	if err != nil {
		return "", err
	}
	defer api.releaseRef(uti)
	ref := api.copyRole(uti, lsRolesAll)
	if ref == 0 {
		return "", nil
	}
	defer api.releaseRef(ref)
	return api.goString(ref), nil
}

// workspaceTakeOverAPI 封装 macOS 12+ 的 NSWorkspace + UniformTypeIdentifiers 默认应用读写接口。
// 相比已废弃的 LSSetDefaultRoleHandlerForContentType，新接口直接按 .app 包 URL 绑定，
// 在较新 macOS（含 macOS 26）上兼容性更好，并能在系统需要时走原生授权流程。
type workspaceTakeOverAPI struct {
	clsWorkspace objc.Class
	clsURL       objc.Class
	clsBundle    objc.Class
	clsUTType    objc.Class

	selSharedWorkspace      objc.SEL
	selRespondsToSelector   objc.SEL
	selFileURLWithPath      objc.SEL
	selTypeWithIdentifier   objc.SEL
	selSetDefaultApp        objc.SEL
	selURLForAppToOpen      objc.SEL
	selBundleWithURL        objc.SEL
	selBundleIdentifier     objc.SEL
	selDomain               objc.SEL
	selCode                 objc.SEL
	selLocalizedDescription objc.SEL
}

var workspaceTakeOverOnce = sync.OnceValues(func() (*workspaceTakeOverAPI, error) {
	if _, err := purego.Dlopen(appKitPath, purego.RTLD_LAZY); err != nil {
		return nil, fmt.Errorf("load AppKit: %w", err)
	}
	if _, err := purego.Dlopen(utTypePath, purego.RTLD_LAZY); err != nil {
		return nil, fmt.Errorf("load UniformTypeIdentifiers: %w", err)
	}
	api := &workspaceTakeOverAPI{
		clsWorkspace:            objc.GetClass("NSWorkspace"),
		clsURL:                  objc.GetClass("NSURL"),
		clsBundle:               objc.GetClass("NSBundle"),
		clsUTType:               objc.GetClass("UTType"),
		selSharedWorkspace:      objc.RegisterName("sharedWorkspace"),
		selRespondsToSelector:   objc.RegisterName("respondsToSelector:"),
		selFileURLWithPath:      objc.RegisterName("fileURLWithPath:"),
		selTypeWithIdentifier:   objc.RegisterName("typeWithIdentifier:"),
		selSetDefaultApp:        objc.RegisterName("setDefaultApplicationAtURL:toOpenContentType:completionHandler:"),
		selURLForAppToOpen:      objc.RegisterName("URLForApplicationToOpenContentType:"),
		selBundleWithURL:        objc.RegisterName("bundleWithURL:"),
		selBundleIdentifier:     objc.RegisterName("bundleIdentifier"),
		selDomain:               objc.RegisterName("domain"),
		selCode:                 objc.RegisterName("code"),
		selLocalizedDescription: objc.RegisterName("localizedDescription"),
	}
	if api.clsWorkspace == 0 || api.clsURL == 0 || api.clsBundle == 0 || api.clsUTType == 0 {
		return nil, errors.New("NSWorkspace / UTType classes unavailable")
	}
	return api, nil
})

func (w *workspaceTakeOverAPI) decodeNSError(ls *launchServicesAPI, nsErr objc.ID) error {
	if nsErr == 0 {
		return nil
	}
	domain := ls.goString(uintptr(nsErr.Send(w.selDomain)))
	code := int64(int(nsErr.Send(w.selCode)))
	if domain == nsCocoaErrorDomain && code == nsUserCancelledError {
		return ErrSystemFileViewerCancelled
	}
	desc := ls.goString(uintptr(nsErr.Send(w.selLocalizedDescription)))
	if desc != "" {
		return fmt.Errorf("NSWorkspace setDefaultApplication(%s): %s (%s %d)", folderContentType, desc, domain, code)
	}
	return fmt.Errorf("NSWorkspace setDefaultApplication(%s): %s %d", folderContentType, domain, code)
}

// setDefaultHandler 通过 NSWorkspace.setDefaultApplicationAtURL:toOpenContentType:completionHandler:
// 切换 contentType 的默认应用，等待系统回调结束（含可能的系统授权确认）。
func (w *workspaceTakeOverAPI) setDefaultHandler(ls *launchServicesAPI, contentType, appPath string) error {
	done := make(chan error, 1)
	var once sync.Once
	blk := objc.NewBlock(func(_ objc.Block, nsErr objc.ID) {
		var cbErr error
		if nsErr != 0 {
			// 回调可能运行在 GCD 后台队列，在锁定线程的独立 autorelease pool 内读取 NSError。
			withAutoreleasePool(func() {
				cbErr = w.decodeNSError(ls, nsErr)
			})
		}
		once.Do(func() { done <- cbErr })
	})
	defer blk.Release()

	var startErr error
	// 仅把发起 ObjC 异步调用的短窗口放进 autorelease pool；
	// 严禁在持有 pool 或 LockOSThread 时阻塞等待 channel。
	withAutoreleasePool(func() {
		ws := objc.ID(w.clsWorkspace).Send(w.selSharedWorkspace)
		if ws == 0 || uint8(ws.Send(w.selRespondsToSelector, w.selSetDefaultApp)) == 0 {
			startErr = errors.New("NSWorkspace setDefaultApplicationAtURL:toOpenContentType:completionHandler: unavailable")
			return
		}

		pathCF, err := ls.cfString(appPath)
		if err != nil {
			startErr = err
			return
		}
		defer ls.releaseRef(pathCF)

		utiCF, err := ls.cfString(contentType)
		if err != nil {
			startErr = err
			return
		}
		defer ls.releaseRef(utiCF)

		appURL := objc.ID(w.clsURL).Send(w.selFileURLWithPath, objc.ID(pathCF))
		utType := objc.ID(w.clsUTType).Send(w.selTypeWithIdentifier, objc.ID(utiCF))
		if appURL == 0 || utType == 0 {
			startErr = fmt.Errorf("NSWorkspace invalid URL or UTType for %s", contentType)
			return
		}
		ws.Send(w.selSetDefaultApp, appURL, utType, blk)
	})
	if startErr != nil {
		return startErr
	}

	select {
	case err := <-done:
		return err
	case <-time.After(workspaceSetDefaultTimeout):
		return fmt.Errorf("NSWorkspace setDefaultApplication(%s) timed out", contentType)
	}
}

// defaultHandler 通过 NSWorkspace.URLForApplicationToOpenContentType: 读取当前默认应用的 bundle ID。
func (w *workspaceTakeOverAPI) defaultHandler(ls *launchServicesAPI, contentType string) (string, error) {
	var (
		bundleID string
		retErr   error
	)
	withAutoreleasePool(func() {
		ws := objc.ID(w.clsWorkspace).Send(w.selSharedWorkspace)
		if ws == 0 || uint8(ws.Send(w.selRespondsToSelector, w.selURLForAppToOpen)) == 0 {
			return
		}
		utiCF, err := ls.cfString(contentType)
		if err != nil {
			retErr = err
			return
		}
		defer ls.releaseRef(utiCF)

		utType := objc.ID(w.clsUTType).Send(w.selTypeWithIdentifier, objc.ID(utiCF))
		if utType == 0 {
			return
		}
		appURL := ws.Send(w.selURLForAppToOpen, utType)
		if appURL == 0 {
			return
		}
		bundle := objc.ID(w.clsBundle).Send(w.selBundleWithURL, appURL)
		if bundle == 0 {
			return
		}
		bundleID = ls.goString(uintptr(bundle.Send(w.selBundleIdentifier)))
	})
	return bundleID, retErr
}

// runningAppBundlePath 返回当前进程所属的 .app 包路径；非包内运行时返回空字符串。
func runningAppBundlePath() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return ""
	}
	return appBundlePathFromExecutable(exe)
}

func appBundlePathFromExecutable(exe string) string {
	dir := filepath.Dir(exe)
	for depth := 0; depth < 8; depth++ {
		if strings.HasSuffix(dir, ".app") {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

// isTranslocatedBundlePath 判断应用是否运行在 macOS Gatekeeper 的 App Translocation 临时只读目录中。
func isTranslocatedBundlePath(appPath string) bool {
	return strings.Contains(appPath, "/AppTranslocation/")
}

// isReadOnlyMountedBundle 判断应用是否直接从只读挂载卷（例如尚未拷贝的 .dmg 镜像）启动；
// 外接可写磁盘（/Volumes/SSD/...）不会被误判。
func isReadOnlyMountedBundle(appPath string) bool {
	if !strings.HasPrefix(appPath, "/Volumes/") {
		return false
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(appPath, &st); err != nil {
		return false
	}
	return st.Flags&mntReadOnly != 0
}

// plistString 从 XML 格式的 Info.plist 中提取顶层字符串值。
// 仅用于读取本应用自身包信息，键值紧随 <key> 之后，无需完整 plist 解析器。
func plistString(raw, key string) string {
	marker := "<key>" + key + "</key>"
	i := strings.Index(raw, marker)
	if i < 0 {
		return ""
	}
	rest := raw[i+len(marker):]
	open := strings.Index(rest, "<string>")
	end := strings.Index(rest, "</string>")
	if open < 0 || end < 0 || open > end {
		return ""
	}
	return strings.TrimSpace(rest[open+len("<string>") : end])
}

// runningBundleIdentifier 读取当前运行包 Info.plist 的 CFBundleIdentifier。
// dev 构建（go tool mygo dev）的标识符带 .dev 后缀，因此不硬编码，始终以实际包为准。
var runningBundleIdentifier = sync.OnceValues(func() (string, error) {
	app := runningAppBundlePath()
	if app == "" {
		return "", errNotAppBundle
	}
	raw, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		return "", err
	}
	id := plistString(string(raw), "CFBundleIdentifier")
	if id == "" {
		return "", errNotAppBundle
	}
	return id, nil
})

// refreshLaunchServicesRegistration 主动让 LaunchServices 重新登记当前 .app 包。
// 应用升级更新 Info.plist（如新增 AllFiles 声明）或首次安装后，强制刷新可避免命中旧缓存。
func refreshLaunchServicesRegistration(appPath string) {
	if appPath == "" {
		return
	}
	_ = exec.Command(lsRegisterPath, "-f", appPath).Run()
}

// setGlobalFileViewer 写入/清除全局 NSFileViewer 偏好（多数应用 Reveal in Finder 的入口）。
func setGlobalFileViewer(bundleID string) error {
	return exec.Command(defaultsBinPath, "write", "-g", nsFileViewerKey, "-string", bundleID).Run()
}

// globalFileViewer 读取当前全局 NSFileViewer（未设置时返回空字符串）。
func globalFileViewer() string {
	out, err := exec.Command(defaultsBinPath, "read", "-g", nsFileViewerKey).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func clearGlobalFileViewer() {
	// 键不存在时 defaults delete 返回非零，属正常情况，忽略即可。
	_ = exec.Command(defaultsBinPath, "delete", "-g", nsFileViewerKey).Run()
}

// setDefaultFolderHandler 切换 public.folder 的默认处理器：
// 优先使用 macOS 12+ 的 NSWorkspace 现代 API；非用户取消失败时回退到旧 LaunchServices C API。
func setDefaultFolderHandler(ls *launchServicesAPI, targetAppPath, targetBundleID string) error {
	var wsErr error
	if ws, err := workspaceTakeOverOnce(); err == nil {
		wsErr = ws.setDefaultHandler(ls, folderContentType, targetAppPath)
		if wsErr == nil || errors.Is(wsErr, ErrSystemFileViewerCancelled) {
			return wsErr
		}
	} else {
		wsErr = err
	}
	if lsErr := ls.setDefaultHandler(folderContentType, targetBundleID); lsErr != nil {
		if wsErr != nil {
			return fmt.Errorf("%v; fallback: %w", wsErr, lsErr)
		}
		return lsErr
	}
	return nil
}

// currentDefaultFolderHandler 读取当前系统对 public.folder 的默认处理器 bundle ID。
func currentDefaultFolderHandler(ls *launchServicesAPI) (string, error) {
	if ws, err := workspaceTakeOverOnce(); err == nil {
		if id, err := ws.defaultHandler(ls, folderContentType); err == nil && id != "" {
			return id, nil
		}
	}
	return ls.defaultHandler(folderContentType)
}

func systemFileViewerSupportedPlatform() bool {
	_, err := runningBundleIdentifier()
	return err == nil
}

func setSystemFileViewerTakenOverPlatform(enable bool) error {
	id, err := runningBundleIdentifier()
	if err != nil {
		return ErrSystemFileViewerUnsupported
	}
	app := runningAppBundlePath()
	if enable && (isTranslocatedBundlePath(app) || isReadOnlyMountedBundle(app)) {
		return ErrSystemFileViewerNotInstalled
	}
	ls, err := launchServicesOnce()
	if err != nil {
		return err
	}

	targetApp := finderAppPath
	targetBundle := finderBundleID
	if enable {
		targetApp = app
		targetBundle = id
		// 开启前主动刷新本包在 LaunchServices 中的声明，避免升级后残留旧 Info.plist 缓存。
		refreshLaunchServicesRegistration(app)
	}

	if err := setDefaultFolderHandler(ls, targetApp, targetBundle); err != nil {
		return err
	}

	if enable {
		if err := setGlobalFileViewer(id); err != nil {
			// 全局偏好写入失败时回滚文件夹默认处理器，避免两个通道状态不一致。
			_ = setDefaultFolderHandler(ls, finderAppPath, finderBundleID)
			return err
		}
		return nil
	}
	clearGlobalFileViewer()
	return nil
}

func isSystemFileViewerTakenOverPlatform() (bool, error) {
	id, err := runningBundleIdentifier()
	if err != nil {
		return false, ErrSystemFileViewerUnsupported
	}
	ls, err := launchServicesOnce()
	if err != nil {
		return false, err
	}
	current, err := currentDefaultFolderHandler(ls)
	if err != nil {
		return false, err
	}
	if !strings.EqualFold(current, id) {
		return false, nil
	}
	// 两个通道都要指向本应用才算完整接管：用户可能随后又被其他文件管理器改写全局 NSFileViewer。
	return strings.EqualFold(globalFileViewer(), id), nil
}
