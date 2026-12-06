package core

import (
	"path/filepath"
	"testing"

	"zfm/internal/i18n"
	"zfm/internal/theme"
)

func TestPaneHistoryAndNavigation(t *testing.T) {
	p := NewPaneState("/tmp")
	if p.CanBack() || p.CanForward() {
		t.Fatalf("initial pane should not have back/forward history")
	}

	p.Navigate("/tmp/a")
	p.Navigate("/tmp/a/b")
	if !p.CanBack() || p.CanForward() {
		t.Fatalf("expected CanBack=true, CanForward=false")
	}

	if !p.Back() || p.Path != filepath.Clean("/tmp/a") {
		t.Fatalf("expected back to /tmp/a, got %q", p.Path)
	}
	if !p.CanForward() {
		t.Fatalf("expected CanForward=true after Back")
	}
	if !p.Forward() || p.Path != filepath.Clean("/tmp/a/b") {
		t.Fatalf("expected forward to /tmp/a/b, got %q", p.Path)
	}
	if !p.GoUp() || p.Path != filepath.Clean("/tmp/a") {
		t.Fatalf("expected GoUp to /tmp/a, got %q", p.Path)
	}
}

func TestAppStateTabsAndToggles(t *testing.T) {
	s := NewAppState()
	if len(s.Tabs) != 1 {
		t.Fatalf("expected 1 initial tab, got %d", len(s.Tabs))
	}

	// 至少保留 1 个标签页
	if s.CloseTab(s.Tabs[0].ID) {
		t.Fatalf("closing the last tab should fail")
	}

	tb2 := s.NewTab(filepath.Join(s.HomeDir, "Downloads"))
	if len(s.Tabs) != 2 || s.ActiveTabID != tb2.ID {
		t.Fatalf("expected 2 tabs with second active")
	}

	if !s.CloseTab(tb2.ID) || len(s.Tabs) != 1 {
		t.Fatalf("expected closing second tab to succeed")
	}

	// 验证双语、视图模式、隐藏文件与主题切换
	s.ToggleLang()
	if s.Lang != i18n.LangEN {
		t.Fatalf("expected LangEN after ToggleLang")
	}
	s.SetViewMode(ViewGrid)
	if s.ViewMode != ViewGrid {
		t.Fatalf("expected ViewGrid")
	}
	s.ToggleHidden()
	if !s.ShowHidden {
		t.Fatalf("expected ShowHidden=true")
	}
	s.ToggleTheme(true)
	if s.ThemeMode != theme.ModeLight {
		t.Fatalf("expected ModeLight when toggling from dark")
	}
}
