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
	"sort"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const (
	foundationPath    = "/System/Library/Frameworks/Foundation.framework/Foundation"
	nsModalResponseOK = 1
	utApplicationID   = "com.apple.application"
	utAppBundleID     = "com.apple.application-bundle"
)

// SupportsSystemOpenWithDialog macOS 使用应用内「打开方式」子菜单 + 原生 .app 选择器，不走独立系统弹窗。
func SupportsSystemOpenWithDialog() bool {
	return false
}

func showSystemOpenWithDialogPlatform(_ string) error {
	return fmt.Errorf("system open-with dialog is not used on macOS")
}

func openWithAppPlatform(filePath, appPath string) error {
	return exec.Command("open", "-a", appPath, filePath).Start()
}

func writeClipboardTextPlatform(text string) error {
	cmd := exec.Command("pbcopy")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

// listInstalledAppsPlatform 未注入 mygo.Shell.InstalledApps 时的轻量兜底：扫描标准应用目录中的 .app 应用包。
func listInstalledAppsPlatform() ([]InstalledApp, error) {
	roots := []string{
		"/Applications",
		"/System/Applications",
		"/System/Applications/Utilities",
		filepath.Join(HomeDir(), "Applications"),
	}
	seen := make(map[string]struct{}, 64)
	var apps []InstalledApp
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if !strings.HasSuffix(strings.ToLower(name), ".app") {
				continue
			}
			full := filepath.Join(root, name)
			if _, ok := seen[full]; ok {
				continue
			}
			seen[full] = struct{}{}
			display := strings.TrimSuffix(name, filepath.Ext(name))
			apps = append(apps, InstalledApp{
				Name: display,
				Path: full,
			})
		}
	}
	return apps, nil
}

// darwinOpenWithAPI 通过 purego 动态绑定 AppKit / Foundation / LaunchServices 接口，
// 在「纯 Go、零 CGO」约束下实现：
//  1. 查询系统 Launch Services 登记的可打开目标文件的全部应用与默认应用（对齐访达「打开方式」）；
//  2. 弹出原生 NSOpenPanel 选择应用程序，显式使用 UTType com.apple.application 过滤，
//     避免按扩展名 "app" 推导 UTType 时因默认要求符合 public.data 返回动态类型导致所有 .app 变灰。
type darwinOpenWithAPI struct {
	ls *launchServicesAPI

	// CoreFoundation / LaunchServices 辅助 C 函数（兼容 macOS 12 以下回退与长路径字符串读取）。
	cfStringGetLength  func(ref uintptr) int64
	cfStringMaxSize    func(length int64, encoding uint32) int64
	lsCopyAppURLs      func(inURL uintptr, roles uint32) uintptr
	lsCopyDefaultApp   func(inURL uintptr, roles uint32, outErr *uintptr) uintptr
	hasLSCopyAppURLs   bool
	hasLSCopyDefAppURL bool

	clsWorkspace   objc.Class
	clsFileManager objc.Class
	clsURL         objc.Class
	clsBundle      objc.Class
	clsArray       objc.Class
	clsUTType      objc.Class
	clsApp         objc.Class
	clsOpenPanel   objc.Class
	clsOpQueue     objc.Class
	clsThread      objc.Class

	selRetain                     objc.SEL
	selRelease                    objc.SEL
	selRespondsToSelector         objc.SEL
	selSharedWorkspace            objc.SEL
	selDefaultManager             objc.SEL
	selFileURLWithPath            objc.SEL
	selPath                       objc.SEL
	selDisplayNameAtPath          objc.SEL
	selBundleWithURL              objc.SEL
	selBundleIdentifier           objc.SEL
	selURLsForAppsToOpenURL       objc.SEL
	selURLForAppToOpenURL         objc.SEL
	selCount                      objc.SEL
	selObjectAtIndex              objc.SEL
	selArrayWithObject            objc.SEL
	selTypeWithIdentifier         objc.SEL
	selSharedApplication          objc.SEL
	selKeyWindow                  objc.SEL
	selMainWindow                 objc.SEL
	selIsVisible                  objc.SEL
	selActivateIgnoringOtherApps  objc.SEL
	selOpenPanel                  objc.SEL
	selSetTitle                   objc.SEL
	selSetCanChooseFiles          objc.SEL
	selSetCanChooseDirectories    objc.SEL
	selSetAllowsMultipleSelection objc.SEL
	selSetTreatsPackagesAsDirs    objc.SEL
	selSetDirectoryURL            objc.SEL
	selSetAllowedContentTypes     objc.SEL
	selSetAllowedFileTypes        objc.SEL
	selBeginSheetModal            objc.SEL
	selRunModal                   objc.SEL
	selURL                        objc.SEL
	selMainQueue                  objc.SEL
	selAddOperationWithBlock      objc.SEL
	selIsMainThread               objc.SEL
}

