package zfmui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
)

// writeAudioTestWAV 生成静音 WAV，供无头测试验证打开/切歌/暂停，不依赖声卡也不发声。
func writeAudioTestWAV(t *testing.T, path string, seconds float64) {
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

// setupAudioBarDir 创建两首可播放 WAV、一个不支持的 m4a、一个文本文件与子目录。
func setupAudioBarDir(t *testing.T) (dir string, state *core.AppState, v *AppView, tt *ui.Tester) {
	t.Helper()
	dir = t.TempDir()
	writeAudioTestWAV(t, filepath.Join(dir, "a.wav"), 0.2)
	writeAudioTestWAV(t, filepath.Join(dir, "b.wav"), 0.2)
	if err := os.WriteFile(filepath.Join(dir, "song.m4a"), []byte("not audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	state = core.NewAppStateWithPath(dir)
	state.WaitAllAsync()
	state.SetSort(fsops.SortName, true)
	state.WaitAllAsync()

	v = NewAppView(state, nil)
	tt = ui.NewTester(v.View, 1100, 720)
	tt.SetDark(true)
	tt.Frame()
	return dir, state, v, tt
}

// pressPreviewSpace 模拟一次空格快速预览：按键当帧记录意图，下一帧开头才真正打开。
func pressPreviewSpace(t *testing.T, tt *ui.Tester, state *core.AppState) {
	t.Helper()
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()
}

func TestAudioBarOpensAndToggles(t *testing.T) {
	_, state, v, tt := setupAudioBarDir(t)

	clickRow(t, tt, "a.wav")
	pressPreviewSpace(t, tt, state)

	if !state.AudioSnapshot().Open {
		t.Fatal("expected audio mini player opened by Space")
	}
	if !state.AudioSnapshot().Playing {
		t.Fatal("expected autoplay after opening")
	}
	if v.hasModalOpen() {
		t.Fatal("audio mini player must not be modal")
	}
	if v.audioBar.expanded {
		t.Fatal("expected collapsed bar by default")
	}

	// 当前曲目再按空格：暂停，再按恢复
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	tt.Frame()
	if state.AudioSnapshot().Playing {
		t.Fatal("expected Space on the current track to pause")
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	tt.Frame()
	if !state.AudioSnapshot().Playing {
		t.Fatal("expected Space on the paused track to resume")
	}

	// 播放中文件列表仍可正常点击（非模态）
	clickRow(t, tt, "notes.txt")
	if !v.paneViewFor(state.ActivePane()).selection.Has(filepath.Join(state.ActivePane().Path, "notes.txt")) {
		t.Fatal("expected file list still interactive while audio plays")
	}
}

func TestAudioBarExpandSwitchAndClose(t *testing.T) {
	_, state, v, tt := setupAudioBarDir(t)

	clickRow(t, tt, "a.wav")
	pressPreviewSpace(t, tt, state)
	if !state.AudioSnapshot().Open {
		t.Fatal("expected audio bar open")
	}

	// 展开播放列表
	if err := tt.Click(i18n.T(state.Lang, i18n.AudioExpand)); err != nil {
		t.Fatalf("click expand: %v", err)
	}
	tt.Frame()
	if !v.audioBar.expanded {
		t.Fatal("expected expanded playlist")
	}

	// 折叠
	if err := tt.Click(i18n.T(state.Lang, i18n.AudioCollapse)); err != nil {
		t.Fatalf("click collapse: %v", err)
	}
	tt.Frame()
	if v.audioBar.expanded {
		t.Fatal("expected collapsed playlist")
	}

	// 在列表里选中另一首再按空格：切歌并继续播放
	clickRow(t, tt, "b.wav")
	pressPreviewSpace(t, tt, state)
	if state.AudioSnapshot().Index != 1 || state.AudioSnapshot().Current.Name != "b.wav" {
		t.Fatalf("expected switch to b.wav, index=%d name=%q", state.AudioSnapshot().Index, state.AudioSnapshot().Current.Name)
	}
	if !state.AudioSnapshot().Playing {
		t.Fatal("expected playback after switching track")
	}

	// 关闭按钮：停止并释放会话
	if err := tt.Click(i18n.T(state.Lang, i18n.AudioClose)); err != nil {
		t.Fatalf("click close: %v", err)
	}
	tt.Frame()
	if state.AudioSnapshot().Open {
		t.Fatal("expected audio bar closed by X")
	}
	if state.AudioSnapshot().Items != nil || v.audioBar.lastIndex != -1 {
		t.Fatal("expected audio session and bar view state reset after close")
	}
}

// barVisible 判断迷你条是否真的渲染在当前帧（用唯一的关闭按钮标签检测）。
func barVisible(tt *ui.Tester, state *core.AppState) bool {
	_, ok := tt.Find(i18n.T(state.Lang, i18n.AudioClose))
	return ok
}

// TestAudioBarScopedToOwningTab 验证迷你条只在发起预览的 Tab 显示，切 Tab 继续播放、回来恢复显示。
func TestAudioBarScopedToOwningTab(t *testing.T) {
	_, state, _, tt := setupAudioBarDir(t)
	originTab := state.ActiveTab().ID

	clickRow(t, tt, "a.wav")
	pressPreviewSpace(t, tt, state)
	if !state.AudioSnapshot().Open || !barVisible(tt, state) {
		t.Fatal("expected bar visible in the owning tab")
	}

	// 新建并切到另一个 Tab：不显示，但音频继续播放
	state.NewTab("")
	state.WaitAllAsync()
	tt.Frame()
	if !state.AudioSnapshot().Open || !state.AudioSnapshot().Playing {
		t.Fatal("switching tabs must keep the audio playing")
	}
	if barVisible(tt, state) {
		t.Fatal("bar must not show in another tab")
	}

	// 回到原 Tab（目录未变）：重新显示
	state.SwitchTab(originTab)
	state.WaitAllAsync()
	tt.Frame()
	if !barVisible(tt, state) {
		t.Fatal("bar should show again in its owning tab")
	}
}

// TestAudioBarDestroyedOnDirectoryChange 验证归属栏切换目录后播放器自动销毁。
func TestAudioBarDestroyedOnDirectoryChange(t *testing.T) {
	dir, state, _, tt := setupAudioBarDir(t)

	clickRow(t, tt, "a.wav")
	pressPreviewSpace(t, tt, state)
	if !state.AudioSnapshot().Open {
		t.Fatal("expected audio bar open")
	}

	state.NavigateCurrent(filepath.Join(dir, "sub"))
	state.WaitAllAsync()
	tt.Frame()
	if state.AudioSnapshot().Open || barVisible(tt, state) {
		t.Fatal("navigating to another directory must destroy the player")
	}
}

// TestAudioBarDestroyedOnTabClose 验证关闭归属 Tab 后播放器销毁。
func TestAudioBarDestroyedOnTabClose(t *testing.T) {
	_, state, _, tt := setupAudioBarDir(t)
	originTab := state.ActiveTab().ID

	clickRow(t, tt, "a.wav")
	pressPreviewSpace(t, tt, state)
	if !state.AudioSnapshot().Open {
		t.Fatal("expected audio bar open")
	}

	state.NewTab("")
	state.WaitAllAsync()
	tt.Frame()
	if !state.AudioSnapshot().Open {
		t.Fatal("new tab must not stop playback")
	}
	state.CloseTab(originTab)
	tt.Frame()
	if state.AudioSnapshot().Open {
		t.Fatal("closing the owning tab must destroy the player")
	}
}

// TestAudioBarEscDoesNotClose 验证 Esc 不关闭迷你条（只允许 X 或换目录）。
func TestAudioBarEscDoesNotClose(t *testing.T) {
	_, state, _, tt := setupAudioBarDir(t)

	clickRow(t, tt, "a.wav")
	pressPreviewSpace(t, tt, state)
	if !state.AudioSnapshot().Open {
		t.Fatal("expected audio bar open")
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !state.AudioSnapshot().Open || !barVisible(tt, state) {
		t.Fatal("Esc must not close the audio bar")
	}
}

// TestAudioBarSplitPaneBinding 验证双栏下只有发起预览的那一栏换目录才销毁。
func TestAudioBarSplitPaneBinding(t *testing.T) {
	dir, state, _, tt := setupAudioBarDir(t)

	clickRow(t, tt, "a.wav")
	pressPreviewSpace(t, tt, state)
	if !state.AudioSnapshot().Open {
		t.Fatal("expected audio bar open")
	}

	state.ToggleSplit()
	state.WaitAllAsync()
	tt.Frame()

	// 新激活的右栏换目录：绑定的是原左栏，播放应保留
	state.NavigateCurrent(filepath.Join(dir, "sub"))
	state.WaitAllAsync()
	tt.Frame()
	if !state.AudioSnapshot().Open {
		t.Fatal("navigating the other pane must keep the player")
	}

	// 关闭绑定的左栏：播放器销毁
	state.ClosePane(0)
	tt.Frame()
	if state.AudioSnapshot().Open {
		t.Fatal("closing the owning pane must destroy the player")
	}
}

// TestAudioBarRebindsToNewTabPreview 验证在另一个 Tab 里重新预览音频会把播放器归属切到那个 Tab。
func TestAudioBarRebindsToNewTabPreview(t *testing.T) {
	dir, state, _, tt := setupAudioBarDir(t)
	originTab := state.ActiveTab().ID

	clickRow(t, tt, "a.wav")
	pressPreviewSpace(t, tt, state)

	state.NewTab("")
	state.WaitAllAsync()
	state.NavigateCurrent(dir)
	state.WaitAllAsync()
	tt.Frame()

	newTab := state.ActiveTab().ID
	clickRow(t, tt, "a.wav")
	pressPreviewSpace(t, tt, state)
	if !state.AudioSnapshot().Open || state.AudioSnapshot().TabID != newTab {
		t.Fatalf("expected player rebound to tab %d, got %d", newTab, state.AudioSnapshot().TabID)
	}
	if !barVisible(tt, state) {
		t.Fatal("expected bar visible in the new owning tab")
	}

	// 原 Tab 不再显示
	state.SwitchTab(originTab)
	state.WaitAllAsync()
	tt.Frame()
	if barVisible(tt, state) {
		t.Fatal("bar must not show in the previous tab after rebinding")
	}
}

// TestAudioBarCollapsesOnOutsidePress 验证展开态下点击播放器外部只收起折叠，不停播也不销毁会话。
func TestAudioBarCollapsesOnOutsidePress(t *testing.T) {
	_, state, v, tt := setupAudioBarDir(t)

	clickRow(t, tt, "a.wav")
	pressPreviewSpace(t, tt, state)
	if err := tt.Click(i18n.T(state.Lang, i18n.AudioExpand)); err != nil {
		t.Fatalf("click expand: %v", err)
	}
	tt.Frame()
	if !v.audioBar.expanded {
		t.Fatal("expected expanded playlist")
	}

	// 点击文件行（播放器外部）：折叠播放列表，播放与会话保持不变
	clickRow(t, tt, "notes.txt")
	if v.audioBar.expanded {
		t.Fatal("expected outside press to collapse the playlist")
	}
	snap := state.AudioSnapshot()
	if !snap.Open || !snap.Playing || snap.Index != 0 {
		t.Fatalf("outside press must not stop or reset playback: open=%v playing=%v index=%d",
			snap.Open, snap.Playing, snap.Index)
	}
	if !barVisible(tt, state) {
		t.Fatal("collapsed bar must stay visible after outside press")
	}
}

// TestAudioBarStaysExpandedOnInsidePress 验证点击播放器内部不折叠，暂停后外部点击仍可折叠。
func TestAudioBarStaysExpandedOnInsidePress(t *testing.T) {
	_, state, v, tt := setupAudioBarDir(t)

	clickRow(t, tt, "a.wav")
	pressPreviewSpace(t, tt, state)
	if err := tt.Click(i18n.T(state.Lang, i18n.AudioExpand)); err != nil {
		t.Fatalf("click expand: %v", err)
	}
	tt.Frame()
	if !v.audioBar.expanded {
		t.Fatal("expected expanded playlist")
	}

	// 点击播放键（播放器内部）：只暂停，不折叠
	if err := tt.Click(i18n.T(state.Lang, i18n.AudioPause)); err != nil {
		t.Fatalf("click pause: %v", err)
	}
	tt.Frame()
	if !v.audioBar.expanded {
		t.Fatal("inside press must not collapse the playlist")
	}
	if state.AudioSnapshot().Playing {
		t.Fatal("expected pause after clicking the play button")
	}

	// 暂停状态下点击外部同样只折叠，不销毁会话
	clickRow(t, tt, "notes.txt")
	if v.audioBar.expanded {
		t.Fatal("expected outside press to collapse the paused playlist")
	}
	if !state.AudioSnapshot().Open {
		t.Fatal("outside press must not close the player")
	}
}

// TestAudioBarUnsupportedFormatNoop 验证非内置解码的音频格式空格不触发预览。
func TestAudioBarUnsupportedFormatNoop(t *testing.T) {
	_, state, _, tt := setupAudioBarDir(t)

	// m4a 属于音频类型但不在内置解码白名单：空格应无任何效果
	clickRow(t, tt, "song.m4a")
	pressPreviewSpace(t, tt, state)
	if state.AudioSnapshot().Open || state.Editor.Open || state.ImageViewer.Open {
		t.Fatal("unsupported audio format must not preview")
	}
}

// TestAudioBarAutoAdvanceWhileWindowHidden 验证窗口隐藏（最小化/被遮挡）时仍会自动切到下一首。
func TestAudioBarAutoAdvanceWhileWindowHidden(t *testing.T) {
	_, state, _, tt := setupAudioBarDir(t)

	clickRow(t, tt, "a.wav")
	pressPreviewSpace(t, tt, state)
	if !state.AudioSnapshot().Open {
		t.Fatal("expected audio bar open")
	}

	// 隐藏窗口后不再调用 Frame：自动连播必须由 OnEnd 后台完成
	tt.SetWindowHidden(true)
	var snap core.AudioSnapshot
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snap = state.AudioSnapshot()
		if snap.Index == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if snap.Index != 1 {
		t.Fatalf("expected auto advance to b.wav while hidden, got index=%d", snap.Index)
	}
	if !snap.Playing {
		t.Fatal("expected the next track to play while hidden")
	}

	// 恢复窗口后迷你条正常显示新曲目
	tt.SetWindowHidden(false)
	tt.Frame()
	if !barVisible(tt, state) {
		t.Fatal("expected bar visible after restoring the window")
	}
}
