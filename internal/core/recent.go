package core

import (
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// MaxRecentItems 是「最近打开」保留的最大文件记录数（LRU 淘汰最旧记录）。
const MaxRecentItems = 100

// RecentItem 表示一条已持久化的最近打开文件记录。
type RecentItem struct {
	Path     string // 规范化后的本地绝对路径
	OpenedAt int64  // 最近一次打开的 Unix 秒时间戳
}

// SetOnRecentChange 注册「最近打开」变更回调，供入口层异步防抖/合并落盘到 recent.json。
func (s *AppState) SetOnRecentChange(fn func()) {
	s.onRecentChange = fn
}

func (s *AppState) notifyRecentChange() {
	if s.onRecentChange != nil {
		s.onRecentChange()
	}
}

// SetRecentItems 用启动时加载的历史列表初始化内存状态（去重、裁剪、过滤虚拟与非绝对路径，不触发写盘回调）。
func (s *AppState) SetRecentItems(items []RecentItem) {
	if len(items) == 0 {
		s.recentItems = nil
		return
	}
	seen := make(map[string]struct{}, min(len(items), MaxRecentItems))
	out := make([]RecentItem, 0, min(len(items), MaxRecentItems))
	for _, it := range items {
		clean, ok := normalizeRecentFilePath(it.Path)
		if !ok {
			continue
		}
		key := recentPathKey(clean)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, RecentItem{
			Path:     clean,
			OpenedAt: it.OpenedAt,
		})
		if len(out) >= MaxRecentItems {
			break
		}
	}
	s.recentItems = out
}

// RecentSnapshot 返回当前「最近打开」列表的只读浅拷贝，供入口层安全传递给后台落盘协程。
func (s *AppState) RecentSnapshot() []RecentItem {
	if len(s.recentItems) == 0 {
		return nil
	}
	return slices.Clone(s.recentItems)
}

// RecentCount 返回当前持久化的「最近打开」条目总数（含暂时离线卷上的记录）。
func (s *AppState) RecentCount() int {
	return len(s.recentItems)
}

// RecordRecentFile 将一次文件打开记录置顶到「最近打开」（仅记录本地绝对文件路径，自动去重并截断到 MaxRecentItems）。
// 废纸篓内文件与虚拟路径会被静默忽略；若当前有面板正打开「最近打开」视图，会同步触发一次轻量静默刷新。
func (s *AppState) RecordRecentFile(path string) bool {
	clean, ok := normalizeRecentFilePath(path)
	if !ok {
		return false
	}
	now := time.Now().Unix()
	if s.recentNow != nil {
		now = s.recentNow().Unix()
	}
	key := recentPathKey(clean)

	// 查找是否已存在；存在则就地移除再置顶，避免额外分配。
	for i := range s.recentItems {
		if recentPathKey(s.recentItems[i].Path) == key {
			copy(s.recentItems[1:i+1], s.recentItems[:i])
			s.recentItems[0] = RecentItem{Path: clean, OpenedAt: now}
			s.notifyRecentChange()
			s.refreshRecentPanes(true)
			return true
		}
	}

	if len(s.recentItems) >= MaxRecentItems {
		copy(s.recentItems[1:], s.recentItems[:MaxRecentItems-1])
		s.recentItems[0] = RecentItem{Path: clean, OpenedAt: now}
	} else {
		s.recentItems = append(s.recentItems, RecentItem{})
		copy(s.recentItems[1:], s.recentItems[:len(s.recentItems)-1])
		s.recentItems[0] = RecentItem{Path: clean, OpenedAt: now}
	}

	s.notifyRecentChange()
	s.refreshRecentPanes(true)
	return true
}

// RemoveRecentPaths 从「最近打开」中移除指定路径记录（不触碰磁盘文件），供右键「从最近打开中移除」使用。
func (s *AppState) RemoveRecentPaths(paths []string) int {
	removed := s.removeRecentInternal(paths, false)
	if removed > 0 {
		s.pushToast(i18n.T(s.Lang, i18n.ToastRecentRemoved), "", false)
	}
	return removed
}

// removeRecentByDeletedPaths 在文件或目录被移入回收站/永久删除后同步清理对应历史记录（支持目录前缀级联清理）。
func (s *AppState) removeRecentByDeletedPaths(paths []string) int {
	return s.removeRecentInternal(paths, true)
}

func (s *AppState) removeRecentInternal(paths []string, cascadeDir bool) int {
	if len(paths) == 0 || len(s.recentItems) == 0 {
		return 0
	}
	exact := make(map[string]struct{}, len(paths))
	var prefixes []string
	sep := string(filepath.Separator)
	for _, raw := range paths {
		clean := platform.CleanPath(raw)
		if clean == "" || platform.IsVirtualPath(clean) {
			continue
		}
		key := recentPathKey(clean)
		exact[key] = struct{}{}
		if cascadeDir {
			p := key
			if !strings.HasSuffix(p, sep) {
				p += sep
			}
			prefixes = append(prefixes, p)
		}
	}
	if len(exact) == 0 {
		return 0
	}

	kept := s.recentItems[:0]
	removed := 0
	for _, it := range s.recentItems {
		k := recentPathKey(it.Path)
		drop := false
		if _, ok := exact[k]; ok {
			drop = true
		} else if cascadeDir {
			for _, pre := range prefixes {
				if strings.HasPrefix(k, pre) {
					drop = true
					break
				}
			}
		}
		if drop {
			removed++
			continue
		}
		kept = append(kept, it)
	}
	if removed == 0 {
		return 0
	}
	clear(s.recentItems[len(kept):])
	s.recentItems = kept
	s.notifyRecentChange()
	s.refreshRecentPanes(true)
	return removed
}

