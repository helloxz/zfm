package platform

import "testing"

// TestIsDirectExecExt 校验「可直接运行」白名单：只放行独立可执行包，
// .deb/.rpm/.so/.sh 等必须继续走系统默认关联，避免行为突变。
func TestIsDirectExecExt(t *testing.T) {
	cases := []struct {
		ext  string
		want bool
	}{
		{"appimage", true},
		{"AppImage", true},
		{"APPIMAGE", true},
		{"run", true},
		{"bin", true},
		{"deb", false},
		{"rpm", false},
		{"so", false},
		{"sh", false},
		{"desktop", false},
		{"", false},
	}
	for _, c := range cases {
		if got := IsDirectExecExt(c.ext); got != c.want {
			t.Fatalf("IsDirectExecExt(%q) = %v, want %v", c.ext, got, c.want)
		}
	}
}

// TestDirectExecHandlers 校验注入的处理器优先于平台实现，便于无头单测隔离真实进程与文件权限。
func TestDirectExecHandlers(t *testing.T) {
	defer func() {
		SetDirectExecSupportedHandler(nil)
		SetRunExecutableHandler(nil)
		SetMakeExecutableHandler(nil)
	}()

	if SupportsDirectExec() {
		t.Log("当前平台原生支持直接运行，跳过能力覆盖断言")
	}

	SetDirectExecSupportedHandler(func() bool { return true })
	if !SupportsDirectExec() {
		t.Fatal("注入的能力判定未生效")
	}

	var ranPath string
	SetRunExecutableHandler(func(path string) error {
		ranPath = path
		return nil
	})
	if err := RunExecutable("/tmp/tool.AppImage"); err != nil {
		t.Fatalf("RunExecutable failed: %v", err)
	}
	if ranPath != "/tmp/tool.AppImage" {
		t.Fatalf("RunExecutable 注入处理器收到的路径 = %q", ranPath)
	}

	var chmodPath string
	SetMakeExecutableHandler(func(path string) error {
		chmodPath = path
		return nil
	})
	if err := MakeExecutable("/tmp/tool.AppImage"); err != nil {
		t.Fatalf("MakeExecutable failed: %v", err)
	}
	if chmodPath != "/tmp/tool.AppImage" {
		t.Fatalf("MakeExecutable 注入处理器收到的路径 = %q", chmodPath)
	}
}
