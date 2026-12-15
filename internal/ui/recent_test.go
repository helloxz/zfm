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

	// 2. 记录一条文件后，视图自动刷新并展示文件名、「打开时间」与「位置」列；
	// 面包屑行内不再渲染「清空最近打开」按钮，清空入口仅保留在空白区右键菜单。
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
	clearLabel := i18n.T(i18n.LangZH, i18n.MenuClearRecent)
	if tt.HasText(clearLabel) {
		t.Fatalf("expected no inline clear recent button in toolbar, texts=%v", tt.Texts())
	}

	// 3. 空白区右键菜单选择「清空最近打开」应清空并回到空态
	tt.RightClickAt(760, 620)
	tt.Frame()
	if !menuContains(tt.Menu(), clearLabel) {
		t.Fatalf("expected background menu item %q, menu=%v", clearLabel, tt.Menu())
	}
	if err := tt.ChooseMenuItem(clearLabel); err != nil {
		t.Fatalf("choose clear recent from background menu: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()

	if state.RecentCount() != 0 {
		t.Fatalf("expected 0 recent items after clearing from context menu, got %d", state.RecentCount())
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.EmptyRecentDir)) {
		t.Fatalf("expected empty placeholder after clearing recent")
	}

	// 4. 确认虚拟路径不可作为拖拽投放目标
	if canDropIntoDir(fileDragPayload{SinglePath: doc, SourceDir: sub}, platform.VirtualRecentPath) {
		t.Fatal("VirtualRecentPath must reject drops")
	}
}

// TestRecentAndTrashDisablePathInput 验证「最近打开」与废纸篓/回收站视图不提供路径输入：
// Cmd/Ctrl+L 不进入编辑态、面包屑尾部不再有可点击的编辑热区；普通目录保持原行为。
func TestRecentAndTrashDisablePathInput(t *testing.T) {
	root := t.TempDir()
	trashDir := filepath.Join(root, ".Trash")
	if err := os.MkdirAll(trashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	platform.SetTrashDirHandler(func() string { return trashDir })
	defer platform.SetTrashDirHandler(nil)

	state := core.NewAppStateWithPath(root)
	state.HomeDir = root
	defer state.Close()
	state.WaitAllAsync()

	app := NewAppView(state, nil)
	app.disableNativeDrag = true
	tt := ui.NewTester(app.View, 1280, 800)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	editLabel := i18n.T(i18n.LangZH, i18n.EditPath)
	placeholder := i18n.T(i18n.LangZH, i18n.PathPlaceholder)
	assertPathInputDisabled := func(name string) {
		t.Helper()
		state.WaitAllAsync()
		tt.Frame()
		if _, ok := tt.Find(editLabel); ok {
			t.Fatalf("%s: breadcrumb edit area must not be rendered, texts=%v", name, tt.Texts())
		}
		tt.Key(ui.Cmd, ui.KeyL)
		tt.Frame()
		if state.ActivePane().EditingPath {
			t.Fatalf("%s: Cmd+L must not enter path editing", name)
		}
		if _, ok := tt.Find(placeholder); ok {
			t.Fatalf("%s: path editor placeholder must not appear", name)
		}
	}

	state.NavigateCurrent(platform.VirtualRecentPath)
	if !state.ActivePane().IsRecent() {
		t.Fatalf("expected recent view, got %q", state.ActivePane().Path)
	}
	assertPathInputDisabled("recent")

	state.OpenTrash()
	if !state.ActivePane().IsTrash() {
		t.Fatalf("expected trash view, got %q", state.ActivePane().Path)
	}
	assertPathInputDisabled("trash")

	// 普通目录仍保留路径编辑入口与 Cmd+L 快捷键
	state.NavigateCurrent(root)
	state.WaitAllAsync()
	tt.Frame()
	if _, ok := tt.Find(editLabel); !ok {
		t.Fatalf("expected breadcrumb edit area in normal directory, texts=%v", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyL)
	tt.Frame()
	if !state.ActivePane().EditingPath {
		t.Fatal("expected Cmd+L to enter path editing in normal directory")
	}
}

// TestRecentRecordsArchiveSpacePreview 验证空格预览压缩包后，「最近打开」视图能看到该压缩包。
func TestRecentRecordsArchiveSpacePreview(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "project.zip")
	writeUITestZip(t, zipPath, map[string]string{"README.md": "# Project"})

	state := core.NewAppStateWithPath(dir)
	defer state.Close()
	state.WaitAllAsync()
	app := NewAppView(state, nil)
	tt := ui.NewTester(app.View, 1000, 680)
	tt.SetDark(true)
	tt.Frame()

	clickRow(t, tt, "project.zip")
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()
	if !state.ArchivePreview.Open {
		t.Fatal("expected Space to open archive preview")
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if state.ArchivePreview.Open {
		t.Fatal("expected Space to close archive preview")
	}

	if state.RecentCount() != 1 || state.RecentSnapshot()[0].Path != zipPath {
		t.Fatalf("expected archive preview recorded in recent, got %+v", state.RecentSnapshot())
	}

	// 点击侧边栏「最近打开」后能看到刚预览过的压缩包
	if err := tt.Click(i18n.T(state.Lang, i18n.Recent)); err != nil {
		t.Fatalf("click recent sidebar entry: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if !state.ActivePane().IsRecent() {
		t.Fatalf("expected active pane in recent view, got %q", state.ActivePane().Path)
	}
	if !tt.HasText("project.zip") {
		t.Fatalf("expected previewed archive project.zip visible in recent view, texts=%v", tt.Texts())
	}
}
