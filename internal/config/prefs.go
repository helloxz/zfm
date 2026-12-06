package config

import (
	"encoding/json"
	"os"
	"path/filepath"

	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

// Prefs 表示需要跨会话持久化的轻量用户偏好。
type Prefs struct {
	Theme      string `json:"theme"`       // "system" | "light" | "dark"
	Lang       string `json:"lang"`        // "zh" | "en"
	ViewMode   string `json:"view_mode"`   // "list" | "grid"
	ShowHidden bool   `json:"show_hidden"` // 是否显示隐藏文件
}

// DefaultPrefs 返回默认偏好配置。
func DefaultPrefs() Prefs {
	return Prefs{
		Theme:      "system",
		Lang:       "zh",
		ViewMode:   "list",
		ShowHidden: false,
	}
}

// DefaultPath 返回当前平台标准的偏好文件路径（macOS: ~/Library/Application Support/zfm/prefs.json，Windows: %AppData%\zfm\prefs.json）。
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "zfm", "prefs.json"), nil
}

// LoadFrom 从指定 JSON 文件读取偏好；文件不存在或格式损坏时静默回退到默认值，不阻塞启动。
func LoadFrom(path string) Prefs {
	def := DefaultPrefs()
	if path == "" {
		return def
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return def
	}
	var p Prefs
	if err := json.Unmarshal(data, &p); err != nil {
		return def
	}
	if p.Theme == "" {
		p.Theme = def.Theme
	}
	if p.Lang == "" {
		p.Lang = def.Lang
	}
	if p.ViewMode == "" {
		p.ViewMode = def.ViewMode
	}
	return p
}

// SaveTo 以“写临时文件 + 原子重命名”的方式保存偏好，防止异常退出导致配置文件损坏。
func SaveTo(path string, p Prefs) error {
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Apply 将已加载的偏好配置应用到 core.AppState。
func Apply(s *core.AppState, p Prefs) {
	if s == nil {
		return
	}
	switch p.Theme {
	case "light":
		s.ThemeMode = theme.ModeLight
	case "dark":
		s.ThemeMode = theme.ModeDark
	default:
		s.ThemeMode = theme.ModeSystem
	}

	if p.Lang == "en" {
		s.Lang = i18n.LangEN
	} else {
		s.Lang = i18n.LangZH
	}

	if p.ViewMode == "grid" {
		s.ViewMode = core.ViewGrid
	} else {
		s.ViewMode = core.ViewList
	}

	s.ShowHidden = p.ShowHidden
}

// Snapshot 从 core.AppState 提取当前偏好快照用于持久化保存。
func Snapshot(s *core.AppState) Prefs {
	p := DefaultPrefs()
	if s == nil {
		return p
	}
	switch s.ThemeMode {
	case theme.ModeLight:
		p.Theme = "light"
	case theme.ModeDark:
		p.Theme = "dark"
	default:
		p.Theme = "system"
	}

	if s.Lang == i18n.LangEN {
		p.Lang = "en"
	} else {
		p.Lang = "zh"
	}

	if s.ViewMode == core.ViewGrid {
		p.ViewMode = "grid"
	} else {
		p.ViewMode = "list"
	}

	p.ShowHidden = s.ShowHidden
	return p
}
