//go:build !js

package zfmui

// 官网截图生成器：用 MyGo 的无头渲染器（ui.Tester，2x 缩放）输出真实界面截图，
// 再把结果提交到 website/src/assets/shots，供 Astro 构建时压缩为 WebP/AVIF。
//
// 生成命令（在仓库根目录执行）：
//
//	ZFM_WEBSITE_SHOTS=1 go test ./internal/ui -run TestWebsiteShots -count=1 -v
//
// 演示数据放在 /Users/Shared/设计素材，面包屑不会出现本机用户名；
// 目录由本测试独占创建，运行结束自动清理。

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	stddraw "image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

const (
	shotWidth  = 1120
	shotHeight = 720
	demoRoot   = "/Users/Shared/设计素材"
)

func TestWebsiteShots(t *testing.T) {
	if os.Getenv("ZFM_WEBSITE_SHOTS") == "" {
		t.Skip("设置 ZFM_WEBSITE_SHOTS=1 才会生成官网截图")
	}
	if runtime.GOOS != "darwin" {
		t.Skip("官网截图仅在 macOS 上生成")
	}

	websiteDir := filepath.Join("..", "..", "website")
	shotsDir := filepath.Join(websiteDir, "src", "assets", "shots")
	if err := os.MkdirAll(shotsDir, 0o755); err != nil {
		t.Fatalf("创建截图目录失败: %v", err)
	}

	root, ocrText := prepareDemoTree(t)
	t.Cleanup(func() { _ = os.RemoveAll(demoRoot) })

	// 1) 详细列表：首屏主视觉（暗 / 亮）
	state, v, tt := newWebsiteShot(t, root)
	if err := tt.Click("首页设计稿.png"); err != nil {
		t.Fatalf("选中首页设计稿失败: %v", err)
	}
	tt.Frame()
	hero := writeWebsiteShot(t, tt, shotsDir, "list-dark.png")
	tt.SetDark(false)
	tt.Frame()
	writeWebsiteShot(t, tt, shotsDir, "list-light.png")

	// 2) 网格视图：缩略图墙（暗 / 亮）
	state.NavigateCurrent(filepath.Join(root, "产品截图"))
	state.WaitAllAsync()
	state.SetSort(fsops.SortName, true)
	state.WaitAllAsync()
	state.SetViewMode(core.ViewGrid)
	state.WaitAllAsync()
	v.thumbs.WaitIdle()
	tt.SetDark(true)
	tt.Frame()
	writeWebsiteShot(t, tt, shotsDir, "grid-dark.png")
	tt.SetDark(false)
	tt.Frame()
	writeWebsiteShot(t, tt, shotsDir, "grid-light.png")

	// 3) 左右分栏（暗 / 亮）
	state.NavigateCurrent(root)
	state.WaitAllAsync()
	state.SetSort(fsops.SortModTime, false)
	state.SetViewMode(core.ViewList)
	state.WaitAllAsync()
	state.ToggleSplit()
	state.WaitAllAsync()
	state.NavigateCurrent(filepath.Join(root, "字体"))
	state.WaitAllAsync()
	tt.SetDark(true)
	tt.Frame()
	writeWebsiteShot(t, tt, shotsDir, "split-dark.png")
	tt.SetDark(false)
	tt.Frame()
	writeWebsiteShot(t, tt, shotsDir, "split-light.png")

	// 4) 文本编辑 + Markdown 预览（暗 / 亮）
	editorState, editorView, editorTT := newWebsiteShot(t, root)
	selectRow(t, editorState, "配色方案.md")
	editorTT.Key(ui.Cmd, ui.KeyE)
	editorState.WaitAllAsync()
	editorTT.Frame()
	if err := editorTT.Click(i18n.T(editorState.Lang, i18n.EditorPreview)); err != nil {
		t.Fatalf("打开 Markdown 预览失败: %v", err)
	}
	editorView.editorView.preview.images.WaitIdle()
	editorState.WaitAllAsync()
	editorTT.Frame()
	writeWebsiteShot(t, editorTT, shotsDir, "editor-dark.png")
	editorTT.SetDark(false)
	editorTT.Frame()
	writeWebsiteShot(t, editorTT, shotsDir, "editor-light.png")

	// 5) 图片查看器 + OCR 抽屉（暗 / 亮，仅 macOS 有 OCR）
	if platform.SupportsTextRecognition() {
		platform.SetTextRecognitionHandler(func(_ context.Context, _ string) (string, error) {
			return ocrText, nil
		})
		t.Cleanup(func() { platform.SetTextRecognitionHandler(nil) })

		ocrState, _, ocrTT := newWebsiteShot(t, root)
		openRow(t, ocrState, "需求记录.png")
		ocrState.WaitAllAsync()
		ocrTT.Frame()
		if err := ocrTT.Click(i18n.T(ocrState.Lang, i18n.ImgViewerOCR)); err != nil {
			t.Fatalf("触发 OCR 失败: %v", err)
		}
		ocrState.WaitAllAsync()
		ocrTT.Frame()
		writeWebsiteShot(t, ocrTT, shotsDir, "ocr-dark.png")
		ocrTT.SetDark(false)
		ocrTT.Frame()
		writeWebsiteShot(t, ocrTT, shotsDir, "ocr-light.png")
	} else {
		t.Log("当前平台不支持 OCR，跳过 ocr-dark.png / ocr-light.png")
	}

	// 6) 分享图（1200x630）：中英文各一张
	ogZH := ogText{
		line1: "原生、简洁、零 WebView",
		line2: "的桌面文件管理器",
		sub:   "macOS 13+ · Windows 10+ · 免费开源",
		site:  "zfm.xphub.dev",
	}
	ogEN := ogText{
		line1: "Native, minimal,",
		line2: "zero-WebView file manager",
		sub:   "macOS 13+ · Windows 10+ · Free & open source",
		site:  "zfm.xphub.dev",
	}
	iconPath := filepath.Join(websiteDir, "public", "icon-512.png")
	if err := writeOGImage(filepath.Join(websiteDir, "public", "og.png"), hero, iconPath, ogZH); err != nil {
		t.Fatalf("生成 og.png 失败: %v", err)
	}
	if err := writeOGImage(filepath.Join(websiteDir, "public", "og-en.png"), hero, iconPath, ogEN); err != nil {
		t.Fatalf("生成 og-en.png 失败: %v", err)
	}
}

