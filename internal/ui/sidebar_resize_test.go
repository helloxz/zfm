package zfmui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
)

// dragSidebarDivider 把侧边栏分割线从 fromX 拖到 toX，并等待宽度稳定后落盘。
func dragSidebarDivider(tt *ui.Tester, fromX, toX, y float32) {
	tt.Press(fromX, y)
	tt.Move(toX, y)
	tt.Release(toX, y)
	// 第一帧标记待提交，第二帧宽度稳定后写入 AppState。
	tt.Frame()
	tt.Frame()
}

// TestSidebarResizeDragClampAndReset 覆盖侧边栏宽度拖动：
// 默认 216（同时是最小值）、最宽拖到 320、不能窄于 216、双击分割线复位，
// 以及拖动结果在宽度稳定后同步到 core.AppState 以便异步落盘。
func TestSidebarResizeDragClampAndReset(t *testing.T) {
	root, _ := makeSampleDir(t)
	state, v, tt := newBookmarkTestView(t, root)

	if v.sidebarWidth != core.DefaultSidebarWidth {
		t.Fatalf("default sidebar width = %v, want %v", v.sidebarWidth, core.DefaultSidebarWidth)
	}
	y := float32(400)
	dividerX := core.DefaultSidebarWidth // 分割线左边缘（宽 1 DIP）

	// 1. 向右拖到 300：宽度跟随指针并提交到 AppState
	dragSidebarDivider(tt, dividerX, 300, y)
	if v.sidebarWidth != 300 {
		t.Fatalf("after drag sidebar width = %v, want 300", v.sidebarWidth)
	}
	if state.SidebarWidth != 300 {
		t.Fatalf("after drag persisted width = %v, want 300", state.SidebarWidth)
	}

	// 2. 拖过上限被钳制到 320
	dragSidebarDivider(tt, 300, 1000, y)
	if v.sidebarWidth != core.MaxSidebarWidth {
		t.Fatalf("over-drag sidebar width = %v, want %v", v.sidebarWidth, core.MaxSidebarWidth)
	}
	if state.SidebarWidth != core.MaxSidebarWidth {
		t.Fatalf("over-drag persisted width = %v, want %v", state.SidebarWidth, core.MaxSidebarWidth)
	}

	// 3. 双击分割线复位到默认宽度
	tt.ClickAt(core.MaxSidebarWidth, y)
	tt.ClickAt(core.MaxSidebarWidth, y)
	tt.Frame()
	tt.Frame()
	if v.sidebarWidth != core.DefaultSidebarWidth {
		t.Fatalf("after reset sidebar width = %v, want %v", v.sidebarWidth, core.DefaultSidebarWidth)
	}

	// 4. 向左拖不得窄于最小值（默认即最小）
	dragSidebarDivider(tt, core.DefaultSidebarWidth, 60, y)
	if v.sidebarWidth != core.MinSidebarWidth {
		t.Fatalf("under-drag sidebar width = %v, want %v", v.sidebarWidth, core.MinSidebarWidth)
	}

	// 5. 折叠再展开后宽度保持，不会重置为默认值
	dragSidebarDivider(tt, core.MinSidebarWidth, 288, y)
	v.sidebarCollapsed = true
	tt.Frame()
	v.sidebarCollapsed = false
	tt.Frame()
	if v.sidebarWidth != 288 {
		t.Fatalf("sidebar width after collapse/expand = %v, want 288", v.sidebarWidth)
	}
}
