package zfmui

import (
	"path/filepath"
	"runtime"
	"testing"

	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// TestRootEntryRoleLabelOnSystemRoot 验证系统盘根目录关键目录的用途文案：
// 只改类型展示，不改真实名称；非根目录、非目录条目与非收录名称一律回退为空。
func TestRootEntryRoleLabelOnSystemRoot(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("root role labels are macOS-only")
	}
	lang := i18n.LangZH
	rootPane := core.NewPaneState(1, platform.RootDir())

	cases := map[string]string{
		"Applications": "应用程序",
		"Library":      "资源库",
		"System":       "系统",
		"Users":        "用户",
		"applications": "应用程序", // 大小写不敏感（APFS 默认不区分大小写）
		"opt":          "",
		"Users.txt":    "",
	}
	for name, want := range cases {
		got := rootEntryRoleLabel(lang, rootPane, fsops.Entry{Name: name, IsDir: true})
		if got != want {
			t.Fatalf("rootEntryRoleLabel(%q) = %q, want %q", name, got, want)
		}
	}

	// 普通文件不参与角色标记
	if got := rootEntryRoleLabel(lang, rootPane, fsops.Entry{Name: "Applications"}); got != "" {
		t.Fatalf("file entry must not get a role label, got %q", got)
	}
	// 非系统盘根目录不生效（如挂载卷内的同名目录）
	nested := core.NewPaneState(2, filepath.Join(platform.RootDir(), "Users"))
	if got := rootEntryRoleLabel(lang, nested, fsops.Entry{Name: "Library", IsDir: true}); got != "" {
		t.Fatalf("nested pane must not get a role label, got %q", got)
	}
	if got := rootEntryRoleLabel(lang, nil, fsops.Entry{Name: "Applications", IsDir: true}); got != "" {
		t.Fatalf("nil pane must not get a role label, got %q", got)
	}
}