// newWebsiteShot 用演示目录创建应用状态与 2x 无头渲染器（暗色、列表视图）。
func newWebsiteShot(t *testing.T, path string) (*core.AppState, *AppView, *ui.Tester) {
	t.Helper()

	state := core.NewAppStateWithPath(path)
	state.FoldersFirst = true
	state.SetSort(fsops.SortModTime, false)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, shotWidth, shotHeight)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetScale(2)
	tt.SetDark(true)
	tt.Frame()
	return state, v, tt
}

func selectRow(t *testing.T, state *core.AppState, name string) {
	t.Helper()
	pane := state.ActivePane()
	for i, entry := range pane.Visible {
		if entry.Name == name {
			pane.SelectedRow = i
			return
		}
	}
	t.Fatalf("演示目录中找不到 %q", name)
}

func openRow(t *testing.T, state *core.AppState, name string) {
	t.Helper()
	pane := state.ActivePane()
	for _, entry := range pane.Visible {
		if entry.Name == name {
			if err := state.OpenEntry(entry); err != nil {
				t.Fatalf("打开 %q 失败: %v", name, err)
			}
			return
		}
	}
	t.Fatalf("演示目录中找不到 %q", name)
}

func writeWebsiteShot(t *testing.T, tt *ui.Tester, dir, name string) *image.RGBA {
	t.Helper()
	img := tt.Image()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("编码 %s 失败: %v", name, err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
		t.Fatalf("写入 %s 失败: %v", name, err)
	}
	t.Logf("已生成 %s（%d KB）", name, len(buf.Bytes())/1024)
	return img
}

// -----------------------------------------------------------------------------
// 演示数据
// -----------------------------------------------------------------------------

