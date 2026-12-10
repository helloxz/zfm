package core

import (
	"path/filepath"
	"testing"

	"zfm/internal/fsops"
	"zfm/internal/platform"
)

// TestCanRunEntryWhitelist 校验「直接运行」白名单：仅 Linux 平台、且扩展名命中白名单的普通文件。
func TestCanRunEntryWhitelist(t *testing.T) {
	platform.SetDirectExecSupportedHandler(func() bool { return true })
	defer platform.SetDirectExecSupportedHandler(nil)

	cases := []struct {
		name  string
		entry fsops.Entry
		want  bool
	}{
		{"appimage", fsops.Entry{Name: "tool.AppImage", Path: "/tmp/tool.AppImage", Ext: "appimage", Kind: fsops.KindExecutable}, true},
		{"run", fsops.Entry{Name: "setup.run", Path: "/tmp/setup.run", Ext: "run", Kind: fsops.KindExecutable}, true},
		{"bin", fsops.Entry{Name: "fw.bin", Path: "/tmp/fw.bin", Ext: "bin", Kind: fsops.KindExecutable}, true},
		{"deb 保持系统关联", fsops.Entry{Name: "pkg.deb", Path: "/tmp/pkg.deb", Ext: "deb", Kind: fsops.KindExecutable}, false},
		{"sh 保持系统关联", fsops.Entry{Name: "run.sh", Path: "/tmp/run.sh", Ext: "sh", Kind: fsops.KindCode}, false},
		{"目录", fsops.Entry{Name: "dir", Path: "/tmp/dir", IsDir: true, Kind: fsops.KindFolder}, false},
		{"虚拟回收站", fsops.Entry{Name: "tool.AppImage", Path: platform.VirtualTrashPath, Ext: "appimage"}, false},
		{"系统回收站内不运行", fsops.Entry{Name: "tool.AppImage", Path: filepath.Join(platform.TrashDir(), "tool.AppImage"), Ext: "appimage"}, false},
	}
	for _, c := range cases {
		if got := CanRunEntry(c.entry); got != c.want {
			t.Fatalf("%s: CanRunEntry = %v, want %v", c.name, got, c.want)
		}
	}

	// 非 Linux 平台由系统负责运行可执行文件，必须完全保持既有行为。
	platform.SetDirectExecSupportedHandler(func() bool { return false })
	if CanRunEntry(fsops.Entry{Name: "tool.AppImage", Path: "/tmp/tool.AppImage", Ext: "appimage"}) {
		t.Fatal("平台不支持直接运行时不应命中运行分支")
	}
}

// TestRunEntryDirectAndConfirm 校验两条路径：
// 带执行位直接运行；缺少执行位先弹二次确认，确认后先补权限再运行，且弹窗状态被正确清理。
func TestRunEntryDirectAndConfirm(t *testing.T) {
	platform.SetDirectExecSupportedHandler(func() bool { return true })
	var ran, chmodded []string
	platform.SetRunExecutableHandler(func(path string) error {
		ran = append(ran, path)
		return nil
	})
	platform.SetMakeExecutableHandler(func(path string) error {
		chmodded = append(chmodded, path)
		return nil
	})
	defer func() {
		platform.SetDirectExecSupportedHandler(nil)
		platform.SetRunExecutableHandler(nil)
		platform.SetMakeExecutableHandler(nil)
	}()

	s := NewAppStateWithPath(t.TempDir())

	execEntry := fsops.Entry{Name: "tool.AppImage", Path: "/tmp/tool.AppImage", Ext: "appimage", Executable: true}
	if err := s.OpenEntry(execEntry); err != nil {
		t.Fatalf("OpenEntry failed: %v", err)
	}
	if s.RunConfirmOpen {
		t.Fatal("带执行位时不应弹二次确认")
	}
	s.WaitAllAsync()
	if len(ran) != 1 || ran[0] != execEntry.Path {
		t.Fatalf("期望直接运行一次，实际 %v", ran)
	}
	if len(chmodded) != 0 {
		t.Fatalf("带执行位时不应改动权限，实际 %v", chmodded)
	}

	plainEntry := fsops.Entry{Name: "fresh.AppImage", Path: "/tmp/fresh.AppImage", Ext: "appimage"}
	if err := s.OpenEntry(plainEntry); err != nil {
		t.Fatalf("OpenEntry failed: %v", err)
	}
	if !s.RunConfirmOpen || s.RunConfirmPath != plainEntry.Path || s.RunConfirmName != plainEntry.Name {
		t.Fatalf("缺少执行位时应打开确认弹窗，实际 open=%v path=%q name=%q", s.RunConfirmOpen, s.RunConfirmPath, s.RunConfirmName)
	}
	if len(ran) != 1 {
		t.Fatalf("确认前不应运行，实际 %v", ran)
	}

	s.ConfirmRunExecutable()
	if s.RunConfirmOpen || s.RunConfirmPath != "" || s.RunConfirmName != "" {
		t.Fatal("确认后应立即清理弹窗状态")
	}
	s.WaitAllAsync()
	if len(chmodded) != 1 || chmodded[0] != plainEntry.Path {
		t.Fatalf("期望先补执行位，实际 %v", chmodded)
	}
	if len(ran) != 2 || ran[1] != plainEntry.Path {
		t.Fatalf("期望确认后运行一次，实际 %v", ran)
	}

	// 取消后不得改动权限、不得运行
	cancelEntry := fsops.Entry{Name: "cancel.AppImage", Path: "/tmp/cancel.AppImage", Ext: "appimage"}
	s.RunEntry(cancelEntry)
	if !s.RunConfirmOpen {
		t.Fatal("应打开确认弹窗")
	}
	s.CancelRunExecutable()
	s.WaitAllAsync()
	if len(chmodded) != 1 || len(ran) != 2 {
		t.Fatalf("取消后不应有任何副作用，实际 chmod=%v run=%v", chmodded, ran)
	}
}
