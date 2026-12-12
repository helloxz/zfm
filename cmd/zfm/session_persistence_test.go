package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"zfm/internal/config"
	"zfm/internal/core"
)

func TestSessionPersistenceDebounceClearAndFlush(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	store := newSessionPersistence(path, 40*time.Millisecond)

	// 1. 连续防抖写入：最终只落盘最后一次快照。
	store.ScheduleSave(core.TabSession{
		ActiveTab: 0,
		Tabs:      []core.SessionTab{{Panes: []string{"/first"}}},
	})
	store.ScheduleSave(core.TabSession{
		ActiveTab: 0,
		Tabs:      []core.SessionTab{{Panes: []string{"/second", "/second-right"}, ActivePane: 1}},
	})

	deadline := time.Now().Add(2 * time.Second)
	for {
		got, err := config.LoadSession(path)
		if err == nil && len(got.Tabs) == 1 && slices.Equal(got.Tabs[0].Panes, []string{"/second", "/second-right"}) {
			if got.Tabs[0].ActivePane != 1 {
				t.Fatalf("unexpected ActivePane: %d", got.Tabs[0].ActivePane)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for debounced save, last=%+v err=%v", got, err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// 2. 防抖尚未到期时调用 FlushSync，应立即同步写入最新快照。
	store.ScheduleSave(core.TabSession{
		ActiveTab: 0,
		Tabs:      []core.SessionTab{{Panes: []string{"/stale"}}},
	})
	store.FlushSync(true, core.TabSession{
		ActiveTab: 0,
		Tabs:      []core.SessionTab{{Panes: []string{"/flushed"}}},
	})
	got, err := config.LoadSession(path)
	if err != nil || len(got.Tabs) != 1 || !slices.Equal(got.Tabs[0].Panes, []string{"/flushed"}) {
		t.Fatalf("FlushSync did not persist latest snapshot: got=%+v err=%v", got, err)
	}

	// 3. 关闭开关调用 ClearAsync，应异步删除残留文件，且后续 FlushSync(false, ...) 不会重写。
	store.ClearAsync()
	deadline = time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for ClearAsync to remove session.json")
		}
		time.Sleep(10 * time.Millisecond)
	}

	store.FlushSync(false, core.TabSession{
		ActiveTab: 0,
		Tabs:      []core.SessionTab{{Panes: []string{"/should-not-write"}}},
	})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("FlushSync with enabled=false must not create session.json, stat err=%v", err)
	}
}
