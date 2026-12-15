package core

import (
	"os"
	"path/filepath"
	"testing"

	"zfm/internal/platform"
)

func TestSplitPathInput(t *testing.T) {
	cases := []struct {
		in     string
		dir    string
		prefix string
	}{
		{"/Users/xiaoz/Down", "/Users/xiaoz/", "Down"},
		{"/Users/xiaoz/", "/Users/xiaoz/", ""},
		{"/", "/", ""},
		{"~/Doc", "~/", "Doc"},
		{"Doc", "", "Doc"},
		{"", "", ""},
		{`C:\Users\`, `C:\Users\`, ""},
		{`C:\Us`, `C:\`, "Us"},
	}
	for _, tc := range cases {
		got := splitPathInput(tc.in)
		if got.dir != tc.dir || got.prefix != tc.prefix {
			t.Errorf("splitPathInput(%q) = (%q, %q), want (%q, %q)", tc.in, got.dir, got.prefix, tc.dir, tc.prefix)
		}
	}
}

func TestPathSuggestionsFromCurrentPaneSnapshot(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"Alpha", "beta", ".secret"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(root)
	s.WaitAsync()
	p := s.ActivePane()

	// 进入编辑模式即列出当前目录的直属子目录（不含文件），点开头目录不参与补全。
	s.StartEditPath()
	if !p.EditingPath || p.PathInput != root {
		t.Fatalf("expected editing current path, got editing=%v input=%q", p.EditingPath, p.PathInput)
	}
	if len(p.Suggestions) != 2 || p.Suggestions[0] != "Alpha" || p.Suggestions[1] != "beta" {
		t.Fatalf("expected [Alpha beta] without dot dirs, got %+v", p.Suggestions)
	}

	// 输入末段前缀时只保留前缀匹配项
	p.PathInput = root + string(filepath.Separator) + "al"
	s.RefreshPathSuggestions()
	if len(p.Suggestions) != 1 || p.Suggestions[0] != "Alpha" {
		t.Fatalf("expected [Alpha] for prefix al, got %+v", p.Suggestions)
	}
	if want := root + string(filepath.Separator); p.SuggestDir != want {
		t.Fatalf("expected SuggestDir %q, got %q", want, p.SuggestDir)
	}

	// 「隐藏文件」开关不影响显式路径补全，但点开头目录始终不参与
	s.ToggleHidden()
	p.PathInput = root + string(filepath.Separator)
	s.RefreshPathSuggestions()
	if len(p.Suggestions) != 2 || p.Suggestions[0] != "Alpha" || p.Suggestions[1] != "beta" {
		t.Fatalf("expected dot dirs excluded regardless of toggle, got %+v", p.Suggestions)
	}

	// 输入点前缀时点目录重新参与补全
	p.PathInput = root + string(filepath.Separator) + ".s"
	s.RefreshPathSuggestions()
	if len(p.Suggestions) != 1 || p.Suggestions[0] != ".secret" {
		t.Fatalf("expected [.secret] for dot prefix, got %+v", p.Suggestions)
	}
	p.PathInput = root + string(filepath.Separator) + "."
	s.RefreshPathSuggestions()
	if len(p.Suggestions) != 1 || p.Suggestions[0] != ".secret" {
		t.Fatalf("expected [.secret] for lone dot, got %+v", p.Suggestions)
	}

	// 选中候选立即跳转，并释放候选状态
	s.ApplyPathSuggestion("beta")
	s.WaitAsync()
	if p.Path != filepath.Join(root, "beta") {
		t.Fatalf("expected navigate to beta, got %q", p.Path)
	}
	if p.EditingPath || p.SuggestDir != "" || len(p.Suggestions) != 0 {
		t.Fatalf("expected suggestion state cleared after navigate, got editing=%v dir=%q sugg=%+v", p.EditingPath, p.SuggestDir, p.Suggestions)
	}
}

func TestPathSuggestionsAsyncForOtherDir(t *testing.T) {
	root := t.TempDir()
	cur := filepath.Join(root, "cur")
	if err := os.Mkdir(cur, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cur, "note.md"), []byte("# hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "zz-cmd"), 0o755); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(cur)
	s.WaitAsync()
	p := s.ActivePane()
	s.StartEditPath()

	// 输入父目录下的前缀：当前目录命中不了，交给后台轻量读取
	sep := string(filepath.Separator)
	p.PathInput = root + sep + "zz"
	s.RefreshPathSuggestions()
	if len(p.Suggestions) != 0 {
		t.Fatalf("expected no suggestions before async read, got %+v", p.Suggestions)
	}
	s.WaitAsync()
	if len(p.Suggestions) != 1 || p.Suggestions[0] != "zz-cmd" {
		t.Fatalf("expected [zz-cmd] after async read, got %+v", p.Suggestions)
	}
	if want := root + sep; p.SuggestDir != want {
		t.Fatalf("expected SuggestDir %q, got %q", want, p.SuggestDir)
	}

	// 同一目录已有读取在途时连续输入只需一次磁盘读取，并按最新前缀过滤
	p.PathInput = root + sep + "z"
	s.RefreshPathSuggestions()
	p.PathInput = root + sep + "c"
	s.RefreshPathSuggestions()
	s.WaitAsync()
	if len(p.Suggestions) != 1 || p.Suggestions[0] != "cur" {
		t.Fatalf("expected [cur] after prefix change, got %+v", p.Suggestions)
	}

	// 同一目录命中单槽缓存：退格或重复输入不再触发读盘即可立即得到候选
	p.PathInput = root + sep
	s.RefreshPathSuggestions()
	if len(p.Suggestions) != 2 || p.Suggestions[0] != "cur" || p.Suggestions[1] != "zz-cmd" {
		t.Fatalf("expected cached [cur zz-cmd], got %+v", p.Suggestions)
	}
}

// TestPathEditDisabledInRecentAndTrash 验证「最近打开」与废纸篓/回收站视图禁用路径编辑：
// 不进入编辑态、不产生候选；普通目录不受影响。
func TestPathEditDisabledInRecentAndTrash(t *testing.T) {
	root := t.TempDir()
	trashDir := filepath.Join(root, ".Trash")
	if err := os.MkdirAll(trashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	platform.SetTrashDirHandler(func() string { return trashDir })
	defer platform.SetTrashDirHandler(nil)

	s := NewAppStateWithPath(root)
	defer s.Close()
	s.WaitAllAsync()
	p := s.ActivePane()
	if p == nil || !p.CanEditPath() {
		t.Fatalf("expected normal directory editable, pane=%+v", p)
	}

	// 最近打开：禁用路径编辑
	s.NavigateCurrent(platform.VirtualRecentPath)
	s.WaitAllAsync()
	if !p.IsRecent() || p.CanEditPath() {
		t.Fatalf("expected recent view non-editable, path=%q", p.Path)
	}
	s.StartEditPath()
	if p.EditingPath || p.PathInput != "" || p.FocusPathInput || len(p.Suggestions) != 0 {
		t.Fatalf("expected StartEditPath no-op in recent view, editing=%v input=%q focus=%v sugg=%+v",
			p.EditingPath, p.PathInput, p.FocusPathInput, p.Suggestions)
	}

	// 回收站：禁用路径编辑
	s.OpenTrash()
	s.WaitAllAsync()
	if !p.IsTrash() || p.CanEditPath() {
		t.Fatalf("expected trash view non-editable, path=%q", p.Path)
	}
	s.StartEditPath()
	if p.EditingPath || p.PathInput != "" || p.FocusPathInput || len(p.Suggestions) != 0 {
		t.Fatalf("expected StartEditPath no-op in trash view, editing=%v input=%q focus=%v sugg=%+v",
			p.EditingPath, p.PathInput, p.FocusPathInput, p.Suggestions)
	}

	// 回到普通目录：路径编辑恢复正常
	s.NavigateCurrent(root)
	s.WaitAllAsync()
	s.StartEditPath()
	if !p.EditingPath || p.PathInput != root {
		t.Fatalf("expected normal directory path editing restored, editing=%v input=%q", p.EditingPath, p.PathInput)
	}
	s.CancelEditPath()
}
