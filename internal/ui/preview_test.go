package zfmui

import (
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/platform"
)

// setupPreviewDir 创建一组用于空格预览测试的条目：
// 一张内置可预览图片、一个文本文件、一个 Markdown、一个不支持的压缩包与一个目录。
func setupPreviewDir(t *testing.T) (dir string, state *core.AppState, v *AppView, tt *ui.Tester) {
	t.Helper()
	dir = t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("notes.txt", "hello world\n")
	write("guide.md", "# Guide\n\n- item\n")
	write("archive.zip", "PK\x03\x04")
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeViewerTestPNG(t, filepath.Join(dir, "photo.png"), 32, 24, color.NRGBA{R: 20, G: 120, B: 220, A: 255})

	state = core.NewAppStateWithPath(dir)
	state.WaitAllAsync()
	v = NewAppView(state, nil)
	tt = ui.NewTester(v.View, 1000, 680)
	tt.SetDark(true)
	tt.Frame()
	return dir, state, v, tt
}

// clickRow 选中指定名称的条目并推进一帧，保证表格拿到键盘焦点。
func clickRow(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatalf("click %q: %v", name, err)
	}
	tt.Frame()
}

// TestSpacePreviewImageOpensAndClosesViewer 验证图片按下空格打开内置查看器，再按空格关闭。
func TestSpacePreviewImageOpensAndClosesViewer(t *testing.T) {
	_, state, v, tt := setupPreviewDir(t)

	clickRow(t, tt, "photo.png")
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()

	if !state.ImageViewer.Open {
		t.Fatal("expected image viewer opened by Space")
	}
	if v.imageViewerView.bmp == nil {
		t.Fatal("expected decoded bitmap in image viewer")
	}

	// 查看器打开后再按空格：与访达 Quick Look 一致，直接关闭
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if state.ImageViewer.Open {
		t.Fatal("expected Space to close the image viewer")
	}
	if v.imageViewerView.bmp != nil {
		t.Fatal("expected viewer bitmap released after close")
	}

	// 关闭后键盘焦点应回到文件列表，方向键继续可用
	rowBefore := state.ActivePane().SelectedRow
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if state.ActivePane().SelectedRow == rowBefore {
		t.Fatal("expected focus restored to the file list after closing the viewer")
	}
}

// TestSpacePreviewTextOpensEditableEditor 验证文本文件打开可编辑编辑器，且空格不会关闭编辑器。
func TestSpacePreviewTextOpensEditableEditor(t *testing.T) {
	_, state, v, tt := setupPreviewDir(t)

	clickRow(t, tt, "notes.txt")
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()

	if !state.Editor.Open {
		t.Fatal("expected text editor opened by Space")
	}
	if state.Editor.ReadOnly {
		t.Fatal("expected editable editor for a regular text file")
	}
	if v.editorView.buf == nil {
		t.Fatal("expected editor buffer built after load")
	}

	// 空格在可编辑正文里是输入字符，不得关闭编辑器
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !state.Editor.Open {
		t.Fatal("Space must not close an editable text editor")
	}
}

