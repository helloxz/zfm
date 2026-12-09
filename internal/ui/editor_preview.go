package zfmui

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

const (
	// mdPreviewDocMaxBytes / mdPreviewDocMaxLines 是打开 Markdown 预览的文件规模上限。
	// mygo v0.11.1 的 markdown.View 是 immediate-mode：每帧重建整篇文档的 block，
	// 且图片会在首次构建时全部加载。基准测试（BenchmarkMarkdownPreviewFrame）显示
	// 1000 行约 7ms/帧，2000 行约 19ms/帧，因此超过 1000 行直接提示不支持，
	// 避免滚动明显掉帧。
	mdPreviewDocMaxBytes = 1 << 20
	mdPreviewDocMaxLines = 1000

	// mdPreviewContentWidth 是正文的最大文本宽度，宽窗口下水平居中；
	// 窄窗口自动退回满宽。与 GitHub README 的阅读宽度接近。
	mdPreviewContentWidth = 860
	// mdPreviewContentGutter / mdPreviewContentPaddingY 是预览区的左右/上下留白。
	mdPreviewContentGutter   = 28
	mdPreviewContentPaddingY = 18
)

// markdownPreviewState 是文本编辑器弹窗内的 Markdown 预览瞬态。
// 关闭预览时 reset 会丢弃 Options（其中缓存着已解码位图）与文本快照，
// 让位图引用消失，GPU 纹理随后由渲染器的弱引用清扫回收。
type markdownPreviewState struct {
	open     bool
	tooLarge bool
	text     string
	opts     *markdown.Options
	images   *mdImageLoader
	scroll   ui.ScrollState
	focus    bool
}

// reset 退出预览并释放会话资源：取消在途下载、丢弃位图缓存与文本快照。
func (p *markdownPreviewState) reset() {
	if p.images != nil {
		p.images.Close()
		p.images = nil
	}
	p.open = false
	p.tooLarge = false
	p.text = ""
	p.opts = nil
	p.scroll = ui.ScrollState{}
	p.focus = false
}

// enter 基于当前缓冲区快照进入预览。快照包含未保存的修改，与磁盘内容无关。
// cacheDir 为空时网络图片照常加载但不落盘（无头测试与未注入缓存的场景）。
func (p *markdownPreviewState) enter(sess *core.EditorSession, buf *editor.Buffer, cacheDir string) {
	p.reset()
	if sess == nil || buf == nil {
		return
	}
	// 先按行数粗筛，避免为超大文件复制整段字符串。
	tooLarge := buf.LineCount() > mdPreviewDocMaxLines
	text := ""
	if !tooLarge {
		text = buf.String()
		if len(text) > mdPreviewDocMaxBytes {
			tooLarge = true
			text = ""
		}
	}
	p.open = true
	p.tooLarge = tooLarge
	p.text = text
	p.focus = true
	if tooLarge {
		return
	}

	dir := filepath.Dir(sess.Path)
	// 网络图片缓存独立成子目录，便于整体清理，不污染缓存根目录。
	cacheRoot := ""
	if cacheDir != "" {
		cacheRoot = filepath.Join(cacheDir, "md-images")
	}
	loader := newMDImageLoader(context.Background(), dir, cacheRoot)
	p.images = loader
	p.opts = &markdown.Options{
		LoadImage: loader.Load,
		WrapCode:  false,
	}
}

// isMarkdownEditor 判断当前编辑会话是否应按 Markdown 预览。
// 优先看编辑器识别出的语法，其次看扩展名与 README/CHANGELOG 约定文件名，
// 这样用户把语法手动切成「纯文本」后仍然可以预览。
func isMarkdownEditor(sess *core.EditorSession, ed *editorViewState) bool {
	if sess == nil {
		return false
	}
	if ed != nil && ed.buf != nil {
		if l := ed.buf.Language(); l != nil && l.Name == "Markdown" {
			return true
		}
	}
	name := sess.DisplayName
	if name == "" {
		name = filepath.Base(sess.Path)
	}
	return isMarkdownPath(sess.Path, name)
}

