package zfmui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

// editorViewState 保存弹窗文本编辑器在 UI 层的瞬态渲染状态与缓存文本。
// 弹窗关闭时调用 reset() 立即置空 Buffer 与 State，防止大文件驻留内存。
type editorViewState struct {
	state           *editor.State
	buf             *editor.Buffer
	contentVersion  uint64
	savedSeq        uint64
	softWrap        bool
	lineEndingDirty bool
	unsavedConfirm  bool
	focusPending    bool
	manualLanguage  bool // 用户手动选择语法后，重解码不再覆盖所选语法

	// 只读预览会话（Markdown 排版预览或普通文本预览，见 editor_preview.go）；
	// 弹窗关闭与切换文件时必须 reset。
	preview editorPreviewState

	// 状态栏文本缓存：仅在版本号、光标偏移或语言变化时更新，避免渲染帧每帧格式化字符串。
	cachedBufVer     uint64
	cachedCursorOff  int
	cachedSelCount   int
	cachedLang       i18n.Lang
	cachedCursorText string
	cachedSizeVer    uint64
	cachedSizeDisk   int64
	cachedSizeDirty  bool
	cachedSizeText   string
}

func (e *editorViewState) reset() {
	e.preview.reset()
	e.state = nil
	e.buf = nil
	e.contentVersion = 0
	e.savedSeq = 0
	e.lineEndingDirty = false
	e.unsavedConfirm = false
	e.focusPending = false
	e.manualLanguage = false
	e.cachedBufVer = 0
	e.cachedCursorOff = -1
	e.cachedSelCount = 0
	e.cachedCursorText = ""
	e.cachedSizeVer = 0
	e.cachedSizeDisk = -1
	e.cachedSizeDirty = false
	e.cachedSizeText = ""
}

// 预构建暗/亮两套编辑器主题单例与排序语言列表，确保渲染帧零分配。
var (
	editorAssetsOnce sync.Once
	darkEditorTheme  *editor.Theme
	lightEditorTheme *editor.Theme
	sortedLanguages  []*editor.Language
)