// TestSpacePreviewMarkdownEntersPreview 验证 Markdown 打开后自动进入预览，空格不会关闭，Esc 可关闭。
func TestSpacePreviewMarkdownEntersPreview(t *testing.T) {
	_, state, v, tt := setupPreviewDir(t)

	clickRow(t, tt, "guide.md")
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()

	if !state.Editor.Open {
		t.Fatal("expected editor opened for markdown")
	}
	if !v.editorView.md.open {
		t.Fatal("expected markdown preview entered automatically")
	}
	if v.editorView.md.tooLarge {
		t.Fatal("small markdown should not exceed preview limits")
	}

	// 预览态下空格不关闭编辑器（避免与翻页/输入语义冲突）
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !state.Editor.Open || !v.editorView.md.open {
		t.Fatal("Space must not close the markdown preview")
	}

	// Esc 先退出预览（与 VS Code 一致），再按一次才关闭编辑器
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !state.Editor.Open || v.editorView.md.open {
		t.Fatal("expected first Esc to leave the markdown preview")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if state.Editor.Open {
		t.Fatal("expected second Esc to close the editor")
	}
}

// TestSpacePreviewUnsupportedAndDirectory 验证压缩包与目录按下空格无任何效果。
func TestSpacePreviewUnsupportedAndDirectory(t *testing.T) {
	dir, state, _, tt := setupPreviewDir(t)

	clickRow(t, tt, "archive.zip")
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if state.Editor.Open || state.ImageViewer.Open {
		t.Fatal("unsupported file type must not preview")
	}

	clickRow(t, tt, "sub")
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if state.Editor.Open || state.ImageViewer.Open {
		t.Fatal("directory must not preview")
	}
	if state.ActivePane().Path != dir {
		t.Fatalf("Space must not navigate into a directory, path=%q", state.ActivePane().Path)
	}
}

// TestSpacePreviewMultiSelectionNoop 验证多选时空格无效果。
func TestSpacePreviewMultiSelectionNoop(t *testing.T) {
	_, state, v, tt := setupPreviewDir(t)

	clickRow(t, tt, "notes.txt")
	if err := tt.ClickWith(ui.Cmd, "photo.png"); err != nil {
		t.Fatalf("cmd-click photo.png: %v", err)
	}
	tt.Frame()
	if got := v.paneViewFor(state.ActivePane()).selection.Len(); got != 2 {
		t.Fatalf("expected 2 selected rows, got %d", got)
	}

	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if state.Editor.Open || state.ImageViewer.Open {
		t.Fatal("multi-selection must not preview")
	}
}

// TestSpacePreviewInputsAndRename 验证输入框与行内重命名里的空格只作为文本输入。
func TestSpacePreviewInputsAndRename(t *testing.T) {
	_, state, _, tt := setupPreviewDir(t)

	// 1. 搜索框：Cmd+F 聚焦后输入空格，不得触发预览
	clickRow(t, tt, "photo.png")
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.TypeKey(0, ui.KeySpace, " ")
	tt.Frame()
	if state.ActivePane().SearchQuery != " " {
		t.Fatalf("expected a space typed into the search box, got %q", state.ActivePane().SearchQuery)
	}
	if state.Editor.Open || state.ImageViewer.Open {
		t.Fatal("space in the search box must not preview")
	}

	// 清空过滤并退出输入态
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if state.ActivePane().SearchQuery != "" {
		t.Fatalf("expected search cleared by Esc, got %q", state.ActivePane().SearchQuery)
	}

	// 2. 行内重命名：空格写入文件名输入框，不得触发预览
	clickRow(t, tt, "notes.txt")
	tt.Key(0, ui.KeyF2)
	tt.Frame()
	pane := state.ActivePane()
	if pane.RenamingPath == "" {
		t.Fatal("expected inline rename started by F2")
	}
	tt.TypeKey(0, ui.KeySpace, " ")
	tt.Frame()
	if !strings.Contains(pane.RenameInput, " ") {
		t.Fatalf("expected space typed into the rename input, got %q", pane.RenameInput)
	}
	if state.Editor.Open || state.ImageViewer.Open {
		t.Fatal("space during inline rename must not preview")
	}
}

// TestSpacePreviewGridWorks 验证网格视图下空格预览同样生效。
func TestSpacePreviewGridWorks(t *testing.T) {
	_, state, _, tt := setupPreviewDir(t)
	state.SetViewMode(core.ViewGrid)
	state.WaitAllAsync()
	tt.Frame()

	clickRow(t, tt, "photo.png")
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()
	if !state.ImageViewer.Open {
		t.Fatal("expected Space to open the image viewer from the grid view")
	}
}

// TestSpacePreviewKeyboardSelection 验证用方向键改变选中行后，空格预览作用于当前焦点行。
func TestSpacePreviewKeyboardSelection(t *testing.T) {
	dir, state, _, tt := setupPreviewDir(t)
	state.SetSort(fsops.SortName, true)
	state.WaitAllAsync()
	tt.Frame()

	// 名称升序下：archive.zip → guide.md，从压缩包向下移动一格后按空格应预览 Markdown
	clickRow(t, tt, "archive.zip")
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	pane := state.ActivePane()
	if pane.SelectedRow < 0 || pane.SelectedRow >= len(pane.Visible) {
		t.Fatalf("expected a focused row after KeyDown, got %d", pane.SelectedRow)
	}
	if got := pane.Visible[pane.SelectedRow].Name; got != "guide.md" {
		t.Fatalf("expected keyboard selection on guide.md, got %q", got)
	}

	tt.Key(0, ui.KeySpace)
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()
	if !state.Editor.Open || state.Editor.Path != filepath.Join(dir, "guide.md") {
		t.Fatalf("expected Space to preview the keyboard-focused markdown, editor=%v path=%q", state.Editor.Open, state.Editor.Path)
	}
}

// TestPreviewSelectedSkipsVirtualTrash 验证虚拟回收站条目不参与空格预览。
func TestPreviewSelectedSkipsVirtualTrash(t *testing.T) {
	dir := t.TempDir()
	state := core.NewAppStateWithPath(dir)
	state.WaitAllAsync()
	v := NewAppView(state, nil)

	pane := &core.PaneState{
		Path: platform.VirtualTrashPath,
		Visible: []fsops.Entry{{
			Name: "stale.txt", Path: "/stale/stale.txt", Ext: "txt", Size: 4,
		}},
	}
	pv := v.paneViewFor(state.ActivePane())
	pv.selection.Clear()
	pv.selection.Add("/stale/stale.txt")

	v.previewSelected(pane, pv)
	if state.Editor.Open || state.ImageViewer.Open {
		t.Fatal("virtual trash entries must not preview")
	}
}

// TestIsMarkdownPath 覆盖 Markdown 路径判定，防止后续改动收起扩展名与约定文件名规则。
func TestIsMarkdownPath(t *testing.T) {
	cases := []struct {
		path string
		name string
		want bool
	}{
		{"a.md", "a.md", true},
		{"a.markdown", "a.markdown", true},
		{"a.mdx", "a.mdx", true},
		{"a.mkd", "a.mkd", true},
		{"README", "README", true},
		{"CHANGELOG", "CHANGELOG", true},
		{"notes.txt", "notes.txt", false},
		{"", "", false},
	}
	for _, tc := range cases {
		if got := isMarkdownPath(tc.path, tc.name); got != tc.want {
			t.Fatalf("isMarkdownPath(%q, %q) = %v, want %v", tc.path, tc.name, got, tc.want)
		}
	}
}