var darwinOpenWithOnce = sync.OnceValues(func() (*darwinOpenWithAPI, error) {
	ls, err := launchServicesOnce()
	if err != nil {
		return nil, err
	}
	cf, err := purego.Dlopen(coreFoundationPath, purego.RTLD_LAZY)
	if err != nil {
		return nil, fmt.Errorf("load CoreFoundation: %w", err)
	}
	lsLib, err := purego.Dlopen(launchServicesPath, purego.RTLD_LAZY)
	if err != nil {
		return nil, fmt.Errorf("load LaunchServices: %w", err)
	}
	if _, err := purego.Dlopen(foundationPath, purego.RTLD_LAZY); err != nil {
		return nil, fmt.Errorf("load Foundation: %w", err)
	}
	if _, err := purego.Dlopen(appKitPath, purego.RTLD_LAZY); err != nil {
		return nil, fmt.Errorf("load AppKit: %w", err)
	}
	// UniformTypeIdentifiers 自 macOS 11 起提供；旧系统加载失败时安全降级到 setAllowedFileTypes:。
	_, _ = purego.Dlopen(utTypePath, purego.RTLD_LAZY)

	api := &darwinOpenWithAPI{
		ls:                            ls,
		clsWorkspace:                  objc.GetClass("NSWorkspace"),
		clsFileManager:                objc.GetClass("NSFileManager"),
		clsURL:                        objc.GetClass("NSURL"),
		clsBundle:                     objc.GetClass("NSBundle"),
		clsArray:                      objc.GetClass("NSArray"),
		clsUTType:                     objc.GetClass("UTType"),
		clsApp:                        objc.GetClass("NSApplication"),
		clsOpenPanel:                  objc.GetClass("NSOpenPanel"),
		clsOpQueue:                    objc.GetClass("NSOperationQueue"),
		clsThread:                     objc.GetClass("NSThread"),
		selRetain:                     objc.RegisterName("retain"),
		selRelease:                    objc.RegisterName("release"),
		selRespondsToSelector:         objc.RegisterName("respondsToSelector:"),
		selSharedWorkspace:            objc.RegisterName("sharedWorkspace"),
		selDefaultManager:             objc.RegisterName("defaultManager"),
		selFileURLWithPath:            objc.RegisterName("fileURLWithPath:"),
		selPath:                       objc.RegisterName("path"),
		selDisplayNameAtPath:          objc.RegisterName("displayNameAtPath:"),
		selBundleWithURL:              objc.RegisterName("bundleWithURL:"),
		selBundleIdentifier:           objc.RegisterName("bundleIdentifier"),
		selURLsForAppsToOpenURL:       objc.RegisterName("URLsForApplicationsToOpenURL:"),
		selURLForAppToOpenURL:         objc.RegisterName("URLForApplicationToOpenURL:"),
		selCount:                      objc.RegisterName("count"),
		selObjectAtIndex:              objc.RegisterName("objectAtIndex:"),
		selArrayWithObject:            objc.RegisterName("arrayWithObject:"),
		selTypeWithIdentifier:         objc.RegisterName("typeWithIdentifier:"),
		selSharedApplication:          objc.RegisterName("sharedApplication"),
		selKeyWindow:                  objc.RegisterName("keyWindow"),
		selMainWindow:                 objc.RegisterName("mainWindow"),
		selIsVisible:                  objc.RegisterName("isVisible"),
		selActivateIgnoringOtherApps:  objc.RegisterName("activateIgnoringOtherApps:"),
		selOpenPanel:                  objc.RegisterName("openPanel"),
		selSetTitle:                   objc.RegisterName("setTitle:"),
		selSetCanChooseFiles:          objc.RegisterName("setCanChooseFiles:"),
		selSetCanChooseDirectories:    objc.RegisterName("setCanChooseDirectories:"),
		selSetAllowsMultipleSelection: objc.RegisterName("setAllowsMultipleSelection:"),
		selSetTreatsPackagesAsDirs:    objc.RegisterName("setTreatsFilePackagesAsDirectories:"),
		selSetDirectoryURL:            objc.RegisterName("setDirectoryURL:"),
		selSetAllowedContentTypes:     objc.RegisterName("setAllowedContentTypes:"),
		selSetAllowedFileTypes:        objc.RegisterName("setAllowedFileTypes:"),
		selBeginSheetModal:            objc.RegisterName("beginSheetModalForWindow:completionHandler:"),
		selRunModal:                   objc.RegisterName("runModal"),
		selURL:                        objc.RegisterName("URL"),
		selMainQueue:                  objc.RegisterName("mainQueue"),
		selAddOperationWithBlock:      objc.RegisterName("addOperationWithBlock:"),
		selIsMainThread:               objc.RegisterName("isMainThread"),
	}
	if api.clsWorkspace == 0 || api.clsFileManager == 0 || api.clsURL == 0 {
		return nil, errors.New("AppKit / Foundation classes unavailable")
	}

	purego.RegisterLibFunc(&api.cfStringGetLength, cf, "CFStringGetLength")
	purego.RegisterLibFunc(&api.cfStringMaxSize, cf, "CFStringGetMaximumSizeForEncoding")
	if _, err := purego.Dlsym(lsLib, "LSCopyApplicationURLsForURL"); err == nil {
		purego.RegisterLibFunc(&api.lsCopyAppURLs, lsLib, "LSCopyApplicationURLsForURL")
		api.hasLSCopyAppURLs = true
	}
	if _, err := purego.Dlsym(lsLib, "LSCopyDefaultApplicationURLForURL"); err == nil {
		purego.RegisterLibFunc(&api.lsCopyDefaultApp, lsLib, "LSCopyDefaultApplicationURLForURL")
		api.hasLSCopyDefAppURL = true
	}
	return api, nil
})