func initEditorAssets() {
	darkPal := theme.Resolve(theme.ModeDark, true)
	darkEditorTheme = buildEditorTheme(darkPal)

	lightPal := theme.Resolve(theme.ModeLight, false)
	lightEditorTheme = buildEditorTheme(lightPal)

	langs := slices.Clone(editor.Languages())
	slices.SortFunc(langs, func(a, b *editor.Language) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	sortedLanguages = langs
}

func buildEditorTheme(pal *theme.Palette) *editor.Theme {
	ct := editor.DefaultTheme(pal.UI)
	ct.Background = pal.CanvasBg
	ct.Text = pal.TextPrimary
	ct.LineNumber = pal.TextMuted
	ct.ActiveLineNumber = pal.TextPrimary
	if pal.Dark {
		ct.ActiveLine = ui.RGBA(255, 255, 255, 0.04)
	} else {
		ct.ActiveLine = ui.RGBA(15, 23, 42, 0.035)
	}
	ct.Selection = pal.AccentSoft
	ct.Cursor = pal.Accent
	return ct
}

func editorThemeFor(pal *theme.Palette) *editor.Theme {
	editorAssetsOnce.Do(initEditorAssets)
	if pal.Dark {
		return darkEditorTheme
	}
	return lightEditorTheme
}

func editorLanguageList() []*editor.Language {
	editorAssetsOnce.Do(initEditorAssets)
	return sortedLanguages
}

// renderTextEditorModal 渲染内置文本编辑器居中大弹窗（顶部标题栏 + MyGo 原生代码编辑器 + 仿截图底部状态栏）。
func (v *AppView) renderTextEditorModal(c *ui.Context, pal *theme.Palette) {
	sess := &v.state.Editor
	if !sess.Open {
		// 弹窗关闭时清除空格预览的待自动预览标记，避免下次以其它方式打开同一文件被误触发
		v.pendingPreview = ""
		if v.editorView.buf != nil || v.editorView.state != nil {
			v.editorView.reset()
		}
		return
	}

	ed := &v.editorView
	lang := v.state.Lang

	// 1. 消费后台文件读取或“以编码重新打开”完成后的文本内容
	if !sess.Loading && sess.ContentVersion != 0 && sess.ContentVersion != ed.contentVersion {
		// 缓冲区即将重建，旧预览快照与图片缓存全部失效。
		ed.preview.reset()
		ver, text := v.state.ConsumeEditorLoadedText()
		var prevLang *editor.Language
		if ed.manualLanguage && ed.buf != nil {
			prevLang = ed.buf.Language()
		}
		buf := editor.NewBuffer(text)
		if prevLang != nil {
			buf.SetLanguage(prevLang)
		} else {
			buf.SetLanguage(editor.LanguageForText(sess.DisplayName, text))
		}
		ed.buf = buf
		ed.state = &editor.State{
			Buffer:      buf,
			LineNumbers: editor.LineNumbersOn,
			Indent:      editor.IndentDetect,
			SoftWrap:    ed.softWrap,
			ReadOnly:    sess.ReadOnly,
			Theme:       editorThemeFor(pal),
			Label:       sess.DisplayName,
		}
		ed.contentVersion = ver
		ed.savedSeq = sess.SavedSeq
		ed.lineEndingDirty = false
		ed.focusPending = true
		ed.cachedCursorOff = -1
		ed.cachedSizeDisk = -1

		// 空格快速预览：内容就绪后自动进入预览态。
		// Markdown 走排版预览；其余文本与超过排版上限的 Markdown 走只读文本预览，
		// 保证空格预览始终不可编辑，按 Ctrl/Cmd+E 或右键「编辑」才直接编辑。
		if v.pendingPreview != "" && v.pendingPreview == sess.Path {
			v.pendingPreview = ""
			ed.preview.enter(sess, ed, v.state.CacheDir)
			// 预览区接管键盘焦点，不再把焦点交给正文缓冲区
			ed.focusPending = false
		}
	}

	// 2. 后台保存成功后同步清除缓冲区修改标记
	if sess.SavedSeq != ed.savedSeq {
		ed.savedSeq = sess.SavedSeq
		if ed.buf != nil {
			ed.buf.MarkSaved()
		}
		ed.lineEndingDirty = false
		ed.cachedSizeDisk = -1
	}

	dirty := ed.isDirty(sess)
	if ed.state != nil {
		ed.state.SoftWrap = ed.softWrap
		// 预览态下正文一律不可编辑（只读文件本身也保持只读语义）。
		ed.state.ReadOnly = sess.ReadOnly || ed.preview.open
		ed.state.Theme = editorThemeFor(pal)
		if ed.preview.open && !ed.preview.markdown {
			// 普通文本预览隐藏行号、光标、当前行高亮与折叠标记，呈只读阅读态；
			// 退出预览或切回 Markdown 预览时恢复编辑器默认外观。
			ed.state.LineNumbers = editor.LineNumbersOff
			ed.state.CursorShape = editor.CursorNone
			ed.state.NoActiveLine = true
			ed.state.NoFolding = true
		} else {
			ed.state.LineNumbers = editor.LineNumbersOn
			ed.state.CursorShape = editor.CursorBar
			ed.state.NoActiveLine = false
			ed.state.NoFolding = false
		}
	}

	// 动态计算弹窗宽高：占窗口约 88% 并保留安全留白
	winW, winH := c.Size()
	modalW := clampFloat32(winW*0.88, 520, 1140)
	modalH := clampFloat32(winH*0.86, 380, 820)
	if winW > 24 && modalW > winW-24 {
		modalW = winW - 24
	}
	if winH > 24 && modalH > winH-24 {
		modalH = winH - 24
	}

	// 使用 ui.Overlay + Modal 替代默认 ui.Modal：
	// 1. Escape 仍由编辑器自身优先消费（查找/替换栏、选区、多光标、补全弹窗、状态栏菜单），
	//    只有编辑器没有可取消对象时才由 OverlayShortcut 兜底关闭弹窗；
	// 2. 点击遮罩（弹窗外部）同样请求关闭，但未保存修改统一先弹确认框，不会直接丢内容。
	ui.Overlay(c, func() {
		back := ui.Box(c.Key("text-editor-backdrop")).
			Absolute().
			Left(0).Top(0).Right(0).Bottom(0).
			Center().
			Background(ui.RGBA(0, 0, 0, 0.48)).
			Modal()

		// 弹窗级快捷键：Cmd/Ctrl+S 保存，Cmd/Ctrl+W 与 Esc 请求关闭（无二次确认弹窗时生效）；
		// 预览态下空格也关闭弹窗。Esc 会先经过编辑器及其上层菜单，只有它们没有消费时才会送达这里。
		// 放在面板构建之后执行，避免关闭当帧因 Buffer 已释放而闪出加载态。
		var panel ui.Element
		back.Children(func() {
			panel = ui.Column(c.Key("text-editor-panel")).
				Width(modalW).
				Height(modalH).
				Radius(10).
				Background(pal.CanvasBg).
				Border(1, pal.BorderStrong).
				Shadow(0, 16, 40, 0, ui.RGBA(0, 0, 0, 0.36)).
				Clip().
				AlignItems(ui.Stretch).
				Children(func() {
					v.renderEditorHeader(c, pal, sess, ed, dirty)
					v.renderEditorBody(c, pal, sess, ed, modalW)
					v.renderEditorStatusBar(c, pal, sess, ed, dirty)
				})
		})

		if !ed.unsavedConfirm {
			if back.OverlayShortcut(ui.Cmd, ui.KeyS) {
				v.triggerEditorSave(false)
			}
			if back.OverlayShortcut(ui.Cmd, ui.KeyW) {
				v.requestCloseEditor()
			}
			// 预览态下空格关闭弹窗（与访达快速预览一致）。这里必须用非 overlay 的
			// Shortcut：预览区（Markdown 滚动容器或只读编辑器）获得焦点后，空格会先被
			// 滚动容器当作翻页消费，OverlayShortcut 收不到。
			if ed.preview.open && back.Shortcut(0, ui.KeySpace) {
				v.requestCloseEditor()
			}
			if back.OverlayShortcut(0, ui.KeyEscape) {
				// 预览优先：Esc 先退出预览，再按一次才关闭弹窗（与 VS Code 一致）。
				if ed.preview.open {
					ed.preview.reset()
					ed.focusPending = true
				} else {
					v.requestCloseEditor()
				}
			}
		}

		// 点击弹窗外部（遮罩）请求关闭，与 Esc 行为一致：有未保存修改时先弹确认框。
		// 用面板的 PressedOutside 判断，面板内空白与挂在面板上的胶囊菜单都不算外部。
		if !ed.unsavedConfirm && panel.PressedOutside() {
			v.requestCloseEditor()
		}
	})

	// 未保存更改二次确认框（置于编辑器弹窗之上）
	if ed.unsavedConfirm {
		v.renderEditorUnsavedModal(c, pal, lang)
	}
}

func (e *editorViewState) isDirty(sess *core.EditorSession) bool {
	if sess == nil || !sess.Open || sess.Loading || sess.ReadOnly {
		return false
	}
	bufDirty := e.buf != nil && e.buf.Modified()
	return bufDirty || e.lineEndingDirty || sess.EncodingDirty()
}

// renderEditorHeader 渲染编辑器弹窗顶部标题栏（文件名、只读标记、路径、查找/保存/关闭操作）。
func (v *AppView) renderEditorHeader(c *ui.Context, pal *theme.Palette, sess *core.EditorSession, ed *editorViewState, dirty bool) {
	lang := v.state.Lang
	parentDir := filepath.Dir(sess.Path)
	if parentDir == "." {
		parentDir = ""
	}

	ui.Row(c).
		Height(42).
		Padding(0, 12, 0, 14).
		Gap(10).
		AlignItems(ui.Center).
		Justify(ui.SpaceBetween).
		Background(pal.ShellBg).
		BorderWidth(0, 0, 1, 0).
		BorderColor(pal.Border).
		Shrink(0).
		Children(func() {
			// 左侧：文件图标 + 名称 + 只读标签 + 轻量所在路径
			ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Clip().Children(func() {
				fileIcon := icons.File
				if ed.buf != nil && ed.buf.Language() != nil {
					fileIcon = icons.FileCode
				}
				ui.Icon(c, icons.Get(fileIcon)).FontSize(14).TextColor(pal.Accent).Shrink(0)

				ui.Text(c, sess.DisplayName).
					FontSize(13).
					FontWeight(500).
					TextColor(pal.TextPrimary).
					SingleLine().
					Shrink(0)

				if dirty {
					ui.Box(c).
						Width(6).
						Height(6).
						Radius(3).
						Background(pal.Accent).
						Shrink(0)
				}

				if sess.ReadOnly {
					ui.Box(c).
						Padding(2, 6).
						Radius(4).
						Background(pal.SurfaceBg).
						Border(1, pal.Border).
						Shrink(0).
						Children(func() {
							ui.Text(c, i18n.T(lang, i18n.EditorReadOnly)).
								FontSize(11).
								TextColor(pal.TextSecondary).
								SingleLine()
						})
				}

				if parentDir != "" {
					ui.Text(c, parentDir).
						FontSize(11).
						TextColor(pal.TextMuted).
						SingleLine().
						TruncateMiddle().
						Grow(1).
						MinWidth(0)
				}
			})

			// 右侧：预览 + 查找 + 保存 + 关闭，统一为 28×28 图标按钮。
			// 预览对所有文本文件可用（Markdown 排版预览 / 其余只读文本预览）。
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
				busy := sess.Loading || ed.state == nil
				label := i18n.T(lang, i18n.EditorPreview)
				if ed.preview.open {
					label = i18n.T(lang, i18n.EditorPreviewExit)
				}
				if editorPreviewButton(c, pal, label, ed.preview.open, busy) {
					if ed.preview.open {
						ed.preview.reset()
						ed.focusPending = true
					} else {
						ed.preview.enter(sess, ed, v.state.CacheDir)
					}
				}

				findDisabled := busy
				if iconButton(c.Key("editor-find-btn"), pal, icons.Search, i18n.T(lang, i18n.EditorFind), 28, findDisabled) {
					// 预览中点击查找：先回到编辑态再打开查找栏，避免焦点落在不可编辑的预览区。
					if ed.preview.open {
						ed.preview.reset()
						ed.focusPending = true
					}
					ed.state.Run(editor.Find)
				}

				if !sess.ReadOnly {
					canSave := !sess.Loading && !sess.Saving && dirty
					saveLabel := i18n.T(lang, i18n.EditorSave)
					if sess.Saving {
						saveLabel = i18n.T(lang, i18n.EditorSaving)
					}
					if editorSaveButton(c.Key("editor-save-btn"), pal, saveLabel, !canSave) {
						v.triggerEditorSave(false)
					}
				}

				if iconButton(c.Key("editor-close-btn"), pal, icons.Close, i18n.T(lang, i18n.Close), 28, false) {
					v.requestCloseEditor()
				}
			})
		})
}

