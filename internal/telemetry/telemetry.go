// Package telemetry 实现轻量的匿名使用统计上报（接口见 stats.node.mba/v1/collect）。
//
// 设计要点：
//   - 只在打包发行版启用，由入口层判断（开发版版本号为空，直接不创建上报器）；
//   - 单 goroutine 串行执行，启动 / 每小时定时 / 用户打开开关三个入口走同一条判断路径，
//     判断本身只比较时间戳，不产生任何网络请求；
//   - 触发条件（满足其一）：距上次成功上报满 12 小时；或上海自然日已变化（跨天补报，
//     避免「昨晚报过、今早只隔几小时」的用户整日没有记录，服务端日活按上海日聚合）；
//   - 失败重试一次（间隔 5s），仅针对网络错误与 5xx；400/413 重试无意义，429 当天不再尝试；
//   - install_id 与上报时间持久化在同一个 JSON 中，安装身份首次生成后永不改变。
//
// 本包不引入任何 UI 依赖，也不在渲染帧内被调用。
package telemetry

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// ProductID 是服务端 PRODUCTS 列表中登记的产品标识。
	ProductID = "zfm"

	// DefaultEndpoint 是唯一生产端点（由服务端统一鉴权与限流，客户端不做多端点回退）。
	DefaultEndpoint = "https://stats.node.mba/v1/collect"

	// reportInterval 是常驻用户的心跳间隔。
	reportInterval = 12 * time.Hour
	// checkInterval 只是「检查是否该上报」的周期，不等同于上报周期。
	checkInterval = time.Hour
	// retryDelay 是首次失败后的重试间隔。
	retryDelay = 5 * time.Second
	// requestTimeout 覆盖一次完整请求（含重定向与读取响应），避免 goroutine 长期挂起。
	requestTimeout = 10 * time.Second
	// stateVersion 是本地状态文件的格式版本，便于后续无损演进。
	stateVersion = 1
)

// shanghai 固定为 UTC+8：服务端按 Asia/Shanghai 自然日聚合，而 Windows 没有 tzdata，
// 不能依赖 time.LoadLocation("Asia/Shanghai")；中国 1991 年后不再使用夏令时，固定偏移等价。
var shanghai = time.FixedZone("CST", 8*60*60)

// Options 描述上报器的静态配置。OS/Arch 缺省时取运行时值，便于单测覆盖。
type Options struct {
	Version   string // 应用版本，如 "0.3.1"
	StatePath string // 状态文件（install_id + 上报时间）完整路径
	Endpoint  string // 上报地址，缺省为 DefaultEndpoint
	OS        string
	Arch      string
	OSVersion string
	Enabled   bool
}

// report 是一次上报的请求体；服务端会忽略多余字段，缺省字段直接省略。
type report struct {
	ProductID  string `json:"product_id"`
	AppVersion string `json:"app_version"`
	OS         string `json:"os,omitempty"`
	OSVersion  string `json:"os_version,omitempty"`
	Arch       string `json:"arch,omitempty"`
	InstallID  string `json:"install_id"`
	ClientTS   string `json:"client_ts,omitempty"`
}

// state 是持久化到磁盘的本地状态。install_id 只生成一次；其余字段都可随时丢弃重建。
type state struct {
	Version      int    `json:"version"`
	InstallID    string `json:"install_id"`
	LastReportAt string `json:"last_report_at,omitempty"`
	BlockedUntil string `json:"blocked_until,omitempty"`
}

// Reporter 是匿名统计上报器。创建后调用 Run 启动单个后台 goroutine。
type Reporter struct {
	opts   Options
	client *http.Client

	enabled atomic.Bool
	wake    chan struct{}

	// 以下字段仅测试替换：时钟与重试间隔，避免单测真实等待。
	now       func() time.Time
	retryWait time.Duration

	mu     sync.Mutex
	state  state
	loaded bool
}

