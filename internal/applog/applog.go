// Package applog 提供 ZFM 的本地轻量日志：错误信息与复制 / 移动 / 删除的操作概要。
//
// 设计约束（对齐 AGENTS.md 的性能红线）：
//   - 调用点只做一次非阻塞入队，真正的落盘由独立 goroutine 完成，绝不阻塞 UI 线程；
//   - 单文件按大小轮转（默认 1MB × 3），每条写入后立即 flush，异常退出最多丢最后一条；
//   - 未 Init 时（单测 / 无头测试）只保留内存环形缓冲，不产生任何磁盘文件；
//   - 只记录路径、数量与错误文本，绝不记录文件内容；不联网、不上报。
//
// 一行一条 JSONL，既方便用户直接阅读，也让启动预热能无歧义地解析历史记录。
package applog

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// DefaultMaxBytes 是单个日志文件的上限（1MB）。
	DefaultMaxBytes = 1 << 20
	// DefaultMaxFiles 是轮转后保留的文件总数（含当前文件）。
	DefaultMaxFiles = 3
	// ringCap 是内存环形缓冲的容量，也是日志弹窗单次可展示的最大条数。
	ringCap = 500
	// queueCap 是落盘队列容量：用户操作级别的日志量很小，256 足够且不会占内存。
	queueCap = 256
	// logFileName 是当前日志文件名，历史文件为 zfm.1.log、zfm.2.log……
	logFileName = "zfm.log"
)

// Level 表示日志级别。
type Level string

const (
	LevelInfo  Level = "info"
	LevelWarn  Level = "warn"
	LevelError Level = "error"
)

// 操作类型：同时用于 JSON 存储与界面本地化文案。
const (
	KindCopy   = "copy"
	KindMove   = "move"
	KindPaste  = "paste"
	KindTrash  = "trash"
	KindDelete  = "delete"
	KindUpload  = "upload"
	KindExtract = "extract"
	KindError   = "error"
	KindSystem = "system"
	KindPanic  = "panic"
)

// Entry 是一条日志的结构化表示：同一份数据既写入磁盘，也供日志弹窗渲染。
type Entry struct {
	Time  time.Time `json:"t"`
	Level Level     `json:"lv"`
	Kind  string    `json:"k"`
	Total int       `json:"n,omitempty"`    // 本次操作的条目总数
	Done  int       `json:"done,omitempty"` // 成功条目数（部分成功时小于 Total）
	Src   string    `json:"src,omitempty"`  // 来源目录
	Dest  string    `json:"dest,omitempty"` // 目标目录
	Names []string  `json:"names,omitempty"`
	Err   string    `json:"err,omitempty"`
	Note  string    `json:"note,omitempty"`
	// Canceled 标记用户主动取消的传输：它不是错误，界面上单独显示为「已取消」。
	Canceled bool `json:"canceled,omitempty"`
}

// Options 控制日志初始化。
type Options struct {
	Dir      string // 日志目录；为空表示只保留内存缓冲，不落盘
	MaxBytes int    // 单文件上限，<=0 使用默认值
	MaxFiles int    // 轮转保留数，<=0 使用默认值
}

type logger struct {
	dir      string
	maxBytes int64
	maxFiles int

	// queue 只承载待落盘条目；满时丢弃并计数，宁可少记一条也不阻塞文件操作。
	queue chan Entry
	stop  chan struct{}
	wg    sync.WaitGroup

	// fileMu 保护文件句柄与写入，Clear / Close 需要等待在途写入结束。
	fileMu sync.Mutex
	file   *os.File
	bw     *bufio.Writer
	size   int64

	// mu 保护内存环形缓冲，读取方（UI）与后台写日志并发安全。
	// ring 满容量后由 head 指向最旧元素，新记录原地覆盖，写入 O(1) 且稳态零分配。
	mu   sync.Mutex
	ring []Entry
	head int

	closed atomic.Bool
	rev    atomic.Uint64
}

var (
	stateMu sync.RWMutex
	current *logger
)

// init 预置一个纯内存 logger：即使入口层从未调用 Init（单测、无头 UI 测试），
// 业务代码也能安全记录日志并供断言读取，且不会在仓库里生成文件。
func init() {
	current = &logger{maxBytes: DefaultMaxBytes, maxFiles: DefaultMaxFiles}
}