// editorSaveButton 渲染顶栏保存按钮：与左侧查找按钮同尺寸同风格（28×28、无底色、悬停浅灰），
// 仅在有未保存修改时用强调色点亮图标，避免与查找按钮产生视觉割裂。
func editorSaveButton(c *ui.Context, pal *theme.Palette, label string, disabled bool) bool {
	btn := ui.ButtonBase(c).
		Width(28).
		Height(28).
		Radius(6).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Label(label).
		Tooltip(label).
		Disabled(disabled)

	fg := pal.Accent
	if disabled {
		fg = pal.TextMuted
		btn.Opacity(0.42)
	} else {
		btn.Cursor(ui.CursorPointer)
		if btn.Pressed() {
			btn.Background(pal.SurfaceActive)
		} else if btn.Hovered() {
			btn.Background(pal.SurfaceHover)
		}
	}

	btn.Children(func() {
		ui.Icon(c, icons.Get(icons.Save)).FontSize(14).TextColor(fg)
	})
	return !disabled && btn.Clicked()
}

// renderEditorBody 渲染加载态或 MyGo 原生代码编辑器主视图。
func (v *AppView) renderEditorBody(c *ui.Context, pal *theme.Palette, sess *core.EditorSession, ed *editorViewState, panelWidth float32) {
	lang := v.state.Lang
	if sess.Loading || ed.state == nil {
		ui.Column(c).
			Grow(1).
			MinHeight(0).
			FillWidth().
			Center().
			Gap(10).
			Background(pal.CanvasBg).
			Children(func() {
				ui.Text(c, i18n.T(lang, i18n.EditorLoading)).
					FontSize(13).
					TextColor(pal.TextSecondary)
			})
		return
	}

	if ed.preview.open {
		if ed.preview.markdown {
			v.renderMarkdownPreview(c, pal, ed, panelWidth)
		} else {
			v.renderTextPreview(c, ed)
		}
		return
	}

	ev := editor.View(c.Key("text-editor-view"), ed.state).
		Grow(1).
		MinHeight(0).
		FillWidth()
	if ed.focusPending {
		ed.focusPending = false
		ev.Focus()
	}
}