func prepareDemoTree(t *testing.T) (string, string) {
	t.Helper()

	marker := filepath.Join(demoRoot, ".zfm-website-shots")
	if _, err := os.Stat(demoRoot); err == nil {
		if _, err := os.Stat(marker); err != nil {
			t.Fatalf("目录 %s 已存在且不是截图工具创建的，拒绝覆盖", demoRoot)
		}
		if err := os.RemoveAll(demoRoot); err != nil {
			t.Fatalf("清理演示目录失败: %v", err)
		}
	}
	if err := os.MkdirAll(demoRoot, 0o755); err != nil {
		t.Fatalf("创建演示目录失败: %v", err)
	}
	writeDemoFile(t, marker, []byte("generated by internal/ui/website_shots_test.go\n"), demoTime(12, 8, 9, 0))

	rootDirs := []string{"产品截图", "项目文档", "品牌VI", "字体", "归档"}
	for _, name := range rootDirs {
		mkdirDemo(t, filepath.Join(demoRoot, name), demoTime(12, 7, 18, 0))
	}

	// 网格视图用的图片作品集
	artPalettes := []struct {
		name string
		c1   color.RGBA
		c2   color.RGBA
		w, h int
	}{
		{"01-主视觉.png", color.RGBA{249, 115, 22, 255}, color.RGBA{124, 58, 237, 255}, 1200, 800},
		{"02-移动端.png", color.RGBA{14, 165, 233, 255}, color.RGBA{34, 211, 238, 255}, 720, 1280},
		{"03-图标.png", color.RGBA{34, 197, 94, 255}, color.RGBA{15, 118, 110, 255}, 800, 800},
		{"04-配色.png", color.RGBA{244, 63, 94, 255}, color.RGBA{245, 158, 11, 255}, 1200, 800},
		{"05-包装.png", color.RGBA{99, 102, 241, 255}, color.RGBA{168, 85, 247, 255}, 1200, 900},
		{"06-启动页.png", color.RGBA{15, 23, 42, 255}, color.RGBA{51, 65, 85, 255}, 720, 1280},
		{"07-横幅.png", color.RGBA{251, 113, 133, 255}, color.RGBA{253, 186, 116, 255}, 1440, 600},
		{"08-海报.png", color.RGBA{56, 189, 248, 255}, color.RGBA{129, 140, 248, 255}, 1000, 1414},
	}
	for _, art := range artPalettes {
		writeDemoPNG(t, filepath.Join(demoRoot, "产品截图", art.name), artImage(art.w, art.h, art.c1, art.c2), demoTime(12, 8, 10, 0))
	}

	// 首屏详情列表中的文件
	hero := artImage(1440, 960, color.RGBA{30, 41, 59, 255}, color.RGBA{59, 130, 246, 255})
	writeDemoPNG(t, filepath.Join(demoRoot, "首页设计稿.png"), hero, demoTime(12, 8, 10, 22))
	writeDemoPNG(t, filepath.Join(demoRoot, "名片-正面.png"),
		artImage(1000, 600, color.RGBA{248, 250, 252, 255}, color.RGBA{203, 213, 225, 255}), demoTime(12, 8, 9, 41))

	// OCR 演示图：白底中文文档
	doc, ocrLines := documentImage(t)
	writeDemoPNG(t, filepath.Join(demoRoot, "需求记录.png"), doc, demoTime(12, 8, 10, 16))

	writeDemoFile(t, filepath.Join(demoRoot, "配色方案.md"), []byte(markdownDemo), demoTime(12, 8, 10, 5))
	writeDemoFile(t, filepath.Join(demoRoot, "品牌手册.pdf"), pdfStub(), demoTime(12, 7, 16, 33))
	writeDemoFile(t, filepath.Join(demoRoot, "项目排期.xlsx"), zipStub(86_000), demoTime(12, 7, 11, 20))
	writeDemoFile(t, filepath.Join(demoRoot, "演示视频.mp4"), stubBytes(3_400_000), demoTime(12, 6, 17, 2))
	writeDemoFile(t, filepath.Join(demoRoot, "素材包.zip"), zipStub(1_600_000), demoTime(12, 5, 20, 15))
	writeDemoFile(t, filepath.Join(demoRoot, "交付清单.txt"), []byte(deliveryListDemo), demoTime(12, 5, 9, 30))

	writeDemoFile(t, filepath.Join(demoRoot, "项目文档", "需求说明.md"), []byte("# 需求说明\n\n- 支持分栏\n- 支持 OCR\n"), demoTime(12, 7, 15, 0))
	writeDemoFile(t, filepath.Join(demoRoot, "项目文档", "会议纪要.txt"), []byte("10:30 同步进度\n11:00 评审设计稿\n"), demoTime(12, 7, 15, 30))
	writeDemoFile(t, filepath.Join(demoRoot, "品牌VI", "VI规范.pdf"), pdfStub(), demoTime(12, 6, 12, 0))
	writeDemoFile(t, filepath.Join(demoRoot, "字体", "思源黑体-Regular.otf"), stubBytes(1_200_000), demoTime(12, 6, 15, 12))
	writeDemoFile(t, filepath.Join(demoRoot, "字体", "思源黑体-Bold.otf"), stubBytes(1_260_000), demoTime(12, 6, 15, 13))
	writeDemoFile(t, filepath.Join(demoRoot, "字体", "授权说明.txt"), []byte("SIL Open Font License 1.1\n"), demoTime(12, 6, 15, 20))
	writeDemoFile(t, filepath.Join(demoRoot, "归档", "2025-旧版.zip"), zipStub(2_000_000), demoTime(11, 28, 11, 5))

	// 目录 mtime 决定列表顺序（文件夹置顶 + 修改时间倒序）
	setDemoTime(t, filepath.Join(demoRoot, "产品截图"), demoTime(12, 8, 10, 24))
	setDemoTime(t, filepath.Join(demoRoot, "项目文档"), demoTime(12, 8, 9, 58))
	setDemoTime(t, filepath.Join(demoRoot, "品牌VI"), demoTime(12, 7, 18, 40))
	setDemoTime(t, filepath.Join(demoRoot, "字体"), demoTime(12, 6, 15, 12))
	setDemoTime(t, filepath.Join(demoRoot, "归档"), demoTime(11, 28, 11, 5))
	setDemoTime(t, demoRoot, demoTime(12, 8, 10, 30))

	return demoRoot, ocrLines
}

