//go:build windows

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func detectOpenInTargetsPlatform() []OpenInTarget {
	targets := DefaultOpenInTargets()
	if resolveWindowsVSCode() != "" {
		targets = append(targets, OpenTargetVSCode)
	}
	if resolveWindowsZed() != "" {
		targets = append(targets, OpenTargetZed)
	}
	return targets
}

func openDirInPlatform(target OpenInTarget, dirPath string) error {
	switch target {
	case OpenTargetFileManager:
		return exec.Command("explorer.exe", dirPath).Start()
	case OpenTargetTerminal:
		return openWindowsTerminal(dirPath)
	case OpenTargetVSCode:
		bin := resolveWindowsVSCode()
		if bin == "" {
			return fmt.Errorf("VS Code not found")
		}
		return exec.Command(bin, dirPath).Start()
	case OpenTargetZed:
		bin := resolveWindowsZed()
		if bin == "" {
			return fmt.Errorf("Zed not found")
		}
		return exec.Command(bin, dirPath).Start()
	default:
		return fmt.Errorf("unsupported open-in target: %d", target)
	}
}

func openWindowsTerminal(dirPath string) error {
	// 优先拉起现代 Windows Terminal，未安装时自动回退至 PowerShell / CMD
	if wt, err := exec.LookPath("wt.exe"); err == nil {
		return exec.Command(wt, "-d", dirPath).Start()
	}
	shellBin := "cmd.exe"
	for _, cand := range []string{"pwsh.exe", "powershell.exe"} {
		if p, err := exec.LookPath(cand); err == nil {
			shellBin = p
			break
		}
	}
	cmd := exec.Command("cmd.exe", "/c", "start", "", shellBin)
	cmd.Dir = dirPath
	return cmd.Start()
}

// resolveWindowsVSCode 定位 VS Code 可执行文件，顺序为：默认安装目录 → 注册表 App Paths → PATH。
// 优先定位 Code.exe，避免调用 code.cmd 时闪现控制台黑窗。
func resolveWindowsVSCode() string {
	candidates := append(
		exeCandidatesIn(windowsAppRoots(), []string{
			`Programs\Microsoft VS Code\Code.exe`,
			`Microsoft VS Code\Code.exe`,
			`Programs\Microsoft VS Code Insiders\Code - Insiders.exe`,
			`Microsoft VS Code Insiders\Code - Insiders.exe`,
		}),
		// 自定义安装目录（如 D:\Apps\VSCode）不会落在上面的固定根目录里，
		// 但 VS Code 安装器一定会把真实路径写进 App Paths 注册表。
		registryAppPaths(`Code.exe`, `Code - Insiders.exe`)...,
	)
	if p := firstExistingFile(candidates...); p != "" {
		return p
	}
	return lookPathExecutable("code.exe", "code.cmd", "code")
}

// resolveWindowsZed 定位 Zed 可执行文件。Windows 上真实文件名是小写 zed.exe，
// 官方安装器（winget ZedIndustries.Zed / Chocolatey）默认装到用户目录
// %LOCALAPPDATA%\Programs\Zed，管理员模式安装则落到 %ProgramFiles%\Zed。
func resolveWindowsZed() string {
	candidates := append(
		exeCandidatesIn(windowsAppRoots(), []string{
			`Programs\Zed\zed.exe`,
			`Zed\zed.exe`,
			// Zed Preview 通道使用独立的目录名，官方 issue 中确认的布局。
			`Programs\Zed Editor Preview\zed.exe`,
			`Zed Editor Preview\zed.exe`,
		}),
		registryAppPaths(`Zed.exe`, `zed.exe`)...,
	)
	if p := firstExistingFile(candidates...); p != "" {
		return p
	}
	return lookPathExecutable("zed.exe", "zed")
}

// registryAppPaths 读取 Windows「App Paths」注册表中为指定可执行文件登记的默认值（即完整路径）。
// 只读查询，成本约 1ms 量级，且仅在后台探测 goroutine 内执行。
func registryAppPaths(exeNames ...string) []string {
	const appPathsKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`
	out := make([]string, 0, len(exeNames)*2)
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, name := range exeNames {
			key, err := registry.OpenKey(root, appPathsKey+name, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			val, typ, err := key.GetStringValue("")
			key.Close()
			if err != nil || val == "" {
				continue
			}
			// 少数安装器写入 REG_EXPAND_SZ（含 %LOCALAPPDATA% 之类），需要先展开再判存在。
			if typ == registry.EXPAND_SZ {
				val = expandWindowsEnv(val)
			}
			out = append(out, val)
		}
	}
	return out
}

// expandWindowsEnv 展开 %VAR% 形式的 Windows 环境变量，供 REG_EXPAND_SZ 类型的注册表值使用。
func expandWindowsEnv(value string) string {
	if !strings.Contains(value, "%") {
		return value
	}
	src, err := windows.UTF16PtrFromString(value)
	if err != nil {
		return value
	}
	buf := make([]uint16, 512)
	n, err := windows.ExpandEnvironmentStrings(src, &buf[0], uint32(len(buf)))
	// n 含结尾 NUL；超出缓冲区时（极少见）保持原值，交给后续存在性判断处理。
	if err != nil || n == 0 || int(n) > len(buf) {
		return value
	}
	return windows.UTF16ToString(buf[:n-1])
}

// windowsAppRoots 返回 Windows 上第三方应用常见的安装根目录（用户级在前，命中概率更高）。
func windowsAppRoots() []string {
	roots := make([]string, 0, 3)
	for _, env := range []string{"LocalAppData", "ProgramFiles", "ProgramFiles(x86)"} {
		if v := os.Getenv(env); v != "" {
			roots = append(roots, v)
		}
	}
	return roots
}

func openInTargetIconPathPlatform(target OpenInTarget) string {
	switch target {
	case OpenTargetFileManager:
		if winDir := os.Getenv("WINDIR"); winDir != "" {
			return filepath.Join(winDir, "explorer.exe")
		}
		return `C:\Windows\explorer.exe`
	case OpenTargetTerminal:
		// Windows Terminal 是 MSIX 包，PATH 里的 wt.exe 只是 %LOCALAPPDATA%\Microsoft\WindowsApps
		// 下的 0 字节应用执行别名；Shell 图标接口顺着别名解析到 console 子系统，只能得到与
		// cmd.exe 完全相同的通用控制台图标，并不是 Terminal 的 logo。
		// 因此这里不再提供图标路径，菜单层改用内嵌 Tabler 终端图标（见 internal/ui/context_menu.go），
		// 顺带省掉一次必然得到错误结果的 COM 图标提取。
		return ""
	case OpenTargetVSCode:
		return resolveWindowsVSCode()
	case OpenTargetZed:
		return resolveWindowsZed()
	default:
		return ""
	}
}