// renderEditorStatusBar 渲染仿截图风格的底部状态栏：
// 左侧：文件名、语言胶囊、编码胶囊、行尾序列胶囊、自动换行开关；
// 右侧：光标行列号（按 Unicode 字符列计数）、文件大小与未保存蓝点指示。
func (v *AppView) renderEditorStatusBar(c *ui.Context, pal *theme.Palette, sess *core.EditorSession, ed *editorViewState, dirty bool) {
	lang := v.state.Lang

	langLabel := i18n.T(lang, i18n.EditorPlainText)
	if ed.buf != nil {
		if l := ed.buf.Language(); l != nil {
			langLabel = l.Name
		}
	}

	eolLabel := "LF"
	if ed.buf != nil {
		switch ed.buf.LineEnding() {
		case "\r\n":
			eolLabel = "CRLF"
		case "\r":
			eolLabel = "CR"
		default:
			eolLabel = "LF"
		}
		if ed.buf.MixedLineEndings() {
			eolLabel += " (" + i18n.T(lang, i18n.EditorMixed) + ")"
		}
	}

	cursorText := ed.cursorStatusText(lang)
	if ed.preview.open {
		// 预览时编辑光标没有意义，状态栏改为显示预览模式。
		cursorText = i18n.T(lang, i18n.EditorPreview)
	}
	sizeText := ed.sizeStatusText(sess, dirty)

	ui.Row(c).
		Height(32).
		Padding(0, 12).
		Gap(8).
		AlignItems(ui.Center).
		Justify(ui.SpaceBetween).
		Background(pal.SidebarBg).
		BorderWidth(1, 0, 0, 0).
		BorderColor(pal.Border).
		Shrink(0).
		Children(func() {
			// 左侧控制胶囊组
			ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Shrink(1).Children(func() {
				ui.Text(c, sess.DisplayName).
					FontSize(11.5).
					TextColor(pal.TextMuted).
					SingleLine().
					TruncateMiddle().
					MaxWidth(160)

				// 1. 语法语言选择胶囊
				langBtn := editorStatusPill(c.Key("editor-lang-pill"), pal, langLabel, i18n.T(lang, i18n.EditorSyntax), ed.buf == nil)
				if ed.buf != nil {
					langBtn.PopoverMenuButton(func(m *ui.Menu) {
						v.buildEditorLanguageMenu(m, ed, lang)
					}, ui.PopoverMenuButtonOptions{
						At:   ui.AnchorTopStart,
						Self: ui.AnchorBottomStart,
					})
				}

				// 2. 编码选择胶囊（区分“以编码重新打开”与“以编码保存”）
				encBtn := editorStatusPill(c.Key("editor-enc-pill"), pal, sess.Encoding.Label(), sess.Encoding.Label(), sess.Loading)
				if !sess.Loading {
					encBtn.PopoverMenuButton(func(m *ui.Menu) {
						v.buildEditorEncodingMenu(m, sess, dirty, lang)
					}, ui.PopoverMenuButtonOptions{
						At:   ui.AnchorTopStart,
						Self: ui.AnchorBottomStart,
					})
				}

				// 3. 换行符选择胶囊（LF / CRLF）
				eolDisabled := ed.buf == nil || sess.ReadOnly
				eolBtn := editorStatusPill(c.Key("editor-eol-pill"), pal, eolLabel, i18n.T(lang, i18n.EditorLineEnding), eolDisabled)
				if !eolDisabled {
					eolBtn.PopoverMenuButton(func(m *ui.Menu) {
						v.buildEditorLineEndingMenu(m, ed)
					}, ui.PopoverMenuButtonOptions{
						At:   ui.AnchorTopStart,
						Self: ui.AnchorBottomStart,
					})
				}

				// 4. 自动换行图标开关（开启时呈现蓝色强调色）
				wrapBtn := ui.ButtonBase(c.Key("editor-wrap-btn")).
					Width(24).
					Height(22).
					Radius(5).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Cursor(ui.CursorPointer).
					Label(i18n.T(lang, i18n.EditorWrap)).
					Tooltip(i18n.T(lang, i18n.EditorWrap))
				wrapColor := pal.TextMuted
				if ed.softWrap {
					wrapColor = pal.Accent
					wrapBtn.Background(pal.AccentSoft)
				} else if wrapBtn.Hovered() {
					wrapBtn.Background(pal.SurfaceHover)
					wrapColor = pal.TextSecondary
				}
				wrapBtn.Children(func() {
					ui.Icon(c, icons.Get(icons.WrapText)).FontSize(13).TextColor(wrapColor)
				})
				if wrapBtn.Clicked() {
					ed.softWrap = !ed.softWrap
					// 自动换行是全局偏好：同步到 AppState 并异步写入 settings.json。
					v.state.SetEditorWordWrap(ed.softWrap)
				}
			})

			// 右侧信息展示组：行/列 + 文件大小 + 修改态圆点
			ui.Row(c).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
				if cursorText != "" {
					ui.Text(c, cursorText).
						FontSize(11.5).
						TextColor(pal.TextSecondary).
						SingleLine()
				}
				if sizeText != "" {
					ui.Text(c, sizeText).
						FontSize(11.5).
						TextColor(pal.TextMuted).
						SingleLine()
				}
				dotColor := pal.BorderStrong
				if dirty {
					dotColor = pal.Accent
				}
				ui.Box(c).
					Width(7).
					Height(7).
					Radius(4).
					Background(dotColor).
					Shrink(0)
			})
		})
}

