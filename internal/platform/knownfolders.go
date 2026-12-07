package platform

import (
	"os"
	"path/filepath"
	"sync"
)

// KnownFolderID 表示系统「已知文件夹」的稳定标识，与平台真实目录名、系统语言无关，
// 供上层映射为界面文案与图标。
type KnownFolderID string

const (
	KnownFolderDesktop   KnownFolderID = "desktop"
	KnownFolderDocuments KnownFolderID = "documents"
	KnownFolderDownloads KnownFolderID = "downloads"
	KnownFolderPictures  KnownFolderID = "pictures"
	KnownFolderMusic     KnownFolderID = "music"
	KnownFolderMovies    KnownFolderID = "movies"
)

// KnownFolder 描述系统中一个真实存在的「已知文件夹」（桌面/文稿/下载/图片/音乐/影片）。
type KnownFolder struct {
	ID   KnownFolderID
	Path string
}

var (
	knownFoldersMu sync.RWMutex
	knownFoldersFn func() []KnownFolder
)

// SetKnownFoldersHandler 允许测试注入自定义「已知文件夹」探测实现，避免依赖真实用户目录。
func SetKnownFoldersHandler(fn func() []KnownFolder) {
	knownFoldersMu.Lock()
	knownFoldersFn = fn
	knownFoldersMu.Unlock()
}

// KnownFolders 返回当前用户真实存在的「已知文件夹」列表，按桌面、文稿、下载、图片、音乐、影片的固定顺序排列；
// 不存在的目录直接跳过，避免侧边栏出现点击即报错的死项。仅在启动时调用一次，不在渲染帧内使用。
func KnownFolders() []KnownFolder {
	knownFoldersMu.RLock()
	fn := knownFoldersFn
	knownFoldersMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return listKnownFoldersPlatform()
}

// knownFolderCandidate 描述单个已知文件夹在主目录下的候选目录名：
// 首选英文原名（macOS/Windows 默认磁盘名），并兼容被本地化或旧版系统使用的中文目录名。
type knownFolderCandidate struct {
	id    KnownFolderID
	names []string
}

// homeKnownFolderCandidates 是各平台主目录探测的共享候选表，顺序即侧边栏展示顺序。
var homeKnownFolderCandidates = []knownFolderCandidate{
	{KnownFolderDesktop, []string{"Desktop", "桌面"}},
	{KnownFolderDocuments, []string{"Documents", "文档", "文稿"}},
	{KnownFolderDownloads, []string{"Downloads", "下载"}},
	{KnownFolderPictures, []string{"Pictures", "图片"}},
	{KnownFolderMusic, []string{"Music", "音乐"}},
	{KnownFolderMovies, []string{"Movies", "影片", "视频", "Videos"}},
}

// knownFoldersFromHome 在给定主目录下探测候选目录，只保留真实存在且为目录的项，并保持候选顺序。
// 供 macOS 原生探测、Linux XDG 兜底以及 Windows API 失败时的兜底复用，便于用临时目录单测。
func knownFoldersFromHome(home string) []KnownFolder {
	if home == "" {
		return nil
	}
	out := make([]KnownFolder, 0, len(homeKnownFolderCandidates))
	for _, cand := range homeKnownFolderCandidates {
		if path, ok := firstExistingDirIn(home, cand.names); ok {
			out = append(out, KnownFolder{ID: cand.id, Path: path})
		}
	}
	return out
}

// existingKnownFolders 过滤候选列表，仅保留当前真实存在且为目录的路径（保持候选顺序）。
func existingKnownFolders(candidates []KnownFolder) []KnownFolder {
	out := make([]KnownFolder, 0, len(candidates))
	for _, f := range candidates {
		if f.Path == "" {
			continue
		}
		if info, err := os.Stat(f.Path); err == nil && info.IsDir() {
			out = append(out, f)
		}
	}
	return out
}

// firstExistingDirIn 返回主目录下第一个真实存在的子目录路径。
func firstExistingDirIn(home string, names []string) (string, bool) {
	for _, name := range names {
		path := filepath.Join(home, name)
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return path, true
		}
	}
	return "", false
}
