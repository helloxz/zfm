package main

import (
	"sync"
	"time"

	"zfm/internal/applog"
	"zfm/internal/config"
	"zfm/internal/core"
)

// sessionPersistence 负责把标签页会话快照按防抖策略串行写入 session.json，
// 并在开关关闭时删除残留文件、进程退出前同步刷盘，杜绝并发写临时文件竞态与高频切目录 I/O。
//
// 所有公开方法接收的 snap 均由调用方在主线程预先采集，后台协程绝不触碰 core.AppState。
type sessionPersistence struct {
	path     string
	debounce time.Duration

	mu            sync.Mutex
	ioMu          sync.Mutex // 串行化所有磁盘写入与删除，避免异步协程与退出同步刷盘同时竞争 .tmp 文件
	timer         *time.Timer
	gen           uint64
	hasPending    bool
	pendingSnap   core.TabSession
	pendingRemove bool
	writing       bool
}

func newSessionPersistence(path string, debounce time.Duration) *sessionPersistence {
	if debounce <= 0 {
		debounce = 500 * time.Millisecond
	}
	return &sessionPersistence{
		path:     path,
		debounce: debounce,
	}
}

// ScheduleSave 在防抖窗口后将最新会话快照异步落盘；窗口内连续切目录/切标签只写最终一次。
func (p *sessionPersistence) ScheduleSave(snap core.TabSession) {
	if p == nil || p.path == "" {
		return
	}
	p.mu.Lock()
	p.pendingRemove = false
	p.pendingSnap = snap
	p.hasPending = true
	p.gen++
	gen := p.gen
	if p.timer != nil {
		p.timer.Stop()
	}
	p.timer = time.AfterFunc(p.debounce, func() {
		p.kickAsync(gen)
	})
	p.mu.Unlock()
}

// SaveNowAsync 立即触发一次后台异步落盘（用于用户在设置中刚开启开关时立刻记下当前标签页）。
func (p *sessionPersistence) SaveNowAsync(snap core.TabSession) {
	if p == nil || p.path == "" {
		return
	}
	p.mu.Lock()
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	p.pendingRemove = false
	p.pendingSnap = snap
	p.hasPending = true
	p.gen++
	p.startWorkerLocked()
	p.mu.Unlock()
}

// ClearAsync 取消待写任务并在后台删除 session.json（关闭开关时清理历史路径残留）。
func (p *sessionPersistence) ClearAsync() {
	if p == nil || p.path == "" {
		return
	}
	p.mu.Lock()
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	p.hasPending = false
	p.pendingSnap = core.TabSession{}
	p.pendingRemove = true
	p.gen++
	p.startWorkerLocked()
	p.mu.Unlock()
}

// FlushSync 在窗口关闭或进程退出前同步收尾：
//   - enabled=true：取消防抖并同步原子写入最终快照；
//   - enabled=false：取消防抖，若此前存在待删除标记则同步删除。
func (p *sessionPersistence) FlushSync(enabled bool, snap core.TabSession) {
	if p == nil || p.path == "" {
		return
	}
	p.mu.Lock()
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	p.gen++
	p.hasPending = false
	p.pendingSnap = core.TabSession{}
	needRemove := p.pendingRemove
	p.pendingRemove = false
	p.mu.Unlock()

	p.ioMu.Lock()
	defer p.ioMu.Unlock()
	if enabled {
		if err := config.SaveSession(p.path, snap); err != nil {
			applog.Error("save session.json", err.Error())
		}
		return
	}
	if needRemove {
		if err := config.RemoveSession(p.path); err != nil {
			applog.Error("remove session.json", err.Error())
		}
	}
}

func (p *sessionPersistence) kickAsync(gen uint64) {
	p.mu.Lock()
	if p.gen != gen {
		p.mu.Unlock()
		return
	}
	p.timer = nil
	p.startWorkerLocked()
	p.mu.Unlock()
}

func (p *sessionPersistence) startWorkerLocked() {
	if p.writing {
		return
	}
	p.writing = true
	go p.runWorker()
}

func (p *sessionPersistence) runWorker() {
	for {
		p.mu.Lock()
		// 若有防抖定时器尚未到期且未要求立即删除，等待定时器触发后再写，避免提前落盘。
		if p.timer != nil && !p.pendingRemove {
			p.writing = false
			p.mu.Unlock()
			return
		}
		remove := p.pendingRemove
		hasSnap := p.hasPending
		snap := p.pendingSnap
		if !remove && !hasSnap {
			p.writing = false
			p.mu.Unlock()
			return
		}
		p.pendingRemove = false
		p.hasPending = false
		p.pendingSnap = core.TabSession{}
		p.mu.Unlock()

		p.ioMu.Lock()
		if remove {
			if err := config.RemoveSession(p.path); err != nil {
				applog.Error("remove session.json", err.Error())
			}
		} else if hasSnap {
			if err := config.SaveSession(p.path, snap); err != nil {
				applog.Error("save session.json", err.Error())
			}
		}
		p.ioMu.Unlock()
	}
}
