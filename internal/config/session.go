package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"zfm/internal/core"
)

// SessionVersion 是 session.json 的结构版本，便于后续演进时兼容旧快照。
const SessionVersion = 1

type sessionTabJSON struct {
	Panes      []string `json:"panes"`
	ActivePane int      `json:"active_pane,omitempty"`
}

type sessionFile struct {
	Version   int              `json:"version"`
	ActiveTab int              `json:"active_tab"`
	Tabs      []sessionTabJSON `json:"tabs"`
}

// LoadSession 读取上次关闭前保存的标签页会话快照。
// 文件不存在视为“暂无历史会话”，返回空快照且不报错；JSON 损坏时返回错误，由入口层记日志后按默认单标签启动。
func LoadSession(path string) (core.TabSession, error) {
	if path == "" {
		return core.TabSession{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return core.TabSession{}, nil
		}
		return core.TabSession{}, err
	}
	var f sessionFile
	if err := json.Unmarshal(data, &f); err != nil {
		return core.TabSession{}, fmt.Errorf("parse session: %w", err)
	}
	return sanitizeSession(f), nil
}

// SaveSession 以原子写入方式持久化标签页会话快照；空会话直接清理旧文件，避免残留陈旧路径。
func SaveSession(path string, sess core.TabSession) error {
	if path == "" {
		return nil
	}
	raw := sessionFile{
		Version:   SessionVersion,
		ActiveTab: sess.ActiveTab,
		Tabs:      make([]sessionTabJSON, 0, len(sess.Tabs)),
	}
	for _, tb := range sess.Tabs {
		raw.Tabs = append(raw.Tabs, sessionTabJSON{
			Panes:      tb.Panes,
			ActivePane: tb.ActivePane,
		})
	}
	clean := sanitizeSession(raw)
	if len(clean.Tabs) == 0 {
		return RemoveSession(path)
	}

	out := sessionFile{
		Version:   SessionVersion,
		ActiveTab: clean.ActiveTab,
		Tabs:      make([]sessionTabJSON, 0, len(clean.Tabs)),
	}
	for _, tb := range clean.Tabs {
		out.Tabs = append(out.Tabs, sessionTabJSON{
			Panes:      tb.Panes,
			ActivePane: tb.ActivePane,
		})
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

// RemoveSession 删除本地会话快照文件（关闭「恢复上次打开的标签页」开关时清理隐私残留）；文件不存在视为成功。
func RemoveSession(path string) error {
	if path == "" {
		return nil
	}
	err := os.Remove(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// sanitizeSession 过滤空路径、限制标签页/分栏数量上限，并同步修正 ActiveTab 与 ActivePane 索引。
func sanitizeSession(f sessionFile) core.TabSession {
	if len(f.Tabs) == 0 {
		return core.TabSession{}
	}
	tabs := make([]core.SessionTab, 0, min(len(f.Tabs), core.MaxSessionTabs))
	activeTab := 0
	for i, raw := range f.Tabs {
		if len(tabs) >= core.MaxSessionTabs {
			break
		}
		panes := make([]string, 0, min(len(raw.Panes), 2))
		for _, p := range raw.Panes {
			trimmed := strings.TrimSpace(p)
			if trimmed == "" {
				continue
			}
			panes = append(panes, trimmed)
			if len(panes) == 2 {
				break
			}
		}
		if len(panes) == 0 {
			continue
		}
		activePane := raw.ActivePane
		if activePane < 0 || activePane >= len(panes) {
			activePane = 0
		}
		if i == f.ActiveTab {
			activeTab = len(tabs)
		}
		tabs = append(tabs, core.SessionTab{
			Panes:      panes,
			ActivePane: activePane,
		})
	}
	if len(tabs) == 0 {
		return core.TabSession{}
	}
	if activeTab < 0 || activeTab >= len(tabs) {
		activeTab = 0
	}
	return core.TabSession{
		Tabs:      tabs,
		ActiveTab: activeTab,
	}
}