// goString 读取任意长度的 CFStringRef / NSString 为 Go UTF-8 字符串，避免长路径截断。
func (api *darwinOpenWithAPI) goString(ref uintptr) string {
	if ref == 0 {
		return ""
	}
	n := api.cfStringGetLength(ref)
	if n <= 0 {
		return ""
	}
	capBytes := api.cfStringMaxSize(n, cfStringEncodingUTF8) + 1
	if capBytes < 64 {
		capBytes = 64
	}
	buf := make([]byte, capBytes)
	if api.ls.getCString(ref, &buf[0], capBytes, cfStringEncodingUTF8) == 0 {
		return ""
	}
	if i := bytes.IndexByte(buf, 0); i >= 0 {
		buf = buf[:i]
	}
	return string(buf)
}

func (api *darwinOpenWithAPI) readAppFromURL(fm objc.ID, appURL objc.ID) (InstalledApp, bool) {
	if appURL == 0 {
		return InstalledApp{}, false
	}
	pathNS := appURL.Send(api.selPath)
	appPath := api.goString(uintptr(pathNS))
	if appPath == "" {
		return InstalledApp{}, false
	}
	name := ""
	if fm != 0 && pathNS != 0 {
		name = api.goString(uintptr(fm.Send(api.selDisplayNameAtPath, pathNS)))
	}
	name = trimAppSuffix(name)
	if name == "" {
		name = trimAppSuffix(filepath.Base(appPath))
	}
	bundleID := ""
	if api.clsBundle != 0 {
		if bundle := objc.ID(api.clsBundle).Send(api.selBundleWithURL, appURL); bundle != 0 {
			bundleID = api.goString(uintptr(bundle.Send(api.selBundleIdentifier)))
		}
	}
	return InstalledApp{
		Name: name,
		ID:   bundleID,
		Path: appPath,
	}, true
}

