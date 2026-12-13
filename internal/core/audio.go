package core

import (
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"
	// 音频格式通过副作用注册：WAV 内置，MP3 / Ogg Vorbis / FLAC 由各自子包注册解码器。
	// 按产品取舍，AAC / m4a 等 LGPL 或未内置的格式不在此列。
	_ "github.com/egoist/mygo/audio/flac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/vorbis"

	"zfm/internal/fsops"
)

// DefaultAudioVolume 是音频迷你播放器首次使用时的音量（0~1）。
const DefaultAudioVolume = 0.8

// AudioPreviewSession 保存右下角音频迷你播放器的业务状态（不持有任何 UI 控件）。
//
// 自动连播由 OnEnd 的后台 goroutine 直接推进，不再依赖 UI 帧（窗口最小化时 MyGo
// 会暂停构建视图）；因此播放器、列表、索引等字段统一由 mu 保护，UI 通过
// AudioSnapshot 一次性读取渲染快照，避免跨线程读写。
type AudioPreviewSession struct {
	mu sync.Mutex

	Open    bool
	Loading bool
	Items   []fsops.Entry
	Index   int
	Current fsops.Entry
	ErrMsg  string

	// 归属快照：迷你条只在发起预览的 Tab 内显示，并在该栏离开原目录时自动销毁。
	TabID  int
	PaneID uint64
	Dir    string

	player  *audio.Player
	volume  float64
	volSet  bool
	loadSeq uint64
}

// AudioSnapshot 是一帧渲染所需的音频会话只读快照。
// Items 仅在建立新会话时整体替换、播放过程中不原地修改，因此复制切片头即可安全使用。
type AudioSnapshot struct {
	Open     bool
	Loading  bool
	Items    []fsops.Entry
	Index    int
	Current  fsops.Entry
	ErrMsg   string
	TabID    int
	Playing  bool
	Position time.Duration
	Duration time.Duration
	Volume   float64
}

// AudioSnapshot 返回当前音频会话的渲染快照（线程安全，开销为一次短锁与一次切片头复制）。
func (s *AppState) AudioSnapshot() AudioSnapshot {
	s.Audio.mu.Lock()
	defer s.Audio.mu.Unlock()
	return s.Audio.snapshotLocked()
}

func (a *AudioPreviewSession) snapshotLocked() AudioSnapshot {
	snap := AudioSnapshot{
		Open:    a.Open,
		Loading: a.Loading,
		Items:   a.Items,
		Index:   a.Index,
		Current: a.Current,
		ErrMsg:  a.ErrMsg,
		TabID:   a.TabID,
		Volume:  a.volumeLocked(),
	}
	if a.player != nil {
		snap.Playing = a.player.Playing()
		snap.Position = a.player.Position()
		snap.Duration = a.player.Duration()
	}
	return snap
}

func (a *AudioPreviewSession) volumeLocked() float64 {
	if a.volSet {
		return a.volume
	}
	return DefaultAudioVolume
}

// Position 返回当前实际听到的播放位置；未打开或尚未加载时返回 0。
func (a *AudioPreviewSession) Position() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.player == nil {
		return 0
	}
	return a.player.Position()
}

// Duration 返回当前曲目总时长；未知时返回 0。
func (a *AudioPreviewSession) Duration() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.player == nil {
		return 0
	}
	return a.player.Duration()
}

// Playing 返回当前是否正在播放。
func (a *AudioPreviewSession) Playing() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.player != nil && a.player.Playing()
}

// CanSwitch 返回播放列表是否有其它曲目可切换。
func (a *AudioPreviewSession) CanSwitch() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.Open && len(a.Items) > 1
}

