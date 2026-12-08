package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"zfm/internal/core"
)

// BookmarksVersion 是 bookmarks.json 的结构版本，字段增减时递增并保留读取旧版本的兼容分支。
const BookmarksVersion = 1

// bookmarkItemJSON 是收藏条目的磁盘结构。
// 只保存用户数据（路径、别名、颜色），不保存运行时探测出的 Missing 状态，避免文件越用越“陈旧”。
type bookmarkItemJSON struct {
	ID    string `json:"id,omitempty"`
	Path  string `json:"path"`
	Label string `json:"label,omitempty"`
	Color string `json:"color,omitempty"`
}

// bookmarksFile 是 bookmarks.json 的完整结构：items 的数组顺序即侧边栏显示顺序（拖拽排序直接重写它）。
type bookmarksFile struct {
	Version int                `json:"version"`
	Items   []bookmarkItemJSON `json:"items"`
}

// LoadBookmarks 从独立文件读取个人收藏。
// 文件不存在视为“从未收藏过”，返回空列表且不报错；JSON 损坏时返回错误，由入口层隔离坏文件后以空列表启动。
func LoadBookmarks(path string) ([]core.Bookmark, error) {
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
	var f bookmarksFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parse bookmarks: %w", err)
	}
	if len(f.Items) == 0 {
		return nil, nil
	}
	out := make([]core.Bookmark, 0, len(f.Items))
	for _, it := range f.Items {
		out = append(out, core.Bookmark{
			ID:    it.ID,
			Path:  it.Path,
			Label: it.Label,
			Color: core.ParseBookmarkColor(it.Color),
		})
	}
	return out, nil
}

// SaveBookmarks 以原子写入方式保存个人收藏；path 为空时静默跳过（无头测试或未解析到配置目录）。
func SaveBookmarks(path string, bookmarks []core.Bookmark) error {
	if path == "" {
		return nil
	}
	f := bookmarksFile{Version: BookmarksVersion, Items: make([]bookmarkItemJSON, 0, len(bookmarks))}
	for _, b := range bookmarks {
		// 路径为空属于损坏数据，直接丢弃，避免写回后反复触发同一问题。
		if b.Path == "" {
			continue
		}
		f.Items = append(f.Items, bookmarkItemJSON{
			ID:    b.ID,
			Path:  b.Path,
			Label: b.Label,
			Color: b.Color.String(),
		})
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

// QuarantineBookmarks 把无法解析的 bookmarks.json 改名备份（保留用户原始数据），
// 避免应用以空列表启动后又把坏文件覆盖掉，造成收藏永久丢失。
func QuarantineBookmarks(path string) error {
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
