package zfmui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/fsops"
)

func populateSynthetic10k(pane *core.PaneState) {
	const n = 10000
	entries := make([]fsops.Entry, n)
	for i := range n {
		isDir := i < 500
		name := fmt.Sprintf("item_%05d.go", i)
		kind := fsops.KindCode
		size := int64((i + 1) * 256)
		sizeText := "4.0 KB"
		if isDir {
			name = fmt.Sprintf("dir_%05d", i)
			kind = fsops.KindFolder
			size = 0
			sizeText = "--"
		}
		entries[i] = fsops.Entry{
			Name:        name,
			NameLower:   name,
			Path:        pane.Path + "/" + name,
			Kind:        kind,
			Size:        size,
			ModTime:     1700000000 + int64(i),
			SizeText:    sizeText,
			ModTimeText: "2026-12-06 21:00",
			IsDir:       isDir,
		}
	}
	pane.Loading = false
	pane.ErrMsg = ""
	pane.Entries = entries
	pane.Visible = entries
	pane.UnfilteredCount = n
	pane.Version++
}

// TestLargeDir10kVirtualizationAndMemory 验证 10,000 个条目下的列表/网格虚拟化帧耗时与 Tab 关闭内存释放。
func TestLargeDir10kVirtualizationAndMemory(t *testing.T) {
	state := core.NewAppStateWithPath(t.TempDir())
	state.WaitAllAsync()

	// 新建第二个标签页装载 10,000 个条目，便于后续验证关闭 Tab 立即回收视图状态
	tb := state.NewTab(t.TempDir())
	state.WaitAllAsync()
	pane := tb.Active()
	populateSynthetic10k(pane)

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.Frame()

	// 1. 详细列表视图跳转到第 5000 行，验证虚拟化帧耗时保持低延迟
	pv := v.paneViewFor(pane)
	pv.table.ScrollTo(5000, ui.Start)
	tt.Frame()

	start := time.Now()
	const frames = 20
	for range frames {
		tt.Frame()
	}
	avgList := time.Since(start) / frames
	if avgList > 40*time.Millisecond {
		t.Fatalf("10k list frame too slow: avg=%v", avgList)
	}
	t.Logf("10k Detailed List avg frame: %v", avgList)

	// 2. 切换至网格视图并滚动到中段，验证虚拟化网格帧耗时同样保持低延迟
	state.SetViewMode(core.ViewGrid)
	tt.Frame()
	pv.gridScroll.Y = 24000
	tt.Frame()

	start = time.Now()
	for range frames {
		tt.Frame()
	}
	avgGrid := time.Since(start) / frames
	if avgGrid > 40*time.Millisecond {
		t.Fatalf("10k grid frame too slow: avg=%v", avgGrid)
	}
	t.Logf("10k Grid View avg frame: %v", avgGrid)

	// 3. 关闭 10k 标签页后，验证 Entries/Visible 与 paneViews 缓存均已立即释放
	paneID := pane.ID
	if !state.CloseTab(tb.ID) {
		t.Fatalf("expected CloseTab to succeed")
	}
	tt.Frame()
	if pane.Entries != nil || pane.Visible != nil {
		t.Fatalf("expected closed pane Entries/Visible released for GC")
	}
	if _, leaked := v.paneViews[paneID]; leaked {
		t.Fatalf("expected closed paneViewState pruned from paneViews map")
	}
}

// BenchmarkAppViewFrame10k 基准测试万级文件目录下单帧 UI 渲染构建开销。
func BenchmarkAppViewFrame10k(b *testing.B) {
	state := core.NewAppStateWithPath(b.TempDir())
	state.WaitAllAsync()
	populateSynthetic10k(state.ActivePane())

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.Frame()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tt.Frame()
	}
}
