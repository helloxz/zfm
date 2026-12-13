package core

import (
	"context"
	"math"
	"path/filepath"
	"time"

	"zfm/internal/fsops"
	"zfm/internal/platform"
)

// TransferTask 描述一个正在后台执行的复制/移动任务只读快照，
// 仅在主线程 DrainAsync 中更新，供底部状态栏与详情 Popover 零锁读取。
type TransferTask struct {
	ID          uint64
	Move        bool
	Extract     bool
	Title       string              // 单项时为源条目基名，多项时为首个源条目基名
	ItemCount   int                 // 顶层源条目数量
	DestDir     string              // 目标目录绝对路径
	DestName    string              // 目标目录友好展示名
	Phase       fsops.TransferPhase // Preparing / Running
	CurrentName string              // 当前正在处理的文件名
	DoneBytes   int64               // 已传输字节数
	TotalBytes  int64               // 预估总字节数
	DoneItems   int                 // 已完成子文件数
	TotalItems  int                 // 预估总子文件数
	BytesPerSec float64             // EMA 平滑估算速率（字节/秒）
	StartedAt   time.Time           // 任务启动时间（用于短操作延迟显现宽限期）
	Canceling   bool                // 用户已请求取消，正在等待当前 64KB 块退出
}

// Progress 返回 [0, 1] 之间的进度比例；当处于准备阶段或总大小未知时返回 -1（不确定进度）。
func (t TransferTask) Progress() float64 {
	if t.Phase == fsops.TransferPhasePreparing {
		return -1
	}
	if t.TotalBytes > 0 {
		p := float64(t.DoneBytes) / float64(t.TotalBytes)
		if p < 0 {
			return 0
		}
		if p > 1 {
			return 1
		}
		return p
	}
	if t.TotalItems > 0 {
		p := float64(t.DoneItems) / float64(t.TotalItems)
		if p < 0 {
			return 0
		}
		if p > 1 {
			return 1
		}
		return p
	}
	return -1
}