func editorStatusPill(c *ui.Context, pal *theme.Palette, text, tip string, disabled bool) ui.Element {
	btn := ui.ButtonBase(c).
		Height(22).
		Padding(0, 7).
		Gap(4).
		Radius(11).
		AlignItems(ui.Center).
		Shrink(0).
		Border(1, pal.Border).
		Background(pal.SurfaceBg).
		Disabled(disabled).
		Label(tip).
		Tooltip(tip)
	if !disabled {
		btn.Cursor(ui.CursorPointer)
		if btn.Hovered() {
			btn.Background(pal.SurfaceHover).BorderColor(pal.BorderStrong)
		}
	} else {
		btn.Opacity(0.55)
	}
	btn.Children(func() {
		ui.Text(c, text).FontSize(11).TextColor(pal.TextSecondary).SingleLine()
		ui.Icon(c, icons.Get(icons.ChevronDown)).FontSize(10).TextColor(pal.TextMuted)
	})
	return btn
}

func (v *AppView) buildEditorLanguageMenu(m *ui.Menu, ed *editorViewState, lang i18n.Lang) {
	if ed.buf == nil {
		return
	}
	cur := ed.buf.Language()
	if m.Item(i18n.T(lang, i18n.EditorPlainText)).Checked(cur == nil).Chosen() {
		ed.buf.SetLanguage(nil)
		ed.manualLanguage = true
	}
	m.Separator()
	for _, l := range editorLanguageList() {
		checked := cur != nil && cur.Name == l.Name
		if m.Item(l.Name).Checked(checked).Chosen() {
			ed.buf.SetLanguage(l)
			ed.manualLanguage = true
		}
	}
}

