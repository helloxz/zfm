//go:build windows

package platform

import (
	"errors"
	"slices"
	"sync"

	"golang.org/x/sys/windows"
)

const winDirNotifyFilter = windows.FILE_NOTIFY_CHANGE_FILE_NAME |
	windows.FILE_NOTIFY_CHANGE_DIR_NAME |
	windows.FILE_NOTIFY_CHANGE_SIZE |
	windows.FILE_NOTIFY_CHANGE_LAST_WRITE |
	windows.FILE_NOTIFY_CHANGE_ATTRIBUTES

// DirWatcher 基于 Windows ReadDirectoryChangesW（异步 OVERLAPPED 模式）实现的轻量级单层目录监听器：
// - 只监听当前可见的 1~2 个目录，watchSubtree=false 不递归子目录；
// - 以 FILE_SHARE_READ|WRITE|DELETE 打开目录句柄，不阻止外部应用删除或重命名该目录。
type DirWatcher struct {
	onEvent func(DirWatchEvent)

	mu      sync.Mutex
	desired []string
	watches map[string]*winDirWatch
	closed  bool
}

type winDirWatch struct {
	dir     string
	handle  windows.Handle
	ioEvent windows.Handle
	stopEv  windows.Handle
	onEvent func(DirWatchEvent)
	onExit  func(*winDirWatch)
	done    chan struct{}
}

// NewDirWatcher 创建单层目录监听器；收到目录变更时在后台 goroutine 回调 onEvent。
func NewDirWatcher(onEvent func(DirWatchEvent)) (*DirWatcher, error) {
	return &DirWatcher{
		onEvent: onEvent,
		watches: make(map[string]*winDirWatch, 2),
	}, nil
}

// SetPaths 同步当前需要监听的目录集合（最多 1~2 个当前可见目录）；集合未变时直接返回。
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

	want := make(map[string]struct{}, len(next))
	for _, p := range next {
		want[p] = struct{}{}
	}

	var toStop []*winDirWatch
	for dir, entry := range w.watches {
		if _, keep := want[dir]; !keep {
			delete(w.watches, dir)
			toStop = append(toStop, entry)
		}
	}

	for _, dir := range next {
		if _, exists := w.watches[dir]; exists {
			continue
		}
		var entry *winDirWatch
		entry, err := startWinDirWatch(dir, w.onEvent, func(self *winDirWatch) {
			w.dropWatch(dir, self)
		})
		if err != nil {
			// 权限不足、目录不存在或特殊卷不支持监听时静默跳过，由切回刷新兜底
			continue
		}
		w.watches[dir] = entry
	}
	w.mu.Unlock()

	for _, entry := range toStop {
		entry.stop()
	}
}

// Close 停止全部目录监听并等待后台 goroutine 退出，释放句柄与事件对象。
func (w *DirWatcher) Close() error {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	toStop := make([]*winDirWatch, 0, len(w.watches))
	for dir, entry := range w.watches {
		delete(w.watches, dir)
		toStop = append(toStop, entry)
	}
	w.mu.Unlock()

	for _, entry := range toStop {
		entry.stop()
	}
	return nil
}

func (w *DirWatcher) dropWatch(dir string, self *winDirWatch) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if cur, ok := w.watches[dir]; !ok || cur != self {
		return
	}
	delete(w.watches, dir)
	for i, p := range w.desired {
		if p == dir {
			w.desired = slices.Delete(w.desired, i, i+1)
			break
		}
	}
}

func startWinDirWatch(dir string, onEvent func(DirWatchEvent), onExit func(*winDirWatch)) (*winDirWatch, error) {
	ptr, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(
		ptr,
		windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED,
		0,
	)
	if err != nil {
		return nil, err
	}
	ioEvent, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	stopEv, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(ioEvent)
		_ = windows.CloseHandle(handle)
		return nil, err
	}

	entry := &winDirWatch{
		dir:     dir,
		handle:  handle,
		ioEvent: ioEvent,
		stopEv:  stopEv,
		onEvent: onEvent,
		onExit:  onExit,
		done:    make(chan struct{}),
	}
	go entry.loop()
	return entry, nil
}

func (e *winDirWatch) stop() {
	_ = windows.SetEvent(e.stopEv)
	<-e.done
}

func (e *winDirWatch) loop() {
	defer close(e.done)
	defer func() {
		if e.onExit != nil {
			e.onExit(e)
		}
		_ = windows.CloseHandle(e.handle)
		_ = windows.CloseHandle(e.ioEvent)
		_ = windows.CloseHandle(e.stopEv)
	}()

	// 8 KB 单层事件缓冲区：即便高频写入导致溢出（bytesReturned==0），同样视作目录有变更并触发一次去抖刷新。
	buf := make([]byte, 8192)
	handles := [2]windows.Handle{e.ioEvent, e.stopEv}

	for {
		if err := windows.ResetEvent(e.ioEvent); err != nil {
			return
		}
		ov := windows.Overlapped{HEvent: e.ioEvent}
		err := windows.ReadDirectoryChanges(
			e.handle,
			&buf[0],
			uint32(len(buf)),
			false,
			winDirNotifyFilter,
			nil,
			&ov,
			0,
		)
		if err != nil {
			if isWinDirRemovedErr(err) && e.onEvent != nil {
				e.onEvent(DirWatchEvent{Dir: e.dir, Removed: true})
			}
			return
		}

		waitRes, waitErr := windows.WaitForMultipleObjects(handles[:], false, windows.INFINITE)
		if waitErr != nil {
			e.cancelPending(&ov)
			return
		}
		if waitRes == windows.WAIT_OBJECT_0+1 {
			// stopEv 已触发：取消未完成的异步 I/O 并等待内核归还 buf/ov 所有权后再安全退出。
			e.cancelPending(&ov)
			return
		}
		if waitRes != windows.WAIT_OBJECT_0 {
			e.cancelPending(&ov)
			return
		}

		var bytesReturned uint32
		if err := windows.GetOverlappedResult(e.handle, &ov, &bytesReturned, false); err != nil {
			if errors.Is(err, windows.ERROR_OPERATION_ABORTED) {
				return
			}
			if isWinDirRemovedErr(err) && e.onEvent != nil {
				e.onEvent(DirWatchEvent{Dir: e.dir, Removed: true})
			}
			return
		}

		if e.onEvent != nil {
			e.onEvent(DirWatchEvent{Dir: e.dir, Removed: false})
		}
	}
}

func (e *winDirWatch) cancelPending(ov *windows.Overlapped) {
	_ = windows.CancelIoEx(e.handle, ov)
	var ignored uint32
	_ = windows.GetOverlappedResult(e.handle, ov, &ignored, true)
}

func isWinDirRemovedErr(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_DELETE_PENDING) ||
		errors.Is(err, windows.ERROR_INVALID_HANDLE) ||
		errors.Is(err, windows.ERROR_FILE_NOT_FOUND) ||
		errors.Is(err, windows.ERROR_PATH_NOT_FOUND)
}
