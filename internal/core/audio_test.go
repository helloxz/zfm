package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"

	"zfm/internal/fsops"
)

// writeTestWAV 生成一段指定时长的静音 WAV，避免测试发声或依赖外部素材。
func writeTestWAV(t *testing.T, path string, seconds float64) {
	t.Helper()
	const rate = 48000
	frames := int(float64(rate) * seconds)
	sound := audio.NewSound(rate, 1, make([]float32, frames))
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := sound.WriteWAV(f); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// findVisibleEntry 由 properties_test.go 提供：按名称从当前面板可见快照取条目。

// waitAudioSettled 等待后台打开音频流完成（切换曲目是异步的）。
func waitAudioSettled(t *testing.T, state *AppState) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !state.AudioSnapshot().Loading {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for audio open")
}

func TestAudioPreviewLifecycle(t *testing.T) {
	dir := t.TempDir()
	writeTestWAV(t, filepath.Join(dir, "a.wav"), 1.5)
	writeTestWAV(t, filepath.Join(dir, "b.wav"), 1.5)

	state := NewAppStateWithPath(dir)
	state.WaitAllAsync()
	// 名称升序，保证 a.wav 在播放列表第 0 位
	state.SetSort(fsops.SortName, true)
	state.WaitAllAsync()

	state.PreviewAudio(findVisibleEntry(t, state, "a.wav"))
	state.WaitAllAsync()

	snap := state.AudioSnapshot()
	if !snap.Open || snap.Loading {
		t.Fatalf("expected audio preview open, open=%v loading=%v", snap.Open, snap.Loading)
	}
	if len(snap.Items) != 2 {
		t.Fatalf("expected 2 audio items, got %d", len(snap.Items))
	}
	if snap.Current.Name != "a.wav" || snap.Index != 0 {
		t.Fatalf("expected a.wav at index 0, got index=%d name=%q", snap.Index, snap.Current.Name)
	}
	if snap.ErrMsg != "" {
		t.Fatalf("unexpected error: %s", snap.ErrMsg)
	}
	if d := state.Audio.Duration(); d < 1400*time.Millisecond || d > 1600*time.Millisecond {
		t.Fatalf("unexpected duration: %v", d)
	}
	if !state.Audio.Playing() {
		t.Fatal("expected playback to start automatically")
	}

	// 暂停 / 继续
	state.ToggleAudioPlayback()
	if state.Audio.Playing() {
		t.Fatal("expected paused after toggle")
	}
	state.ToggleAudioPlayback()
	if !state.Audio.Playing() {
		t.Fatal("expected resumed after second toggle")
	}

	// 跳转：Seek 立即移动位置
	state.SeekAudio(100 * time.Millisecond)
	if pos := state.Audio.Position(); pos < 50*time.Millisecond || pos > 250*time.Millisecond {
		t.Fatalf("unexpected position after seek: %v", pos)
	}

	// 下一首 / 循环
	state.AudioNext()
	state.WaitAllAsync()
	snap = state.AudioSnapshot()
	if snap.Index != 1 || snap.Current.Name != "b.wav" {
		t.Fatalf("expected b.wav after next, got index=%d name=%q", snap.Index, snap.Current.Name)
	}
	if !snap.Playing {
		t.Fatal("expected next track to play")
	}
	state.AudioNext()
	state.WaitAllAsync()
	if got := state.AudioSnapshot().Index; got != 0 {
		t.Fatalf("expected playlist to loop back to index 0, got %d", got)
	}

	// 关闭：停止并释放播放器
	state.CloseAudioPreview()
	snap = state.AudioSnapshot()
	if snap.Open || snap.Playing {
		t.Fatal("expected player closed and released")
	}
	if len(snap.Items) != 0 || snap.Index != -1 {
		t.Fatal("expected audio session cleared")
	}
}

func TestAudioPreviewSwitchesWithinPlaylist(t *testing.T) {
	dir := t.TempDir()
	writeTestWAV(t, filepath.Join(dir, "a.wav"), 2)
	writeTestWAV(t, filepath.Join(dir, "b.wav"), 2)

	state := NewAppStateWithPath(dir)
	state.WaitAllAsync()
	state.SetSort(fsops.SortName, true)
	state.WaitAllAsync()

	state.PreviewAudio(findVisibleEntry(t, state, "a.wav"))
	state.WaitAllAsync()
	// 同一列表内预览另一首：应切歌而不是重建列表
	state.PreviewAudio(findVisibleEntry(t, state, "b.wav"))
	state.WaitAllAsync()
	if snap := state.AudioSnapshot(); snap.Index != 1 || len(snap.Items) != 2 {
		t.Fatalf("expected switch to b.wav, index=%d items=%d", snap.Index, len(snap.Items))
	}

	// 当前曲目再 PreviewAudio 等价于播放/暂停切换
	state.PreviewAudio(findVisibleEntry(t, state, "b.wav"))
	if state.AudioSnapshot().Playing {
		t.Fatal("expected PreviewAudio on current track to pause")
	}
	state.PreviewAudio(findVisibleEntry(t, state, "b.wav"))
	if !state.AudioSnapshot().Playing {
		t.Fatal("expected PreviewAudio on current track to resume")
	}
}

func TestAudioPreviewBadFile(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "broken.wav")
	if err := os.WriteFile(bad, []byte("not a wave file"), 0o644); err != nil {
		t.Fatal(err)
	}

	state := NewAppStateWithPath(dir)
	state.WaitAllAsync()
	state.PreviewAudio(findVisibleEntry(t, state, "broken.wav"))
	state.WaitAllAsync()

	snap := state.AudioSnapshot()
	if !snap.Open {
		t.Fatal("expected audio session to stay open on decode failure")
	}
	if snap.ErrMsg == "" {
		t.Fatal("expected decode error message")
	}
	if snap.Playing {
		t.Fatal("expected no playback for a broken file")
	}
	state.CloseAudioPreview()
}