// isMarkdownPath 按路径与展示名判断文件是否应按 Markdown 处理：
// 常见 Markdown 扩展名，以及 README / CHANGELOG 这类无扩展名约定文件。
func isMarkdownPath(path, name string) bool {
	switch ext := filepath.Ext(path); {
	case strings.EqualFold(ext, ".md"), strings.EqualFold(ext, ".markdown"),
		strings.EqualFold(ext, ".mdx"), strings.EqualFold(ext, ".mkd"):
		return true
	}
	return strings.EqualFold(name, "readme") || strings.EqualFold(name, "changelog")
}

// renderMarkdownPreview 渲染只读预览区（滚动容器 + mygo 原生 Markdown 视图）。
func (v *AppView) renderMarkdownPreview(c *ui.Context, pal *theme.Palette, ed *editorViewState, panelWidth float32) {
	lang := v.state.Lang
	if ed.md.tooLarge {
		ui.Column(c).
			Grow(1).
			MinHeight(0).
			FillWidth().
			Center().
			Gap(8).
			Padding(24).
			Background(pal.CanvasBg).
			Children(func() {
				ui.Icon(c, icons.Get(icons.FileMarkdown)).FontSize(28).TextColor(pal.TextMuted)
				ui.Text(c, i18n.T(lang, i18n.EditorPreviewTooLarge)).
					FontSize(13).
					TextColor(pal.TextSecondary)
				ui.Text(c, i18n.T(lang, i18n.EditorPreviewTooLargeDesc)).
					FontSize(11.5).
					TextColor(pal.TextMuted).
					MaxWidth(420).
					TextAlign(ui.Center)
			})
		return
	}

	scroll := ui.Scroll(c.Key("text-editor-preview-scroll")).
		Grow(1).
		MinHeight(0).
		FillWidth().
		Background(pal.CanvasBg).
		TrackScroll(&ed.md.scroll)
	if ed.md.focus {
		ed.md.focus = false
		scroll.Focus()
	}
	// 宽窗口下把内容收进 860 DIP 的居中栏：两侧留白按面板宽度对称放大，
	// 窄窗口回退到最小 28 DIP 内边距，避免横向溢出。
	gutter := float32(mdPreviewContentGutter)
	if panelWidth > mdPreviewContentWidth {
		if wide := (panelWidth - mdPreviewContentWidth) / 2; wide > gutter {
			gutter = wide
		}
	}
	scroll.Children(func() {
		ui.Column(c.Key("text-editor-preview-doc")).
			FillWidth().
			Padding(mdPreviewContentPaddingY, gutter).
			AlignItems(ui.Stretch).
			Children(func() {
				markdown.View(c, ed.md.text, ed.md.opts)
			})
	})
}

// editorPreviewButton 渲染顶栏预览开关：与查找/保存同样的 28×28 图标按钮，
// 预览中切换到「退出预览」图标并用强调色点亮。
func editorPreviewButton(c *ui.Context, pal *theme.Palette, label string, active, disabled bool) bool {
	btn := ui.ButtonBase(c.Key("editor-preview-btn")).
		Width(28).
		Height(28).
		Radius(6).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Label(label).
		Tooltip(label).
		Disabled(disabled)

	fg := pal.TextSecondary
	if active {
		fg = pal.Accent
		btn.Background(pal.AccentSoft)
	}
	if disabled {
		fg = pal.TextMuted
		btn.Opacity(0.42)
	} else {
		btn.Cursor(ui.CursorPointer)
		if btn.Pressed() {
			btn.Background(pal.SurfaceActive)
		} else if btn.Hovered() && !active {
			btn.Background(pal.SurfaceHover)
		}
	}

	icon := icons.Eye
	if active {
		icon = icons.EyeOff
	}
	btn.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(14).TextColor(fg)
	})
	return !disabled && btn.Clicked()
}
