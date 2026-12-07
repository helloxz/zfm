//go:build !darwin && !windows

package platform

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// xdgUserDirKeys 将 XDG 用户目录变量名映射为应用内的已知文件夹标识。
var xdgUserDirKeys = map[string]KnownFolderID{
	"XDG_DESKTOP_DIR":   KnownFolderDesktop,
	"XDG_DOCUMENTS_DIR": KnownFolderDocuments,
	"XDG_DOWNLOAD_DIR":  KnownFolderDownloads,
	"XDG_PICTURES_DIR":  KnownFolderPictures,
	"XDG_MUSIC_DIR":     KnownFolderMusic,
	"XDG_VIDEOS_DIR":    KnownFolderMovies,
}

// listKnownFoldersPlatform 在其他类 Unix 系统上优先读取 XDG 用户目录配置
// （~/.config/user-dirs.dirs），未配置的项回退到主目录下的常规目录名探测。
func listKnownFoldersPlatform() []KnownFolder {
	home := HomeDir()
	xdg := readXDGUserDirs(filepath.Join(home, ".config", "user-dirs.dirs"))

	candidates := make([]KnownFolder, 0, len(homeKnownFolderCandidates))
	for _, cand := range homeKnownFolderCandidates {
		if path := xdg[cand.id]; path != "" {
			candidates = append(candidates, KnownFolder{ID: cand.id, Path: path})
			continue
		}
		if path, ok := firstExistingDirIn(home, cand.names); ok {
			candidates = append(candidates, KnownFolder{ID: cand.id, Path: path})
		}
	}
	return existingKnownFolders(candidates)
}

// readXDGUserDirs 解析 user-dirs.dirs 中的 XDG_*_DIR 配置（形如 XDG_DESKTOP_DIR="$HOME/Desktop"），
// 仅做轻量行解析，不引入外部依赖；文件不存在或格式异常时返回空映射。
func readXDGUserDirs(path string) map[KnownFolderID]string {
	out := make(map[KnownFolderID]string, len(xdgUserDirKeys))
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		id, known := xdgUserDirKeys[strings.TrimSpace(key)]
		if !known {
			continue
		}
		if dir := expandXDGUserDirValue(value); dir != "" {
			out[id] = dir
		}
	}
	return out
}

// expandXDGUserDirValue 去掉引号并展开 $HOME / ~ 前缀，返回规范化后的绝对路径。
func expandXDGUserDirValue(raw string) string {
	v := strings.TrimSpace(raw)
	v = strings.Trim(v, `"`)
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	switch {
	case v == "$HOME":
		return HomeDir()
	case strings.HasPrefix(v, "$HOME/"):
		return filepath.Clean(filepath.Join(HomeDir(), v[len("$HOME/"):]))
	case v == "~":
		return HomeDir()
	case strings.HasPrefix(v, "~/"):
		return filepath.Clean(filepath.Join(HomeDir(), v[2:]))
	}
	if !filepath.IsAbs(v) {
		return ""
	}
	return filepath.Clean(v)
}
