package zfmui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
)

func TestStatusBarTransferProgressAndPopover(t *testing.T) {
	state := core.NewAppStateWithPath(t.TempDir())
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	// 1. 刚启动且尚在 150ms 延迟宽限期内的短任务不闪现进度胶囊
	state.Transfers = []core.TransferTask{
		{
			ID:          1,
			Move:        true,
			Title:       "quick.bin",
			ItemCount:   1,
			DestName:    "Archive",
			Phase:       fsops.TransferPhaseRunning,
			CurrentName: "quick.bin",
			DoneBytes:   1024,
			TotalBytes:  4096,
			StartedAt:   time.Now(),
		},
	}
	tt.Frame()
	if tt.HasText("移动 quick.bin 中") {
		t.Fatalf("expected task within grace delay to stay hidden, texts=%v", tt.Texts())
	}

	// 2. 超过宽限期后在底栏显示紧凑进度胶囊（文件名 + 百分比）
	state.Transfers[0] = core.TransferTask{
		ID:          1,
		Move:        true,
		Title:       "movie.mkv",
		ItemCount:   1,
		DestName:    "Archive",
		Phase:       fsops.TransferPhaseRunning,
		CurrentName: "movie.mkv",
		DoneBytes:   40 * 1024 * 1024,
		TotalBytes:  100 * 1024 * 1024,
		BytesPerSec: 25 * 1024 * 1024,
		StartedAt:   time.Now().Add(-2 * time.Second),
	}
	tt.Frame()
	if !tt.HasText("移动 movie.mkv 中") || !tt.HasText("40%") {
		t.Fatalf("expected single transfer pill in status bar, texts=%v", tt.Texts())
	}
	if v.transferPopoverOpen {
		t.Fatalf("expected popover closed by default")
	}

	// 3. 点击底栏胶囊向上展开轻量 Popover，显示已传/总大小、速率与目标目录
	if err := tt.Click("移动 movie.mkv 中"); err != nil {
		t.Fatalf("click transfer pill: %v", err)
	}
	tt.Frame()
	if !v.transferPopoverOpen {
		t.Fatalf("expected transfer popover open after click")
	}
	for _, want := range []string{
		i18n.T(i18n.LangZH, i18n.TransferPopoverTitle),
		"40.0 MB / 100.0 MB · 25.0 MB/s",
		"→ Archive",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected popover text %q, got %v", want, tt.Texts())
		}
	}

	// 4. 再次点击胶囊收起 Popover
	if err := tt.Click("移动 movie.mkv 中"); err != nil {
		t.Fatalf("click transfer pill second time: %v", err)
	}
	tt.Frame()
	if v.transferPopoverOpen {
		t.Fatalf("expected transfer popover closed on second toggle click")
	}

	// 4.5 单任务胶囊上的快捷取消按钮应触发取消且不误展开 Popover
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.TransferCancel)); err != nil {
		t.Fatalf("click inline cancel button: %v", err)
	}
	tt.Frame()
	if !state.Transfers[0].Canceling {
		t.Fatalf("expected Canceling=true after clicking inline cancel")
	}
	if v.transferPopoverOpen {
		t.Fatalf("expected inline cancel click not to open popover")
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.TransferCanceling)) {
		t.Fatalf("expected canceling status text, got %v", tt.Texts())
	}

	// 5. 多任务并发时底栏显示汇总条数与加权百分比，展开 Popover 可查看全部任务
	state.Transfers = []core.TransferTask{
		{
			ID:          1,
			Move:        true,
			Title:       "movie.mkv",
			ItemCount:   1,
			DestName:    "Archive",
			Phase:       fsops.TransferPhaseRunning,
			CurrentName: "movie.mkv",
			DoneBytes:   50 * 1024 * 1024,
			TotalBytes:  100 * 1024 * 1024,
			BytesPerSec: 20 * 1024 * 1024,
			StartedAt:   time.Now().Add(-2 * time.Second),
		},
		{
			ID:          2,
			Move:        false,
			Title:       "photos",
			ItemCount:   12,
			DestName:    "Backup",
			Phase:       fsops.TransferPhaseRunning,
			CurrentName: "IMG_0042.JPG",
			DoneBytes:   50 * 1024 * 1024,
			TotalBytes:  300 * 1024 * 1024,
			BytesPerSec: 30 * 1024 * 1024,
			StartedAt:   time.Now().Add(-2 * time.Second),
		},
	}
	tt.Frame()
	if !tt.HasText("正在传输 2 项任务") || !tt.HasText("25%") {
		t.Fatalf("expected multi-task summary (25%%), got %v", tt.Texts())
	}

	if err := tt.Click("正在传输 2 项任务"); err != nil {
		t.Fatalf("open multi-task popover: %v", err)
	}
	tt.Frame()
	for _, want := range []string{
		"正在传输 (2)",
		"移动 movie.mkv 中",
		"复制 12 个项目中",
		"IMG_0042.JPG · → Backup",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected multi-task popover text %q, got %v", want, tt.Texts())
		}
	}

	// 6. 全部任务结束后 Popover 自动收起，底栏恢复纯净
	state.Transfers = nil
	tt.Frame()
	if v.transferPopoverOpen {
		t.Fatalf("expected popover auto-closed when transfers empty")
	}
	if tt.HasText("正在传输") {
		t.Fatalf("expected status bar clean when no active transfers, got %v", tt.Texts())
	}
}

func TestStatusBarTransferProgressStableWidthAcrossPercentChanges(t *testing.T) {
	state := core.NewAppStateWithPath(t.TempDir())
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})

	state.Transfers = []core.TransferTask{
		{
			ID:          1,
			Move:        false,
			Title:       "archive.iso",
			ItemCount:   1,
			DestName:    "External",
			Phase:       fsops.TransferPhaseRunning,
			CurrentName: "archive.iso",
			TotalBytes:  100 * 1024 * 1024,
			StartedAt:   time.Now().Add(-2 * time.Second),
		},
	}

	var baseRect ui.Rect
	for i, pct := range []int64{0, 1, 9, 11, 23, 88, 99, 100} {
		state.Transfers[0].DoneBytes = pct * 1024 * 1024
		tt.Frame()
		rect, ok := tt.Find("复制 archive.iso 中")
		if !ok {
			t.Fatalf("pct=%d%%: transfer pill not found in texts=%v", pct, tt.Texts())
		}
		if i == 0 {
			baseRect = rect
			continue
		}
		if rect.X != baseRect.X || rect.W != baseRect.W {
			t.Fatalf("pct=%d%%: pill shifted/resized from (X=%.2f, W=%.2f) to (X=%.2f, W=%.2f)",
				pct, baseRect.X, baseRect.W, rect.X, rect.W)
		}
	}
}
