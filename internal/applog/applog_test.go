package applog

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// resetMemory 把全局 logger 换回纯内存实现：每个用例互不影响，也不会在仓库里留下文件。
func resetMemory(t *testing.T) {
	t.Helper()
	Close()
	stateMu.Lock()
	current = &logger{maxBytes: DefaultMaxBytes, maxFiles: DefaultMaxFiles}
	stateMu.Unlock()
}

func TestMemoryOnlyRecordsWithoutFiles(t *testing.T) {
	resetMemory(t)

	Op(KindCopy, 3, 3, "/src", "/dst", []string{"a.txt", "b.png", "c.jpg"}, nil)
	Error("操作失败", "permission denied")

	entries := Recent(10)
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	// Recent 返回新→旧
	if entries[0].Kind != KindError || entries[0].Level != LevelError {
		t.Fatalf("unexpected newest entry: %+v", entries[0])
	}
	if entries[1].Kind != KindCopy || entries[1].Total != 3 || entries[1].Done != 3 {
		t.Fatalf("unexpected op entry: %+v", entries[1])
	}
	if Dir() != "" {
		t.Fatalf("memory-only logger should have empty dir, got %q", Dir())
	}
}

func TestOpClipsNamesAndLevel(t *testing.T) {
	resetMemory(t)

	Op(KindMove, 5, 2, "/a", "/b", []string{"1", "2", "3", "4"}, errors.New("boom"))
	e := Recent(1)[0]
	if len(e.Names) != 2 {
		t.Fatalf("expected names clipped to 2, got %v", e.Names)
	}
	if e.Level != LevelWarn || e.Err != "boom" {
		t.Fatalf("expected warn level with error detail, got %+v", e)
	}
	// 调用方传入的切片不应被 logger 持有
	if e.Names[0] != "1" {
		t.Fatalf("unexpected names order: %v", e.Names)
	}
}

func TestCanceledOpIsNotAnError(t *testing.T) {
	resetMemory(t)

	Op(KindCopy, 2, 1, "/s", "/d", []string{"a"}, context.Canceled)
	e := Recent(1)[0]
	if !e.Canceled || e.Level != LevelInfo || e.Err != "" {
		t.Fatalf("expected canceled info entry, got %+v", e)
	}
}

func TestShortNameMiddleEllipsis(t *testing.T) {
	long := strings.Repeat("a", 40) + "报告.pdf"
	got := ShortName(long, 20)
	if utf8.RuneCountInString(got) != 20 {
		t.Fatalf("expected 20 runes, got %d (%q)", utf8.RuneCountInString(got), got)
	}
	if !strings.Contains(got, "…") {
		t.Fatalf("expected middle ellipsis, got %q", got)
	}
	if !strings.HasSuffix(got, "报告.pdf") {
		t.Fatalf("expected extension preserved, got %q", got)
	}
	// 未超长时原样返回，零改动。
	if got := ShortName("note.txt", 20); got != "note.txt" {
		t.Fatalf("expected unchanged short name, got %q", got)
	}
}

func TestFileWriteSeedAndClear(t *testing.T) {
	dir := t.TempDir()
	Close()
	closeFn, err := Init(Options{Dir: dir, MaxBytes: 1 << 20, MaxFiles: 3})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	Op(KindDelete, 2, 2, "/work", "", []string{"x.txt", "y.txt"}, nil)
	Warn("directory watch unavailable")
	Sync()
	closeFn()

	// 历史记录要能被下一次启动预热读回，保证日志弹窗跨会话可看。
	resetMemory(t)
	if _, err := Init(Options{Dir: dir}); err != nil {
		t.Fatalf("re-Init: %v", err)
	}
	defer Close()

	entries := Recent(10)
	if len(entries) < 2 {
		t.Fatalf("expected seeded entries, got %d", len(entries))
	}
	found := false
	for _, e := range entries {
		if e.Kind == KindDelete && e.Total == 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected delete entry after seeding, got %+v", entries)
	}

	if err := Clear(); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if got := Recent(10); len(got) != 0 {
		t.Fatalf("expected empty ring after clear, got %+v", got)
	}
	// Clear 后目录里只允许存在一个空的当前文件。
	if info, err := os.Stat(filepath.Join(dir, logFileName)); err == nil && info.Size() != 0 {
		t.Fatalf("expected empty current log after clear, size=%d", info.Size())
	}
	for i := 1; i < 3; i++ {
		if _, err := os.Stat(filepath.Join(dir, "zfm."+strconv.Itoa(i)+".log")); !os.IsNotExist(err) {
			t.Fatalf("expected rotated file %d removed, err=%v", i, err)
		}
	}
}

