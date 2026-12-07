package zfmui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
)

func TestTextEditorModalEditSaveFindAndStatusBar(t *testing.T) {
	root := t.TempDir()
	goPath := filepath.Join(root, "demo.go")
	origSrc := "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"你好世界\")\n}\n"
	if err := os.WriteFile(goPath, []byte(origSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	// 1. 选中 demo.go 并通过快捷键 Cmd/Ctrl+E 打开内置文本编辑器弹窗
	pane := state.ActivePane()
	pane.SelectedRow = 0
	tt.Key(ui.Cmd, ui.KeyE)
	state.WaitAllAsync()
	tt.Frame()

	if !state.Editor.Open {
		t.Fatal("expected text editor modal to open on Cmd/Ctrl+E")
	}
	if v.editorView.buf == nil || v.editorView.state == nil {
		t.Fatal("expected editor buffer and state initialized")
	}
	if l := v.editorView.buf.Language(); l == nil || l.Name != "Go" {
		t.Fatalf("expected Go syntax highlighting, got %v", l)
	}
	if v.editorView.state.LineNumbers != editor.LineNumbersOn {
		t.Fatalf("expected LineNumbersOn by default")
	}

	// 验证 CJK 字符按 Unicode 列号计数（而非 UTF-8 字节偏移）
	// 第 6 行（index 5）内容为 `\tfmt.Println("你好世界")`
	line5 := v.editorView.buf.Line(5)
	idxWorld := strings.Index(line5, "世界")
	if idxWorld < 0 {
		t.Fatalf("unexpected line 5: %q", line5)
	}
	v.editorView.state.GoTo(editor.Pos{Line: 5, Col: idxWorld})
	tt.Frame()
	wantCursor := "行 6, 列 17" // \t(1) + fmt.Println("(13) + 你(14) + 好(15) -> 下一列为 17 (1-based)
	if got := v.editorView.cursorStatusText(i18n.LangZH); got != wantCursor {
		t.Fatalf("CJK cursor column = %q, want %q", got, wantCursor)
	}

	// 2. 验证自动换行按钮点击切换
	if err := tt.Click(i18n.T(state.Lang, i18n.EditorWrap)); err != nil {
		t.Fatalf("click word wrap toggle: %v", err)
	}
	if !v.editorView.softWrap || !v.editorView.state.SoftWrap {
		t.Fatal("expected SoftWrap=true after clicking wrap toggle")
	}

	// 3. 验证查找栏打开后按 Escape 仅关闭查找栏，不会误关编辑器弹窗
	if err := tt.Click(i18n.T(state.Lang, i18n.EditorFind)); err != nil {
		t.Fatalf("click find button: %v", err)
	}
	tt.Frame()
	saveSnapshot(t, tt, "editor_modal_dark.png")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !state.Editor.Open {
		t.Fatal("Escape inside FindBar must NOT close the text editor modal")
	}

	// 4. 修改文本 + 切换行尾为 CRLF，验证未保存保护弹窗，再通过 Cmd/Ctrl+S 落盘
	v.editorView.buf.Edit(editor.Edit{Start: 0, End: 0, Text: "// edited\n"})
	v.editorView.buf.SetLineEnding("\r\n")
	v.editorView.lineEndingDirty = true
	tt.Frame()

	if !v.editorView.isDirty(&state.Editor) {
		t.Fatal("expected editor to be dirty after edit")
	}

	// Cmd/Ctrl+W 弹出未保存确认框，不直接关闭
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if !v.editorView.unsavedConfirm || !state.Editor.Open {
		t.Fatal("expected unsaved changes confirmation modal on Cmd/Ctrl+W")
	}
	// 点击取消返回编辑
	if err := tt.Click(i18n.T(state.Lang, i18n.Cancel)); err != nil {
		t.Fatalf("click cancel in unsaved confirm modal: %v", err)
	}
	if v.editorView.unsavedConfirm {
		t.Fatal("expected unsaved confirm modal closed after cancel")
	}

	// Cmd/Ctrl+S 保存并验证 CRLF 落盘
	tt.Key(ui.Cmd, ui.KeyS)
	state.WaitAllAsync()
	tt.Frame()
	if v.editorView.isDirty(&state.Editor) {
		t.Fatal("expected dirty cleared after Cmd/Ctrl+S save")
	}
	diskBytes, err := os.ReadFile(goPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(diskBytes), "// edited\r\n") {
		t.Fatalf("expected CRLF saved content, got %q", string(diskBytes[:min(24, len(diskBytes))]))
	}

	// 5. 已保存状态下 Cmd/Ctrl+W 直接关闭并立即释放 Buffer 内存
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if state.Editor.Open || v.editorView.buf != nil || v.editorView.state != nil {
		t.Fatal("expected editor closed and UI buffer/state released on clean Cmd/Ctrl+W")
	}
}

func TestTextEditorModalReadOnlyAndDiscard(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "hosts")
	if err := os.WriteFile(path, []byte("127.0.0.1 localhost\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1000, 680)
	tt.SetDark(false)
	tt.Frame()

	// 1. 只读模式打开无后缀文件（如废纸篓或无写权限文件）
	state.OpenTextEditor(fsops.Entry{Name: "hosts", Path: path, Size: 20}, true)
	state.WaitAllAsync()
	tt.Frame()
	saveSnapshot(t, tt, "editor_modal_light_readonly.png")

	if !v.editorView.state.ReadOnly {
		t.Fatal("expected ReadOnly=true on editor.State")
	}
	if _, found := tt.Find(i18n.T(state.Lang, i18n.EditorSave)); found {
		t.Fatal("save button should be hidden in read-only mode")
	}
	state.CloseTextEditor()
	tt.Frame()

	// 2. 可写模式修改后在未保存确认框点击“不保存”直接放弃并关闭
	state.OpenTextEditor(fsops.Entry{Name: "hosts", Path: path, Size: 20}, false)
	state.WaitAllAsync()
	tt.Frame()

	v.editorView.buf.Edit(editor.Edit{Start: 0, End: 0, Text: "# temp\n"})
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()

	if err := tt.Click(i18n.T(state.Lang, i18n.EditorDontSave)); err != nil {
		t.Fatalf("click Don't Save in unsaved confirm modal: %v", err)
	}
	tt.Frame()

	if state.Editor.Open || v.editorView.buf != nil {
		t.Fatal("expected editor closed and released after Don't Save")
	}
	diskBytes, _ := os.ReadFile(path)
	if string(diskBytes) != "127.0.0.1 localhost\n" {
		t.Fatalf("file should remain unchanged after Don't Save, got %q", string(diskBytes))
	}
}

// TestTextEditorModalCloseByEscapeAndOutsideClick 验证编辑器弹窗支持 ESC 与点击外部关闭，
// 且存在未保存修改时必须先经过二次确认，不能直接丢弃内容。
func TestTextEditorModalCloseByEscapeAndOutsideClick(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "notes.txt")
	origSrc := "hello\n"
	if err := os.WriteFile(path, []byte(origSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()
	state.ActivePane().SelectedRow = 0

	openEditor := func() {
		t.Helper()
		tt.Key(ui.Cmd, ui.KeyE)
		state.WaitAllAsync()
		tt.Frame()
		if !state.Editor.Open || v.editorView.buf == nil {
			t.Fatal("expected text editor modal opened and loaded")
		}
	}

	// 1. 无修改时按 ESC 直接关闭并释放 Buffer
	openEditor()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if state.Editor.Open || v.editorView.buf != nil || v.editorView.state != nil {
		t.Fatal("expected ESC to close clean editor and release buffer")
	}

	// 2. 无修改时点击弹窗外部（遮罩）同样直接关闭
	openEditor()
	tt.ClickAt(8, 8)
	tt.Frame()
	if state.Editor.Open {
		t.Fatal("expected outside click to close clean editor")
	}

	// 3. 有未保存修改时，ESC 先弹确认框而不是直接丢弃
	openEditor()
	v.editorView.buf.Edit(editor.Edit{Start: 0, End: 0, Text: "draft\n"})
	tt.Frame()
	if !v.editorView.isDirty(&state.Editor) {
		t.Fatal("expected editor dirty after edit")
	}
	saveSnapshot(t, tt, "editor_modal_dirty_save_icon.png")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !state.Editor.Open || !v.editorView.unsavedConfirm {
		t.Fatal("expected unsaved confirm on ESC with dirty editor")
	}
	// 取消后回到编辑器，内容仍在
	if err := tt.Click(i18n.T(state.Lang, i18n.Cancel)); err != nil {
		t.Fatalf("click cancel in unsaved confirm modal: %v", err)
	}
	tt.Frame()
	if v.editorView.unsavedConfirm || !state.Editor.Open {
		t.Fatal("expected editor kept open after cancel")
	}

	// 4. 有未保存修改时，点击外部同样先弹确认框；选择“不保存”后关闭且磁盘不变
	tt.ClickAt(8, 8)
	tt.Frame()
	if !v.editorView.unsavedConfirm {
		t.Fatal("expected unsaved confirm on outside click with dirty editor")
	}
	if err := tt.Click(i18n.T(state.Lang, i18n.EditorDontSave)); err != nil {
		t.Fatalf("click Don't Save in unsaved confirm modal: %v", err)
	}
	tt.Frame()
	if state.Editor.Open || v.editorView.buf != nil {
		t.Fatal("expected editor closed and released after discard")
	}
	if got, _ := os.ReadFile(path); string(got) != origSrc {
		t.Fatalf("file changed after discard: %q", string(got))
	}

	// 5. 顶栏保存按钮为 28×28 图标按钮：有修改时可点击落盘且不关闭弹窗
	openEditor()
	v.editorView.buf.Edit(editor.Edit{Start: 0, End: 0, Text: "saved\n"})
	tt.Frame()
	if err := tt.Click(i18n.T(state.Lang, i18n.EditorSave)); err != nil {
		t.Fatalf("click header save icon button: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if v.editorView.isDirty(&state.Editor) {
		t.Fatal("expected dirty cleared after clicking save icon button")
	}
	if !state.Editor.Open {
		t.Fatal("expected save icon button to keep editor open")
	}
	if got, _ := os.ReadFile(path); string(got) != "saved\n"+origSrc {
		t.Fatalf("unexpected saved content: %q", string(got))
	}
}