func demoTime(month, day, hour, minute int) time.Time {
	return time.Date(2026, time.Month(month), day, hour, minute, 0, 0, time.Local)
}

func mkdirDemo(t *testing.T, path string, mod time.Time) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("创建目录 %s 失败: %v", path, err)
	}
	setDemoTime(t, path, mod)
}

func setDemoTime(t *testing.T, path string, mod time.Time) {
	t.Helper()
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatalf("设置 %s 时间失败: %v", path, err)
	}
}

func writeDemoFile(t *testing.T, path string, data []byte, mod time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("写入 %s 失败: %v", path, err)
	}
	setDemoTime(t, path, mod)
}

func writeDemoPNG(t *testing.T, path string, img image.Image, mod time.Time) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("编码 %s 失败: %v", path, err)
	}
	writeDemoFile(t, path, buf.Bytes(), mod)
}

func stubBytes(size int) []byte {
	if size < 0 {
		size = 0
	}
	return make([]byte, size)
}

func zipStub(size int) []byte {
	buf := make([]byte, size)
	if size >= 4 {
		copy(buf, []byte{'P', 'K', 0x03, 0x04})
	}
	return buf
}

func pdfStub() []byte {
	body := []byte("%PDF-1.4\n1 0 obj<</Type/Catalog>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n")
	padding := make([]byte, 240_000)
	return append(body, padding...)
}

// artImage 生成带渐变、柔光与暗角的抽象封面图，作为演示目录中的图片素材。
func artImage(w, h int, c1, c2 color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		fy := float64(y) / float64(h-1)
		for x := 0; x < w; x++ {
			fx := float64(x) / float64(w-1)
			t := 0.62*fx + 0.38*fy
			t = t * t * (3 - 2*t)

			dx := fx - 0.28
			dy := fy - 0.22
			glow := math.Max(0, 1-math.Sqrt(dx*dx+dy*dy)/0.62)
			glow = glow * glow * 46

			dist := math.Sqrt((fx-0.5)*(fx-0.5) + (fy-0.5)*(fy-0.5))
			vignette := 1 - 0.28*dist

			band := math.Sin((fx+fy)*7.5) * 3

			img.SetRGBA(x, y, color.RGBA{
				R: clamp8((lerp8(c1.R, c2.R, t) + glow + band) * vignette),
				G: clamp8((lerp8(c1.G, c2.G, t) + glow + band) * vignette),
				B: clamp8((lerp8(c1.B, c2.B, t) + glow + band) * vignette),
				A: 255,
			})
		}
	}
	return img
}

