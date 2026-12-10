package zfmui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
)

// TestGridCardContentHeightBudget 校验网格卡片的内容高度预算：
// 文件名固定两行行高后，内容（预览槽 + 两行名字 + 元信息）必须完整落在
// gridCardHeight 内（扣掉 GridView 单元格上下各 2px 点击态边框），
// 否则底部「大小」文字会被 card.Clip() 裁掉。
func TestGridCardContentHeightBudget(t *testing.T) {
	const cellBorder = 4 // GridView 单元格上下各 2px 边框
	need := gridCardContentHeight(2) + cellBorder
	if need > gridCardHeight {
		t.Fatalf("two-line card content = %v DIP, exceeds card height %v DIP", need, gridCardHeight)
	}
	if slack := gridCardHeight - need; slack > 4 {
		t.Fatalf("grid card leaves %v DIP unused; adjust gridCardHeight", slack)
	}
}

// TestGridCardLongNameKeepsMetaVisible 覆盖 Linux 字体行高偏大时的回归问题：
// 两行文件名的卡片底部「大小」文字曾被裁掉，且单行/两行卡片的名字与元信息基线不齐。
// 固定行高 + 两行名字槽后，两类卡片必须严格同基线，元信息完整可见。
func TestGridCardLongNameKeepsMetaVisible(t *testing.T) {
	dir := t.TempDir()
	const (
		longName  = "Qoder-CN-linux-amd64.deb"
		shortName = "a.md"
	)
	if err := os.WriteFile(filepath.Join(dir, longName), make([]byte, 303800), 0o644); err != nil {
		t.Fatalf("write long name file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, shortName), []byte("x"), 0o644); err != nil {
		t.Fatalf("write short name file: %v", err)
	}

	state := core.NewAppStateWithPath(dir)
	state.WaitAllAsync()
	state.SetViewMode(core.ViewGrid)

	v := NewAppView(state, nil)
	v.disableNativeDrag = true
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()
	tt.Frame()
	saveSnapshot(t, tt, "grid_two_line_name.png")

	pane := state.ActivePane()
	pv := v.paneViewFor(pane)
	longSize, shortSize := "", ""
	var longPath string
	for _, e := range pane.Visible {
		switch e.Name {
		case longName:
			longSize, longPath = e.SizeText, e.Path
		case shortName:
			shortSize = e.SizeText
		}
	}
	if longSize == "" || shortSize == "" || longSize == shortSize {
		t.Fatalf("expected distinct size texts, got %q and %q", longSize, shortSize)
	}

	// 注意：GridView 单元格本身也以文件名为 Label，tt.Find(名字) 返回的是卡片矩形，
	// 因此这里只校验元信息文本（唯一 label）来验证「两行名字不再把底部挤出去、
	// 且单行/两行卡片的元信息同基线」。长名字在当前 12px 字号、约 123px 内容宽度下
	// 必然换成两行，无需再断言。

	longMeta, ok := tt.Find(longSize)
	if !ok {
		t.Fatalf("long card meta %q not rendered", longSize)
	}
	shortMeta, ok := tt.Find(shortSize)
	if !ok {
		t.Fatalf("short card meta %q not rendered", shortSize)
	}
	// 元信息完整可见：被卡片 Clip 裁掉时可见高度会小于固定行高。
	if longMeta.H < gridMetaLineHeight-0.5 {
		t.Fatalf("meta clipped: visible height %v DIP, want %v", longMeta.H, gridMetaLineHeight)
	}
	// 所有卡片的「大小」处于同一水平基线。
	if dy := longMeta.Y - shortMeta.Y; dy < -0.5 || dy > 0.5 {
		t.Fatalf("meta baselines differ: two-line y=%v single-line y=%v", longMeta.Y, shortMeta.Y)
	}

	// 元信息底边必须留在卡片内（不越出卡片下边缘）。
	cardRect, ok := gridCardRectForPath(pv, longPath)
	if !ok {
		t.Fatalf("grid card rect for %q not collected", longName)
	}
	if bottom := longMeta.Y + longMeta.H; bottom > cardRect.Y+cardRect.H+0.5 {
		t.Fatalf("meta bottom %v exceeds card bottom %v", bottom, cardRect.Y+cardRect.H)
	}
}

// gridCardRectForPath 返回当前视口中最外层网格卡片（不含点击态边框）的窗口矩形。
func gridCardRectForPath(pv *paneViewState, path string) (ui.Rect, bool) {
	for _, hit := range pv.gridCardHits {
		if hit.path == path {
			return hit.rect, true
		}
	}
	return ui.Rect{}, false
}