// PreviewAudio 处理空格对音频条目的动作：
// 归属一致时当前曲目 → 播放/暂停，列表内其它曲目 → 切歌；
// 换 Tab、换栏或换目录则按当前栏重建播放列表并重新绑定。
func (s *AppState) PreviewAudio(entry fsops.Entry) {
	if !fsops.CanPreviewAudioEntry(entry) || entry.Path == "" {
		return
	}
	tb := s.ActiveTab()
	pane := s.ActivePane()
	if tb == nil || pane == nil {
		return
	}

	s.Audio.mu.Lock()
	bound := s.Audio.Open && s.Audio.TabID == tb.ID && s.Audio.PaneID == pane.ID && s.Audio.Dir == pane.Path
	if bound && s.Audio.Current.Path == entry.Path && s.Audio.ErrMsg == "" {
		loading := s.Audio.Loading
		s.Audio.mu.Unlock()
		if !loading {
			s.ToggleAudioPlayback()
		}
		return
	}
	if bound {
		seq := s.Audio.loadSeq
		for i := range s.Audio.Items {
			if s.Audio.Items[i].Path == entry.Path {
				s.Audio.mu.Unlock()
				s.loadAudioAt(i, false, 0, seq)
				s.RecordRecentFile(entry.Path)
				return
			}
		}
	}
	s.Audio.mu.Unlock()
	s.openAudioPlaylist(entry, tb.ID, pane.ID, pane.Path)
	s.RecordRecentFile(entry.Path)
}

// openAudioPlaylist 按当前面板可见列表（保持排序与过滤顺序）收集可预览音频，
// 与图片查看器的取法一致；目标不在列表中时退化为单曲列表。
func (s *AppState) openAudioPlaylist(entry fsops.Entry, tabID int, paneID uint64, dir string) {
	var items []fsops.Entry
	selectedIdx := -1
	if p := s.ActivePane(); p != nil && len(p.Visible) > 0 {
		items = make([]fsops.Entry, 0, min(len(p.Visible), 64))
		for _, e := range p.Visible {
			if fsops.CanPreviewAudioEntry(e) {
				if e.Path == entry.Path {
					selectedIdx = len(items)
				}
				items = append(items, e)
			}
		}
	}
	if selectedIdx < 0 {
		items = []fsops.Entry{entry}
		selectedIdx = 0
	}

	s.Audio.mu.Lock()
	// 重建播放列表即视为新一任会话，旧播放器的 OnEnd 回调随之失效
	s.Audio.loadSeq++
	s.Audio.Open = true
	s.Audio.TabID = tabID
	s.Audio.PaneID = paneID
	s.Audio.Dir = dir
	s.Audio.Items = items
	s.Audio.mu.Unlock()
	s.loadAudioAt(selectedIdx, false, 0, 0)
}

// AudioBindingAlive 返回迷你条归属的 Tab / 栏是否仍存在，且该栏仍停留在打开预览时的目录。
// Tab 关闭、分栏关闭或该栏换目录都返回 false，由 UI 每帧调用以决定是否销毁播放器。
func (s *AppState) AudioBindingAlive() bool {
	s.Audio.mu.Lock()
	open := s.Audio.Open
	tabID := s.Audio.TabID
	paneID := s.Audio.PaneID
	dir := s.Audio.Dir
	s.Audio.mu.Unlock()
	if !open {
		return false
	}
	for _, tb := range s.Tabs {
		for _, p := range tb.Panes {
			if p != nil && p.ID == paneID {
				return tb.ID == tabID && p.Path == dir
			}
		}
	}
	return false
}