func lerp8(a, b uint8, t float64) float64 {
	return float64(a) + (float64(b)-float64(a))*t
}

func clamp8(v float64) uint8 {
	switch {
	case v <= 0:
		return 0
	case v >= 255:
		return 255
	default:
		return uint8(v + 0.5)
	}
}

const markdownDemo = `# 品牌配色方案

> 2026 秋季视觉更新：主色调整为更克制的蓝，弱化装饰，突出内容。

## 主色板

| 名称 | 色值 | 用途 |
| --- | --- | --- |
| 主蓝 | ` + "`#3B82F6`" + ` | 按钮、链接、选中态 |
| 墨黑 | ` + "`#0B0D11`" + ` | 界面背景 |
| 浅灰 | ` + "`#9CA3AF`" + ` | 次要文字 |

## 使用建议

- 主色只用于需要被注意到的元素
- 大面积背景保持低对比
- 正文对比度至少 4.5:1

` + "```css" + `
:root {
  --brand: #3b82f6;
  --surface: #0b0d11;
}
` + "```" + `
`

const deliveryListDemo = `交付清单

1. 首页设计稿（PNG，2 套分辨率）
2. 品牌手册（PDF）
3. 产品截图（8 张）
4. 字体授权说明
`

func documentImage(t *testing.T) (*image.RGBA, string) {
	t.Helper()

	const w, h = 1000, 700
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(img, color.RGBA{250, 250, 247, 255})

	accent := color.RGBA{59, 130, 246, 255}
	stddraw.Draw(img, image.Rect(72, 64, 168, 72), &image.Uniform{C: accent}, image.Point{}, stddraw.Src)

	title, err := loadFace(42)
	if err != nil {
		t.Fatalf("加载中文字体失败: %v", err)
	}
	body, err := loadFace(23)
	if err != nil {
		t.Fatalf("加载中文字体失败: %v", err)
	}
	meta, err := loadFace(18)
	if err != nil {
		t.Fatalf("加载中文字体失败: %v", err)
	}

	drawText(img, title, 72, 132, color.RGBA{17, 24, 39, 255}, "产品需求 · 12 月评审")
	drawText(img, meta, 72, 170, color.RGBA{107, 114, 128, 255}, "ZFM 0.4 版本 · 会议记录")

	lines := []string{
		"1. 支持自定义快捷键（录制与冲突提示）",
		"2. 网格视图支持调整图标大小",
		"3. 压缩包内可直接预览文件",
		"4. 优化大目录的滚动性能",
		"5. 增加最近访问记录",
	}
	y := 246.0
	for _, line := range lines {
		drawText(img, body, 72, y, color.RGBA{31, 41, 55, 255}, line)
		y += 52
	}

	stddraw.Draw(img, image.Rect(72, 560, 928, 561), &image.Uniform{C: color.RGBA{229, 231, 235, 255}}, image.Point{}, stddraw.Src)
	drawText(img, meta, 72, 602, color.RGBA{156, 163, 175, 255}, "时间：12 月 8 日 10:30   ·   参与：产品 / 设计 / 客户端")

	return img, lines[0] + "\n" + lines[1] + "\n" + lines[2] + "\n" + lines[3] + "\n" + lines[4]
}

// -----------------------------------------------------------------------------
// 字体与分享图
// -----------------------------------------------------------------------------

