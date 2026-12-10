//go:build !linux

package platform

// supportsDirectExecPlatform 非 Linux 平台由系统负责运行可执行文件
// （macOS LaunchServices / Windows ShellExecuteW），应用不介入。
func supportsDirectExecPlatform() bool {
	return false
}

// runExecutablePlatform 回退到系统默认打开，保证 macOS / Windows 行为零变化。
func runExecutablePlatform(path string) error {
	return OpenDefault(path)
}

// makeExecutablePlatform 非 Linux 平台不提供补执行位能力。
func makeExecutablePlatform(_ string) error {
	return ErrMakeExecutableUnsupported
}
