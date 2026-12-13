package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"zfm/internal/imgurl"
)

// ImgURLVersion 是 imgurl.json 的结构版本号，便于后续字段平滑演进。
const ImgURLVersion = 1

type imgURLFile struct {
	Version    int               `json:"version"`
	Enabled    bool              `json:"enabled"`
	Token      string            `json:"token"`
	AlbumID    int               `json:"album_id"`
	AlbumName  string            `json:"album_name,omitempty"`
	Albums     []imgurl.Album    `json:"albums,omitempty"`
	Compress   bool              `json:"compress"`
	Dedup      bool              `json:"dedup"`
	CopyFormat imgurl.CopyFormat `json:"copy_format"`
}

// LoadImgURL 从独立文件读取 ImgURL 图床配置。
// 文件不存在视为从未配置，返回默认关闭配置且不报错；JSON 损坏时返回错误，由入口层隔离备份后回退默认。
func LoadImgURL(path string) (imgurl.Config, error) {
	def := imgurl.DefaultConfig()
	if path == "" {
		return def, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return def, nil
		}
		return def, err
	}
	var f imgURLFile
	if err := json.Unmarshal(data, &f); err != nil {
		return def, fmt.Errorf("parse imgurl config: %w", err)
	}
	cfg := imgurl.Config{
		Enabled:    f.Enabled,
		Token:      f.Token,
		AlbumID:    f.AlbumID,
		AlbumName:  f.AlbumName,
		Albums:     f.Albums,
		Compress:   f.Compress,
		Dedup:      f.Dedup,
		CopyFormat: f.CopyFormat,
	}
	return cfg.Normalize(), nil
}

// SaveImgURL 以原子写入方式保存 ImgURL 图床配置（明文 Token，仅限当前用户读写 0600）。
// path 为空时静默跳过（无头测试或未解析到配置目录）。
func SaveImgURL(path string, cfg imgurl.Config) error {
	if path == "" {
		return nil
	}
	norm := cfg.Normalize()
	f := imgURLFile{
		Version:    ImgURLVersion,
		Enabled:    norm.Enabled,
		Token:      norm.Token,
		AlbumID:    norm.AlbumID,
		AlbumName:  norm.AlbumName,
		Albums:     norm.Albums,
		Compress:   norm.Compress,
		Dedup:      norm.Dedup,
		CopyFormat: norm.CopyFormat,
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomicMode(path, data, 0o600)
}

// QuarantineImgURL 将损坏无法解析的 imgurl.json 改名备份为 .bad，避免启动后静默覆盖用户原始配置。
func QuarantineImgURL(path string) error {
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
