package core

import (
	"os"
	"path/filepath"
	"testing"

	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

func TestAsyncNavigationHistoryAndFilters(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".secret"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "note.md"), []byte("# hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(root)
	s.WaitAsync()

	p := s.ActivePane()
	if p == nil || p.ErrMsg != "" {
		t.Fatalf("expected clean initial load, pane=%+v", p)
	}
	// 默认不含隐藏文件：sub + a.go
	if len(p.Visible) != 2 {
		t.Fatalf("expected 2 visible items, got %d", len(p.Visible))
	}

	// 开启隐藏文件：sub + a.go + .secret
	s.ToggleHidden()
	if len(p.Visible) != 3 {
		t.Fatalf("expected 3 visible items with hidden shown, got %d", len(p.Visible))
	}

	// 关键字过滤
	s.SetSearchQuery("sec")
	if len(p.Visible) != 1 || p.Visible[0].Name != ".secret" {
		t.Fatalf("expected .secret after filter, got %+v", p.Visible)
	}

	// 导航进入子目录并测试前进/后退/返回上级
	s.NavigateCurrent(sub)
	s.WaitAsync()
	if p.Path != sub || len(p.Visible) != 1 || p.Visible[0].Name != "note.md" {
		t.Fatalf("expected sub loaded with note.md, got path=%q visible=%+v", p.Path, p.Visible)
	}

	if !s.BackCurrent() {
		t.Fatalf("expected BackCurrent to succeed")
	}
	s.WaitAsync()
	if p.Path != root {
		t.Fatalf("expected back to root %q, got %q", root, p.Path)
	}

	if !s.ForwardCurrent() {
		t.Fatalf("expected ForwardCurrent to succeed")
	}
	s.WaitAsync()
	if p.Path != sub {
		t.Fatalf("expected forward to sub %q, got %q", sub, p.Path)
	}

	if !s.GoUpCurrent() {
		t.Fatalf("expected GoUpCurrent to succeed")
	}
	s.WaitAsync()
	if p.Path != root {
		t.Fatalf("expected GoUp to root %q, got %q", root, p.Path)
	}

	// 验证手动编辑路径提交
	s.StartEditPath()
	p.PathInput = sub
	s.CommitEditPath()
	s.WaitAsync()
	if p.Path != sub {
		t.Fatalf("expected CommitEditPath to navigate to %q, got %q", sub, p.Path)
	}

	// 验证排序切换
	s.SetSort(fsops.SortSize, false)
	if p.SortBy != fsops.SortSize || p.SortAsc {
		t.Fatalf("expected SortSize desc")
	}
}

func TestAppStateTabsAndToggles(t *testing.T) {
	root := t.TempDir()
	s := NewAppStateWithPath(root)
	s.WaitAsync()
	if len(s.Tabs) != 1 {
		t.Fatalf("expected 1 initial tab, got %d", len(s.Tabs))
	}

	// 至少保留 1 个标签页
	if s.CloseTab(s.Tabs[0].ID) {
		t.Fatalf("closing the last tab should fail")
	}

	tb2 := s.NewTab(root)
	s.WaitAsync()
	if len(s.Tabs) != 2 || s.ActiveTabID != tb2.ID {
		t.Fatalf("expected 2 tabs with second active")
	}

	if !s.CloseTab(tb2.ID) || len(s.Tabs) != 1 {
		t.Fatalf("expected closing second tab to succeed")
	}

	// 验证双语、视图模式、主题与设置开关
	s.ToggleLang()
	if s.Lang != i18n.LangEN {
		t.Fatalf("expected LangEN after ToggleLang")
	}
	s.SetViewMode(ViewGrid)
	if s.ViewMode != ViewGrid {
		t.Fatalf("expected ViewGrid")
	}
	s.SetThemeMode(theme.ModeLight)
	if s.ThemeMode != theme.ModeLight {
		t.Fatalf("expected ModeLight")
	}
	s.ToggleSettings()
	if !s.SettingsOpen {
		t.Fatalf("expected SettingsOpen=true")
	}
}
