//go:build darwin

package platform

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/ebitengine/purego"
)

// macOS 接管访达打开的两个系统开关：
//  1. LaunchServices 把「public.folder」的默认处理器指向本应用 —— 覆盖 `open <dir>`、
//     双击文件夹、解压后打开等「打开文件夹」路径，改写后立即生效（等价于访达「显示简介 → 全部更改」）；
//  2. 全局偏好 NSFileViewer —— 覆盖多数应用「在访达中显示 / Reveal in Finder」所走的
//     NSWorkspace 文件查看器 API，需重启相关应用后生效。
//
// 两者缺一不可：只设 LaunchServices 时 Reveal 仍进访达，只设 NSFileViewer 时打开文件夹仍进访达。
const (
	folderContentType = "public.folder"
	finderBundleID    = "com.apple.finder"
	nsFileViewerKey   = "NSFileViewer"

	// CoreFoundation 的 CFStringEncoding 与 LaunchServices 的角色掩码常量。
	cfStringEncodingUTF8 = 0x08000100
	lsRolesAll           = 0xFFFFFFFF

	coreFoundationPath = "/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation"
	launchServicesPath = "/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/LaunchServices"
	lsRegisterPath     = "/System/Library/Frameworks/CoreServices.framework/Versions/A/Frameworks/LaunchServices.framework/Versions/A/Support/lsregister"
	defaultsBinPath    = "/usr/bin/defaults"
)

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

// cfString 创建 UTF-8 的 CFStringRef，调用方负责通过 releaseRef 释放。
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

// setDefaultHandler 将 contentType 的默认处理器切换为 bundleID（OSStatus 为 0 表示成功）。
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

// defaultHandler 读取 contentType 当前的默认处理器 bundle ID。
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
	buf := make([]byte, 512)
	if api.getCString(ref, &buf[0], int64(len(buf)), cfStringEncodingUTF8) == 0 {
		return "", nil
	}
	if i := bytes.IndexByte(buf, 0); i >= 0 {
		buf = buf[:i]
	}
	return string(buf), nil
}

// runningAppBundlePath 返回当前进程所属的 .app 包路径；非包内运行时返回空字符串。
func runningAppBundlePath() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return ""
	}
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

// refreshLaunchServicesRegistration 主动让 LaunchServices 重新登记本应用包。
// 首次安装或包更新后，系统可能尚未完成登记，此时设置默认处理器会返回错误。
func refreshLaunchServicesRegistration() {
	app := runningAppBundlePath()
	if app == "" {
		return
	}
	_ = exec.Command(lsRegisterPath, "-f", app).Run()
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

func systemFileViewerSupportedPlatform() bool {
	_, err := runningBundleIdentifier()
	return err == nil
}

func setSystemFileViewerTakenOverPlatform(enable bool) error {
	id, err := runningBundleIdentifier()
	if err != nil {
		return ErrSystemFileViewerUnsupported
	}
	api, err := launchServicesOnce()
	if err != nil {
		return err
	}

	target := finderBundleID
	if enable {
		target = id
	}
	if err := api.setDefaultHandler(folderContentType, target); err != nil {
		if !enable {
			return err
		}
		// 首次接管：确保系统已登记本应用后重试一次
		refreshLaunchServicesRegistration()
		if retryErr := api.setDefaultHandler(folderContentType, target); retryErr != nil {
			return retryErr
		}
	}

	if enable {
		if err := setGlobalFileViewer(id); err != nil {
			// 全局偏好写入失败时回滚 LaunchServices 绑定，避免两个通道状态不一致
			_ = api.setDefaultHandler(folderContentType, finderBundleID)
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
	api, err := launchServicesOnce()
	if err != nil {
		return false, err
	}
	current, err := api.defaultHandler(folderContentType)
	if err != nil {
		return false, err
	}
	if !strings.EqualFold(current, id) {
		return false, nil
	}
	// 两个通道都要指向本应用才算完整接管：用户可能随后又被其他文件管理器改写全局 NSFileViewer
	return strings.EqualFold(globalFileViewer(), id), nil
}
