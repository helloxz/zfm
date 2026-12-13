package core

import (
	"strings"

	"zfm/internal/fsops"
	"zfm/internal/platform"
)

// MaxSessionTabs 限制持久化和恢复的最大标签页数量，防止异常或被篡改的 session.json 在启动时创建海量标签。
const MaxSessionTabs = 50

// SessionTab 表示需要跨会话持久化的单个标签页布局（兼容单栏与左右双栏）。
type SessionTab struct {
	Panes      []string // 1 条为单栏，2 条为左右双栏
	ActivePane int      // 激活分栏索引（0 或 1）
}

// TabSession 表示一次关闭前的完整标签页会话快照。
type TabSession struct {
	Tabs      []SessionTab
	ActiveTab int // 激活标签页在 Tabs 中的索引
}

// SetOnSessionChange 注册标签页会话变更回调（新建/关闭/切换标签、导航、开关分栏、切换分栏等），
// 供入口层按开关状态防抖异步落盘到 session.json。
func (s *AppState) SetOnSessionChange(fn func()) {
	s.onSessionChange = fn
}

func (s *AppState) notifySessionChange() {
	if s.onSessionChange != nil {
		s.onSessionChange()
	}
}

// SetRestoreTabs 切换「启动时恢复上次打开的标签页」偏好开关，并触发全局偏好落盘。
func (s *AppState) SetRestoreTabs(on bool) {
	if s.RestoreTabs == on {
		return
	}
	s.RestoreTabs = on
	s.notifyPrefsChange()
}

// SessionSnapshot 在主线程提取当前全部标签页与分栏路径的只读快照，供入口层安全传递到后台协程写盘。
func (s *AppState) SessionSnapshot() TabSession {
	if len(s.Tabs) == 0 {
		return TabSession{}
	}
	tabs := make([]SessionTab, 0, min(len(s.Tabs), MaxSessionTabs))
	activeTab := 0
	for _, tb := range s.Tabs {
		if tb == nil || len(tb.Panes) == 0 {
			continue
		}
		panes := make([]string, 0, min(len(tb.Panes), 2))
		for _, p := range tb.Panes {
			if p == nil {
				continue
			}
			clean := strings.TrimSpace(p.Path)
			if clean == "" {
				continue
			}
			panes = append(panes, clean)
			if len(panes) == 2 {
				break
			}
		}
		if len(panes) == 0 {
			continue
		}
		activePane := tb.ActivePane
		if activePane < 0 || activePane >= len(panes) {
			activePane = 0
		}
		if tb.ID == s.ActiveTabID {
			activeTab = len(tabs)
		}
		tabs = append(tabs, SessionTab{
			Panes:      panes,
			ActivePane: activePane,
		})
		if len(tabs) >= MaxSessionTabs {
			break
		}
	}
	if len(tabs) == 0 {
		return TabSession{}
	}
	if activeTab < 0 || activeTab >= len(tabs) {
		activeTab = 0
	}
	return TabSession{
		Tabs:      tabs,
		ActiveTab: activeTab,
	}
}

// RestoreSession 用上次保存的会话快照替换当前标签页集合（启动阶段主线程调用）。
//   - 仅立即加载当前激活标签页的可见面板（1~2 个），其余后台标签页延迟到首次切入时再扫描磁盘，避免多标签启动 I/O 风暴；
//   - 恢复的面板标记 fallbackOnMissing：首次加载若发现目录已删除或卷已卸载，自动回退到最近存在的父目录或主目录；
//   - 若会话快照无有效标签页则返回 false，保持默认单标签不动。
func (s *AppState) RestoreSession(sess TabSession) bool {
	cleaned := make([]SessionTab, 0, min(len(sess.Tabs), MaxSessionTabs))
	rawToCleaned := make([]int, len(sess.Tabs))
	for i := range rawToCleaned {
		rawToCleaned[i] = -1
	}

	for i, st := range sess.Tabs {
		if len(cleaned) >= MaxSessionTabs {
			break
		}
		panes := make([]string, 0, min(len(st.Panes), 2))
		for _, rawPath := range st.Panes {
			p := platform.CleanPath(strings.TrimSpace(rawPath))
			if p == "" {
				continue
			}
			panes = append(panes, p)
			if len(panes) == 2 {
				break
			}
		}
		if len(panes) == 0 {
			continue
		}
		activePane := st.ActivePane
		if activePane < 0 || activePane >= len(panes) {
			activePane = 0
		}
		rawToCleaned[i] = len(cleaned)
		cleaned = append(cleaned, SessionTab{
			Panes:      panes,
			ActivePane: activePane,
		})
	}
	if len(cleaned) == 0 {
		return false
	}

	activeIdx := 0
	if sess.ActiveTab >= 0 && sess.ActiveTab < len(rawToCleaned) && rawToCleaned[sess.ActiveTab] >= 0 {
		activeIdx = rawToCleaned[sess.ActiveTab]
	}

	// 释放初始化阶段创建的默认标签页并取消其尚未完成的后台目录扫描，避免无效磁盘 I/O。
	for _, old := range s.Tabs {
		if old == nil {
			continue
		}
		for _, p := range old.Panes {
			if p != nil {
				p.dispose()
			}
		}
	}

	newTabs := make([]*Tab, 0, len(cleaned))
	for i, st := range cleaned {
		isActiveTab := i == activeIdx
		panes := make([]*PaneState, 0, len(st.Panes))
		for _, dir := range st.Panes {
			p := NewPaneState(s.nextPaneID, dir)
			s.nextPaneID++
			if p.IsRecent() {
				p.SortBy = fsops.SortModTime
				p.SortAsc = false
			} else {
				p.SortBy = s.SortBy
				p.SortAsc = s.SortAsc
			}
			p.fallbackOnMissing = true
			if !isActiveTab {
				p.deferredLoad = true
			}
			panes = append(panes, p)
		}
		tb := &Tab{
			ID:         s.nextTabID,
			Panes:      panes,
			ActivePane: st.ActivePane,
		}
		s.nextTabID++
		newTabs = append(newTabs, tb)
	}

	s.Tabs = newTabs
	s.ActiveTabID = newTabs[activeIdx].ID
	s.sessionRestored = true
	s.syncSidebarHighlight()
	s.syncWatchedDirs()

	for _, p := range newTabs[activeIdx].Panes {
		s.triggerLoad(p)
	}
	return true
}

// ensureActiveTabLoaded 在切换到新激活标签页后按需触发加载：
// 首次进入从会话恢复的后台标签页时走完整加载（展示加载态并在失效目录时自动回退）；
// 已加载过的标签页则沿用带冷却的后台静默校验。
func (s *AppState) ensureActiveTabLoaded() {
	tb := s.ActiveTab()
	if tb == nil {
		return
	}
	hasDeferred := false
	for _, p := range tb.Panes {
		if p != nil && p.deferredLoad {
			p.deferredLoad = false
			hasDeferred = true
			s.triggerLoad(p)
		}
	}
	if !hasDeferred {
		s.RefreshVisibleSilent()
	}
}
