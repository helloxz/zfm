package zfmui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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
	if !state.EditorWordWrap {
		t.Fatal("word wrap toggle should be persisted into AppState")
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

// openEditorOn 选中指定文件并用 Cmd/Ctrl+E 打开内置编辑器，供 Markdown 预览测试复用。
func openEditorOn(t *testing.T, tt *ui.Tester, state *core.AppState, name string) {
	t.Helper()
	pane := state.ActivePane()
	idx := -1
	for i, entry := range pane.Visible {
		if entry.Name == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatalf("%q not found in %v", name, pane.Visible)
	}
	pane.SelectedRow = idx
	tt.Key(ui.Cmd, ui.KeyE)
	state.WaitAllAsync()
	tt.Frame()
	if !state.Editor.Open {
		t.Fatalf("expected editor to open for %q", name)
	}
}

func TestMarkdownPreviewToggleEscAndRelease(t *testing.T) {
	root := t.TempDir()
	mdPath := filepath.Join(root, "README.md")
	content := "# 预览标题\n\n正文 **加粗** 与 `code`。\n\n- 列表项\n\n> 引用\n\n| 列 A | 列 B |\n|---|---|\n| 1 | 2 |\n\n```go\nfmt.Println(\"hi\")\n```\n\n![示意图](shot.png)\n"
	if err := os.WriteFile(mdPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestPNG(t, filepath.Join(root, "shot.png"), 120, 80)

	state := core.NewAppStateWithPath(root)
	state.CacheDir = t.TempDir()
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	openEditorOn(t, tt, state, "README.md")
	if !isMarkdownEditor(&state.Editor, &v.editorView) {
		t.Fatal("expected README.md to be recognized as Markdown")
	}

	previewLabel := i18n.T(state.Lang, i18n.EditorPreview)
	if err := tt.Click(previewLabel); err != nil {
		t.Fatalf("click preview button: %v", err)
	}
	tt.Frame()
	if !v.editorView.preview.open || !v.editorView.preview.markdown {
		t.Fatal("expected markdown preview open")
	}
	if v.editorView.preview.text == "" || v.editorView.preview.opts == nil || v.editorView.preview.images == nil {
		t.Fatal("expected preview snapshot and image loader to be initialized")
	}
	for _, want := range []string{"预览标题", "正文", "code", "列表项", "引用", "列 A", "fmt.Println(\"hi\")"} {
		if !tt.HasText(want) {
			t.Fatalf("preview is missing %q in %v", want, tt.Texts())
		}
	}
	saveSnapshot(t, tt, "editor_markdown_preview.png")

	// 本地图片由后台 goroutine 解码，完成后应重绘为图像而不是 alt 文本。
	v.editorView.preview.images.WaitIdle()
	tt.Frame()

	// Esc 只退出预览，不关闭弹窗，并释放预览资源。
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !state.Editor.Open {
		t.Fatal("Escape in preview must not close the editor modal")
	}
	md := &v.editorView.preview
	if md.open || md.opts != nil || md.images != nil || md.text != "" {
		t.Fatalf("preview resources not released: %+v", md)
	}
	if v.editorView.buf == nil {
		t.Fatal("editor buffer must stay alive after leaving preview")
	}

	// 再次进入预览后关闭弹窗，reset 同样要清理预览资源。
	if err := tt.Click(previewLabel); err != nil {
		t.Fatalf("click preview again: %v", err)
	}
	tt.Frame()
	if !md.open {
		t.Fatal("expected preview reopened")
	}
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if state.Editor.Open {
		t.Fatal("expected Cmd/Ctrl+W to close the editor modal")
	}
	if v.editorView.buf != nil || md.open || md.opts != nil || md.images != nil {
		t.Fatal("editor and preview state must be reset on close")
	}
}

func TestTextPreviewToggleAndLargeMarkdownFallback(t *testing.T) {
	root := t.TempDir()
	var big strings.Builder
	big.WriteString("# 大文件\n\n")
	for i := 0; i < mdPreviewDocMaxLines+10; i++ {
		big.WriteString("- item\n")
	}
	if err := os.WriteFile(filepath.Join(root, "big.md"), []byte(big.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "demo.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(root)
	state.CacheDir = t.TempDir()
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	previewLabel := i18n.T(state.Lang, i18n.EditorPreview)

	// 1. 非 Markdown 文件同样提供预览入口，进入只读文本预览。
	openEditorOn(t, tt, state, "demo.go")
	if err := tt.Click(previewLabel); err != nil {
		t.Fatalf("preview button must exist for non-Markdown text files: %v", err)
	}
	tt.Frame()
	p := &v.editorView.preview
	if !p.open || p.markdown {
		t.Fatalf("expected read-only text preview, got open=%v markdown=%v", p.open, p.markdown)
	}
	if !v.editorView.state.ReadOnly {
		t.Fatal("editor state must be read-only while previewing")
	}
	if v.editorView.state.LineNumbers != editor.LineNumbersOff || v.editorView.state.CursorShape != editor.CursorNone {
		t.Fatal("text preview should hide line numbers and caret")
	}
	saveSnapshot(t, tt, "editor_text_preview.png")

	// Esc 只退出预览，回到可编辑状态且不关闭弹窗。
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !state.Editor.Open || p.open {
		t.Fatal("Escape should leave text preview and keep the editor open")
	}
	if v.editorView.state.ReadOnly {
		t.Fatal("editor state should be editable again after leaving preview")
	}
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if state.Editor.Open {
		t.Fatal("expected demo.go editor closed")
	}

	// 2. 超过 Markdown 排版上限时回退为只读纯文本预览，不解析排版、不加载图片。
	openEditorOn(t, tt, state, "big.md")
	if err := tt.Click(previewLabel); err != nil {
		t.Fatalf("click preview on large markdown: %v", err)
	}
	tt.Frame()
	if !p.open || p.markdown {
		t.Fatalf("expected text fallback preview, got open=%v markdown=%v", p.open, p.markdown)
	}
	if p.text != "" || p.opts != nil || p.images != nil {
		t.Fatal("text fallback preview must not keep markdown text or image resources")
	}
	if v.editorView.state.ReadOnly != true {
		t.Fatal("fallback preview must be read-only")
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !state.Editor.Open || p.open {
		t.Fatal("Escape should leave preview and keep the editor open")
	}
}

func TestMarkdownPreviewNetworkImageDiskCache(t *testing.T) {
	root := t.TempDir()
	pngData := writeTestPNG(t, filepath.Join(root, "source.png"), 24, 18)
	if err := os.Remove(filepath.Join(root, "source.png")); err != nil {
		t.Fatal(err)
	}

	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Cache-Control", "max-age=3600")
		_, _ = w.Write(pngData)
	}))
	defer srv.Close()

	mdPath := filepath.Join(root, "README.md")
	content := "# 远程图片\n\n![远程图](" + srv.URL + "/remote.png)\n"
	if err := os.WriteFile(mdPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(root)
	state.CacheDir = t.TempDir()
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	openEditorOn(t, tt, state, "README.md")
	previewLabel := i18n.T(state.Lang, i18n.EditorPreview)
	if err := tt.Click(previewLabel); err != nil {
		t.Fatalf("click preview: %v", err)
	}
	tt.Frame()
	v.editorView.preview.images.WaitIdle()
	tt.Frame()
	if got := requests.Load(); got != 1 {
		t.Fatalf("network requests = %d, want 1", got)
	}

	// 图片应写入 <CacheDir>/md-images，供下次预览直接命中。
	cacheEntries, err := os.ReadDir(filepath.Join(state.CacheDir, "md-images"))
	if err != nil {
		t.Fatalf("read md image cache: %v", err)
	}
	bodies := 0
	for _, entry := range cacheEntries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			bodies++
		}
	}
	if bodies == 0 {
		t.Fatal("expected a cached image body on disk")
	}

	// 退出再进入应命中磁盘缓存，不再发网络请求。
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := tt.Click(previewLabel); err != nil {
		t.Fatalf("reopen preview: %v", err)
	}
	tt.Frame()
	v.editorView.preview.images.WaitIdle()
	tt.Frame()
	if got := requests.Load(); got != 1 {
		t.Fatalf("cached preview made %d requests, want 1", got)
	}
}

func TestEditorWordWrapRestoredFromState(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "demo.txt"), []byte("hello\nworld\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(root)
	state.EditorWordWrap = true // 模拟 settings.json 中已开启自动换行
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	openEditorOn(t, tt, state, "demo.txt")
	if !v.editorView.softWrap || !v.editorView.state.SoftWrap {
		t.Fatal("editor should start with word wrap restored from settings")
	}

	if err := tt.Click(i18n.T(state.Lang, i18n.EditorWrap)); err != nil {
		t.Fatalf("click word wrap toggle: %v", err)
	}
	tt.Frame()
	if v.editorView.softWrap || v.editorView.state.SoftWrap {
		t.Fatal("word wrap should be off after toggling")
	}
	if state.EditorWordWrap {
		t.Fatal("turning word wrap off should be persisted into AppState")
	}
}