// Init 启用文件日志并预热历史记录，返回的 close 函数必须在进程退出前调用。
// 目录不可创建 / 不可写时返回错误，但调用方仍可继续运行：此时自动退化为纯内存日志。
func Init(o Options) (closeFn func(), err error) {
	closeFn = func() {}
	dir := strings.TrimSpace(o.Dir)
	if dir == "" {
		return closeFn, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return closeFn, err
	}

	l := &logger{
		dir:      dir,
		maxBytes: int64(o.MaxBytes),
		maxFiles: o.MaxFiles,
		queue:    make(chan Entry, queueCap),
		stop:     make(chan struct{}),
	}
	if l.maxBytes <= 0 {
		l.maxBytes = DefaultMaxBytes
	}
	if l.maxFiles <= 0 {
		l.maxFiles = DefaultMaxFiles
	}
	if l.maxFiles < 1 {
		l.maxFiles = 1
	}
	// 预热：把最近的历史记录读入内存，日志弹窗打开时无需读盘。
	l.seed()

	l.fileMu.Lock()
	err = l.openLocked()
	l.fileMu.Unlock()

	stateMu.Lock()
	prev := current
	current = l
	stateMu.Unlock()
	// 重复 Init（测试或多实例场景）时先收掉上一个写入协程，避免句柄泄漏。
	prev.shutdown()

	if err != nil {
		// 打开失败：保持纯内存记录，避免队列无谓堆积。
		l.closed.Store(true)
		return func() { Close() }, err
	}

	l.wg.Add(1)
	go l.run()

	var once sync.Once
	closeFn = func() { once.Do(Close) }
	return closeFn, nil
}

// Dir 返回当前日志目录；纯内存模式下为空。
func Dir() string {
	l := snapshot()
	if l == nil {
		return ""
	}
	return l.dir
}

// Revision 返回日志版本号，每次写入自增；UI 据此判断是否需要刷新快照。
func Revision() uint64 {
	l := snapshot()
	if l == nil {
		return 0
	}
	return l.rev.Load()
}

// Recent 返回最近的 limit 条记录（新→旧），供日志弹窗直接渲染，零磁盘 I/O。
func Recent(limit int) []Entry {
	l := snapshot()
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if limit <= 0 || limit > len(l.ring) {
		limit = len(l.ring)
	}
	if limit == 0 {
		return nil
	}
	out := make([]Entry, 0, limit)
	if len(l.ring) < ringCap {
		for i := len(l.ring) - 1; i >= 0 && len(out) < limit; i-- {
			out = append(out, l.ring[i])
		}
		return out
	}
	// 环形已满：head 指向最旧元素，新→旧从 head-1 反向读。
	idx := (l.head - 1 + ringCap) % ringCap
	for k := 0; k < limit; k++ {
		out = append(out, l.ring[idx])
		idx = (idx - 1 + ringCap) % ringCap
	}
	return out
}

// Clear 清空内存缓冲并删除全部日志文件，随后重新打开当前文件继续记录。
func Clear() error {
	l := snapshot()
	if l == nil {
		return nil
	}
	l.mu.Lock()
	l.ring = l.ring[:0]
	l.head = 0
	l.mu.Unlock()
	l.rev.Add(1)

	if l.dir == "" {
		return nil
	}
	l.fileMu.Lock()
	defer l.fileMu.Unlock()
	if l.bw != nil {
		_ = l.bw.Flush()
	}
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
		l.bw = nil
	}
	for i := 0; i < l.maxFiles; i++ {
		_ = os.Remove(l.filePath(i))
	}
	l.size = 0
	return l.openLocked()
}

// Sync 把队列中尚未落盘的记录写完并 flush，供进程退出与崩溃前调用。
func Sync() {
	l := snapshot()
	if l == nil || l.dir == "" {
		return
	}
	l.fileMu.Lock()
	defer l.fileMu.Unlock()
	l.flushLocked()
}

// Close 停止后台写入协程并关闭文件；调用后仍可继续内存记录，但不再落盘。
func Close() {
	snapshot().shutdown()
}

