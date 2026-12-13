package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

const (
	// defaultLargeDirThreshold 超过该条目数视为大目录，自动放宽监听防抖与节流间隔，降低高频构建时的磁盘扫描开销。
	defaultLargeDirThreshold = 5000

	defaultWatchDebounceFocused   = 250 * time.Millisecond
	defaultWatchThrottleFocused   = 1000 * time.Millisecond
	defaultWatchDebounceUnfocused = 600 * time.Millisecond
	defaultWatchThrottleUnfocused = 1500 * time.Millisecond
	defaultWatchDebounceLarge     = 1000 * time.Millisecond
	defaultWatchThrottleLarge     = 3000 * time.Millisecond
	defaultWatchDebounceRemoved   = 80 * time.Millisecond
	defaultFocusRefreshCooldown   = 1000 * time.Millisecond
)

// watchPolicy 控制目录自动监听的防抖、节流与切回冷却阈值；生产环境使用默认常量，单测可按需缩短以加速验证。
type watchPolicy struct {
	largeDirThreshold int
	debounceFocused   time.Duration
	throttleFocused   time.Duration
	debounceUnfocused time.Duration
	throttleUnfocused time.Duration
	debounceLarge     time.Duration
	throttleLarge     time.Duration
	debounceRemoved   time.Duration
	focusCooldown     time.Duration
}

func defaultWatchPolicy() watchPolicy {
	return watchPolicy{
		largeDirThreshold: defaultLargeDirThreshold,
		debounceFocused:   defaultWatchDebounceFocused,
		throttleFocused:   defaultWatchThrottleFocused,
		debounceUnfocused: defaultWatchDebounceUnfocused,
		throttleUnfocused: defaultWatchThrottleUnfocused,
		debounceLarge:     defaultWatchDebounceLarge,
		throttleLarge:     defaultWatchThrottleLarge,
		debounceRemoved:   defaultWatchDebounceRemoved,
		focusCooldown:     defaultFocusRefreshCooldown,
	}
}

type watchTimerState struct {
	firstEventAt time.Time
	timer        *time.Timer
	removed      bool
	gen          uint64
}

type watchRefreshEvent struct {
	dir     string
	removed bool
}

// StartDirWatch 启动当前可见面板的单层操作系统目录监听
// （macOS kqueue / Windows ReadDirectoryChangesW / Linux inotify）。
// 仅监听当前激活标签页的可见面板（单栏 1 个、双栏最多 2 个），绝不递归子目录；
// 入口层在窗口挂载后调用，退出时调用 Close 释放句柄与 goroutine。
func (s *AppState) StartDirWatch() error {
	s.watchMu.Lock()
	if s.dirWatcher != nil {
		s.watchMu.Unlock()
		s.syncWatchedDirs()
		return nil
	}
	w, err := platform.NewDirWatcher(s.handleDirWatchEvent)
	if err != nil {
		s.watchMu.Unlock()
		return err
	}
	s.dirWatcher = w
	if s.watchTimers == nil {
		s.watchTimers = make(map[string]*watchTimerState, 2)
	}
	if s.watchDirSizes == nil {
		s.watchDirSizes = make(map[string]int, 2)
	}
	s.watchMu.Unlock()

	s.syncWatchedDirs()
	return nil
}

// Close 停止操作系统目录监听并清理防抖定时器，释放全部后台 goroutine 与文件描述符。
func (s *AppState) Close() {
	s.watchMu.Lock()
	w := s.dirWatcher
	s.dirWatcher = nil
	for dir, st := range s.watchTimers {
		if st.timer != nil {
			st.timer.Stop()
		}
		delete(s.watchTimers, dir)
	}
	s.watchMu.Unlock()

	if w != nil {
		_ = w.Close()
	}
	// 音频播放器持有文件句柄与输出资源，退出时必须显式关闭。
	s.CloseAudioPreview()
	s.CloseArchivePreview()
}

