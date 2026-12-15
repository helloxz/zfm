package platform

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestFilterOneDriveRoots 校验候选同步根过滤规则：
// 空值、相对路径与无效目录被跳过；大小写不同的同一路径去重；多账户按规范化路径稳定排序。
func TestFilterOneDriveRoots(t *testing.T) {
	base := t.TempDir()
	primary := filepath.Join(base, "OneDrive")
	business := filepath.Join(base, "OneDrive - Contoso")
	missing := filepath.Join(base, "Missing")
	allowed := map[string]struct{}{
		strings.ToLower(filepath.Clean(primary)):  {},
		strings.ToLower(filepath.Clean(business)): {},
	}
	valid := func(p string) bool {
		_, ok := allowed[strings.ToLower(p)]
		return ok
	}

	got := filterOneDriveRoots([]string{
		"",
		"   ",
		"relative/OneDrive",
		primary,
		strings.ToUpper(primary), // Windows 路径大小写不敏感，应视为同一路径
		business,
		business,
		missing,
	}, valid)

	want := []string{filepath.Clean(primary), filepath.Clean(business)}
	if len(got) != len(want) {
		t.Fatalf("filterOneDriveRoots returned %d roots %+v, want %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i].Path != want[i] {
			t.Fatalf("root[%d] = %q, want %q", i, got[i].Path, want[i])
		}
	}
}

// TestOneDriveRootsHandlerInjection 验证测试注入的探测实现优先生效。
func TestOneDriveRootsHandlerInjection(t *testing.T) {
	defer SetOneDriveRootsHandler(nil)
	SetOneDriveRootsHandler(func() []OneDriveRoot {
		return []OneDriveRoot{{Path: "/virtual/OneDrive"}}
	})
	got := OneDriveRoots()
	if len(got) != 1 || got[0].Path != "/virtual/OneDrive" {
		t.Fatalf("unexpected injected roots: %+v", got)
	}
}
