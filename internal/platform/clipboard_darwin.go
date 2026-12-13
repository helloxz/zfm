//go:build darwin

package platform

import (
	"bytes"
	"errors"
	"fmt"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const (
	// darwinClipboardURLItemLimit 控制 macOS 文件剪贴板采用逐项 NSURL 即时写入的上限：
	// - 小批量（≤200）写入即时 NSURL 对象（public.file-url），兼容访达、微信、浏览器等全部现代应用，
	//   且不注册任何 NSPasteboardItemDataProvider 懒加载回调；
	// - 大批量（>200，如全选复制上万个文件）改写单一 NSFilenamesPboardType plist，避免在系统剪贴板
	//   创建上万个独立 NSPasteboardItem 与数万条懒加载 Promise，彻底杜绝通用剪贴板（sharingd）或
	//   剪贴板历史工具在复制 1–2 秒后回打主线程引发的数秒假死与转圈圈。
	darwinClipboardURLItemLimit = 200

	darwinFilenamesPboardType = "NSFilenamesPboardType"
)

type darwinClipboardAPI struct {
	ls *launchServicesAPI

	cfStringGetLength func(ref uintptr) int64
	cfStringMaxSize   func(length int64, encoding uint32) int64

	clsPasteboard   objc.Class
	clsMutableArray objc.Class
	clsArray        objc.Class
	clsString       objc.Class
	clsURL          objc.Class

	selGeneralPasteboard      objc.SEL
	selClearContents          objc.SEL
	selWriteObjects           objc.SEL
	selDeclareTypesOwner      objc.SEL
	selSetPropertyListForType objc.SEL
	selPropertyListForType    objc.SEL
	selChangeCount            objc.SEL
	selArrayWithCapacity      objc.SEL
	selAddObject              objc.SEL
	selCount                  objc.SEL
	selObjectAtIndex          objc.SEL
	selIsKindOfClass          objc.SEL
	selFileURLWithPath        objc.SEL
}

var darwinClipboardOnce = sync.OnceValues(func() (*darwinClipboardAPI, error) {
	ls, err := launchServicesOnce()
	if err != nil {
		return nil, err
	}
	cf, err := purego.Dlopen(coreFoundationPath, purego.RTLD_LAZY)
	if err != nil {
		return nil, fmt.Errorf("load CoreFoundation: %w", err)
	}
	if _, err := purego.Dlopen(appKitPath, purego.RTLD_LAZY); err != nil {
		return nil, fmt.Errorf("load AppKit: %w", err)
	}

	api := &darwinClipboardAPI{
		ls:                        ls,
		clsPasteboard:             objc.GetClass("NSPasteboard"),
		clsMutableArray:           objc.GetClass("NSMutableArray"),
		clsArray:                  objc.GetClass("NSArray"),
		clsString:                 objc.GetClass("NSString"),
		clsURL:                    objc.GetClass("NSURL"),
		selGeneralPasteboard:      objc.RegisterName("generalPasteboard"),
		selClearContents:          objc.RegisterName("clearContents"),
		selWriteObjects:           objc.RegisterName("writeObjects:"),
		selDeclareTypesOwner:      objc.RegisterName("declareTypes:owner:"),
		selSetPropertyListForType: objc.RegisterName("setPropertyList:forType:"),
		selPropertyListForType:    objc.RegisterName("propertyListForType:"),
		selChangeCount:            objc.RegisterName("changeCount"),
		selArrayWithCapacity:      objc.RegisterName("arrayWithCapacity:"),
		selAddObject:              objc.RegisterName("addObject:"),
		selCount:                  objc.RegisterName("count"),
		selObjectAtIndex:          objc.RegisterName("objectAtIndex:"),
		selIsKindOfClass:          objc.RegisterName("isKindOfClass:"),
		selFileURLWithPath:        objc.RegisterName("fileURLWithPath:"),
	}
	purego.RegisterLibFunc(&api.cfStringGetLength, cf, "CFStringGetLength")
	purego.RegisterLibFunc(&api.cfStringMaxSize, cf, "CFStringGetMaximumSizeForEncoding")
	if api.clsPasteboard == 0 || api.clsMutableArray == 0 || api.clsArray == 0 || api.clsString == 0 || api.clsURL == 0 {
		return nil, errors.New("darwin clipboard classes unavailable")
	}
	return api, nil
})

func (api *darwinClipboardAPI) goString(ref uintptr) string {
	if ref == 0 {
		return ""
	}
	n := api.cfStringGetLength(ref)
	if n <= 0 {
		return ""
	}
	maxBytes := api.cfStringMaxSize(n, cfStringEncodingUTF8) + 1
	if maxBytes <= 1 {
		return ""
	}
	buf := make([]byte, maxBytes)
	if api.ls.getCString(ref, &buf[0], maxBytes, cfStringEncodingUTF8) == 0 {
		return ""
	}
	if i := bytes.IndexByte(buf, 0); i >= 0 {
		buf = buf[:i]
	}
	return string(buf)
}

// InstallNativeClipboardFilesHandler 在 macOS 上安装无懒加载回调的原生 NSPasteboard 文件剪贴板处理器：
// 1. 小批量即时写 NSURL（public.file-url），大批量写单一 NSFilenamesPboardType plist，避免懒加载回打主线程；
// 2. 记录写入后的 changeCount，应用内直接粘贴时 O(1) 判定未变更，免去反序列化与排序上万条路径；
// 3. 外部应用复制的文件优先直读 NSFilenamesPboardType，缺失时平滑回退 fallbackRead（如 mygo.Clipboard.ReadFiles）。
func InstallNativeClipboardFilesHandler(fallbackWrite func([]string) error, fallbackRead func() ([]string, error)) {
	var (
		mu              sync.Mutex
		hasLastWrite    bool
		lastChangeCount int64
	)

	writeFn := func(paths []string) error {
		api, err := darwinClipboardOnce()
		if err != nil {
			if fallbackWrite != nil {
				return fallbackWrite(paths)
			}
			return err
		}

		var writeErr error
		var changeCount int64
		withAutoreleasePool(func() {
			pb := objc.ID(api.clsPasteboard).Send(api.selGeneralPasteboard)
			if pb == 0 {
				writeErr = errors.New("NSPasteboard.generalPasteboard unavailable")
				return
			}
			if len(paths) == 0 {
				pb.Send(api.selClearContents)
				changeCount = int64(pb.Send(api.selChangeCount))
				return
			}

			if len(paths) <= darwinClipboardURLItemLimit {
				arr := objc.ID(api.clsMutableArray).Send(api.selArrayWithCapacity, uintptr(len(paths)))
				for _, p := range paths {
					cf, cfErr := api.ls.cfString(p)
					if cfErr != nil {
						continue
					}
					u := objc.ID(api.clsURL).Send(api.selFileURLWithPath, objc.ID(cf))
					api.ls.releaseRef(cf)
					if u != 0 {
						arr.Send(api.selAddObject, u)
					}
				}
				pb.Send(api.selClearContents)
				if uint8(pb.Send(api.selWriteObjects, arr)) == 0 {
					writeErr = errors.New("NSPasteboard writeObjects failed")
					return
				}
				changeCount = int64(pb.Send(api.selChangeCount))
				return
			}

			// 大批量路径：写入单一 NSFilenamesPboardType plist，仅 1 个剪贴板条目且零懒加载 Provider。
			arr := objc.ID(api.clsMutableArray).Send(api.selArrayWithCapacity, uintptr(len(paths)))
			for _, p := range paths {
				cf, cfErr := api.ls.cfString(p)
				if cfErr != nil {
					continue
				}
				arr.Send(api.selAddObject, objc.ID(cf))
				api.ls.releaseRef(cf)
			}
			typeCF, cfErr := api.ls.cfString(darwinFilenamesPboardType)
			if cfErr != nil {
				writeErr = cfErr
				return
			}
			defer api.ls.releaseRef(typeCF)

			typesArr := objc.ID(api.clsMutableArray).Send(api.selArrayWithCapacity, uintptr(1))
			typesArr.Send(api.selAddObject, objc.ID(typeCF))
			pb.Send(api.selDeclareTypesOwner, typesArr, uintptr(0))
			if uint8(pb.Send(api.selSetPropertyListForType, arr, objc.ID(typeCF))) == 0 {
				writeErr = errors.New("NSPasteboard setPropertyList:forType: failed")
				return
			}
			changeCount = int64(pb.Send(api.selChangeCount))
		})
		if writeErr != nil {
			mu.Lock()
			hasLastWrite = false
			mu.Unlock()
			return writeErr
		}
		mu.Lock()
		hasLastWrite = true
		lastChangeCount = changeCount
		mu.Unlock()
		return nil
	}

	readFn := func() ([]string, error) {
		api, err := darwinClipboardOnce()
		if err == nil {
			var paths []string
			withAutoreleasePool(func() {
				pb := objc.ID(api.clsPasteboard).Send(api.selGeneralPasteboard)
				if pb == 0 {
					return
				}
				typeCF, cfErr := api.ls.cfString(darwinFilenamesPboardType)
				if cfErr != nil {
					return
				}
				defer api.ls.releaseRef(typeCF)

				plist := pb.Send(api.selPropertyListForType, objc.ID(typeCF))
				if plist == 0 || uint8(plist.Send(api.selIsKindOfClass, uintptr(api.clsArray))) == 0 {
					return
				}
				n := int(plist.Send(api.selCount))
				if n <= 0 {
					return
				}
				paths = make([]string, 0, n)
				for i := range n {
					elem := plist.Send(api.selObjectAtIndex, uintptr(i))
					if elem == 0 || uint8(elem.Send(api.selIsKindOfClass, uintptr(api.clsString))) == 0 {
						continue
					}
					if s := api.goString(uintptr(elem)); s != "" {
						paths = append(paths, s)
					}
				}
			})
			if len(paths) > 0 {
				return paths, nil
			}
		}
		if fallbackRead != nil {
			return fallbackRead()
		}
		return nil, ErrClipboardFilesUnsupported
	}

	unchangedFn := func() bool {
		mu.Lock()
		ok := hasLastWrite
		want := lastChangeCount
		mu.Unlock()
		if !ok {
			return false
		}
		api, err := darwinClipboardOnce()
		if err != nil {
			return false
		}
		var cur int64
		var valid bool
		withAutoreleasePool(func() {
			pb := objc.ID(api.clsPasteboard).Send(api.selGeneralPasteboard)
			if pb == 0 {
				return
			}
			cur = int64(pb.Send(api.selChangeCount))
			valid = true
		})
		return valid && cur == want
	}

	SetClipboardFilesHandler(writeFn, readFn)
	SetClipboardFilesUnchangedProbe(unchangedFn)
}