// SetWindowActive 同步主窗口当前是否处于系统前台活跃状态：
// 失焦期间（如并排开着终端编译/下载）监听仍保持实时同步，但自动拉长防抖与节流间隔以压低后台开销。
func (s *AppState) SetWindowActive(active bool) {
	s.watchMu.Lock()
	s.windowActive = active
	s.watchMu.Unlock()
}

// holdWatchDir 让指定目录在批量文件操作（复制/移动/永久删除/移入回收站）期间暂停监听驱动的静默刷新（引用计数）。
// 大目录逐项创建或 unlink 会持续产生目录 NOTE_WRITE，若每次都全量重扫既浪费 I/O，
// 又会让列表在操作中途反复抖动；操作结束后由最终一次静默刷新统一校准。
func (s *AppState) holdWatchDir(dir string) {
	if dir == "" {
		return
	}
	clean := platform.CleanPath(dir)
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	if s.watchHolds == nil {
		s.watchHolds = make(map[string]int, 2)
	}
	s.watchHolds[clean]++
	// 丢弃删除开始前已排队、尚未触发的刷新，避免删除刚启动就被旧事件刷一遍
	if st := s.watchTimers[clean]; st != nil {
		if st.timer != nil {
			st.timer.Stop()
		}
		delete(s.watchTimers, clean)
	}
}

// releaseWatchDir 释放 holdWatchDir 的引用计数；归零后恢复该目录的监听刷新。
func (s *AppState) releaseWatchDir(dir string) {
	if dir == "" {
		return
	}
	clean := platform.CleanPath(dir)
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	if n := s.watchHolds[clean]; n > 1 {
		s.watchHolds[clean] = n - 1
	} else {
		delete(s.watchHolds, clean)
	}
}

// watchDirHeld 报告指定目录当前是否被永久删除持有（暂停监听刷新）。
func (s *AppState) watchDirHeld(dir string) bool {
	s.watchMu.Lock()
	held := s.watchHolds[dir] > 0
	s.watchMu.Unlock()
	return held
}

// syncWatchedDirs 将当前激活标签页的可见面板路径同步给底层目录监听器（最多 2 个目录，去重且跳过虚拟路径）。
// 必须在主线程调用（所有变更 ActiveTab / Panes / Pane.Path 的方法均在主线程）。
func (s *AppState) syncWatchedDirs() {
	tb := s.ActiveTab()
	var paths []string
	if tb != nil {
		paths = make([]string, 0, len(tb.Panes))
		for _, p := range tb.Panes {
			if p == nil || p.Path == "" || p.IsVirtual() {
				continue
			}
			paths = append(paths, p.Path)
		}
	}

	s.watchMu.Lock()
	w := s.dirWatcher
	if s.watchDirSizes == nil {
		s.watchDirSizes = make(map[string]int, 2)
	} else {
		clear(s.watchDirSizes)
	}
	if tb != nil {
		for _, p := range tb.Panes {
			if p == nil || p.Path == "" || p.IsVirtual() {
				continue
			}
			clean := platform.CleanPath(p.Path)
			if cur := len(p.Entries); cur > s.watchDirSizes[clean] {
				s.watchDirSizes[clean] = cur
			}
		}
	}
	// 停止并清理已离开目录的挂起防抖定时器，防止旧目录定时器继续唤醒 UI 或导致 map 持续增长。
	for dir, st := range s.watchTimers {
		if _, keep := s.watchDirSizes[dir]; !keep {
			if st.timer != nil {
				st.timer.Stop()
			}
			delete(s.watchTimers, dir)
		}
	}
	s.watchMu.Unlock()

	if w != nil {
		w.SetPaths(paths)
	}
}

// updateWatchedDirSize 在目录加载完成后刷新当前可见目录的条目规模，供大目录动态节流判断。
func (s *AppState) updateWatchedDirSize(dir string, count int) {
	if dir == "" {
		return
	}
	clean := platform.CleanPath(dir)
	s.watchMu.Lock()
	if s.watchDirSizes != nil {
		if _, ok := s.watchDirSizes[clean]; ok {
			s.watchDirSizes[clean] = count
		}
	}
	s.watchMu.Unlock()
}

