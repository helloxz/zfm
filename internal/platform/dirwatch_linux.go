//go:build linux

package platform

import (
	"errors"
	"slices"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	// dirWatchMask 监听目录直属项的增删改名与元数据变化，以及目录自身被删除/移动。
	dirWatchMask = unix.IN_CREATE |
		unix.IN_DELETE |
		unix.IN_MOVED_FROM |
		unix.IN_MOVED_TO |
		unix.IN_MODIFY |
		unix.IN_ATTRIB |
		unix.IN_DELETE_SELF |
		unix.IN_MOVE_SELF |
		unix.IN_ONLYDIR

	// dirRemovedMask 表示被监听目录自身已消失（删除、移走，或内核回收了 watch）。
	dirRemovedMask = unix.IN_DELETE_SELF | unix.IN_MOVE_SELF | unix.IN_IGNORED

	// inotifyReadBuf 与内核事件队列的单次读取缓冲：事件约 32 字节（名字最长 255），
	// 16KB 一次可读数百条，积压时循环读到 EAGAIN 为止。
	inotifyReadBuf = 16 << 10
)

// DirWatcher 是基于 Linux inotify 的轻量级单层目录监听器：
//   - 只盯当前可见面板（通常 1~2 个目录），绝不递归子目录；
//   - 用一个非阻塞唤醒管道替代 darwin 版的 EVFILT_USER，让 SetPaths/Close 立即生效；
//   - 阻塞等待与事件解析都发生在同一后台 goroutine，回调语义与 darwin/Windows 版保持一致。
type DirWatcher struct {
	inotifyFD int
	wakeR     int
	wakeW     int
	onEvent   func(DirWatchEvent)

	mu      sync.Mutex
	desired []string
	dirty   bool
	closed  bool

	done chan struct{}
}

// NewDirWatcher 创建并启动单层目录监听器；收到目录变更时在后台 goroutine 回调 onEvent。
func NewDirWatcher(onEvent func(DirWatchEvent)) (*DirWatcher, error) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, err
	}
	var wake [2]int
	if err := unix.Pipe2(wake[:], unix.O_CLOEXEC|unix.O_NONBLOCK); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	w := &DirWatcher{
		inotifyFD: fd,
		wakeR:     wake[0],
		wakeW:     wake[1],
		onEvent:   onEvent,
		done:      make(chan struct{}),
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

// Close 停止后台监听循环并释放 inotify 与唤醒管道，支持重复安全调用。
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

// wake 通过写一个字节唤醒阻塞在 Poll 上的监听循环；管道满（EAGAIN）说明已有未消费的唤醒信号。
func (w *DirWatcher) wake() {
	var b [1]byte
	_, _ = unix.Write(w.wakeW, b[:])
}

func (w *DirWatcher) loop() {
	defer close(w.done)

	// pathToWD / wdToPath 只在 loop 单 goroutine 内读写，无需持锁。
	pathToWD := make(map[string]int, 2)
	wdToPath := make(map[int]string, 2)

	defer func() {
		for _, wd := range pathToWD {
			_, _ = unix.InotifyRmWatch(w.inotifyFD, uint32(wd))
		}
		_ = unix.Close(w.inotifyFD)
		_ = unix.Close(w.wakeR)
		_ = unix.Close(w.wakeW)
	}()

	pollFDs := []unix.PollFd{
		{Fd: int32(w.inotifyFD), Events: unix.POLLIN},
		{Fd: int32(w.wakeR), Events: unix.POLLIN},
	}
	buf := make([]byte, inotifyReadBuf)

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
			w.reconcile(desired, pathToWD, wdToPath)
		}

		n, err := unix.Poll(pollFDs, -1)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return
		}
		if n == 0 {
			continue
		}
		if pollFDs[1].Revents&unix.POLLIN != 0 {
			drainWake(w.wakeR)
		}
		if pollFDs[0].Revents&(unix.POLLIN|unix.POLLERR|unix.POLLHUP) != 0 {
			if !w.readEvents(buf, pathToWD, wdToPath) {
				return
			}
		}
	}
}

// readEvents 把内核队列里的事件全部读完（非阻塞读到 EAGAIN），按目录合并后统一回调，
// 避免高频写入时单次 16KB 读出数百条事件导致重复重建防抖定时器。
// 返回 false 表示 inotify 实例已不可用，调用方应结束监听循环。
func (w *DirWatcher) readEvents(buf []byte, pathToWD map[string]int, wdToPath map[int]string) bool {
	var batch map[string]bool
	record := func(dir string, removed bool) {
		if w.onEvent == nil || dir == "" {
			return
		}
		if batch == nil {
			batch = make(map[string]bool, 2)
		}
		if removed {
			batch[dir] = true
		} else if _, exists := batch[dir]; !exists {
			batch[dir] = false
		}
	}
	flush := func() {
		for dir, removed := range batch {
			w.onEvent(DirWatchEvent{Dir: dir, Removed: removed})
		}
	}

	for {
		n, err := unix.Read(w.inotifyFD, buf)
		if err != nil {
			if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
				flush()
				return true
			}
			flush()
			return false
		}
		if n <= 0 {
			flush()
			return true
		}
		for offset := 0; offset+unix.SizeofInotifyEvent <= n; {
			raw := (*unix.InotifyEvent)(unsafe.Pointer(&buf[offset]))
			offset += unix.SizeofInotifyEvent + int(raw.Len)

			// 内核队列溢出：无法得知具体变了哪些目录，只能让全部可见目录各刷新一次。
			if raw.Mask&unix.IN_Q_OVERFLOW != 0 {
				for _, dir := range wdToPath {
					record(dir, false)
				}
				continue
			}

			dir, ok := wdToPath[int(raw.Wd)]
			if !ok {
				// 已主动移除或已被内核回收的 watch，忽略其残留事件。
				continue
			}
			removed := raw.Mask&dirRemovedMask != 0
			if removed {
				// 目录已被删除/移走：立即释放映射，确保同名目录日后重建并重新进入时能重新挂接。
				delete(wdToPath, int(raw.Wd))
				if cur, exists := pathToWD[dir]; exists && cur == int(raw.Wd) {
					delete(pathToWD, dir)
				}
				w.dropDesired(dir)
			}
			record(dir, removed)
		}
	}
}

// drainWake 清空唤醒管道中的字节（非阻塞读直到 EAGAIN）。
func drainWake(fd int) {
	var b [64]byte
	for {
		if _, err := unix.Read(fd, b[:]); err != nil {
			return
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

func (w *DirWatcher) reconcile(desired []string, pathToWD map[string]int, wdToPath map[int]string) {
	want := make(map[string]struct{}, len(desired))
	for _, p := range desired {
		want[p] = struct{}{}
	}
	// 关闭不再可见的目录 watch：先从映射里摘掉，避免 InotifyRmWatch 产生的 IN_IGNORED 触发误回调。
	for dir, wd := range pathToWD {
		if _, keep := want[dir]; !keep {
			delete(pathToWD, dir)
			delete(wdToPath, wd)
			_, _ = unix.InotifyRmWatch(w.inotifyFD, uint32(wd))
		}
	}
	// 为新增的可见目录挂接 inotify watch。
	for _, dir := range desired {
		if _, exists := pathToWD[dir]; exists {
			continue
		}
		wd, err := unix.InotifyAddWatch(w.inotifyFD, dir, dirWatchMask)
		if err != nil {
			// 权限不足、目录暂不存在或特殊虚拟目录时静默跳过，由切回刷新兜底。
			continue
		}
		pathToWD[dir] = wd
		wdToPath[wd] = dir
	}
}
