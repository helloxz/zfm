package telemetry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
	"time"
)

// fakeClock 提供可控的墙上时钟，避免单测真实等待 12 小时或依赖系统时间。
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// cst 构造一个 Asia/Shanghai（UTC+8）时间，便于表达「上海自然日」的边界。
func cst(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, shanghai).UTC()
}

// testServer 启动假的上报服务，记录收到的请求体，并通过 hits 通知新请求到达。
func testServer(t *testing.T, status func(n int) int, header func(http.Header, int)) (*httptest.Server, func() []report, <-chan struct{}) {
	t.Helper()
	var (
		mu   sync.Mutex
		got  []report
		hits = make(chan struct{}, 16)
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rep report
		if err := json.NewDecoder(r.Body).Decode(&rep); err != nil {
			t.Errorf("decode body: %v", err)
		}
		mu.Lock()
		got = append(got, rep)
		n := len(got)
		mu.Unlock()

		code := http.StatusOK
		if status != nil {
			code = status(n)
		}
		if header != nil {
			header(w.Header(), n)
		}
		w.WriteHeader(code)
		_, _ = w.Write([]byte(`{"code":200,"msg":"success","data":{"accepted":1}}`))
		select {
		case hits <- struct{}{}:
		default:
		}
	}))
	t.Cleanup(srv.Close)
	snapshot := func() []report {
		mu.Lock()
		defer mu.Unlock()
		return append([]report(nil), got...)
	}
	return srv, snapshot, hits
}

func newTestReporter(t *testing.T, srv *httptest.Server, clock *fakeClock, enabled bool) (*Reporter, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "analytics.json")
	r := New(Options{
		Version:   "0.3.1",
		StatePath: path,
		Endpoint:  srv.URL,
		OS:        "darwin",
		Arch:      "arm64",
		OSVersion: "15.3",
		Enabled:   enabled,
	})
	r.now = clock.now
	r.retryWait = time.Millisecond
	r.loadState()
	return r, path
}

func readState(t *testing.T, path string) state {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	var st state
	if err := json.Unmarshal(data, &st); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	return st
}

func TestFirstLaunchReportsAndPersists(t *testing.T) {
	srv, requests, _ := testServer(t, nil, nil)
	clock := &fakeClock{t: cst(2026, time.December, 8, 10, 0)}
	r, path := newTestReporter(t, srv, clock, true)

	r.check(context.Background())
	got := requests()
	if len(got) != 1 {
		t.Fatalf("expected 1 report, got %d", len(got))
	}
	rep := got[0]
	if rep.ProductID != ProductID || rep.AppVersion != "0.3.1" {
		t.Fatalf("unexpected identity fields: %+v", rep)
	}
	if rep.OS != "darwin" || rep.Arch != "arm64" || rep.OSVersion != "15.3" {
		t.Fatalf("unexpected platform fields: %+v", rep)
	}
	if !isValidUUIDv4(rep.InstallID) {
		t.Fatalf("install_id is not UUID v4: %q", rep.InstallID)
	}
	if rep.ClientTS != clock.now().Format(time.RFC3339) {
		t.Fatalf("client_ts = %q, want %q", rep.ClientTS, clock.now().Format(time.RFC3339))
	}

	st := readState(t, path)
	if st.InstallID != rep.InstallID {
		t.Fatalf("persisted install_id = %q, want %q", st.InstallID, rep.InstallID)
	}
	if st.LastReportAt != clock.now().Format(time.RFC3339) {
		t.Fatalf("last_report_at = %q, want %q", st.LastReportAt, clock.now().Format(time.RFC3339))
	}

	// 同一天内再次检查（未满 12 小时）不应重复上报。
	clock.add(11 * time.Hour)
	r.check(context.Background())
	if len(requests()) != 1 {
		t.Fatalf("expected no duplicate report within 12h, got %d", len(requests()))
	}
}

func TestTwelveHourHeartbeat(t *testing.T) {
	srv, requests, _ := testServer(t, nil, nil)
	clock := &fakeClock{t: cst(2026, time.December, 8, 0, 5)}
	r, _ := newTestReporter(t, srv, clock, true)

	r.check(context.Background())
	if len(requests()) != 1 {
		t.Fatalf("expected initial report, got %d", len(requests()))
	}
	clock.add(reportInterval)
	r.check(context.Background())
	if len(requests()) != 2 {
		t.Fatalf("expected heartbeat after 12h, got %d", len(requests()))
	}
}

