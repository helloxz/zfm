package fsops

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestEntryExecutableFlag 校验扫描阶段一次性算好的执行位标记：
// 普通文件看权限位、目录恒为 false、软链取目标文件判定（避免 Lstat 恒为 0777 造成误判）。
func TestEntryExecutableFlag(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不使用 POSIX 执行位语义")
	}

	dir := t.TempDir()
	execFile := filepath.Join(dir, "tool.AppImage")
	plainFile := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(execFile, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plainFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	linkExec := filepath.Join(dir, "link-to-exec.AppImage")
	linkPlain := filepath.Join(dir, "link-to-plain.txt")
	linkBroken := filepath.Join(dir, "link-broken.AppImage")
	if err := os.Symlink(execFile, linkExec); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(plainFile, linkPlain); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "missing"), linkBroken); err != nil {
		t.Fatal(err)
	}

	entries, err := ReadDir(context.Background(), dir)
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	byName := make(map[string]Entry, len(entries))
	for _, e := range entries {
		byName[e.Name] = e
	}

	cases := []struct {
		name string
		want bool
	}{
		{"tool.AppImage", true},
		{"notes.txt", false},
		{"sub", false},
		{"link-to-exec.AppImage", true},
		{"link-to-plain.txt", false},
		{"link-broken.AppImage", false},
	}
	for _, c := range cases {
		e, ok := byName[c.name]
		if !ok {
			t.Fatalf("缺少条目 %q，实际扫描结果：%v", c.name, byName)
		}
		if e.Executable != c.want {
			t.Fatalf("%s Executable = %v, want %v", c.name, e.Executable, c.want)
		}
	}
}