func trimAppSuffix(name string) string {
	if len(name) >= 4 && strings.EqualFold(name[len(name)-4:], ".app") {
		return name[:len(name)-4]
	}
	return name
}

// openWithAppsForFilePlatform 查询 macOS Launch Services 返回该文件全部可打开的应用与默认应用。
func openWithAppsForFilePlatform(filePath string) ([]InstalledApp, bool, error) {
	if filePath == "" {
		return nil, true, nil
	}
	api, err := darwinOpenWithOnce()
	if err != nil {
		return nil, false, err
	}

	var (
		raw        []InstalledApp
		defaultApp InstalledApp
		hasDefault bool
		queryErr   error
	)

	// 仅在锁定 OS 线程的自动释放池内执行 ObjC / Launch Services 查询；
	// 退出释放池并解锁 OS 线程后，再执行 os.Stat / EvalSymlinks 等纯 Go 文件系统清洗逻辑，
	// 防止 goroutine 跨 OS 线程迁移导致 AutoreleasePoolPage::pop 崩溃。
	withAutoreleasePool(func() {
		pathCF, cfErr := api.ls.cfString(filePath)
		if cfErr != nil {
			queryErr = cfErr
			return
		}
		defer api.ls.releaseRef(pathCF)

		fileURL := objc.ID(api.clsURL).Send(api.selFileURLWithPath, objc.ID(pathCF))
		if fileURL == 0 {
			return
		}

		ws := objc.ID(api.clsWorkspace).Send(api.selSharedWorkspace)
		fm := objc.ID(api.clsFileManager).Send(api.selDefaultManager)

		// 1. 读取该文件当前的系统默认打开方式（支持单文件绑定与全局类型绑定）
		if ws != 0 && uint8(ws.Send(api.selRespondsToSelector, api.selURLForAppToOpenURL)) != 0 {
			if defURL := ws.Send(api.selURLForAppToOpenURL, fileURL); defURL != 0 {
				defaultApp, hasDefault = api.readAppFromURL(fm, defURL)
			}
		} else if api.hasLSCopyDefAppURL {
			var lsErr uintptr
			if defRef := api.lsCopyDefaultApp(uintptr(fileURL), lsRolesAll, &lsErr); defRef != 0 {
				defaultApp, hasDefault = api.readAppFromURL(fm, objc.ID(defRef))
				api.ls.releaseRef(defRef)
			}
			if lsErr != 0 {
				api.ls.releaseRef(lsErr)
			}
		}

		// 2. 读取 Launch Services 登记的全部可打开应用列表
		if hasDefault {
			raw = append(raw, defaultApp)
		}
		var urlsArr objc.ID
		var releaseArr bool
		if ws != 0 && uint8(ws.Send(api.selRespondsToSelector, api.selURLsForAppsToOpenURL)) != 0 {
			urlsArr = ws.Send(api.selURLsForAppsToOpenURL, fileURL)
		} else if api.hasLSCopyAppURLs {
			if ref := api.lsCopyAppURLs(uintptr(fileURL), lsRolesAll); ref != 0 {
				urlsArr = objc.ID(ref)
				releaseArr = true
			}
		}
		if releaseArr {
			defer api.ls.releaseRef(uintptr(urlsArr))
		}
		if urlsArr != 0 {
			count := int(urlsArr.Send(api.selCount))
			for i := 0; i < count; i++ {
				u := urlsArr.Send(api.selObjectAtIndex, uintptr(i))
				if app, ok := api.readAppFromURL(fm, u); ok {
					raw = append(raw, app)
				}
			}
		}
	})
	if queryErr != nil {
		return nil, true, queryErr
	}
	if len(raw) == 0 {
		return nil, true, nil
	}

	selfID, _ := runningBundleIdentifier()
	selfPath := runningAppBundlePath()
	defaultPath := ""
	if hasDefault {
		defaultPath = defaultApp.Path
	}

	apps := normalizeDarwinOpenWithApps(raw, defaultPath, selfID, selfPath, darwinAppPathChecks{
		homeDir: HomeDir(),
		evalSym: filepath.EvalSymlinks,
		exists: func(p string) bool {
			_, statErr := os.Stat(p)
			return statErr == nil
		},
	})
	return apps, true, nil
}