// New 创建上报器；enabled 可在运行中通过 SetEnabled 切换。
func New(opts Options) *Reporter {
	if opts.OS == "" {
		opts.OS = runtime.GOOS
	}
	if opts.Arch == "" {
		opts.Arch = runtime.GOARCH
	}
	if opts.Endpoint == "" {
		opts.Endpoint = DefaultEndpoint
	}
	r := &Reporter{
		opts: opts,
		client: &http.Client{
			Timeout: requestTimeout,
			// 统计请求不需要跟随外部重定向；保持默认策略即可，这里不额外配置 Transport。
		},
		wake:      make(chan struct{}, 1),
		now:       time.Now,
		retryWait: retryDelay,
	}
	r.enabled.Store(opts.Enabled)
	return r
}

// Enabled 返回当前是否开启上报。
func (r *Reporter) Enabled() bool {
	return r.enabled.Load()
}

// SetEnabled 切换开关：关闭后下一个检查周期即停止；打开时立刻补一次检查，
// 若满足触发条件（跨天或已满 12 小时）会马上补报。
func (r *Reporter) SetEnabled(on bool) {
	if r.enabled.Swap(on) == on {
		return
	}
	if on {
		r.wakeUp()
	}
}

func (r *Reporter) wakeUp() {
	select {
	case r.wake <- struct{}{}:
	default:
		// 已有待处理的唤醒，无需重复入队。
	}
}

// Run 阻塞运行上报循环，直到 ctx 取消。调用方应在后台 goroutine 中启动。
func (r *Reporter) Run(ctx context.Context) {
	if r.opts.StatePath == "" {
		return
	}
	r.loadState()
	r.check(ctx)

	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.check(ctx)
		case <-r.wake:
			r.check(ctx)
		}
	}
}

// check 判断并执行一次上报。所有入口（启动、定时、开关）都收敛到这里。
func (r *Reporter) check(ctx context.Context) {
	if !r.enabled.Load() {
		return
	}
	r.mu.Lock()
	st := r.state
	r.mu.Unlock()
	// 状态初始化失败（无法生成 install_id）时不上报，避免发出必然被拒的空标识。
	if st.InstallID == "" {
		return
	}
	if !due(st, r.now().UTC()) {
		return
	}
	r.send(ctx)
}

// due 判断当前是否满足上报条件。两侧时间都使用 UTC 的墙上时钟：
// time.Time 转 UTC 会剥离单调时钟读数，避免 macOS 合盖休眠期间单调时钟不前进、
// 导致 12 小时门槛迟迟不到。
func due(st state, now time.Time) bool {
	if st.BlockedUntil != "" {
		if until, err := time.Parse(time.RFC3339, st.BlockedUntil); err == nil && until.After(now) {
			return false
		}
	}
	if st.LastReportAt == "" {
		return true
	}
	last, err := time.Parse(time.RFC3339, st.LastReportAt)
	if err != nil {
		return true
	}
	if now.Sub(last) >= reportInterval {
		return true
	}
	// 跨天补报：保证每个上海自然日至少留下一条事件，否则「深夜用过、次日一早再用」
	// 的用户会因间隔不足 12 小时而整日缺失，日活设备数被低估。
	return shanghaiDay(now) != shanghaiDay(last)
}

func shanghaiDay(t time.Time) string {
	return t.In(shanghai).Format("2006-01-02")
}

// send 执行一次上报（含一次 5s 后的重试），并据结果更新本地状态。
func (r *Reporter) send(ctx context.Context) {
	r.mu.Lock()
	body, err := json.Marshal(report{
		ProductID:  ProductID,
		AppVersion: r.opts.Version,
		OS:         r.opts.OS,
		OSVersion:  r.opts.OSVersion,
		Arch:       r.opts.Arch,
		InstallID:  r.state.InstallID,
		ClientTS:   r.now().UTC().Format(time.RFC3339),
	})
	r.mu.Unlock()
	if err != nil || len(body) == 0 {
		return
	}

	for attempt := 0; ; attempt++ {
		out := r.post(ctx, body)
		switch {
		case out.ok:
			r.recordSuccess()
			return
		case out.rateLimited:
			r.recordBlocked(out.until)
			return
		case out.retryable && attempt == 0:
			timer := time.NewTimer(r.retryWait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		default:
			// 4xx 等确定性失败：本次放弃，等下一个检查周期再判断。
			return
		}
	}
}

// outcome 描述一次 HTTP 尝试的结论。
type outcome struct {
	ok          bool
	retryable   bool
	rateLimited bool
	until       time.Time
}

func (r *Reporter) post(ctx context.Context, body []byte) outcome {
	reqCtx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, r.opts.Endpoint, bytes.NewReader(body))
	if err != nil {
		return outcome{}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "zfm/"+r.opts.Version)

	resp, err := r.client.Do(req)
	if err != nil {
		return outcome{retryable: true}
	}
	defer resp.Body.Close()
	// 响应体很小（<1KB），读空以复用连接；上限兜底防止异常响应占用内存。
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<12))

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return outcome{ok: true}
	case resp.StatusCode == http.StatusTooManyRequests:
		return outcome{rateLimited: true, until: rateLimitReset(resp, r.now().UTC())}
	case resp.StatusCode >= 500:
		return outcome{retryable: true}
	default:
		return outcome{}
	}
}