// handleDirWatchEvent 在底层监听器后台 goroutine 中被调用：
// 按窗口前后台状态与目录规模计算防抖 + 最大节流延迟，把高频写入洪峰合并为克制的静默刷新信号。
func (s *AppState) handleDirWatchEvent(ev platform.DirWatchEvent) {
	dir := platform.CleanPath(ev.Dir)
	if dir == "" {
		return
	}

	s.watchMu.Lock()
	if s.dirWatcher == nil {
		s.watchMu.Unlock()
		return
	}
	// 永久删除持有该目录期间跳过普通写入事件的定时器重建与 UI 唤醒，待删除结束后统一校准；
	// 若目录自身被移除（ev.Removed）则仍正常放行以便及时回退父目录。
	if !ev.Removed && s.watchHolds[dir] > 0 {
		s.watchMu.Unlock()
		return
	}
	policy := s.watchPolicy
	if policy.largeDirThreshold <= 0 {
		policy = defaultWatchPolicy()
	}

	var debounce, maxInterval time.Duration
	if ev.Removed {
		debounce = policy.debounceRemoved
		maxInterval = policy.debounceRemoved
	} else if s.watchDirSizes[dir] >= policy.largeDirThreshold {
		debounce = policy.debounceLarge
		maxInterval = policy.throttleLarge
	} else if !s.windowActive {
		debounce = policy.debounceUnfocused
		maxInterval = policy.throttleUnfocused
	} else {
		debounce = policy.debounceFocused
		maxInterval = policy.throttleFocused
	}

	now := time.Now()
	st := s.watchTimers[dir]
	if st == nil {
		st = &watchTimerState{}
		s.watchTimers[dir] = st
	}
	if ev.Removed {
		st.removed = true
	}
	if st.firstEventAt.IsZero() {
		st.firstEventAt = now
	}

	delay := debounce
	if maxInterval > 0 {
		remaining := maxInterval - now.Sub(st.firstEventAt)
		if remaining < 0 {
			remaining = 0
		}
		if remaining < delay {
			delay = remaining
		}
	}

	if st.timer != nil {
		st.timer.Stop()
	}
	st.gen++
	gen := st.gen
	st.timer = time.AfterFunc(delay, func() {
		s.fireWatchRefresh(dir, gen)
	})
	s.watchMu.Unlock()
}

func (s *AppState) fireWatchRefresh(dir string, gen uint64) {
	s.watchMu.Lock()
	if s.dirWatcher == nil {
		s.watchMu.Unlock()
		return
	}
	st := s.watchTimers[dir]
	if st == nil || st.gen != gen {
		// 已被新事件覆盖或离开目录时主动取消，跳过本次过期回调
		s.watchMu.Unlock()
		return
	}
	removed := st.removed
	delete(s.watchTimers, dir)
	s.watchMu.Unlock()

	s.asyncMu.Lock()
	// 队列内对同一目录去重并合并 removed 标记，避免多帧未消费时堆积重复刷新请求
	merged := false
	for i := range s.pendingWatch {
		if s.pendingWatch[i].dir == dir {
			if removed {
				s.pendingWatch[i].removed = true
			}
			merged = true
			break
		}
	}
	if !merged {
		s.pendingWatch = append(s.pendingWatch, watchRefreshEvent{dir: dir, removed: removed})
	}
	wake := s.onWake
	s.asyncMu.Unlock()

	if wake != nil {
		wake()
	}
}

// RefreshVisibleSilent 对当前激活标签页中的可见面板（单栏 1 个、双栏 2 个）执行带冷却的静默后台刷新。
// 用于窗口从后台切回前台或切换标签页时，补齐后台标签变更、网络盘及 macOS 原地覆写文件属性的变化。
func (s *AppState) RefreshVisibleSilent() {
	tb := s.ActiveTab()
	if tb == nil {
		return
	}
	cooldown := s.watchPolicy.focusCooldown
	if cooldown < 0 {
		cooldown = 0
	}
	now := time.Now()
	for _, p := range tb.Panes {
		if p == nil || p.Path == "" || p.Loading {
			continue
		}
		if cooldown > 0 && !p.lastLoadedAt.IsZero() && now.Sub(p.lastLoadedAt) < cooldown {
			continue
		}
		s.triggerSilentLoad(p)
	}
}

