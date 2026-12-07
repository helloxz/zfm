//go:build darwin

package platform

// listKnownFoldersPlatform 探测 macOS 主目录下的标准文件夹。
// macOS 磁盘上通常保留英文目录名（Finder 中的「桌面/文稿」仅是本地化显示名），
// 因此优先按英文名探测，同时兼容确实被创建为中文名的旧环境；不存在的目录会被过滤。
func listKnownFoldersPlatform() []KnownFolder {
	return knownFoldersFromHome(HomeDir())
}
