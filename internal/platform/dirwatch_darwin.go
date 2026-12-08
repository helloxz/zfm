//go:build darwin

package platform

import (
	"errors"
	"slices"
	"sync"

	"golang.org/x/sys/unix"
)

const (
	// kqueueWakeIdent 是 EVFILT_USER 唤醒事件的固定标识，用于在 SetPaths/Close 时零额外 fd 唤醒阻塞中的 kevent 循环。
	kqueueWakeIdent = 1

	// dirVnodeFlags 监听目录直属项增删改名及目录自身删除/移动/卷卸载。
	dirVnodeFlags = unix.NOTE_WRITE |
		unix.NOTE_DELETE |
		unix.NOTE_RENAME |
		unix.NOTE_EXTEND |
		unix.NOTE_ATTRIB |
		unix.NOTE_REVOKE

	dirRemovedFlags = unix.NOTE_DELETE | unix.NOTE_RENAME | unix.NOTE_REVOKE
)

// DirWatcher 基于 macOS kqueue 实现的轻量级单层目录监听器：
// - 只盯当前可见面板（通常 1~2 个目录），绝不递归子目录；
// - 使用 O_EVTONLY 打开目录 fd，绝不阻止外置盘 / DMG 弹出，也不锁死目录删除。
type DirWatcher struct {
	kq      int
	onEvent func(DirWatchEvent)

	mu      sync.Mutex
	desired []string
	dirty   bool
	closed  bool

	done chan struct{}
}

// NewDirWatcher 创建并启动单层目录监听器；收到目录变更时在后台 goroutine 回调 onEvent。
func NewDirWatcher(onEvent func(DirWatchEvent)) (*DirWatcher, error) {
	kq, err := unix.Kqueue()
	if err != nil {
		return nil, err
	}
	unix.CloseOnExec(kq)

	// 注册用户态唤醒事件（EVFILT_USER），避免额外占用 pipe fd。
	reg := []unix.Kevent_t{{
		Ident:  kqueueWakeIdent,
		Filter: unix.EVFILT_USER,
		Flags:  unix.EV_ADD | unix.EV_CLEAR,
	}}
	if _, err := unix.Kevent(kq, reg, nil, nil); err != nil {
		_ = unix.Close(kq)
		return nil, err
	}

	w := &DirWatcher{
		kq:      kq,
		onEvent: onEvent,
		done:    make(chan struct{}),
	}
	go w.loop()
	return w, nil
}

// SetPaths 同步当前需要监听的目录集合（最多 1~2 个当前可见目录）；集合未变时零系统调用直接返回。
func (w *DirWatcher) SetPaths(paths []string) {
	if w == nil {
		return
	}
	next := normalizeWatchPaths(paths)
	w.mu.Lock()
	if w.closed || slices.Equal(w.desired, next) {
		w.mu.Unlock()
		return
	}
	w.desired = next
	w.dirty = true
	w.mu.Unlock()
	w.wake()
}

// Close 停止后台监听循环并释放 kqueue 与全部目录文件描述符，支持重复安全调用。
func (w *DirWatcher) Close() error {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		<-w.done
		return nil
	}
	w.closed = true
	w.mu.Unlock()

	w.wake()
	<-w.done
	return nil
}

func (w *DirWatcher) wake() {
	trig := []unix.Kevent_t{{
		Ident:  kqueueWakeIdent,
		Filter: unix.EVFILT_USER,
		Fflags: unix.NOTE_TRIGGER,
	}}
	_, _ = unix.Kevent(w.kq, trig, nil, nil)
}

func (w *DirWatcher) loop() {
	defer close(w.done)

	// watched 保存当前活跃监听：仅在 loop 单 goroutine 内读写，无需持锁。
	pathToFD := make(map[string]int, 2)
	fdToPath := make(map[int]string, 2)

	defer func() {
		for _, fd := range pathToFD {
			_ = unix.Close(fd)
		}
		_ = unix.Close(w.kq)
	}()

	var events [16]unix.Kevent_t
	for {
		w.mu.Lock()
		closed := w.closed
		dirty := w.dirty
		var desired []string
		if dirty {
			desired = slices.Clone(w.desired)
			w.dirty = false
		}
		w.mu.Unlock()

		if closed {
			return
		}
		if dirty {
			w.reconcile(desired, pathToFD, fdToPath)
		}

		n, err := unix.Kevent(w.kq, nil, events[:], nil)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return
		}

		for i := 0; i < n; i++ {
			ev := events[i]
			if ev.Filter == unix.EVFILT_USER {
				continue
			}
			if ev.Filter != unix.EVFILT_VNODE {
				continue
			}
			fd := int(ev.Ident)
			dir, ok := fdToPath[fd]
			if !ok {
				continue
			}
			removed := ev.Fflags&dirRemovedFlags != 0
			if removed {
				// 目录已被删除/移走/卸载：立即关闭失效 inode 的 fd，并从 desired 中移除，
				// 确保同名目录日后重建并重新进入时 SetPaths 能重新挂接监听。
				delete(fdToPath, fd)
				if curFD, exists := pathToFD[dir]; exists && curFD == fd {
					delete(pathToFD, dir)
				}
				_ = unix.Close(fd)
				w.dropDesired(dir)
			}
			if w.onEvent != nil {
				w.onEvent(DirWatchEvent{Dir: dir, Removed: removed})
			}
		}
	}
}

func (w *DirWatcher) dropDesired(dir string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i, p := range w.desired {
		if p == dir {
			w.desired = slices.Delete(w.desired, i, i+1)
			break
		}
	}
}

func (w *DirWatcher) reconcile(desired []string, pathToFD map[string]int, fdToPath map[int]string) {
	want := make(map[string]struct{}, len(desired))
	for _, p := range desired {
		want[p] = struct{}{}
	}
	// 关闭不再可见的目录 fd（关闭 fd 会自动从 kqueue 移除其 EVFILT_VNODE 过滤项）
	for dir, fd := range pathToFD {
		if _, keep := want[dir]; !keep {
			delete(pathToFD, dir)
			delete(fdToPath, fd)
			_ = unix.Close(fd)
		}
	}
	// 为新增的可见目录打开 O_EVTONLY fd 并挂接 kqueue
	for _, dir := range desired {
		if _, exists := pathToFD[dir]; exists {
			continue
		}
		fd, err := unix.Open(dir, unix.O_EVTONLY|unix.O_CLOEXEC, 0)
		if err != nil {
			// 权限不足、目录暂不存在或特殊虚拟目录时静默跳过，由切回刷新兜底
			continue
		}
		reg := []unix.Kevent_t{{
			Ident:  uint64(fd),
			Filter: unix.EVFILT_VNODE,
			Flags:  unix.EV_ADD | unix.EV_ENABLE | unix.EV_CLEAR,
			Fflags: dirVnodeFlags,
		}}
		if _, err := unix.Kevent(w.kq, reg, nil, nil); err != nil {
			_ = unix.Close(fd)
			continue
		}
		pathToFD[dir] = fd
		fdToPath[fd] = dir
	}
}
