package zfmui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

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

// TestLargeDirSelectionStatsAndMapRelease 验证大选区状态栏统计缓存准确更新，
// 且切换目录后会释放大 map（entryIndex/selection）与 dragPathsBuf 避免内存常驻。
func TestLargeDirSelectionStatsAndMapRelease(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()

	state := core.NewAppStateWithPath(dirA)
	state.WaitAllAsync()
	pane := state.ActivePane()
	populateSynthetic10k(pane)

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.Frame()

	pv := v.paneViewFor(pane)
	// 模拟全选前 800 个条目（超过 selStatsCacheThreshold=64 和 largeMapResetThreshold=512）
	var wantBytes int64
	for i := range 800 {
		e := pane.Visible[i]
		pv.selection.Add(e.Path)
		if !e.IsDir {
			wantBytes += e.Size
		}
	}
	pv.markSelectionDirty()
	pv.dragPathsBuf = append(pv.dragPathsBuf, pane.Visible[0].Path, pane.Visible[1].Path)

	gotCount, gotBytes := pv.selectedStats(pane)
	if gotCount != 800 || gotBytes != wantBytes {
		t.Fatalf("selectedStats first = (%d, %d), want (800, %d)", gotCount, gotBytes, wantBytes)
	}
	if !pv.selStatsValid || pv.selStatsDirty {
		t.Fatalf("expected large selection stats cached")
	}

	// 命中缓存复算结果一致；修改选区并标记脏后立即重算
	c2, b2 := pv.selectedStats(pane)
	if c2 != gotCount || b2 != gotBytes {
		t.Fatalf("selectedStats cached = (%d, %d), want (%d, %d)", c2, b2, gotCount, gotBytes)
	}
	removed := pane.Visible[799]
	pv.selection.Remove(removed.Path)
	pv.markSelectionDirty()
	c3, b3 := pv.selectedStats(pane)
	if c3 != 799 || b3 != wantBytes-removed.Size {
		t.Fatalf("selectedStats after remove = (%d, %d), want (799, %d)", c3, b3, wantBytes-removed.Size)
	}

	// 切换到新目录后，大 entryIndex / selection 与 dragPathsBuf 均应释放重建
	state.NavigateCurrent(dirB)
	state.WaitAllAsync()
	tt.Frame()

	if pv.selection.Len() != 0 {
		t.Fatalf("expected selection cleared after navigation, got %d", pv.selection.Len())
	}
	if pv.entryIndex != nil && len(pv.entryIndex) != 0 {
		t.Fatalf("expected entryIndex released after navigation, len=%d", len(pv.entryIndex))
	}
	if pv.dragPathsBuf != nil {
		t.Fatalf("expected dragPathsBuf released after navigation, cap=%d", cap(pv.dragPathsBuf))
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

// BenchmarkMarkdownPreviewFrame 衡量预览上限（3000 行）下的单帧构建成本。
// mygo v0.11.1 的 markdown.View 是 immediate-mode，每帧都会重建整篇文档的
// block，因此这个数字决定了 mdPreviewDocMaxLines 的上限是否合理。
func BenchmarkMarkdownPreviewFrame(b *testing.B) {
	for _, lines := range []int{300, 500, 800, 1000} {
		b.Run(fmt.Sprintf("lines-%d", lines), func(b *testing.B) {
			var sb strings.Builder
			for i := 0; i < lines; i++ {
				switch i % 12 {
				case 0:
					fmt.Fprintf(&sb, "## Section %d\n\n", i)
				case 11:
					fmt.Fprintf(&sb, "```go\nfunc f%d() {}\n```\n\n", i)
				default:
					fmt.Fprintf(&sb, "- item %d with a little text and a [link](https://example.com/%d)\n", i, i)
				}
			}
			src := sb.String()
			opts := &markdown.Options{}
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Scroll(c).Grow(1).FillWidth().Children(func() {
					markdown.View(c, src, opts)
				})
			}, 1120, 720)
			tt.Frame()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				tt.Frame()
			}
		})
	}
}