type darwinAppPathChecks struct {
	homeDir string
	evalSym func(string) (string, error)
	exists  func(string) bool
}

// normalizeDarwinOpenWithApps 清洗、去重并排序 Launch Services 返回的应用列表：
//   - 过滤失效路径、回收站/Xcode 构建产物/AppTranslocation 中的残留副本；
//   - 排除 ZFM 自身（ZFM 为支持 Reveal in Finder 声明了通配 AllFiles，不应出现在普通文件的打开方式里）；
//   - 同实体（symlink 解析后路径相同）或同 Bundle ID 多副本仅保留一份（默认应用与标准安装目录优先）；
//   - 系统默认应用标记 IsDefault 并置顶，其余按本地化名称不区分大小写排序（与访达一致）。
func normalizeDarwinOpenWithApps(raw []InstalledApp, defaultPath, selfBundleID, selfAppPath string, chk darwinAppPathChecks) []InstalledApp {
	if len(raw) == 0 {
		return nil
	}
	resolve := func(p string) string {
		clean := filepath.Clean(p)
		if chk.evalSym != nil {
			if real, err := chk.evalSym(clean); err == nil && real != "" {
				return filepath.Clean(real)
			}
		}
		return clean
	}

	defaultReal := ""
	if defaultPath != "" {
		defaultReal = resolve(defaultPath)
	}
	selfReal := ""
	if selfAppPath != "" {
		selfReal = resolve(selfAppPath)
	}

	type candidate struct {
		app   InstalledApp
		real  string
		score int
	}

	byReal := make(map[string]candidate, len(raw))
	for _, a := range raw {
		if a.Path == "" || !strings.HasSuffix(strings.ToLower(a.Path), ".app") {
			continue
		}
		cleanPath := filepath.Clean(a.Path)
		if isIgnoredDarwinAppPath(cleanPath) {
			continue
		}
		if chk.exists != nil && !chk.exists(cleanPath) {
			continue
		}
		realPath := resolve(cleanPath)
		isDefault := defaultReal != "" && strings.EqualFold(realPath, defaultReal)
		if !isDefault && isSelfZFMApp(a.ID, realPath, selfBundleID, selfReal) {
			continue
		}
		name := trimAppSuffix(strings.TrimSpace(a.Name))
		if name == "" {
			name = trimAppSuffix(filepath.Base(cleanPath))
		}
		cand := candidate{
			app: InstalledApp{
				Name:      name,
				ID:        a.ID,
				Path:      cleanPath,
				IsDefault: isDefault,
			},
			real:  realPath,
			score: darwinAppPathPriority(cleanPath, chk.homeDir, isDefault),
		}
		key := strings.ToLower(realPath)
		if prev, ok := byReal[key]; !ok || cand.score > prev.score {
			byReal[key] = cand
		}
	}

	// 同 Bundle ID 多副本合并（例如系统里同时存在 /Applications/Foo.app 与备份盘里的旧版 Foo.app）。
	byID := make(map[string]candidate, len(byReal))
	var noID []candidate
	for _, c := range byReal {
		if c.app.ID == "" {
			noID = append(noID, c)
			continue
		}
		idKey := strings.ToLower(c.app.ID)
		if prev, ok := byID[idKey]; !ok || c.score > prev.score {
			byID[idKey] = c
		}
	}

	out := make([]InstalledApp, 0, len(byID)+len(noID))
	for _, c := range byID {
		out = append(out, c.app)
	}
	for _, c := range noID {
		out = append(out, c.app)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDefault != out[j].IsDefault {
			return out[i].IsDefault
		}
		ni := strings.ToLower(out[i].Name)
		nj := strings.ToLower(out[j].Name)
		if ni != nj {
			return ni < nj
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Path < out[j].Path
	})
	return out
}

