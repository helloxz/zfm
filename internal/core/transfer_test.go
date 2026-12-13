package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"zfm/internal/fsops"
	"zfm/internal/platform"
)

func TestTransferTaskLifecycleAndCoalescing(t *testing.T) {
	s := NewAppStateWithPath(t.TempDir())
	s.WaitAllAsync()

	dstDir := filepath.Join(t.TempDir(), "Archive")
	id, ctx, finish := s.beginTransferTask([]string{"/tmp/movie.mkv"}, dstDir, true)

	// 在尚未 DrainAsync 时连续推送两次进度，验证队列原地合并到起始事件不堆积
	s.updateTransferTask(id, fsops.TransferProgress{
		Phase:       fsops.TransferPhaseRunning,
		CurrentName: "movie.mkv",
		DoneBytes:   100,
		TotalBytes:  1000,
	}, 2048)
	s.updateTransferTask(id, fsops.TransferProgress{
		Phase:       fsops.TransferPhaseRunning,
		CurrentName: "movie.mkv",
		DoneBytes:   250,
		TotalBytes:  1000,
	}, 4096)

	s.DrainAsync()
	if len(s.Transfers) != 1 {
		t.Fatalf("expected 1 active transfer, got %d", len(s.Transfers))
	}
	got := s.Transfers[0]
	if got.ID != id || !got.Move || got.Title != "movie.mkv" || got.DestName != "Archive" {
		t.Fatalf("unexpected task metadata: %+v", got)
	}
	if got.PercentInt() != 25 || got.BytesPerSec != 4096 {
		t.Fatalf("expected coalesced 25%% and 4096 B/s, got pct=%d speed=%.0f", got.PercentInt(), got.BytesPerSec)
	}

	// 已 Drain 后再次更新进度并取消
	s.updateTransferTask(id, fsops.TransferProgress{
		Phase:       fsops.TransferPhaseRunning,
		CurrentName: "movie.mkv",
		DoneBytes:   600,
		TotalBytes:  1000,
	}, 8192)
	s.DrainAsync()
	if s.Transfers[0].PercentInt() != 60 {
		t.Fatalf("expected 60%%, got %d%%", s.Transfers[0].PercentInt())
	}

	s.CancelTransfer(id)
	if !s.Transfers[0].Canceling {
		t.Fatalf("expected Canceling=true immediately after CancelTransfer")
	}
	select {
	case <-ctx.Done():
		if ctx.Err() != context.Canceled {
			t.Fatalf("expected context.Canceled, got %v", ctx.Err())
		}
	case <-time.After(time.Second):
		t.Fatalf("expected transfer context canceled")
	}

	// 任务结束后从主线程切片彻底移除
	finish()
	s.DrainAsync()
	if len(s.Transfers) != 0 {
		t.Fatalf("expected 0 transfers after finish, got %d", len(s.Transfers))
	}
}

func TestAggregateTransferProgress(t *testing.T) {
	if got := AggregateTransferProgress(nil); got != -1 {
		t.Fatalf("empty aggregate = %v, want -1", got)
	}

	// 双任务均已知总字节：按总字节加权 (25 + 75) / (100 + 300) = 0.25
	tasks := []TransferTask{
		{Phase: fsops.TransferPhaseRunning, DoneBytes: 25, TotalBytes: 100},
		{Phase: fsops.TransferPhaseRunning, DoneBytes: 75, TotalBytes: 300},
	}
	if got := AggregateTransferProgress(tasks); got != 0.25 {
		t.Fatalf("byte-weighted aggregate = %v, want 0.25", got)
	}

	// 一项准备中 + 一项 50%：避免误报 50%，按任务均值返回 0.25
	mixed := []TransferTask{
		{Phase: fsops.TransferPhasePreparing},
		{Phase: fsops.TransferPhaseRunning, DoneBytes: 50, TotalBytes: 100},
	}
	if got := AggregateTransferProgress(mixed); got != 0.25 {
		t.Fatalf("mixed aggregate = %v, want 0.25", got)
	}

	// 全部准备中：返回不确定态 -1
	prep := []TransferTask{
		{Phase: fsops.TransferPhasePreparing},
		{Phase: fsops.TransferPhasePreparing},
	}
	if got := AggregateTransferProgress(prep); got != -1 {
		t.Fatalf("preparing aggregate = %v, want -1", got)
	}
}

// TestTransferHoldsWatchAndRefreshesSilently 验证复制结束后：
// 1. 目标目录的监听持有计数已完整释放（不泄露 watchHolds）；
// 2. 结束刷新走静默路径（不闪烁 Loading），并正确同步选中新落地条目。
func TestTransferHoldsWatchAndRefreshesSilently(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	dstDir := filepath.Join(root, "dst")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	srcFile := filepath.Join(srcDir, "sample.txt")
	if err := os.WriteFile(srcFile, []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewAppStateWithPath(dstDir)
	s.WaitAllAsync()
	if err := s.StartDirWatch(); err != nil {
		t.Fatalf("StartDirWatch: %v", err)
	}
	defer s.Close()

	s.CopyPaths([]string{srcFile})
	s.PasteIntoCurrent()
	s.WaitAllAsync()

	if s.watchDirHeld(platform.CleanPath(dstDir)) {
		t.Fatalf("expected watch hold released for %s after transfer", dstDir)
	}
	p := s.ActivePane()
	if p == nil {
		t.Fatal("expected active pane")
	}
	if p.Loading {
		t.Fatalf("expected silent refresh after transfer without Loading=true")
	}
	if len(p.Visible) != 1 || p.Visible[0].Name != "sample.txt" {
		t.Fatalf("expected sample.txt visible after paste, got %+v", p.Visible)
	}
	if len(p.SelectSyncPaths) != 1 || filepath.Base(p.SelectSyncPaths[0]) != "sample.txt" {
		t.Fatalf("expected pasted file queued for selection sync, got %+v", p.SelectSyncPaths)
	}
}
