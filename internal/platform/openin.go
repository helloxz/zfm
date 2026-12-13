package platform

import (
	"fmt"
	"sync"
)

// OpenInTarget 表示支持在外部打开当前目录或文件夹的目标应用。
type OpenInTarget uint8

const (
	OpenTargetFileManager OpenInTarget = iota // 系统文件管理器（macOS 访达 / Windows 资源管理器）
	OpenTargetTerminal                        // 系统默认终端（macOS 终端 / Windows Terminal 或 PowerShell）
	OpenTargetVSCode                          // Visual Studio Code
	OpenTargetZed                             // Zed 编辑器
)

var (
	openInTargetsMu sync.RWMutex
	openInTargetsFn func() []OpenInTarget
	openDirInMu     sync.RWMutex
	openDirInFn     func(target OpenInTarget, dirPath string) error
)

// DefaultOpenInTargets 返回零 I/O 的基础外部打开目标（系统文件管理器与默认终端），用于启动首帧占位。
func DefaultOpenInTargets() []OpenInTarget {
	return []OpenInTarget{OpenTargetFileManager, OpenTargetTerminal}
}

// SetOpenInTargetsHandler 允许测试注入本机可用的外部打开目标列表，避免依赖宿主安装环境。
func SetOpenInTargetsHandler(fn func() []OpenInTarget) {
	openInTargetsMu.Lock()
	openInTargetsFn = fn
	openInTargetsMu.Unlock()
}

// DetectOpenInTargets 探测当前系统可用的外部打开目标（应在后台 goroutine 中调用）。
func DetectOpenInTargets() []OpenInTarget {
	openInTargetsMu.RLock()
	fn := openInTargetsFn
	openInTargetsMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return detectOpenInTargetsPlatform()
}

// OpenInTargetIconPath 返回指定外部打开目标对应的宿主应用包或可执行文件路径，供后台异步提取原生菜单图标。
func OpenInTargetIconPath(target OpenInTarget) string {
	return openInTargetIconPathPlatform(target)
}

// SetOpenDirInHandler 允许测试注入外部打开处理器，避免在单测中真实拉起访达/终端/编辑器。
func SetOpenDirInHandler(fn func(target OpenInTarget, dirPath string) error) {
	openDirInMu.Lock()
	openDirInFn = fn
	openDirInMu.Unlock()
}

// OpenDirIn 使用指定的外部应用异步打开目标目录。
func OpenDirIn(target OpenInTarget, dirPath string) error {
	openDirInMu.RLock()
	fn := openDirInFn
	openDirInMu.RUnlock()
	if fn != nil {
		return fn(target, dirPath)
	}
	if IsVirtualTrash(dirPath) {
		if target == OpenTargetFileManager {
			return OpenTrashExternal()
		}
		return fmt.Errorf("target %d is not supported for virtual trash", target)
	}
	if IsVirtualPath(dirPath) {
		return fmt.Errorf("target %d is not supported for virtual path %q", target, dirPath)
	}
	return openDirInPlatform(target, dirPath)
}