func (l *logger) shutdown() {
	if l == nil {
		return
	}
	// 纯内存 logger 没有后台协程与文件句柄，直接返回避免关闭未启动的 stop 通道。
	if l.dir == "" {
		return
	}
	if l.closed.CompareAndSwap(false, true) {
		close(l.stop)
		l.wg.Wait()
	}
	l.fileMu.Lock()
	l.flushLocked()
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
		l.bw = nil
	}
	l.fileMu.Unlock()
}

// Op 记录一次复制 / 移动 / 删除操作的概要。
// total 为本次涉及的条目总数，done 为成功条目数，names 只保存少量代表条目。
func Op(kind string, total, done int, src, dest string, names []string, err error) {
	e := Entry{
		Time:  time.Now(),
		Level: LevelInfo,
		Kind:  kind,
		Total: total,
		Done:  done,
		Src:   src,
		Dest:  dest,
		Names: clipNames(names),
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			// 用户主动取消不是故障：保留一条可回看的记录，但不归入错误。
			e.Canceled = true
		} else {
			e.Level = LevelWarn
			e.Err = err.Error()
		}
	}
	appendEntry(e)
}

// Error 记录一条用户可见的错误（Toast 标题 + 详情）。
func Error(note, detail string) {
	appendEntry(Entry{Time: time.Now(), Level: LevelError, Kind: KindError, Note: note, Err: detail})
}

// Warn 记录一条不影响当前任务继续执行的告警（如目录监听不可用）。
func Warn(note string) {
	appendEntry(Entry{Time: time.Now(), Level: LevelWarn, Kind: KindSystem, Note: note})
}

// Recover 供后台 goroutine 使用：捕获 panic、写入日志并吞掉，
// 让单个文件操作的意外崩溃不拖垮整个应用。
func Recover(scope string) {
	if r := recover(); r != nil {
		recordPanic(scope, r)
	}
}

// Panic 记录主线程 panic 后用于上层决定是否继续崩溃；调用方负责 re-panic。
func Panic(scope string, r any) {
	recordPanic(scope, r)
	Sync()
}

func recordPanic(scope string, r any) {
	appendEntry(Entry{
		Time:  time.Now(),
		Level: LevelError,
		Kind:  KindPanic,
		Note:  "panic: " + scope,
		Err:   fmt.Sprintf("%v\n%s", r, debug.Stack()),
	})
	Sync()
}

// appendEntry 是所有日志的唯一入口。
// 只保留 warning / error，以及复制、移动、删除这类操作记录（成功也保留）；
// 其余 info 级系统信息一律丢弃，避免日志被启动、退出等噪音撑爆。
func appendEntry(e Entry) {
	if e.Level == LevelInfo && !isOpKind(e.Kind) {
		return
	}
	l := snapshot()
	if l == nil {
		return
	}
	l.mu.Lock()
	if len(l.ring) < ringCap {
		l.ring = append(l.ring, e)
	} else {
		l.ring[l.head] = e
		l.head = (l.head + 1) % ringCap
	}
	l.mu.Unlock()
	l.rev.Add(1)

	if l.dir == "" || l.closed.Load() {
		return
	}
	select {
	case l.queue <- e:
	default:
		// 队列满时丢弃并保持非阻塞：日志的价值远低于文件操作本身。
	}
}

// isOpKind 判断是否为需要无条件保留的操作记录。
func isOpKind(kind string) bool {
	switch kind {
	case KindCopy, KindMove, KindPaste, KindTrash, KindDelete, KindUpload, KindExtract:
		return true
	default:
		return false
	}
}

func snapshot() *logger {
	stateMu.RLock()
	l := current
	stateMu.RUnlock()
	return l
}

func (l *logger) filePath(i int) string {
	if i == 0 {
		return filepath.Join(l.dir, logFileName)
	}
	return filepath.Join(l.dir, fmt.Sprintf("zfm.%d.log", i))
}