func isIgnoredDarwinAppPath(p string) bool {
	return strings.Contains(p, "/.Trash/") ||
		strings.Contains(p, "/DerivedData/") ||
		strings.Contains(p, "/AppTranslocation/") ||
		strings.Contains(p, "/CoreSimulator/")
}

func isSelfZFMApp(bundleID, realPath, selfBundleID, selfRealPath string) bool {
	if selfBundleID != "" && bundleID != "" && strings.EqualFold(bundleID, selfBundleID) {
		return true
	}
	if selfRealPath != "" && realPath != "" && strings.EqualFold(realPath, selfRealPath) {
		return true
	}
	// 同时兜底过滤固定包名（例如 dev 构建运行时屏蔽正式版或反之）。
	return strings.EqualFold(bundleID, "org.xiaoz.zfm") || strings.EqualFold(bundleID, "org.xiaoz.zfm.dev")
}

func darwinAppPathPriority(cleanPath, homeDir string, isDefault bool) int {
	score := 0
	if isDefault {
		score += 1000
	}
	switch {
	case strings.HasPrefix(cleanPath, "/Applications/"):
		score += 500
	case strings.HasPrefix(cleanPath, "/System/Applications/"):
		score += 450
	case homeDir != "" && strings.HasPrefix(cleanPath, filepath.Join(homeDir, "Applications")+string(filepath.Separator)):
		score += 400
	case strings.HasPrefix(cleanPath, "/System/Library/CoreServices/"):
		score += 300
	case strings.HasPrefix(cleanPath, "/System/Volumes/Preboot/"):
		score += 200
	default:
		score += 100
	}
	// 路径越浅越优先（例如 /Applications/Foo.app 优于 /Applications/Foo.app/Contents/Helpers/Bar.app）
	depth := strings.Count(cleanPath, string(filepath.Separator))
	return score - depth
}