func TestRotationKeepsBoundedFiles(t *testing.T) {
	dir := t.TempDir()
	Close()
	if _, err := Init(Options{Dir: dir, MaxBytes: 240, MaxFiles: 2}); err != nil {
		t.Fatalf("Init: %v", err)
	}

	for i := 0; i < 40; i++ {
		Op(KindCopy, 1, 1, "/src", "/dst", []string{"file.txt"}, nil)
	}
	Close()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) > 2 {
		t.Fatalf("expected at most 2 log files, got %d (%v)", len(entries), entries)
	}
	if len(entries) == 0 {
		t.Fatal("expected at least one log file")
	}
	// 当前文件不得超过轮转阈值（最后一条可能让文件略超，但不应翻倍）。
	info, err := os.Stat(filepath.Join(dir, logFileName))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() == 0 || info.Size() > 240+512 {
		t.Fatalf("unexpected current log size: %d", info.Size())
	}
	// 每个非空行都必须是可解析的 JSON，保证启动预热不会静默丢历史。
	data, err := os.ReadFile(filepath.Join(dir, logFileName))
	if err != nil {
		t.Fatal(err)
	}
	lines := 0
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		var e Entry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("invalid log line %q: %v", line, err)
		}
		lines++
	}
	if lines == 0 {
		t.Fatal("expected at least one valid line")
	}
}

func TestNonOpInfoDropped(t *testing.T) {
	resetMemory(t)

	// 普通 info 系统信息必须被丢弃：日志只保留 warning / error 与操作记录。
	appendEntry(Entry{Time: time.Now(), Level: LevelInfo, Kind: KindSystem, Note: "start"})
	if got := Recent(10); len(got) != 0 {
		t.Fatalf("expected info system entry dropped, got %+v", got)
	}

	Warn("directory watch unavailable")
	Op(KindCopy, 1, 1, "/s", "/d", nil, nil)
	if got := Recent(10); len(got) != 2 {
		t.Fatalf("expected warn and op entries kept, got %+v", got)
	}
}

func TestRingWrapsAtCapacity(t *testing.T) {
	resetMemory(t)

	const total = ringCap + 200
	for i := 0; i < total; i++ {
		Op(KindCopy, i, i, "/s", "/d", nil, nil)
	}
	got := Recent(ringCap)
	if len(got) != ringCap {
		t.Fatalf("expected %d entries, got %d", ringCap, len(got))
	}
	// 新→旧：最新一条是 total-1，最旧保留的是 total-ringCap。
	if got[0].Total != total-1 {
		t.Fatalf("expected newest total=%d, got %d", total-1, got[0].Total)
	}
	if got[len(got)-1].Total != total-ringCap {
		t.Fatalf("expected oldest kept total=%d, got %d", total-ringCap, got[len(got)-1].Total)
	}
	// 环形满后继续追加不应扩大底层切片容量之外的内存占用（长度恒为 ringCap）。
	if cap(Recent(ringCap)) != ringCap {
		t.Fatalf("unexpected recent slice cap: %d", cap(Recent(ringCap)))
	}
}

func TestConcurrentWrites(t *testing.T) {
	resetMemory(t)

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				Op(KindCopy, 1, 1, "/s", "/d", []string{"f"}, nil)
			}
		}(g)
	}
	wg.Wait()

	if got := len(Recent(ringCap)); got != 400 {
		t.Fatalf("expected 400 ring entries, got %d", got)
	}
}

func TestPanicRecorded(t *testing.T) {
	resetMemory(t)

	func() {
		defer Recover("unit-test")
		panic("kaboom")
	}()

	e := Recent(1)[0]
	if e.Kind != KindPanic || e.Level != LevelError || e.Note != "panic: unit-test" {
		t.Fatalf("unexpected panic entry: %+v", e)
	}
	if e.Err == "" {
		t.Fatal("expected panic stack in detail")
	}
}
