package zfmui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/platform"
)

// withBuiltinTerminalIcon 临时切换「Windows 终端是否使用内嵌图标」的判定，测试结束后还原。
func withBuiltinTerminalIcon(t *testing.T, on bool) {
	t.Helper()
	prev := openInTerminalUsesBuiltinIcon
	openInTerminalUsesBuiltinIcon = on
	t.Cleanup(func() { openInTerminalUsesBuiltinIcon = prev })
}

// 终端项在 Windows 上必须固定使用内嵌 Tabler 图标：
// wt.exe 是 MSIX 包的应用执行别名，Shell 只能解析出通用控制台图标。
func TestOpenInIconKindTerminalUsesBuiltinOnWindows(t *testing.T) {
	withBuiltinTerminalIcon(t, true)

	// 平台层不再提供图标路径。
	if got := openInIconKindFor(platform.OpenTargetTerminal, "", false); got != openInIconBuiltin {
		t.Fatalf("terminal icon kind without path = %v, want builtin", got)
	}
	// 即便将来平台层又给了别名路径，也不能拿它去取图标。
	alias := `C:\Users\xiaoz\AppData\Local\Microsoft\WindowsApps\wt.exe`
	if got := openInIconKindFor(platform.OpenTargetTerminal, alias, false); got != openInIconBuiltin {
		t.Fatalf("terminal icon kind with alias path = %v, want builtin", got)
	}
}

// 其余目标优先使用宿主原生图标；确认提取失败才回退内嵌图标，没有图标路径时维持无图标（Linux 现状）。
func TestOpenInIconKindFallbacks(t *testing.T) {
	withBuiltinTerminalIcon(t, false)

	cases := []struct {
		name   string
		target platform.OpenInTarget
		path   string
		failed bool
		want   openInIconKind
	}{
		{"native app icon", platform.OpenTargetVSCode, "/Applications/Visual Studio Code.app", false, openInIconNative},
		{"terminal app icon", platform.OpenTargetTerminal, "/System/Applications/Utilities/Terminal.app", false, openInIconNative},
		{"failed falls back", platform.OpenTargetVSCode, "/Applications/Visual Studio Code.app", true, openInIconBuiltin},
		{"empty path stays empty", platform.OpenTargetZed, "", false, openInIconNone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := openInIconKindFor(tc.target, tc.path, tc.failed); got != tc.want {
				t.Fatalf("icon kind = %v, want %v", got, tc.want)
			}
		})
	}
}

// 兜底图标要与菜单项动作语义一致：资源管理器用文件夹、终端用终端、编辑器用代码文件。
func TestOpenInFallbackIcon(t *testing.T) {
	cases := []struct {
		target platform.OpenInTarget
		want   icons.Name
	}{
		{platform.OpenTargetFileManager, icons.Folder},
		{platform.OpenTargetTerminal, icons.Terminal},
		{platform.OpenTargetVSCode, icons.FileCode},
		{platform.OpenTargetZed, icons.FileCode},
	}
	for _, tc := range cases {
		if got := openInFallbackIcon(tc.target); got != tc.want {
			t.Fatalf("fallback icon of target %d = %v, want %v", tc.target, got, tc.want)
		}
	}
}

// 未注入 SVG 构造器时必须安静返回 nil，不能在菜单构建帧内 panic。
func TestBuiltinMenuIconWithoutBuilder(t *testing.T) {
	SetMenuIconSVGBuilder(nil)
	resetBuiltinMenuIcons()
	t.Cleanup(resetBuiltinMenuIcons)

	if icon := builtinMenuIcon(icons.Terminal); icon != nil {
		t.Fatalf("expected no builtin menu icon without a builder")
	}
}

// 同一个内嵌图标只栅格化一次，菜单反复打开时只做内存查表。
func TestBuiltinMenuIconBuiltOnce(t *testing.T) {
	calls := 0
	SetMenuIconSVGBuilder(func(*ui.SVG) (ui.MenuIcon, error) {
		calls++
		return nil, nil
	})
	resetBuiltinMenuIcons()
	t.Cleanup(func() {
		SetMenuIconSVGBuilder(nil)
		resetBuiltinMenuIcons()
	})

	builtinMenuIcon(icons.Terminal)
	builtinMenuIcon(icons.Terminal)
	if calls != 1 {
		t.Fatalf("builtin icon built %d times, want 1", calls)
	}
}