// triggerSilentLoad 在后台静默校验指定面板目录：
// - 不置 Loading=true、不清空旧列表，界面零闪烁；
// - 若已有静默加载在途，仅记下 silentRescan 并在完成后自动合并补刷一次，绝不反复取消导致饥饿；
// - 与用户主动导航共享 loadSeq 校验，一旦用户在途切目录则过期结果自动丢弃。
func (s *AppState) triggerSilentLoad(p *PaneState) {
	if p == nil || p.Path == "" || p.Loading {
		return
	}
	if p.silentLoading {
		p.silentRescan = true
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancelSilent = cancel
	p.silentLoading = true
	p.silentRescan = false

	paneID := p.ID
	seq := p.loadSeq
	targetPath := p.Path
	showHidden := s.ShowHidden
	foldersFirst := s.FoldersFirst
	query := p.SearchQuery
	sortBy := p.SortBy
	sortAsc := p.SortAsc
	isRecent := platform.IsRecentPath(targetPath)
	homeDir := s.HomeDir
	var recentSnap []RecentItem
	if isRecent {
		recentSnap = s.RecentSnapshot()
		showHidden = true
		foldersFirst = false
	}

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		var (
			entries []fsops.Entry
			err     error
		)
		if isRecent {
			entries, err = loadRecentEntries(ctx, recentSnap, homeDir)
		} else {
			entries, err = fsops.ReadDir(ctx, targetPath)
		}
		if errors.Is(err, context.Canceled) {
			return
		}
		var visible []fsops.Entry
		var subdirs []fsops.Subdir
		var unfiltered int
		var volKey string
		var fallbackDir string
		if err == nil {
			visible, unfiltered = fsops.FilterAndSortInto(nil, entries, showHidden, query, sortBy, sortAsc, foldersFirst)
			if !isRecent {
				subdirs = fsops.CollectSubdirs(entries)
				volKey = platform.VolumeKey(targetPath)
			}
		} else if errors.Is(err, os.ErrNotExist) && !platform.IsVirtualPath(targetPath) {
			// 在后台 goroutine 提前探测最近可用的父目录，避免主线程 DrainAsync 执行任何磁盘 Stat
			fallbackDir = nearestExistingAncestor(targetPath)
		}

		s.asyncMu.Lock()
		s.pending = append(s.pending, loadResult{
			paneID:       paneID,
			seq:          seq,
			silent:       true,
			path:         targetPath,
			showHidden:   showHidden,
			foldersFirst: foldersFirst,
			query:        query,
			sortBy:       sortBy,
			sortAsc:      sortAsc,
			entries:      entries,
			visible:      visible,
			subdirs:      subdirs,
			unfiltered:   unfiltered,
			volKey:       volKey,
			fallbackDir:  fallbackDir,
			err:          err,
		})
		wake := s.onWake
		s.asyncMu.Unlock()

		if wake != nil {
			wake()
		}
	}()
}

// applySilentLoadResult 在主线程落地一次静默目录校验结果，返回 true 表示可视状态发生了实际变化。
func (s *AppState) applySilentLoadResult(p *PaneState, res loadResult) bool {
	p.silentLoading = false
	p.cancelSilent = nil

	// 若期间发生过主动导航或显式刷新，直接丢弃过期静默结果
	if p.loadSeq != res.seq || p.Path != res.path {
		p.silentRescan = false
		return false
	}

	// 用户正在行内重命名时暂缓替换快照，避免输入框失焦或行位抖动；退出重命名时立即补刷落地
	if p.RenamingPath != "" {
		cp := res
		p.deferredSilent = &cp
		return false
	}

	needRescan := p.silentRescan
	p.silentRescan = false

	changed := s.commitSilentSnapshot(p, res)

	// 若静默扫描在途又收到了新变更事件且目录未回退，补发一次合并校验（走防抖而非立刻狂扫）
	if needRescan && p.Path == res.path && !p.Loading {
		s.scheduleSilentFollowUp(p.Path)
	}
	return changed
}