// PercentInt 返回四舍五入后的 [0, 100] 整数百分比；不确定进度时返回 -1。
func (t TransferTask) PercentInt() int {
	p := t.Progress()
	if p < 0 {
		return -1
	}
	v := int(math.Round(p * 100))
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// AggregateTransferProgress 计算多个并发传输任务的综合进度比例：
// 当所有任务都已知字节总量且均处于运行态时按总字节加权；否则在存在已知进度时取均值；全部不确定时返回 -1。
func AggregateTransferProgress(tasks []TransferTask) float64 {
	if len(tasks) == 0 {
		return -1
	}
	if len(tasks) == 1 {
		return tasks[0].Progress()
	}

	allBytesKnown := true
	var sumDone, sumTotal int64
	var sumRatio float64
	hasKnown := false

	for _, t := range tasks {
		p := t.Progress()
		if t.Phase == fsops.TransferPhasePreparing || t.TotalBytes <= 0 {
			allBytesKnown = false
		} else {
			sumDone += t.DoneBytes
			sumTotal += t.TotalBytes
		}
		if p >= 0 {
			sumRatio += p
			hasKnown = true
		}
	}

	if allBytesKnown && sumTotal > 0 {
		p := float64(sumDone) / float64(sumTotal)
		if p < 0 {
			return 0
		}
		if p > 1 {
			return 1
		}
		return p
	}
	if !hasKnown {
		return -1
	}
	p := sumRatio / float64(len(tasks))
	if p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}

type transferEventKind uint8

const (
	transferEventStart transferEventKind = iota
	transferEventUpdate
	transferEventFinish
)

type transferEvent struct {
	kind        transferEventKind
	id          uint64
	task        TransferTask
	prog        fsops.TransferProgress
	bytesPerSec float64
}

func transferDestDisplayName(destDir string) string {
	clean := filepath.Clean(destDir)
	if clean != "." && filepath.Dir(clean) == clean {
		if name, ok := platform.VolumeNameForPath(clean); ok && name != "" {
			return name
		}
		if vol := filepath.VolumeName(clean); vol != "" {
			return vol
		}
	}
	base := filepath.Base(clean)
	if base == "" || base == "." {
		return destDir
	}
	return base
}

// beginTransferTask 为一次后台复制/移动注册可取消任务快照，并立即通知主线程。
func (s *AppState) beginTransferTask(sources []string, destDir string, move bool) (uint64, context.Context, func()) {
	title := ""
	if len(sources) > 0 {
		title = filepath.Base(filepath.Clean(sources[0]))
	}
	return s.beginBackgroundTask(title, len(sources), destDir, move, false)
}

// beginExtractTask 为一次后台压缩包解压注册可取消任务快照，复用底部状态栏进度胶囊与取消能力。
func (s *AppState) beginExtractTask(archivePath, destDir string) (uint64, context.Context, func()) {
	title := filepath.Base(filepath.Clean(archivePath))
	return s.beginBackgroundTask(title, 1, destDir, false, true)
}

func (s *AppState) beginBackgroundTask(title string, itemCount int, destDir string, move, extract bool) (uint64, context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	now := time.Now()
	task := TransferTask{
		Move:        move,
		Extract:     extract,
		Title:       title,
		ItemCount:   itemCount,
		DestDir:     destDir,
		DestName:    transferDestDisplayName(destDir),
		Phase:       fsops.TransferPhaseRunning,
		CurrentName: title,
		StartedAt:   now,
	}

	s.asyncMu.Lock()
	s.nextTransferID++
	id := s.nextTransferID
	task.ID = id
	if s.transferCancels == nil {
		s.transferCancels = make(map[uint64]context.CancelFunc, 4)
	}
	s.transferCancels[id] = cancel
	s.pendingTransfers = append(s.pendingTransfers, transferEvent{
		kind: transferEventStart,
		id:   id,
		task: task,
	})
	wake := s.onWake
	s.asyncMu.Unlock()

	if wake != nil {
		wake()
	}

	finished := false
	finish := func() {
		if finished {
			return
		}
		finished = true
		cancel()
		s.asyncMu.Lock()
		delete(s.transferCancels, id)
		s.pendingTransfers = append(s.pendingTransfers, transferEvent{
			kind: transferEventFinish,
			id:   id,
		})
		wake := s.onWake
		s.asyncMu.Unlock()
		if wake != nil {
			wake()
		}
	}
	return id, ctx, finish
}

// updateTransferTask 将后台节流上报的进度推送给主线程队列；
// 若队列中已有同一任务的未消费更新，直接原地合并，防止 UI 未唤醒期间事件堆积。
func (s *AppState) updateTransferTask(id uint64, prog fsops.TransferProgress, bytesPerSec float64) {
	s.asyncMu.Lock()
	merged := false
	for i := len(s.pendingTransfers) - 1; i >= 0; i-- {
		ev := &s.pendingTransfers[i]
		if ev.id != id {
			continue
		}
		if ev.kind == transferEventUpdate {
			ev.prog = prog
			ev.bytesPerSec = bytesPerSec
			merged = true
			break
		}
		if ev.kind == transferEventStart {
			ev.task.Phase = prog.Phase
			if prog.CurrentName != "" {
				ev.task.CurrentName = prog.CurrentName
			}
			ev.task.DoneBytes = prog.DoneBytes
			ev.task.TotalBytes = prog.TotalBytes
			ev.task.DoneItems = prog.DoneItems
			ev.task.TotalItems = prog.TotalItems
			ev.task.BytesPerSec = bytesPerSec
			merged = true
			break
		}
		break
	}
	if !merged {
		s.pendingTransfers = append(s.pendingTransfers, transferEvent{
			kind:        transferEventUpdate,
			id:          id,
			prog:        prog,
			bytesPerSec: bytesPerSec,
		})
	}
	wake := s.onWake
	s.asyncMu.Unlock()

	if wake != nil {
		wake()
	}
}

// CancelTransfer 取消指定 ID 的进行中复制/移动任务（主线程调用）。
// 立即标记 Canceling 提供即时反馈，并在底层流式拷贝下一块检查处安全中止并清理未写完的半成品文件。
func (s *AppState) CancelTransfer(id uint64) {
	for i := range s.Transfers {
		if s.Transfers[i].ID == id {
			s.Transfers[i].Canceling = true
			break
		}
	}
	s.asyncMu.Lock()
	cancel := s.transferCancels[id]
	s.asyncMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *AppState) applyTransferEvents(events []transferEvent) {
	for _, ev := range events {
		switch ev.kind {
		case transferEventStart:
			s.Transfers = append(s.Transfers, ev.task)
		case transferEventUpdate:
			for i := range s.Transfers {
				if s.Transfers[i].ID == ev.id {
					t := &s.Transfers[i]
					t.Phase = ev.prog.Phase
					if ev.prog.CurrentName != "" {
						t.CurrentName = ev.prog.CurrentName
					}
					t.DoneBytes = ev.prog.DoneBytes
					t.TotalBytes = ev.prog.TotalBytes
					t.DoneItems = ev.prog.DoneItems
					t.TotalItems = ev.prog.TotalItems
					t.BytesPerSec = ev.bytesPerSec
					break
				}
			}
		case transferEventFinish:
			for i := range s.Transfers {
				if s.Transfers[i].ID == ev.id {
					copy(s.Transfers[i:], s.Transfers[i+1:])
					s.Transfers[len(s.Transfers)-1] = TransferTask{}
					s.Transfers = s.Transfers[:len(s.Transfers)-1]
					break
				}
			}
		}
	}
}

// transferSpeedTracker 在单个传输 goroutine 内使用 EMA 平滑估算实时吞吐速率（字节/秒）。
type transferSpeedTracker struct {
	startedAt     time.Time
	lastSampleAt  time.Time
	lastDoneBytes int64
	emaBytesPerS  float64
}

func newTransferSpeedTracker() *transferSpeedTracker {
	now := time.Now()
	return &transferSpeedTracker{
		startedAt:    now,
		lastSampleAt: now,
	}
}

func (st *transferSpeedTracker) Sample(doneBytes int64) float64 {
	now := time.Now()
	dt := now.Sub(st.lastSampleAt).Seconds()
	if dt >= 0.25 {
		delta := doneBytes - st.lastDoneBytes
		if delta >= 0 {
			inst := float64(delta) / dt
			if st.emaBytesPerS <= 0 {
				st.emaBytesPerS = inst
			} else {
				st.emaBytesPerS = 0.35*inst + 0.65*st.emaBytesPerS
			}
		}
		st.lastSampleAt = now
		st.lastDoneBytes = doneBytes
	}
	if now.Sub(st.startedAt) < 250*time.Millisecond {
		return 0
	}
	return st.emaBytesPerS
}