func loadFace(size float64) (font.Face, error) {
	paths := []string{
		"/System/Library/Fonts/Hiragino Sans GB.ttc",
		"/System/Library/Fonts/Supplemental/Songti.ttc",
		"/System/Library/Fonts/Supplemental/Arial Unicode.ttf",
	}
	var lastErr error
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			lastErr = err
			continue
		}
		var parsed *sfnt.Font
		if bytes.HasPrefix(data, []byte("ttcf")) {
			coll, err := sfnt.ParseCollection(data)
			if err != nil {
				lastErr = err
				continue
			}
			parsed, err = coll.Font(0)
			if err != nil {
				lastErr = err
				continue
			}
		} else {
			parsed, err = sfnt.Parse(data)
			if err != nil {
				lastErr = err
				continue
			}
		}
		face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			lastErr = err
			continue
		}
		return face, nil
	}
	return nil, errors.Join(errors.New("未找到可用的中文字体"), lastErr)
}

func drawText(dst *image.RGBA, face font.Face, x, baseline float64, c color.RGBA, s string) {
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(c),
		Face: face,
		Dot:  fixed.Point26_6{X: fixed.Int26_6(x * 64), Y: fixed.Int26_6(baseline * 64)},
	}
	d.DrawString(s)
}

func fill(dst *image.RGBA, c color.RGBA) {
	stddraw.Draw(dst, dst.Bounds(), &image.Uniform{C: c}, image.Point{}, stddraw.Src)
}

// ogText 是分享图上的文案（中英文各生成一张）。
type ogText struct {
	line1 string
	line2 string
	sub   string
	site  string
}

func writeOGImage(out string, hero *image.RGBA, iconPath string, text ogText) error {
	const w, h = 1200, 630
	canvas := image.NewRGBA(image.Rect(0, 0, w, h))

	// 纵向渐变 + 左上角蓝色柔光
	top := color.RGBA{13, 16, 22, 255}
	bottom := color.RGBA{6, 7, 10, 255}
	for y := 0; y < h; y++ {
		t := float64(y) / float64(h-1)
		base := color.RGBA{
			R: clamp8(lerp8(top.R, bottom.R, t)),
			G: clamp8(lerp8(top.G, bottom.G, t)),
			B: clamp8(lerp8(top.B, bottom.B, t)),
			A: 255,
		}
		stddraw.Draw(canvas, image.Rect(0, y, w, y+1), &image.Uniform{C: base}, image.Point{}, stddraw.Src)
	}
	for y := 0; y < 420; y++ {
		for x := 0; x < 720; x++ {
			dx := (float64(x) - 220) / 620
			dy := (float64(y) - 40) / 420
			glow := math.Max(0, 1-math.Sqrt(dx*dx+dy*dy))
			glow = glow * glow * 0.32
			if glow <= 0.002 {
				continue
			}
			px := canvas.RGBAAt(x, y)
			canvas.SetRGBA(x, y, color.RGBA{
				R: clamp8(float64(px.R) + 59*glow),
				G: clamp8(float64(px.G) + 130*glow),
				B: clamp8(float64(px.B) + 246*glow),
				A: 255,
			})
		}
	}

	// 应用图标
	if icon, err := readPNG(iconPath); err == nil {
		xdraw.CatmullRom.Scale(canvas, image.Rect(72, 64, 152, 144), icon, icon.Bounds(), xdraw.Over, nil)
	}

	if face, err := loadFace(46); err == nil {
		drawText(canvas, face, 172, 128, color.RGBA{248, 250, 252, 255}, "ZFM")
	}
	if face, err := loadFace(38); err == nil {
		drawText(canvas, face, 72, 300, color.RGBA{244, 244, 245, 255}, text.line1)
		drawText(canvas, face, 72, 352, color.RGBA{161, 161, 170, 255}, text.line2)
	}
	if face, err := loadFace(20); err == nil {
		drawText(canvas, face, 72, 424, color.RGBA{113, 113, 122, 255}, text.sub)
		drawText(canvas, face, 72, 466, color.RGBA{96, 165, 250, 255}, text.site)
	}

	// 右侧产品截图
	if hero != nil {
		frame := image.Rect(612, 112, 1136, 448)
		stddraw.Draw(canvas, frame.Inset(-1), &image.Uniform{C: color.RGBA{63, 63, 70, 255}}, image.Point{}, stddraw.Src)
		xdraw.CatmullRom.Scale(canvas, frame, hero, hero.Bounds(), xdraw.Over, nil)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		return err
	}
	return os.WriteFile(out, buf.Bytes(), 0o644)
}

func readPNG(path string) (image.Image, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return img, nil
}
