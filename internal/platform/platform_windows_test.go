//go:build windows

package platform

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestUsesNativeExecutableIcon(t *testing.T) {
	for _, ext := range []string{"exe", "msi"} {
		if !UsesNativeExecutableIcon(ext) {
			t.Fatalf("expected %q to use the native shell icon", ext)
		}
	}
	for _, ext := range []string{"lnk", "dll", "bat", "cmd", ""} {
		if UsesNativeExecutableIcon(ext) {
			t.Fatalf("expected %q to keep the in-app icon", ext)
		}
	}
}

func TestWrapFileIconCallsHandler(t *testing.T) {
	wrapped := wrapFileIcon(func(path string, size int) ([]byte, error) {
		return []byte(path), nil
	})
	if wrapped == nil {
		t.Fatal("expected wrapped handler")
	}
	got, err := wrapped("C:\\Windows\\notepad.exe", 96)
	if err != nil {
		t.Fatalf("wrapped handler returned error: %v", err)
	}
	if string(got) != "C:\\Windows\\notepad.exe" {
		t.Fatalf("unexpected handler result: %q", got)
	}
	if wrapFileIcon(nil) != nil {
		t.Fatal("expected nil handler to stay nil")
	}
}

func TestWrapTypeIconCallsHandler(t *testing.T) {
	wrapped := wrapTypeIcon(func(ext string, size int) ([]byte, error) {
		return []byte(ext), nil
	})
	if wrapped == nil {
		t.Fatal("expected wrapped handler")
	}
	got, err := wrapped("html", 96)
	if err != nil {
		t.Fatalf("wrapped handler returned error: %v", err)
	}
	if string(got) != "html" {
		t.Fatalf("unexpected handler result: %q", got)
	}
	if wrapTypeIcon(nil) != nil {
		t.Fatal("expected nil handler to stay nil")
	}
}

func TestWrapFileIconSkipsRemotePaths(t *testing.T) {
	if !isRemotePath(`\\server\share\app.exe`) {
		t.Fatal("expected UNC path recognized as remote")
	}
	if !isRemotePath(`\\?\UNC\server\share\app.exe`) {
		t.Fatal("expected extended-length UNC path recognized as remote")
	}
	if isRemotePath(`C:\Windows\notepad.exe`) {
		t.Fatal("expected a local drive path not recognized as remote")
	}
	if isRemotePath(`\\?\C:\Windows\notepad.exe`) {
		t.Fatal("expected an extended-length local path not recognized as remote")
	}

	called := false
	wrapped := wrapFileIcon(func(path string, size int) ([]byte, error) {
		called = true
		return nil, nil
	})
	if _, err := wrapped(`\\server\share\app.exe`, 96); err == nil {
		t.Fatal("expected remote path to be skipped")
	}
	if called {
		t.Fatal("expected the shell handler not to run for a remote path")
	}
}

// TestVolumeNameForPathNormalizesDriveLetterCase 验证盘符大小写不影响卷名命中，
// 用户手输 "c:\" 也能得到与枚举一致的友好名称。
func TestVolumeNameForPathNormalizesDriveLetterCase(t *testing.T) {
	SetVolumesHandler(func() []Volume {
		return []Volume{{ID: "vol-C", Name: "本地磁盘 (C:)", Path: `C:\`}}
	})
	defer SetVolumesHandler(nil)

	Volumes()

	for _, p := range []string{`C:\`, `c:\`, `c:/`} {
		if got, ok := VolumeNameForPath(p); !ok || got != "本地磁盘 (C:)" {
			t.Fatalf("VolumeNameForPath(%q) = %q, ok=%v; want 本地磁盘 (C:)/true", p, got, ok)
		}
	}
}

// TestSHFileInfoWLayout 校验 syscall 结构体关键字段偏移，防止后续改动破坏 ABI。
func TestSHFileInfoWLayout(t *testing.T) {
	var info shFileInfoW
	if got := unsafe.Offsetof(info.szDisplayName); got != 16 {
		t.Fatalf("szDisplayName offset = %d, want 16", got)
	}
}

// TestVolumeSpaceLocalDrive 校验本地系统盘能读到容量且可用不超过总量，
// 同时确认网络盘类型不会发起容量查询（避免断线共享阻塞枚举）。
func TestVolumeSpaceLocalDrive(t *testing.T) {
	total, free, ok := volumeSpace(`C:\`, driveFixed)
	if !ok || total == 0 {
		t.Fatalf("volumeSpace(C:\\, DRIVE_FIXED) = %d, %d, %v; want a positive total", total, free, ok)
	}
	if free > total {
		t.Fatalf("free = %d exceeds total = %d", free, total)
	}
	for _, dt := range []uintptr{driveUnknown, driveNoRootDir, driveRemote, driveCDROM} {
		if _, _, ok := volumeSpace(`C:\`, dt); ok {
			t.Fatalf("drive type %d must be skipped for capacity", dt)
		}
	}
}

// attrFileInfo 用于在不触碰真实文件的情况下注入 Win32 文件属性。
type attrFileInfo struct{ attrs uint32 }

func (f attrFileInfo) Name() string       { return "item" }
func (f attrFileInfo) Size() int64        { return 0 }
func (f attrFileInfo) Mode() os.FileMode  { return 0 }
func (f attrFileInfo) ModTime() time.Time { return time.Time{} }
func (f attrFileInfo) IsDir() bool        { return true }
func (f attrFileInfo) Sys() any {
	return &syscall.Win32FileAttributeData{FileAttributes: f.attrs}
}

// TestIsHiddenWithInfoReadsSystemAttribute 验证「系统」属性被当作隐藏处理，
// 与资源管理器默认的「隐藏受保护的操作系统文件」一致；普通目录仍保持可见。
func TestIsHiddenWithInfoReadsSystemAttribute(t *testing.T) {
	const (
		fileAttributeSystem    = 0x4
		fileAttributeDirectory = 0x10
	)
	if !IsHiddenWithInfo("System Volume Information", `C:\System Volume Information`, attrFileInfo{attrs: fileAttributeSystem | fileAttributeDirectory}) {
		t.Fatal("expected FILE_ATTRIBUTE_SYSTEM item to be hidden")
	}
	if IsHiddenWithInfo("Windows", `C:\Windows`, attrFileInfo{attrs: fileAttributeDirectory}) {
		t.Fatal("expected a plain directory such as C:\\Windows to stay visible")
	}

	// 无 info 时回退 GetFileAttributes，同样识别系统属性。
	f := filepath.Join(t.TempDir(), "protected.dat")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := syscall.UTF16PtrFromString(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.SetFileAttributes(p, fileAttributeSystem); err != nil {
		t.Skipf("SetFileAttributes unsupported: %v", err)
	}
	if !IsHiddenWithInfo(filepath.Base(f), f, nil) {
		t.Fatal("expected fallback GetFileAttributes to hide a system-attribute file")
	}
}