func TestCrossDayBackfill(t *testing.T) {
	srv, requests, _ := testServer(t, nil, nil)
	clock := &fakeClock{t: cst(2026, time.December, 7, 22, 0)}
	r, _ := newTestReporter(t, srv, clock, true)

	r.check(context.Background())
	if len(requests()) != 1 {
		t.Fatalf("expected initial report, got %d", len(requests()))
	}

	// 次日 09:00：只隔 11 小时，但上海自然日已变化，必须补报一次，
	// 否则该用户今天在服务端完全没有记录，日活被低估。
	clock.set(cst(2026, time.December, 8, 9, 0))
	r.check(context.Background())
	if len(requests()) != 2 {
		t.Fatalf("expected cross-day backfill, got %d", len(requests()))
	}
}

func TestDisabledReportsNothing(t *testing.T) {
	srv, requests, _ := testServer(t, nil, nil)
	clock := &fakeClock{t: cst(2026, time.December, 8, 10, 0)}
	r, _ := newTestReporter(t, srv, clock, false)

	r.check(context.Background())
	if len(requests()) != 0 {
		t.Fatalf("disabled reporter must not send, got %d", len(requests()))
	}

	// 开关打开后立即补报一次。
	r.SetEnabled(true)
	r.check(context.Background())
	if len(requests()) != 1 {
		t.Fatalf("enabling the reporter should report immediately, got %d", len(requests()))
	}
}

func TestSetEnabledWakesRunningLoop(t *testing.T) {
	srv, requests, hits := testServer(t, nil, nil)
	clock := &fakeClock{t: cst(2026, time.December, 8, 10, 0)}
	r, _ := newTestReporter(t, srv, clock, false)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)

	r.SetEnabled(true)
	select {
	case <-hits:
	case <-time.After(3 * time.Second):
		t.Fatal("enabling the reporter did not trigger a report")
	}
	if len(requests()) != 1 {
		t.Fatalf("expected exactly 1 report, got %d", len(requests()))
	}
}

func TestRetriesOnceOnServerError(t *testing.T) {
	srv, requests, _ := testServer(t, func(n int) int {
		if n == 1 {
			return http.StatusServiceUnavailable
		}
		return http.StatusOK
	}, nil)
	clock := &fakeClock{t: cst(2026, time.December, 8, 10, 0)}
	r, path := newTestReporter(t, srv, clock, true)

	r.check(context.Background())
	if len(requests()) != 2 {
		t.Fatalf("expected 1 retry, got %d attempts", len(requests()))
	}
	if st := readState(t, path); st.LastReportAt == "" {
		t.Fatal("successful retry should record last_report_at")
	}
}

func TestServerErrorWithoutRecoveryStopsAfterOneRetry(t *testing.T) {
	srv, requests, _ := testServer(t, func(int) int { return http.StatusServiceUnavailable }, nil)
	clock := &fakeClock{t: cst(2026, time.December, 8, 10, 0)}
	r, path := newTestReporter(t, srv, clock, true)

	r.check(context.Background())
	if len(requests()) != 2 {
		t.Fatalf("expected exactly 2 attempts, got %d", len(requests()))
	}
	if st := readState(t, path); st.LastReportAt != "" {
		t.Fatal("failed report must not record last_report_at")
	}
}

func TestClientErrorIsNotRetried(t *testing.T) {
	srv, requests, _ := testServer(t, func(int) int { return http.StatusBadRequest }, nil)
	clock := &fakeClock{t: cst(2026, time.December, 8, 10, 0)}
	r, path := newTestReporter(t, srv, clock, true)

	r.check(context.Background())
	if len(requests()) != 1 {
		t.Fatalf("400 must not be retried, got %d attempts", len(requests()))
	}
	if st := readState(t, path); st.LastReportAt != "" || st.BlockedUntil != "" {
		t.Fatalf("400 must not change gating state: %+v", st)
	}
}

func TestRateLimitBlocksUntilReset(t *testing.T) {
	reset := cst(2026, time.December, 9, 0, 0)
	srv, requests, _ := testServer(t, func(int) int { return http.StatusTooManyRequests }, func(h http.Header, _ int) {
		h.Set("X-RateLimit-Reset", reset.Format(time.RFC3339))
	})
	clock := &fakeClock{t: cst(2026, time.December, 8, 10, 0)}
	r, path := newTestReporter(t, srv, clock, true)

	r.check(context.Background())
	if len(requests()) != 1 {
		t.Fatalf("429 must not be retried, got %d attempts", len(requests()))
	}
	if st := readState(t, path); st.BlockedUntil != reset.Format(time.RFC3339) {
		t.Fatalf("blocked_until = %q, want %q", st.BlockedUntil, reset.Format(time.RFC3339))
	}

	// 配额未重置前不再尝试，避免每小时撞一次 429。
	clock.add(2 * time.Hour)
	r.check(context.Background())
	if len(requests()) != 1 {
		t.Fatalf("blocked reporter must stay quiet, got %d attempts", len(requests()))
	}

	// 配额重置后恢复上报。
	clock.set(reset.Add(time.Minute))
	r.check(context.Background())
	if len(requests()) != 2 {
		t.Fatalf("expected report after quota reset, got %d attempts", len(requests()))
	}
}