func (v *AppView) buildEditorEncodingMenu(m *ui.Menu, sess *core.EditorSession, dirty bool, lang i18n.Lang) {
	m.Submenu(i18n.T(lang, i18n.EditorReopenEncoding), func(sm *ui.Menu) {
		for _, enc := range fsops.AllEncodings() {
			item := sm.Item(enc.Label()).Checked(sess.DiskEncoding == enc).Disabled(dirty)
			if item.Chosen() {
				v.state.ReopenEditorWithEncoding(enc)
			}
		}
		if dirty {
			sm.Separator()
			sm.Item(i18n.T(lang, i18n.EditorReopenDirtyTip)).Disabled(true)
		}
	})

	if !sess.ReadOnly {
		m.Submenu(i18n.T(lang, i18n.EditorSaveEncoding), func(sm *ui.Menu) {
			for _, enc := range fsops.AllEncodings() {
				if sm.Item(enc.Label()).Checked(sess.Encoding == enc).Chosen() {
					v.state.SetEditorSaveEncoding(enc)
				}
			}
		})
	}
}

func (v *AppView) buildEditorLineEndingMenu(m *ui.Menu, ed *editorViewState) {
	if ed.buf == nil {
		return
	}
	cur := ed.buf.LineEnding()
	mixed := ed.buf.MixedLineEndings()
	if m.Item("LF (\\n)").Checked(cur == "\n" && !mixed).Chosen() {
		if cur != "\n" || mixed {
			ed.buf.SetLineEnding("\n")
			ed.lineEndingDirty = true
		}
	}
	if m.Item("CRLF (\\r\\n)").Checked(cur == "\r\n" && !mixed).Chosen() {
		if cur != "\r\n" || mixed {
			ed.buf.SetLineEnding("\r\n")
			ed.lineEndingDirty = true
		}
	}
}