// TestAudioPreviewOnEndAdvances 验证真实播放结束会通过 OnEnd 唤醒主线程并自动连播。
func TestAudioPreviewOnEndAdvances(t *testing.T) {
	dir := t.TempDir()
	writeTestWAV(t, filepath.Join(dir, "a.wav"), 0.3)
	writeTestWAV(t, filepath.Join(dir, "b.wav"), 0.3)

	state := NewAppStateWithPath(dir)
	state.WaitAllAsync()
	state.SetSort(fsops.SortName, true)
	state.WaitAllAsync()
	state.PreviewAudio(findVisibleEntry(t, state, "a.wav"))
	state.WaitAllAsync()
	if got := state.AudioSnapshot().Index; got != 0 {
		t.Fatalf("expected start at a.wav, got %d", got)
	}

	// 自动连播在 OnEnd 后台 goroutine 中完成，不依赖 UI 帧或 DrainAsync
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		if state.AudioSnapshot().Index == 1 {
			return
		}
	}
	t.Fatalf("expected OnEnd to advance to b.wav, still at index %d", state.AudioSnapshot().Index)
}

// TestAudioPreviewBindingAlive 验证会话绑定到发起预览的 Tab / 栏 / 目录，离开目录即失效。
func TestAudioPreviewBindingAlive(t *testing.T) {
	dir := t.TempDir()
	writeTestWAV(t, filepath.Join(dir, "a.wav"), 0.2)
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	state := NewAppStateWithPath(dir)
	state.WaitAllAsync()
	tbID := state.ActiveTab().ID
	paneID := state.ActivePane().ID
	root := state.ActivePane().Path

	state.PreviewAudio(findVisibleEntry(t, state, "a.wav"))
	state.WaitAllAsync()
	if state.Audio.TabID != tbID || state.Audio.PaneID != paneID || state.Audio.Dir != root {
		t.Fatalf("unexpected binding: tab=%d pane=%d dir=%q", state.Audio.TabID, state.Audio.PaneID, state.Audio.Dir)
	}
	if !state.AudioBindingAlive() {
		t.Fatal("expected binding alive right after opening")
	}

	state.NavigateCurrent(sub)
	state.WaitAllAsync()
	if state.AudioBindingAlive() {
		t.Fatal("expected binding dead after navigating to another directory")
	}

	state.CloseAudioPreview()
	if state.Audio.TabID != 0 || state.Audio.PaneID != 0 || state.Audio.Dir != "" {
		t.Fatal("expected binding cleared on close")
	}
}

func TestAudioPreviewAutoAdvance(t *testing.T) {
	dir := t.TempDir()
	writeTestWAV(t, filepath.Join(dir, "a.wav"), 2)
	writeTestWAV(t, filepath.Join(dir, "b.wav"), 2)

	state := NewAppStateWithPath(dir)
	state.WaitAllAsync()
	state.SetSort(fsops.SortName, true)
	state.WaitAllAsync()
	state.PreviewAudio(findVisibleEntry(t, state, "a.wav"))
	state.WaitAllAsync()

	// 模拟播放结束：自动连播到下一首（索引在切歌时同步更新，无需等待打开完成）
	state.advanceAudio()
	waitAudioSettled(t, state)
	if got := state.AudioSnapshot().Index; got != 1 {
		t.Fatalf("expected auto advance to b.wav, got index=%d", got)
	}
	// 再结束时循环回第一首
	state.advanceAudio()
	waitAudioSettled(t, state)
	if got := state.AudioSnapshot().Index; got != 0 {
		t.Fatalf("expected auto advance to loop to a.wav, got index=%d", got)
	}
}