func TestInstallIDIsStableAcrossRestarts(t *testing.T) {
	srv, requests, _ := testServer(t, nil, nil)
	clock := &fakeClock{t: cst(2026, time.December, 8, 10, 0)}

	first, path := newTestReporter(t, srv, clock, true)
	first.check(context.Background())
	clock.add(24 * time.Hour)

	second := New(Options{
		Version:   "0.3.1",
		StatePath: path,
		Endpoint:  srv.URL,
		Enabled:   true,
	})
	second.now = clock.now
	second.loadState()
	second.check(context.Background())

	got := requests()
	if len(got) != 2 {
		t.Fatalf("expected 2 reports, got %d", len(got))
	}
	if got[0].InstallID != got[1].InstallID {
		t.Fatalf("install_id changed across restart: %q -> %q", got[0].InstallID, got[1].InstallID)
	}
}

func TestCorruptStateRegeneratesInstallID(t *testing.T) {
	srv, requests, _ := testServer(t, nil, nil)
	clock := &fakeClock{t: cst(2026, time.December, 8, 10, 0)}
	path := filepath.Join(t.TempDir(), "analytics.json")
	if err := os.WriteFile(path, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}

	r := New(Options{Version: "0.3.1", StatePath: path, Endpoint: srv.URL, Enabled: true})
	r.now = clock.now
	r.loadState()
	r.check(context.Background())

	got := requests()
	if len(got) != 1 || !isValidUUIDv4(got[0].InstallID) {
		t.Fatalf("expected one report with a fresh install_id, got %+v", got)
	}
	if st := readState(t, path); st.InstallID != got[0].InstallID {
		t.Fatalf("regenerated install_id was not persisted: %+v", st)
	}
}

func TestMissingStatePathDisablesRun(t *testing.T) {
	r := New(Options{Version: "0.3.1", Enabled: true})
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	// 没有状态文件路径时 Run 必须立即返回，不能留下空转 goroutine。
	done := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run should return immediately without a state path")
	}
}

func TestDueRules(t *testing.T) {
	now := cst(2026, time.December, 8, 10, 0)
	at := func(offset time.Duration) string {
		return now.Add(offset).Format(time.RFC3339)
	}
	cases := []struct {
		name string
		st   state
		want bool
	}{
		{"fresh install", state{}, true},
		{"5h same day", state{LastReportAt: at(-5 * time.Hour)}, false},
		{"12h same day", state{LastReportAt: at(-12 * time.Hour)}, true},
		{"11h across day", state{LastReportAt: at(-11 * time.Hour)}, true},
		{"blocked in future", state{LastReportAt: at(-13 * time.Hour), BlockedUntil: at(time.Hour)}, false},
		{"block expired", state{LastReportAt: at(-13 * time.Hour), BlockedUntil: at(-time.Minute)}, true},
		{"bad timestamp", state{LastReportAt: "not-a-time"}, true},
	}
	for _, tc := range cases {
		if got := due(tc.st, now); got != tc.want {
			t.Errorf("%s: due = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestShanghaiDayBoundary(t *testing.T) {
	// UTC 16:30 已是上海次日 00:30，跨天判定必须按上海时区而不是 UTC。
	utc := time.Date(2026, time.December, 8, 16, 30, 0, 0, time.UTC)
	if got := shanghaiDay(utc); got != "2026-12-09" {
		t.Fatalf("shanghaiDay = %q, want 2026-12-09", got)
	}
}

func TestUUIDv4Format(t *testing.T) {
	pattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	for i := 0; i < 32; i++ {
		id, err := newUUIDv4()
		if err != nil {
			t.Fatalf("newUUIDv4: %v", err)
		}
		if !pattern.MatchString(id) || !isValidUUIDv4(id) {
			t.Fatalf("invalid uuid v4: %q", id)
		}
	}
	for _, bad := range []string{"", "not-a-uuid", "11111111-1111-1111-8111-111111111111"} {
		if bad != "" && isValidUUIDv4(bad) {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
}
