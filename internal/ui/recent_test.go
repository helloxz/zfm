package zfmui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

func TestRecentSidebarAndViewUI(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "notes")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := filepath.Join(sub, "plan.md")
	if err := os.WriteFile(doc, []byte("# plan"), 0o644); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(root)
	state.HomeDir = root
	state.WaitAllAsync()

	app := NewAppView(state, nil)
	app.disableNativeDrag = true
	tt := ui.NewTester(app.View, 1280, 800)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	// 1. 侧边栏「快速访问」存在「最近打开」入口，点击后进入最近打开空态
	recentLabel := i18n.T(i18n.LangZH, i18n.Recent)
	if err := tt.Click(recentLabel); err != nil {
		t.Fatalf("click sidebar quick access entry %q: %v", recentLabel, err)
	}
	state.WaitAllAsync()
	tt.Frame()

	if !state.ActivePane().IsRecent() {
		t.Fatalf("expected active pane in recent view, got %q", state.ActivePane().Path)
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.EmptyRecentDir)) {
		t.Fatalf("expected empty recent placeholder %q, texts=%v", i18n.T(i18n.LangZH, i18n.EmptyRecentDir), tt.Texts())
	}
	if tabDisplayTitle(state.ActiveTab(), i18n.LangZH) != recentLabel {
		t.Fatalf("unexpected tab title: %q", tabDisplayTitle(state.ActiveTab(), i18n.LangZH))
	}
	if tip := tabTooltip(state.ActiveTab(), i18n.LangZH); tip != "" {
		t.Fatalf("recent tab tooltip must not expose internal protocol, got %q", tip)
	}

	// 2. 记录一条文件后，视图自动刷新并展示文件名、「打开时间」与「位置」列，且提供「清空最近打开」按钮
	state.RecordRecentFile(doc)
	state.WaitAllAsync()
	tt.Frame()

	if !tt.HasText("plan.md") {
		t.Fatalf("expected recent file plan.md visible, texts=%v", tt.Texts())
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.ColOpenedAt)) {
		t.Fatalf("expected column header %q", i18n.T(i18n.LangZH, i18n.ColOpenedAt))
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.ColLocation)) {
		t.Fatalf("expected column header %q", i18n.T(i18n.LangZH, i18n.ColLocation))
	}
	if !tt.HasText(filepath.Join("~", "notes")) {
		t.Fatalf("expected folded parent location ~/notes visible, texts=%v", tt.Texts())
	}

	// 3. 点击面包屑右侧「清空最近打开」按钮应清空并回到空态
	clearLabel := i18n.T(i18n.LangZH, i18n.MenuClearRecent)
	if err := tt.Click(clearLabel); err != nil {
		t.Fatalf("click clear button %q: %v", clearLabel, err)
	}
	state.WaitAllAsync()
	tt.Frame()

	if state.RecentCount() != 0 {
		t.Fatalf("expected 0 recent items after clicking clear, got %d", state.RecentCount())
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.EmptyRecentDir)) {
		t.Fatalf("expected empty placeholder after clearing recent")
	}

	// 4. 确认虚拟路径不可作为拖拽投放目标
	if canDropIntoDir(fileDragPayload{SinglePath: doc, SourceDir: sub}, platform.VirtualRecentPath) {
		t.Fatal("VirtualRecentPath must reject drops")
	}
}