// rateLimitReset 解析配额重置时刻：优先 X-RateLimit-Reset（文档明确为 RFC3339），
// 其次 Retry-After（秒），最后回退到下一个上海零点。
func rateLimitReset(resp *http.Response, now time.Time) time.Time {
	if raw := resp.Header.Get("X-RateLimit-Reset"); raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil && t.After(now) {
			return t
		}
	}
	if raw := resp.Header.Get("Retry-After"); raw != "" {
		if secs, err := strconv.Atoi(raw); err == nil && secs > 0 {
			return now.Add(time.Duration(secs) * time.Second)
		}
	}
	return nextShanghaiMidnight(now)
}

func nextShanghaiMidnight(now time.Time) time.Time {
	local := now.In(shanghai)
	y, m, d := local.Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, shanghai)
}

func (r *Reporter) recordSuccess() {
	now := r.now().UTC().Format(time.RFC3339)
	r.mu.Lock()
	r.state.LastReportAt = now
	r.state.BlockedUntil = ""
	r.saveLocked()
	r.mu.Unlock()
}

func (r *Reporter) recordBlocked(until time.Time) {
	if until.IsZero() {
		until = nextShanghaiMidnight(r.now().UTC())
	}
	r.mu.Lock()
	r.state.BlockedUntil = until.UTC().Format(time.RFC3339)
	r.saveLocked()
	r.mu.Unlock()
}

// loadState 读取本地状态；文件缺失或损坏时重新生成 install_id（幂等，可安全重复调用）。
func (r *Reporter) loadState() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.loaded {
		return
	}
	r.loaded = true

	st := state{Version: stateVersion}
	if data, err := os.ReadFile(r.opts.StatePath); err == nil {
		var got state
		if json.Unmarshal(data, &got) == nil {
			st.InstallID = got.InstallID
			st.LastReportAt = got.LastReportAt
			st.BlockedUntil = got.BlockedUntil
		}
	}
	if isValidUUIDv4(st.InstallID) {
		r.state = st
		return
	}

	// install_id 缺失或非法：生成新标识并落盘。安装身份一旦写入就不再改变，
	// 因此状态文件损坏（而非丢失）只会带来一次新的安装计数，不会持续漂移。
	id, err := newUUIDv4()
	if err != nil {
		r.state = st
		return
	}
	st.InstallID = id
	r.state = st
	r.saveLocked()
}

// saveLocked 以「写临时文件 + 原子重命名」保存状态，需持有 r.mu。
func (r *Reporter) saveLocked() {
	if r.opts.StatePath == "" {
		return
	}
	data, err := json.MarshalIndent(r.state, "", "  ")
	if err != nil {
		return
	}
	dir := filepath.Dir(r.opts.StatePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp := r.opts.StatePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	// Windows 上 os.Rename 同样会替换已存在的目标文件。
	_ = os.Rename(tmp, r.opts.StatePath)
}

// newUUIDv4 生成标准 UUID v4（版本位 4、变体位 10xx），服务端会做格式校验。
func newUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// isValidUUIDv4 校验形如 xxxxxxxx-xxxx-4xxx-[89ab]xxx-xxxxxxxxxxxx 的字符串。
func isValidUUIDv4(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !isHex(c) {
				return false
			}
		}
	}
	if s[14] != '4' {
		return false
	}
	switch s[19] {
	case '8', '9', 'a', 'b', 'A', 'B':
		return true
	}
	return false
}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