func (s *AppState) commitSilentSnapshot(p *PaneState, res loadResult) bool {
	if res.err != nil {
		// 目录本身被外部删除或移走：自动回退到后台探测好的最近父目录并给出轻量提示
		if errors.Is(res.err, os.ErrNotExist) && !p.IsVirtual() {
			if fallback := res.fallbackDir; fallback != "" && fallback != p.Path {
				s.pushToast(
					i18n.T(s.Lang, i18n.ToastDirRemoved),
					fmt.Sprintf(i18n.T(s.Lang, i18n.ToastDirRemovedFallback), filepath.Base(fallback)),
					false,
				)
				s.navigatePane(p, fallback)
				return true
			}
			p.Entries = nil
			p.Visible = nil
			p.Subdirs = nil
			p.UnfilteredCount = 0
			p.ErrMsg = res.err.Error()
			p.ErrIsPermission = false
			p.ErrNotExist = true
			p.Version++
			return true
		}
		// 权限拒绝或当前本就处于空/错误态时更新错误信息；其他瞬时错误保留现有快照不破坏浏览
		isPerm := os.IsPermission(res.err) || errors.Is(res.err, os.ErrPermission)
		if isPerm || len(p.Entries) == 0 || p.ErrMsg != "" {
			if p.ErrMsg == res.err.Error() && p.ErrIsPermission == isPerm && len(p.Visible) == 0 {
				return false
			}
			p.Entries = nil
			p.Visible = nil
			p.Subdirs = nil
			p.UnfilteredCount = 0
			p.ErrMsg = res.err.Error()
			p.ErrIsPermission = isPerm
			p.ErrNotExist = false
			p.Version++
			return true
		}
		return false
	}

	p.lastLoadedAt = time.Now()
	s.updateWatchedDirSize(p.Path, len(res.entries))

	nextVisible := res.visible
	nextUnfiltered := res.unfiltered
	wantShowHidden := s.ShowHidden
	wantFoldersFirst := s.FoldersFirst
	if p.IsRecent() {
		wantShowHidden = true
		wantFoldersFirst = false
	}
	if res.showHidden != wantShowHidden ||
		res.foldersFirst != wantFoldersFirst ||
		res.query != p.SearchQuery ||
		res.sortBy != p.SortBy ||
		res.sortAsc != p.SortAsc {
		nextVisible, nextUnfiltered = fsops.FilterAndSortInto(nil, res.entries, wantShowHidden, p.SearchQuery, p.SortBy, p.SortAsc, wantFoldersFirst)
	}

	// 可视列表、过滤总数、直属子目录与错误态完全一致：静默更新底层 Entries（以防隐藏文件变动）并跳过 Version 递增与重绘；
	// 若存在待定位目标（例如同名替换恰好大小与秒级修改时间相同），仍需消费 PendingSelect/Rename 确保高亮生效。
	if p.ErrMsg == "" &&
		!p.ErrIsPermission &&
		p.UnfilteredCount == nextUnfiltered &&
		p.VolumeKey == res.volKey &&
		visibleEntriesEqual(p.Visible, nextVisible) &&
		subdirsEqual(p.Subdirs, res.subdirs) {
		p.Entries = res.entries
		if p.PendingSelectPath != "" || len(p.PendingSelectPaths) > 0 || p.PendingRenamePath != "" {
			s.applyPendingFocus(p)
			if len(p.SelectSyncPaths) > 0 || p.FocusRename {
				p.Version++
				return true
			}
		}
		return false
	}

	// 记录当前主选中条目的路径，快照替换后按路径重定位 SelectedRow，避免新文件插入上方导致选中行漂移
	var prevSelectedPath string
	if p.SelectedRow >= 0 && p.SelectedRow < len(p.Visible) {
		prevSelectedPath = p.Visible[p.SelectedRow].Path
	}

	p.ErrMsg = ""
	p.ErrIsPermission = false
	p.ErrNotExist = false
	p.LastGoodPath = p.Path
	p.Entries = res.entries
	p.Visible = nextVisible
	p.Subdirs = res.subdirs
	p.UnfilteredCount = nextUnfiltered
	p.VolumeKey = res.volKey

	if prevSelectedPath != "" {
		p.SelectedRow = indexOfEntryPath(p.Visible, prevSelectedPath)
	} else if p.SelectedRow >= len(p.Visible) {
		p.SelectedRow = len(p.Visible) - 1
	}

	if p.EditingPath {
		split, base, dir := pathSuggestTarget(p)
		if dir == p.Path {
			p.SuggestDir = base
			p.Suggestions = fsops.FilterSubdirs(p.Subdirs, strings.ToLower(split.prefix), true, maxPathSuggestions)
		}
	}
	s.applyPendingFocus(p)
	p.Version++
	return true
}