// ClearRecent 清空全部「最近打开」记录并刷新所有已打开的最近打开面板。
func (s *AppState) ClearRecent() {
	if len(s.recentItems) == 0 {
		return
	}
	s.recentItems = nil
	s.notifyRecentChange()
	s.refreshRecentPanes(false)
	s.pushToast(i18n.T(s.Lang, i18n.ToastRecentCleared), "", false)
}

// RenameRecentPath 在文件或父目录被重命名/移动后，同步更新「最近打开」中受影响的路径记录。
func (s *AppState) RenameRecentPath(oldPath, newPath string) bool {
	if len(s.recentItems) == 0 {
		return false
	}
	oldClean := platform.CleanPath(oldPath)
	newClean, ok := normalizeRecentFilePath(newPath)
	if oldClean == "" || !ok {
		return false
	}
	oldKey := recentPathKey(oldClean)
	sep := string(filepath.Separator)
	oldPrefix := oldKey
	if !strings.HasSuffix(oldPrefix, sep) {
		oldPrefix += sep
	}

	changed := false
	seen := make(map[string]struct{}, len(s.recentItems))
	out := make([]RecentItem, 0, len(s.recentItems))
	for _, it := range s.recentItems {
		k := recentPathKey(it.Path)
		updated := it.Path
		if k == oldKey {
			updated = newClean
			changed = true
		} else if strings.HasPrefix(k, oldPrefix) {
			// 被重命名/移动的是祖先目录：按原始相对后缀重写子文件路径
			rel := it.Path[len(oldClean):]
			updated = platform.CleanPath(newClean + rel)
			changed = true
		}
		uk := recentPathKey(updated)
		if _, dup := seen[uk]; dup {
			changed = true
			continue
		}
		seen[uk] = struct{}{}
		out = append(out, RecentItem{Path: updated, OpenedAt: it.OpenedAt})
	}
	if !changed {
		return false
	}
	s.recentItems = out
	s.notifyRecentChange()
	s.refreshRecentPanes(true)
	return true
}

// RevealInFolder 在当前面板跳转到目标文件所在父目录，并自动选中滚入该文件。
func (s *AppState) RevealInFolder(filePath string) {
	clean := platform.CleanPath(filePath)
	if clean == "" || platform.IsVirtualPath(clean) {
		return
	}
	dir := filepath.Dir(clean)
	if dir == "" || dir == clean {
		return
	}
	p := s.ActivePane()
	if p == nil {
		return
	}
	p.PendingSelectPath = clean
	p.PendingSelectPaths = nil
	if p.Path == dir && !p.Loading && len(p.Visible) > 0 {
		s.applyPendingFocus(p)
		return
	}
	s.navigatePane(p, dir)
}

// refreshRecentPanes 刷新所有正停留在「最近打开」虚拟视图的面板。
// silent=true 时优先走静默刷新避免列表闪烁；尚未加载完的面板则直接触发完整加载。
func (s *AppState) refreshRecentPanes(silent bool) {
	for _, tb := range s.Tabs {
		for _, p := range tb.Panes {
			if p == nil || !p.IsRecent() {
				continue
			}
			if silent && !p.Loading && len(p.Entries) > 0 {
				s.triggerSilentLoad(p)
			} else {
				s.triggerLoad(p)
			}
		}
	}
}

// normalizeRecentFilePath 校验并规范化可进入「最近打开」的文件路径：
// 必须是非空、本地绝对路径，且不能是虚拟路径或系统废纸篓内文件。
func normalizeRecentFilePath(raw string) (string, bool) {
	clean := platform.CleanPath(raw)
	if clean == "" || platform.IsVirtualPath(clean) || !filepath.IsAbs(clean) {
		return "", false
	}
	if platform.IsTrashPath(clean) || inSystemTrash(clean) {
		return "", false
	}
	return clean, true
}

// recentPathKey 返回用于去重/匹配的路径键：Windows 下路径大小写不敏感，其它平台保持原样。
func recentPathKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

// loadRecentEntries 在后台 goroutine 中批量 Stat 最近打开的文件快照，跳过不存在或已变为目录的条目。
// 每次探测前检查 ctx 取消信号，保证快速切换视图时能及时退出。
func loadRecentEntries(ctx context.Context, items []RecentItem, homeDir string) ([]fsops.Entry, error) {
	if len(items) == 0 {
		return nil, nil
	}
	entries := make([]fsops.Entry, 0, len(items))
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if entry, ok := fsops.StatFileEntry(it.Path, it.OpenedAt, homeDir); ok {
			entries = append(entries, entry)
		}
	}
	return entries, nil
}
