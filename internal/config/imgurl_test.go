package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"zfm/internal/imgurl"
)

func TestImgURLConfigLoadSaveAndQuarantine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "imgurl.json")

	// 文件不存在时返回默认关闭配置且不报错。
	cfg, err := LoadImgURL(path)
	if err != nil {
		t.Fatalf("LoadImgURL missing file error: %v", err)
	}
	if cfg.Enabled || cfg.Token != "" || cfg.CopyFormat != imgurl.CopyFormatURL {
		t.Fatalf("unexpected default config: %+v", cfg)
	}

	want := imgurl.Config{
		Enabled:   true,
		Token:     "sk-plain-token-123",
		AlbumID:   9,
		AlbumName: "博客",
		Albums: []imgurl.Album{
			{ID: 1, Name: "默认"},
			{ID: 9, Name: "博客"},
		},
		Compress:   true,
		Dedup:      true,
		CopyFormat: imgurl.CopyFormatMarkdown,
	}
	if err := SaveImgURL(path, want); err != nil {
		t.Fatalf("SaveImgURL: %v", err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat imgurl.json: %v", err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("expected imgurl.json perm 0600, got %o", mode)
		}
	}

	got, err := LoadImgURL(path)
	if err != nil {
		t.Fatalf("LoadImgURL roundtrip: %v", err)
	}
	if got.Enabled != want.Enabled || got.Token != want.Token || got.AlbumID != want.AlbumID ||
		got.AlbumName != want.AlbumName || got.Compress != want.Compress || got.Dedup != want.Dedup ||
		got.CopyFormat != want.CopyFormat || len(got.Albums) != 2 {
		t.Fatalf("roundtrip mismatch: got %+v want %+v", got, want)
	}

	// 损坏 JSON：返回错误并支持改名隔离为 .bad。
	if err := os.WriteFile(path, []byte("{broken json"), 0o600); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}
	if _, err := LoadImgURL(path); err == nil {
		t.Fatal("expected error for corrupt imgurl.json")
	}
	if err := QuarantineImgURL(path); err != nil {
		t.Fatalf("QuarantineImgURL: %v", err)
	}
	if _, err := os.Stat(path + ".bad"); err != nil {
		t.Fatalf("expected quarantined .bad file: %v", err)
	}
}
