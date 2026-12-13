package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"zfm/internal/core"
	"zfm/internal/platform"
)

// RecentVersion 是 recent.json 的结构版本，便于后续演进时兼容旧文件。
const RecentVersion = 1

type recentItemJSON struct {
	Path     string `json:"path"`
	OpenedAt int64  `json:"opened_at"`
}

type recentFile struct {
	Version int              `json:"version"`
	Items   []recentItemJSON `json:"items"`
}

// LoadRecent 从独立文件读取跨平台「最近打开」文件历史。
// 文件不存在视为“尚无历史记录”，返回空列表且不报错；JSON 损坏时返回错误，由入口层隔离坏文件后以空列表启动。
func LoadRecent(path string) ([]core.RecentItem, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var f recentFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parse recent: %w", err)
	}
	if len(f.Items) == 0 {
		return nil, nil
	}
	out := make([]core.RecentItem, 0, min(len(f.Items), core.MaxRecentItems))
	for _, it := range f.Items {
		clean := platform.CleanPath(strings.TrimSpace(it.Path))
		if clean == "" || platform.IsVirtualPath(clean) {
			continue
		}
		out = append(out, core.RecentItem{
			Path:     clean,
			OpenedAt: it.OpenedAt,
		})
		if len(out) >= core.MaxRecentItems {
			break
		}
	}
	return out, nil
}

// SaveRecent 以原子写入方式保存「最近打开」文件历史；path 为空时静默跳过（无头测试或未解析到数据目录）。
func SaveRecent(path string, items []core.RecentItem) error {
	if path == "" {
		return nil
	}
	capN := min(len(items), core.MaxRecentItems)
	f := recentFile{
		Version: RecentVersion,
		Items:   make([]recentItemJSON, 0, capN),
	}
	for _, it := range items {
		clean := platform.CleanPath(strings.TrimSpace(it.Path))
		if clean == "" || platform.IsVirtualPath(clean) {
			continue
		}
		f.Items = append(f.Items, recentItemJSON{
			Path:     clean,
			OpenedAt: it.OpenedAt,
		})
		if len(f.Items) >= core.MaxRecentItems {
			break
		}
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

// QuarantineRecent 把无法解析的 recent.json 改名备份为 .bad（保留原始文件），
// 避免应用以空列表启动后直接覆盖坏文件。
func QuarantineRecent(path string) error {
	if path == "" {
		return nil
	}
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	bad := path + ".bad"
	_ = os.Remove(bad)
	return os.Rename(path, bad)
}