// loadAudioAt 切换到指定索引并在后台打开音频流（打开是 I/O，绝不放在渲染帧）。
// auto/tried 用于自动连播失败后的坏文件跳过；expectSeq 非 0 时要求会话仍是发起时的同一任，
// 避免后台连播在会话被关闭/重建后误切新会话。
func (s *AppState) loadAudioAt(index int, auto bool, tried int, expectSeq uint64) {
	s.Audio.mu.Lock()
	if expectSeq != 0 && (s.Audio.loadSeq != expectSeq || !s.Audio.Open) {
		s.Audio.mu.Unlock()
		return
	}
	if index < 0 || index >= len(s.Audio.Items) {
		s.Audio.mu.Unlock()
		return
	}
	entry := s.Audio.Items[index]
	old := s.Audio.player
	s.Audio.player = nil
	s.Audio.loadSeq++
	seq := s.Audio.loadSeq
	s.Audio.Index = index
	s.Audio.Current = entry
	s.Audio.Loading = true
	s.Audio.ErrMsg = ""
	s.Audio.mu.Unlock()

	if old != nil {
		old.Close()
	}

	// 自动连播由音频 goroutine 触发，不挂到 loadGroup 上，避免与测试的 Wait 并发使用。
	tracked := !auto
	if tracked {
		s.loadGroup.Add(1)
	}
	targetPath := entry.Path
	go func() {
		if tracked {
			defer s.loadGroup.Done()
		}
		f, err := os.Open(targetPath)
		var player *audio.Player
		if err == nil {
			player, err = audio.OpenStream(f)
			if err != nil {
				_ = f.Close()
			}
		}
		s.finishAudioOpen(seq, player, err, auto, tried)
	}()
}

// finishAudioOpen 在后台打开完成后直接应用（窗口隐藏时也无需等待 UI 帧），并唤醒界面刷新。
func (s *AppState) finishAudioOpen(seq uint64, player *audio.Player, err error, auto bool, tried int) {
	s.Audio.mu.Lock()
	if seq != s.Audio.loadSeq || !s.Audio.Open {
		s.Audio.mu.Unlock()
		if player != nil {
			player.Close()
		}
		return
	}
	s.Audio.Loading = false

	if err != nil || player == nil {
		items := s.Audio.Items
		index := s.Audio.Index
		s.Audio.mu.Unlock()
		if player != nil {
			player.Close()
		}
		// 自动连播时跳过无法解码的条目，最多尝试整张列表一圈
		if auto && len(items) > 1 && tried+1 < len(items) {
			next := (index + 1) % len(items)
			s.loadAudioAt(next, true, tried+1, seq)
			return
		}
		s.Audio.mu.Lock()
		if seq == s.Audio.loadSeq {
			if err != nil {
				s.Audio.ErrMsg = err.Error()
			} else {
				s.Audio.ErrMsg = "audio: cannot play"
			}
		}
		s.Audio.mu.Unlock()
		s.Wake()
		return
	}

	player.SetVolume(s.Audio.volumeLocked())
	// OnEnd 由音频包的独立 goroutine 调用：这里直接推进下一首，不依赖窗口是否可见。
	player.OnEnd(func() {
		s.audioEnded(seq)
	})
	s.Audio.player = player
	player.Play()
	s.Audio.mu.Unlock()
	s.Wake()
}

// audioEnded 在播放结束的 goroutine 上直接推进播放列表（列表循环）。
// 只有一首时停在结尾，再次播放从头重放。
func (s *AppState) audioEnded(seq uint64) {
	s.Audio.mu.Lock()
	if !s.Audio.Open || seq != s.Audio.loadSeq || s.Audio.Loading || len(s.Audio.Items) <= 1 {
		s.Audio.mu.Unlock()
		return
	}
	next := (s.Audio.Index + 1) % len(s.Audio.Items)
	s.Audio.mu.Unlock()
	s.loadAudioAt(next, true, 0, seq)
}

// advanceAudio 由测试直接触发的自动连播入口。
func (s *AppState) advanceAudio() {
	s.Audio.mu.Lock()
	if !s.Audio.Open || len(s.Audio.Items) <= 1 || s.Audio.Loading {
		s.Audio.mu.Unlock()
		return
	}
	seq := s.Audio.loadSeq
	next := (s.Audio.Index + 1) % len(s.Audio.Items)
	s.Audio.mu.Unlock()
	s.loadAudioAt(next, true, 0, seq)
}

