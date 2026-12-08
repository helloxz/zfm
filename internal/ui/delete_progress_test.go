package zfmui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
)

// TestStatusBarDeleteProgress 校验永久删除期间底栏「正在永久删除」胶囊的行为：
// 短暂删除不闪现、超过宽限期显示单条目文件名或批量计数、任务结束后立即消失。
func TestStatusBarDeleteProgress(t *testing.T) {
	state := core.NewAppStateWithPath(t.TempDir())
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	// 1. 处于 150ms 延迟宽限期内的删除不闪现胶囊
	state.Deletes = []core.DeleteTask{{
		ID:        1,
		Count:     1,
		Current:   "quick.bin",
		StartedAt: time.Now(),
	}}
	tt.Frame()
	if tt.HasText("正在永久删除 quick.bin…") {
		t.Fatalf("expected task within grace delay to stay hidden, texts=%v", tt.Texts())
	}

	// 2. 超过宽限期后显示单条目文件名（不确定进度，无取消按钮）
	state.Deletes[0] = core.DeleteTask{
		ID:        1,
		Count:     1,
		Current:   "movie.mkv",
		StartedAt: time.Now().Add(-2 * time.Second),
	}
	tt.Frame()
	if !tt.HasText("正在永久删除 movie.mkv…") {
		t.Fatalf("expected single delete pill in status bar, texts=%v", tt.Texts())
	}
	saveSnapshot(t, tt, "m4_dark_delete_progress_single.png")

	// 3. 批量删除显示总项数与已完成计数
	state.Deletes = []core.DeleteTask{{
		ID:        2,
		Count:     20,
		Done:      5,
		Current:   "batch-5.bin",
		StartedAt: time.Now().Add(-2 * time.Second),
	}}
	tt.Frame()
	if !tt.HasText("正在永久删除 20 项…") || !tt.HasText("5/20") {
		t.Fatalf("expected batch delete pill with counter, texts=%v", tt.Texts())
	}
	saveSnapshot(t, tt, "m4_dark_delete_progress_multi.png")

	// 4. 任务结束后胶囊立即消失
	state.Deletes = nil
	tt.Frame()
	if tt.HasText("正在永久删除 20 项…") {
		t.Fatalf("expected delete pill hidden after task finished, texts=%v", tt.Texts())
	}
}
