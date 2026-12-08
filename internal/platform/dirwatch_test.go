package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestDirWatcherCreateDeleteRenameAndSwitch(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		t.Skip("directory watcher only active on darwin/windows/linux")
	}

	dirA := t.TempDir()
	dirB := t.TempDir()
	cleanA := CleanPath(dirA)
	cleanB := CleanPath(dirB)

	events := make(chan DirWatchEvent, 32)
	w, err := NewDirWatcher(func(ev DirWatchEvent) {
		select {
		case events <- ev:
		default:
		}
	})
	if err != nil {
		t.Fatalf("NewDirWatcher: %v", err)
	}
	defer w.Close()

	waitForDir := func(wantDir string, wantRemoved bool) {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case ev := <-events:
				if ev.Dir == wantDir && ev.Removed == wantRemoved {
					return
				}
			case <-deadline:
				t.Fatalf("timed out waiting for event dir=%q removed=%v", wantDir, wantRemoved)
			}
		}
	}

	// 1. 监听 dirA，外部新建文件应触发事件
	w.SetPaths([]string{dirA, dirA}) // 含重复路径验证去重
	// 等待监听就绪（给 kqueue reconcile 一个极短同步窗口）
	time.Sleep(40 * time.Millisecond)

	fileA := filepath.Join(dirA, "hello.txt")
	if err := os.WriteFile(fileA, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForDir(cleanA, false)

	// 2. 重命名文件应触发事件
	fileA2 := filepath.Join(dirA, "hello2.txt")
	if err := os.Rename(fileA, fileA2); err != nil {
		t.Fatal(err)
	}
	waitForDir(cleanA, false)

	// 3. 删除文件应触发事件
	if err := os.Remove(fileA2); err != nil {
		t.Fatal(err)
	}
	waitForDir(cleanA, false)

	// 4. 切换到仅监听 dirB 后，dirB 的变更触发事件，且 dirA 不再触发事件
	w.SetPaths([]string{dirB})
	time.Sleep(40 * time.Millisecond)
	// 清空可能残余的旧事件
	for len(events) > 0 {
		<-events
	}

	if err := os.WriteFile(filepath.Join(dirA, "ignored.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirB, "active.txt"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForDir(cleanB, false)
	for len(events) > 0 {
		ev := <-events
		if ev.Dir == cleanA {
			t.Fatalf("unexpected event for unwatched dirA: %+v", ev)
		}
	}

	// 5. 被监听目录自身被删除时应收到 Removed=true 且不阻塞删除操作
	sub := filepath.Join(dirB, "ephemeral")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	cleanSub := CleanPath(sub)
	w.SetPaths([]string{sub})
	time.Sleep(40 * time.Millisecond)
	for len(events) > 0 {
		<-events
	}
	if err := os.Remove(sub); err != nil {
		t.Fatalf("expected watched directory to remain removable without lock: %v", err)
	}
	waitForDir(cleanSub, true)

	// 6. 重复 Close 应安全无死锁
	if err := w.Close(); err != nil {
		t.Fatalf("Close 1: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close 2: %v", err)
	}
}