// pickOpenWithAppPlatform 在 macOS 主线程弹出原生 NSOpenPanel 选择应用程序。
// 使用 UTTypeIdentifier "com.apple.application" 过滤，避免按扩展名 "app" 推导 UTType 时
// 因默认要求符合 public.data 返回动态伪类型（dyn.*）导致所有 .app 变灰不可选。
func pickOpenWithAppPlatform(title string) (string, error) {
	api, err := darwinOpenWithOnce()
	if err != nil {
		return "", err
	}
	if api.clsOpenPanel == 0 || api.clsOpQueue == 0 || api.clsApp == 0 {
		return "", ErrPickAppUnsupported
	}

	type pickResult struct {
		path string
		err  error
	}
	done := make(chan pickResult, 1)
	var once sync.Once
	finish := func(p string, e error) {
		once.Do(func() { done <- pickResult{path: p, err: e} })
	}

	present := func(allowSheet bool) {
		var (
			picked  string
			pickErr error
			async   bool
		)
		withAutoreleasePool(func() {
			panel := objc.ID(api.clsOpenPanel).Send(api.selOpenPanel)
			if panel == 0 {
				pickErr = errors.New("NSOpenPanel unavailable")
				return
			}
			if title != "" {
				if titleCF, cfErr := api.ls.cfString(title); cfErr == nil {
					panel.Send(api.selSetTitle, objc.ID(titleCF))
					api.ls.releaseRef(titleCF)
				}
			}
			panel.Send(api.selSetCanChooseFiles, uintptr(1))
			panel.Send(api.selSetCanChooseDirectories, uintptr(0))
			panel.Send(api.selSetAllowsMultipleSelection, uintptr(0))
			panel.Send(api.selSetTreatsPackagesAsDirs, uintptr(0))

			if dirCF, cfErr := api.ls.cfString("/Applications"); cfErr == nil {
				if dirURL := objc.ID(api.clsURL).Send(api.selFileURLWithPath, objc.ID(dirCF)); dirURL != 0 {
					panel.Send(api.selSetDirectoryURL, dirURL)
				}
				api.ls.releaseRef(dirCF)
			}

			// 显式指定 UTType.application（包含 .app 应用包与独立可执行应用），兼容 macOS 11+ 与旧系统。
			filterApplied := false
			if api.clsUTType != 0 && api.clsArray != 0 && uint8(panel.Send(api.selRespondsToSelector, api.selSetAllowedContentTypes)) != 0 {
				for _, idStr := range []string{utApplicationID, utAppBundleID} {
					if utCF, cfErr := api.ls.cfString(idStr); cfErr == nil {
						ut := objc.ID(api.clsUTType).Send(api.selTypeWithIdentifier, objc.ID(utCF))
						api.ls.releaseRef(utCF)
						if ut != 0 {
							if arr := objc.ID(api.clsArray).Send(api.selArrayWithObject, ut); arr != 0 {
								panel.Send(api.selSetAllowedContentTypes, arr)
								filterApplied = true
								break
							}
						}
					}
				}
			}
			if !filterApplied && api.clsArray != 0 && uint8(panel.Send(api.selRespondsToSelector, api.selSetAllowedFileTypes)) != 0 {
				if extCF, cfErr := api.ls.cfString("app"); cfErr == nil {
					if arr := objc.ID(api.clsArray).Send(api.selArrayWithObject, objc.ID(extCF)); arr != 0 {
						panel.Send(api.selSetAllowedFileTypes, arr)
					}
					api.ls.releaseRef(extCF)
				}
			}

			extractSelectedPath := func(resp int) string {
				if resp != nsModalResponseOK {
					return ""
				}
				u := panel.Send(api.selURL)
				if u == 0 {
					return ""
				}
				return api.goString(uintptr(u.Send(api.selPath)))
			}

			nsApp := objc.ID(api.clsApp).Send(api.selSharedApplication)
			var win objc.ID
			if nsApp != 0 {
				win = nsApp.Send(api.selKeyWindow)
				if win == 0 {
					win = nsApp.Send(api.selMainWindow)
				}
			}
			if allowSheet && win != 0 && uint8(win.Send(api.selIsVisible)) != 0 {
				panel.Send(api.selRetain)
				sheetBlk := objc.NewBlock(func(_ objc.Block, resp int) {
					var sheetPicked string
					withAutoreleasePool(func() {
						sheetPicked = extractSelectedPath(resp)
						panel.Send(api.selRelease)
					})
					finish(sheetPicked, nil)
				})
				panel.Send(api.selBeginSheetModal, win, sheetBlk)
				sheetBlk.Release()
				async = true
				return
			}

			if nsApp != 0 {
				nsApp.Send(api.selActivateIgnoringOtherApps, uintptr(1))
			}
			resp := int(panel.Send(api.selRunModal))
			picked = extractSelectedPath(resp)
		})
		if !async {
			finish(picked, pickErr)
		}
	}

	// OpenWithOther 在后台 goroutine 中调用；NSOpenPanel 必须在主线程创建与展示。
	// 先锁定当前 OS 线程再检查是否恰巧位于主线程，避免检查与执行之间发生线程迁移。
	var dispatched bool
	func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if api.clsThread != 0 && uint8(objc.ID(api.clsThread).Send(api.selIsMainThread)) != 0 {
			present(false)
			dispatched = true
		}
	}()
	if !dispatched {
		var mainQ objc.ID
		withAutoreleasePool(func() {
			mainQ = objc.ID(api.clsOpQueue).Send(api.selMainQueue)
			if mainQ == 0 {
				return
			}
			blk := objc.NewBlock(func(_ objc.Block) {
				present(true)
			})
			mainQ.Send(api.selAddOperationWithBlock, blk)
			blk.Release()
		})
		if mainQ == 0 {
			return "", ErrPickAppUnsupported
		}
	}

	res := <-done
	return res.path, res.err
}