// cursorStatusText 返回缓存的“行 X, 列 Y”文本，仅在光标或文档版本变更时重新计算字符列号。
func (e *editorViewState) cursorStatusText(lang i18n.Lang) string {
	if e.state == nil || e.buf == nil {
		return ""
	}
	ver := e.buf.Version()
	off := e.state.Cursor()
	selCount := len(e.state.Selections())
	if ver == e.cachedBufVer && off == e.cachedCursorOff && selCount == e.cachedSelCount && lang == e.cachedLang && e.cachedCursorText != "" {
		return e.cachedCursorText
	}

	pos := e.state.CursorPos()
	lineText := e.buf.Line(pos.Line)
	colBytes := pos.Col
	if colBytes > len(lineText) {
		colBytes = len(lineText)
	}
	colRunes := utf8.RuneCountInString(lineText[:colBytes])

	text := fmt.Sprintf("%s %d, %s %d", i18n.T(lang, i18n.EditorLineLabel), pos.Line+1, i18n.T(lang, i18n.EditorColLabel), colRunes+1)
	e.cachedBufVer = ver
	e.cachedCursorOff = off
	e.cachedSelCount = selCount
	e.cachedLang = lang
	e.cachedCursorText = text
	return text
}

func (e *editorViewState) sizeStatusText(sess *core.EditorSession, dirty bool) string {
	if sess == nil || sess.Loading {
		return ""
	}
	var ver uint64
	if e.buf != nil {
		ver = e.buf.Version()
	}
	if ver == e.cachedSizeVer && sess.DiskSize == e.cachedSizeDisk && dirty == e.cachedSizeDirty && e.cachedSizeText != "" {
		return e.cachedSizeText
	}
	size := sess.DiskSize
	if dirty && e.buf != nil {
		size = int64(e.buf.Len())
	}
	text := fsops.FormatSize(size)
	e.cachedSizeVer = ver
	e.cachedSizeDisk = sess.DiskSize
	e.cachedSizeDirty = dirty
	e.cachedSizeText = text
	return text
}