// flushDeferredSilent 在退出行内重命名时立即应用期间暂存的静默刷新结果。
func (s *AppState) flushDeferredSilent(p *PaneState) {
	if p == nil || p.RenamingPath != "" || p.deferredSilent == nil {
		return
	}
	res := *p.deferredSilent
	p.deferredSilent = nil
	if p.loadSeq != res.seq || p.Path != res.path {
		return
	}
	s.commitSilentSnapshot(p, res)
	if p.silentRescan && p.Path == res.path && !p.Loading {
		p.silentRescan = false
		s.triggerSilentLoad(p)
	}
}

func (s *AppState) scheduleSilentFollowUp(dir string) {
	s.watchMu.Lock()
	hasWatcher := s.dirWatcher != nil
	s.watchMu.Unlock()
	if hasWatcher {
		s.handleDirWatchEvent(platform.DirWatchEvent{Dir: dir})
		return
	}
	// 无监听器时直接补刷一次即可
	for _, tb := range s.Tabs {
		for _, p := range tb.Panes {
			if p != nil && platform.CleanPath(p.Path) == platform.CleanPath(dir) {
				s.triggerSilentLoad(p)
			}
		}
	}
}

func (s *AppState) drainWatchEvents(events []watchRefreshEvent) bool {
	if len(events) == 0 {
		return false
	}
	tb := s.ActiveTab()
	if tb == nil {
		return false
	}
	triggered := false
	for _, ev := range events {
		// 该目录正被永久删除持有：跳过监听刷新，由删除结束时的最终刷新统一校准
		if s.watchDirHeld(ev.dir) {
			continue
		}
		for _, p := range tb.Panes {
			if p == nil || p.IsVirtual() {
				continue
			}
			if platform.CleanPath(p.Path) != ev.dir {
				continue
			}
			if ev.removed && !p.Loading {
				// 目录自身被移除：绕过冷却直接验证并回退父目录
				s.triggerSilentLoad(p)
				triggered = true
				continue
			}
			s.triggerSilentLoad(p)
			triggered = true
		}
	}
	return triggered
}

func nearestExistingAncestor(dir string) string {
	cur := filepath.Clean(dir)
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			if info, err := os.Stat(cur); err == nil && info.IsDir() {
				return cur
			}
			return ""
		}
		if info, err := os.Stat(parent); err == nil && info.IsDir() {
			return parent
		}
		cur = parent
	}
}

func indexOfEntryPath(entries []fsops.Entry, target string) int {
	for i := range entries {
		if entries[i].Path == target {
			return i
		}
	}
	return -1
}

func visibleEntriesEqual(a, b []fsops.Entry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		ea, eb := &a[i], &b[i]
		if ea.Path != eb.Path ||
			ea.Name != eb.Name ||
			ea.Size != eb.Size ||
			ea.ModTime != eb.ModTime ||
			ea.IsDir != eb.IsDir ||
			ea.Hidden != eb.Hidden ||
			ea.Kind != eb.Kind {
			return false
		}
	}
	return true
}

func subdirsEqual(a, b []fsops.Subdir) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || a[i].Hidden != b[i].Hidden {
			return false
		}
	}
	return true
}