// ToggleAudioPlayback 在播放与暂停之间切换当前曲目。
func (s *AppState) ToggleAudioPlayback() {
	s.Audio.mu.Lock()
	defer s.Audio.mu.Unlock()
	player := s.Audio.player
	if player == nil || s.Audio.Loading {
		return
	}
	if player.Playing() {
		player.Pause()
		return
	}
	player.Play()
}

// SeekAudio 跳转到指定播放位置（会被限制在 0~时长之间）。
func (s *AppState) SeekAudio(d time.Duration) {
	s.Audio.mu.Lock()
	defer s.Audio.mu.Unlock()
	player := s.Audio.player
	if player == nil {
		return
	}
	if d < 0 {
		d = 0
	}
	if total := player.Duration(); total > 0 && d > total {
		d = total
	}
	player.Seek(d)
}

// SetAudioVolume 设置当前播放器音量并记住，供切歌与会话重开沿用。
func (s *AppState) SetAudioVolume(v float64) {
	if v < 0 {
		v = 0
	}
	if v > 1 {
		v = 1
	}
	s.Audio.mu.Lock()
	defer s.Audio.mu.Unlock()
	s.Audio.volume = v
	s.Audio.volSet = true
	if s.Audio.player != nil {
		s.Audio.player.SetVolume(v)
	}
}

// AudioVolumePreference 返回已记住的音量（0~1），供配置落盘使用。
func (s *AppState) AudioVolumePreference() float64 {
	s.Audio.mu.Lock()
	defer s.Audio.mu.Unlock()
	return s.Audio.volumeLocked()
}

// PersistAudioVolume 在音量调整稳定后触发偏好异步落盘（由 UI 去抖后调用）。
func (s *AppState) PersistAudioVolume() {
	s.notifyPrefsChange()
}

// AudioPrev 切换到上一首（列表循环）。
func (s *AppState) AudioPrev() {
	s.Audio.mu.Lock()
	if !s.Audio.Open || len(s.Audio.Items) <= 1 {
		s.Audio.mu.Unlock()
		return
	}
	seq := s.Audio.loadSeq
	prev := (s.Audio.Index - 1 + len(s.Audio.Items)) % len(s.Audio.Items)
	s.Audio.mu.Unlock()
	s.loadAudioAt(prev, false, 0, seq)
}

// AudioNext 切换到下一首（列表循环）。
func (s *AppState) AudioNext() {
	s.Audio.mu.Lock()
	if !s.Audio.Open || len(s.Audio.Items) <= 1 {
		s.Audio.mu.Unlock()
		return
	}
	seq := s.Audio.loadSeq
	next := (s.Audio.Index + 1) % len(s.Audio.Items)
	s.Audio.mu.Unlock()
	s.loadAudioAt(next, false, 0, seq)
}

// PlayAudioIndex 播放播放列表中的指定曲目；点击当前曲目时仅从暂停恢复。
func (s *AppState) PlayAudioIndex(index int) {
	s.Audio.mu.Lock()
	if !s.Audio.Open || index < 0 || index >= len(s.Audio.Items) {
		s.Audio.mu.Unlock()
		return
	}
	seq := s.Audio.loadSeq
	current := index == s.Audio.Index
	player := s.Audio.player
	s.Audio.mu.Unlock()

	if current && player != nil {
		if !player.Playing() {
			player.Play()
		}
		return
	}
	s.loadAudioAt(index, false, 0, seq)
}

// CloseAudioPreview 关闭迷你播放器：停止播放并释放解码器与文件句柄，保留音量设置。
func (s *AppState) CloseAudioPreview() {
	s.Audio.mu.Lock()
	s.Audio.loadSeq++
	player := s.Audio.player
	s.Audio.player = nil
	s.Audio.Open = false
	s.Audio.Loading = false
	s.Audio.Items = nil
	s.Audio.Index = -1
	s.Audio.Current = fsops.Entry{}
	s.Audio.ErrMsg = ""
	s.Audio.TabID = 0
	s.Audio.PaneID = 0
	s.Audio.Dir = ""
	s.Audio.mu.Unlock()

	if player != nil {
		player.Close()
	}
}