// triggerEditorSave 从 editor.Buffer 按目标行尾序列导出完整文本并交由 core 后台原子保存。
func (v *AppView) triggerEditorSave(closeAfter bool) {
	sess := &v.state.Editor
	ed := &v.editorView
	if !sess.Open || sess.Loading || sess.Saving || sess.ReadOnly || ed.buf == nil {
		return
	}
	var sb strings.Builder
	sb.Grow(ed.buf.Len() + ed.buf.LineCount())
	_, _ = ed.buf.WriteTo(&sb)
	v.state.SaveTextEditor(sb.String(), closeAfter)
}

func (v *AppView) requestCloseEditor() {
	sess := &v.state.Editor
	if !sess.Open {
		return
	}
	if v.editorView.isDirty(sess) {
		v.editorView.unsavedConfirm = true
		return
	}
	v.editorView.reset()
	v.state.CloseTextEditor()
	v.focusWorkspace = true
}

// renderEditorUnsavedModal 在存在未保存修改时弹出“保存 / 不保存 / 取消”二次确认框。
func (v *AppView) renderEditorUnsavedModal(c *ui.Context, pal *theme.Palette, lang i18n.Lang) {
	ed := &v.editorView
	ui.Modal(c.Key("editor-unsaved-modal"), &ed.unsavedConfirm, func() {
		ui.Column(c).
			Width(360).
			Gap(14).
			AlignItems(ui.Stretch).
			Children(func() {
				ui.Text(c, i18n.T(lang, i18n.EditorUnsavedTitle)).
					FontSize(14).
					Bold().
					TextColor(pal.TextPrimary)

				ui.Text(c, fmt.Sprintf("“%s” — %s", v.state.Editor.DisplayName, i18n.T(lang, i18n.EditorUnsavedDesc))).
					FontSize(12).
					TextColor(pal.TextSecondary)

				ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Padding(4, 0, 0, 0).Children(func() {
					if ui.Button(c.Key("editor-unsaved-cancel"), i18n.T(lang, i18n.Cancel)).Clicked() {
						ed.unsavedConfirm = false
					}

					dontSaveBtn := ui.ButtonBase(c.Key("editor-unsaved-discard")).
						Height(30).
						Padding(0, 12).
						Radius(7).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Cursor(ui.CursorPointer).
						Background(pal.DangerSoft).
						Label(i18n.T(lang, i18n.EditorDontSave))
					if dontSaveBtn.Hovered() {
						dontSaveBtn.Opacity(0.88)
					}
					dontSaveBtn.Children(func() {
						ui.Text(c, i18n.T(lang, i18n.EditorDontSave)).
							FontSize(12).
							FontWeight(500).
							TextColor(pal.Danger).
							SingleLine()
					})
					if dontSaveBtn.Clicked() {
						ed.reset()
						v.state.CloseTextEditor()
						v.focusWorkspace = true
					}

					saveBtn := ui.ButtonBase(c.Key("editor-unsaved-save")).
						Height(30).
						Padding(0, 14).
						Radius(7).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Cursor(ui.CursorPointer).
						Background(pal.Accent).
						Label(i18n.T(lang, i18n.EditorSave))
					if saveBtn.Hovered() {
						saveBtn.Background(pal.AccentHover)
					}
					saveBtn.Children(func() {
						ui.Text(c, i18n.T(lang, i18n.EditorSave)).
							FontSize(12).
							FontWeight(500).
							TextColor(pal.AccentText).
							SingleLine()
					})
					if saveBtn.Clicked() {
						ed.unsavedConfirm = false
						v.triggerEditorSave(true)
					}
				})
			})
	})
}

func clampFloat32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