// run 是唯一的落盘协程：串行写入避免多协程竞争文件句柄与轮转。
func (l *logger) run() {
	defer l.wg.Done()
	for {
		select {
		case e := <-l.queue:
			l.write(e)
		case <-l.stop:
			// 停止前尽量把队列排空，保证最后一条错误不会丢。
			for {
				select {
				case e := <-l.queue:
					l.write(e)
				default:
					l.fileMu.Lock()
					l.flushLocked()
					l.fileMu.Unlock()
					return
				}
			}
		}
	}
}

func (l *logger) write(e Entry) {
	data, err := json.Marshal(e)
	if err != nil {
		return
	}
	data = append(data, '\n')

	l.fileMu.Lock()
	defer l.fileMu.Unlock()

	if l.bw == nil {
		if err := l.openLocked(); err != nil {
			return
		}
	}
	if l.size+int64(len(data)) > l.maxBytes {
		l.rotateLocked()
	}
	if l.bw == nil {
		return
	}
	n, werr := l.bw.Write(data)
	if werr != nil {
		return
	}
	l.size += int64(n)
	// 操作级日志量很小，逐条 flush 换取「崩溃后仍能拿到现场」，代价可忽略。
	_ = l.bw.Flush()
}

func (l *logger) openLocked() error {
	f, err := os.OpenFile(l.filePath(0), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	l.file = f
	l.bw = bufio.NewWriterSize(f, 8<<10)
	if info, serr := f.Stat(); serr == nil {
		l.size = info.Size()
	} else {
		l.size = 0
	}
	return nil
}

func (l *logger) flushLocked() {
	if l.bw != nil {
		_ = l.bw.Flush()
	}
}

// rotateLocked 按 zfm.log → zfm.1.log → zfm.2.log 的顺序滚动，超出的最旧文件删除。
func (l *logger) rotateLocked() {
	l.flushLocked()
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
		l.bw = nil
	}
	if l.maxFiles > 1 {
		_ = os.Remove(l.filePath(l.maxFiles - 1))
		for i := l.maxFiles - 2; i >= 1; i-- {
			_ = os.Rename(l.filePath(i), l.filePath(i+1))
		}
		_ = os.Rename(l.filePath(0), l.filePath(1))
	} else {
		_ = os.Remove(l.filePath(0))
	}
	l.size = 0
	_ = l.openLocked()
}

// seed 读取历史文件并把最近的记录灌入内存环形缓冲（只读一次，不在渲染帧执行）。
func (l *logger) seed() {
	var all []Entry
	// 越旧的文件编号越大，按从旧到新读取，保证最终顺序正确。
	for i := l.maxFiles - 1; i >= 0; i-- {
		entries := readEntries(l.filePath(i))
		all = append(all, entries...)
	}
	if len(all) > ringCap {
		all = all[len(all)-ringCap:]
	}
	l.mu.Lock()
	l.ring = all
	l.head = 0
	l.mu.Unlock()
}

func readEntries(path string) []Entry {
	// 单文件不超过 maxBytes，直接整读；再按行解析，跳过损坏行。
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	lines := strings.Split(string(data), "\n")
	out := make([]Entry, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var e Entry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			continue
		}
		out = append(out, e)
	}
	return out
}

const (
	// maxLogNames 是每条日志保留的代表条目数。日志是概要而非完整审计，
	// 复制/移动几十个文件也只记两个名字，其余用总数表达。
	maxLogNames = 2
	// maxLogNameRunes 是单个条目名在日志中的最大字符数，超出时中间省略。
	maxLogNameRunes = 60
)

// clipNames 只保留少量代表条目并做长度截断，保证单条日志的体积有硬上限。
func clipNames(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	if len(names) > maxLogNames {
		names = names[:maxLogNames]
	}
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = ShortName(n, maxLogNameRunes)
	}
	return out
}

// ShortName 对过长的文件名做中间省略，保留开头与结尾（扩展名因此自然保留）。
// 写入日志与界面渲染共用同一实现，旧记录与新记录在不同入口下的截断结果一致。
func ShortName(name string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(name)
	if len(runes) <= max {
		return name
	}
	if max == 1 {
		return "…"
	}
	// 省略号占 1 个字符，剩余宽度由首尾平分。
	head := (max - 1) / 2
	tail := max - 1 - head
	return string(runes[:head]) + "…" + string(runes[len(runes)-tail:])
}
