//go:build windows

package platform

import (
	"os"
	"path/filepath"
	"unicode/utf16"
	"unsafe"
)

// guid 对应 Win32 GUID 结构，用于 SHGetKnownFolderPath 的 KNOWNFOLDERID 参数。
type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	procSHGetKnownFolderPath = shell32.NewProc("SHGetKnownFolderPath")
	procCoTaskMemFree        = ole32.NewProc("CoTaskMemFree")

	// 下列 GUID 为 Windows 官方 KNOWNFOLDERID 常量（FOLDERID_*）。
	// 通过系统 API 解析真实路径，可正确处理 OneDrive 已知文件夹重定向与本地化目录名。
	folderIDDesktop   = guid{0xB4BFCC3A, 0xDB2C, 0x424C, [8]byte{0xB0, 0x29, 0x7F, 0xE9, 0x9A, 0x87, 0xC6, 0x41}}
	folderIDDocuments = guid{0xFDD39AD0, 0x238F, 0x46AF, [8]byte{0xAD, 0xB4, 0x6C, 0x85, 0x48, 0x03, 0x69, 0xC7}}
	folderIDDownloads = guid{0x374DE290, 0x123F, 0x4565, [8]byte{0x91, 0x64, 0x39, 0xC4, 0x92, 0x5E, 0x46, 0x7B}}
	folderIDPictures  = guid{0x33E28130, 0x4E1E, 0x4676, [8]byte{0x83, 0x5A, 0x98, 0x39, 0x5C, 0x3B, 0xC3, 0xBB}}
	folderIDMusic     = guid{0x4BD8D571, 0x6D19, 0x48D3, [8]byte{0xBE, 0x97, 0x42, 0x22, 0x20, 0x08, 0x0E, 0x43}}
	folderIDVideos    = guid{0x18989B1D, 0x99B5, 0x455B, [8]byte{0x84, 0x1C, 0xAB, 0x7C, 0x74, 0xE4, 0xDD, 0xFC}}
)

// windowsKnownFolders 定义探测顺序（即侧边栏展示顺序）与对应的系统 KNOWNFOLDERID。
var windowsKnownFolders = []struct {
	id  KnownFolderID
	ref guid
}{
	{KnownFolderDesktop, folderIDDesktop},
	{KnownFolderDocuments, folderIDDocuments},
	{KnownFolderDownloads, folderIDDownloads},
	{KnownFolderPictures, folderIDPictures},
	{KnownFolderMusic, folderIDMusic},
	{KnownFolderMovies, folderIDVideos},
}

// listKnownFoldersPlatform 通过 SHGetKnownFolderPath 获取桌面/文稿/下载/图片/音乐/视频的真实路径。
// 这是纯 syscall 实现（无 CGO），能正确处理 OneDrive「备份文件夹」重定向与本地化目录名；
// 仅在 API 整体失败时回退到 %USERPROFILE% 下的常规目录名探测。
func listKnownFoldersPlatform() []KnownFolder {
	out := make([]KnownFolder, 0, len(windowsKnownFolders))
	for i := range windowsKnownFolders {
		item := &windowsKnownFolders[i]
		path, ok := knownFolderPath(&item.ref)
		if !ok {
			continue
		}
		path = filepath.Clean(path)
		if path == "" || path == "." {
			continue
		}
		// 云端重定向目录（UNC）在启动阶段不做 stat，避免按需同步或网络抖动拖慢启动；
		// 本地路径仍校验目录存在，避免系统返回尚未创建或已被删除的已知文件夹。
		if !isRemotePath(path) {
			if info, err := os.Stat(path); err != nil || !info.IsDir() {
				continue
			}
		}
		out = append(out, KnownFolder{ID: item.id, Path: path})
	}
	if len(out) > 0 {
		return out
	}
	return knownFoldersFromHome(HomeDir())
}

// knownFolderPath 调用 SHGetKnownFolderPath 读取指定 KNOWNFOLDERID 的当前用户路径，
// 返回的缓冲区由 COM 分配，必须用 CoTaskMemFree 释放。
func knownFolderPath(id *guid) (string, bool) {
	var buf *uint16
	// KF_FLAG_DEFAULT = 0；hToken = 0 表示当前用户。
	r, _, _ := procSHGetKnownFolderPath.Call(
		uintptr(unsafe.Pointer(id)),
		0,
		0,
		uintptr(unsafe.Pointer(&buf)),
	)
	if r != 0 || buf == nil { // S_OK == 0
		return "", false
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(buf)))
	return utf16PtrToString(buf), true
}

// utf16PtrToString 将 SHGetKnownFolderPath 返回的 NUL 结尾 UTF-16 缓冲区转为 Go 字符串。
// 逐个 code unit 读取可避免越界推断，代理对交由 utf16.Decode 处理。
func utf16PtrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	var units []uint16
	for ptr := unsafe.Pointer(p); ; ptr = unsafe.Add(ptr, 2) {
		unit := *(*uint16)(ptr)
		if unit == 0 {
			break
		}
		units = append(units, unit)
	}
	return string(utf16.Decode(units))
}
