package i18n

// Lang 表示当前界面语言。
type Lang uint8

const (
	LangZH Lang = iota
	LangEN
)

// Key 使用紧凑整型枚举作为文案索引，以数组直查替代 map 哈希，实现每帧零开销取词。
type Key uint16

const (
	AppName Key = iota
	Favorites
	Locations
	Home
	Desktop
	Documents
	Downloads
	Trash
	LocalDisk
	NewTab
	CloseTab
	Back
	Forward
	Up
	SearchPlaceholder
	ListView
	GridView
	NewFolder
	HiddenFiles
	ThemeDark
	ThemeLight
	ThemeSystem
	Settings
	SettingsAppearance
	SettingsLanguage
	LangZHName
	LangENName
	Close
	ColName
	ColModified
	ColKind
	ColSize
	KindFolder
	KindCode
	KindDoc
	KindImage
	KindArchive
	KindFile
	LoadingDir
	EmptyDir
	EmptyFilterDir
	ReadDirError
	Retry
	EditPath
	PathPlaceholder
	RefreshDir
	GridComingSoon
	ItemsUnit
	SelectedPrefix
	SelectedUnit
	keyCount
)

var zhTable = [keyCount]string{
	AppName:            "ZFM",
	Favorites:          "个人收藏",
	Locations:          "位置与设备",
	Home:               "主目录",
	Desktop:            "桌面",
	Documents:          "文稿",
	Downloads:          "下载",
	Trash:              "废纸篓",
	LocalDisk:          "本地磁盘",
	NewTab:             "新建标签页",
	CloseTab:           "关闭标签页",
	Back:               "后退",
	Forward:            "前进",
	Up:                 "返回上级",
	SearchPlaceholder:  "过滤当前目录...",
	ListView:           "详细列表视图",
	GridView:           "网格视图",
	NewFolder:          "新建文件夹",
	HiddenFiles:        "隐藏文件",
	ThemeDark:          "暗色",
	ThemeLight:         "亮色",
	ThemeSystem:        "跟随系统",
	Settings:           "设置",
	SettingsAppearance: "外观主题",
	SettingsLanguage:   "界面语言",
	LangZHName:         "简体中文",
	LangENName:         "English",
	Close:              "关闭",
	ColName:            "名称",
	ColModified:        "修改日期",
	ColKind:            "类型",
	ColSize:            "大小",
	KindFolder:         "文件夹",
	KindCode:           "源代码",
	KindDoc:            "文档",
	KindImage:          "图像",
	KindArchive:        "归档文件",
	KindFile:           "文件",
	LoadingDir:         "正在读取目录...",
	EmptyDir:           "此文件夹为空",
	EmptyFilterDir:     "当前目录没有匹配项",
	ReadDirError:       "无法读取该目录",
	Retry:              "重试",
	EditPath:           "编辑路径 (Cmd/Ctrl+L)",
	PathPlaceholder:    "输入路径并按回车跳转...",
	RefreshDir:         "刷新目录",
	GridComingSoon:     "网格视图将在 M3 阶段接入，当前先使用详细列表视图",
	ItemsUnit:          "个项目",
	SelectedPrefix:     "已选",
	SelectedUnit:       "项",
}

var enTable = [keyCount]string{
	AppName:            "ZFM",
	Favorites:          "Favorites",
	Locations:          "Locations",
	Home:               "Home",
	Desktop:            "Desktop",
	Documents:          "Documents",
	Downloads:          "Downloads",
	Trash:              "Trash",
	LocalDisk:          "Local Disk",
	NewTab:             "New Tab",
	CloseTab:           "Close Tab",
	Back:               "Back",
	Forward:            "Forward",
	Up:                 "Parent Folder",
	SearchPlaceholder:  "Filter folder...",
	ListView:           "Detailed List View",
	GridView:           "Grid View",
	NewFolder:          "New Folder",
	HiddenFiles:        "Hidden Files",
	ThemeDark:          "Dark",
	ThemeLight:         "Light",
	ThemeSystem:        "System",
	Settings:           "Settings",
	SettingsAppearance: "Appearance",
	SettingsLanguage:   "Language",
	LangZHName:         "简体中文",
	LangENName:         "English",
	Close:              "Close",
	ColName:            "Name",
	ColModified:        "Date Modified",
	ColKind:            "Kind",
	ColSize:            "Size",
	KindFolder:         "Folder",
	KindCode:           "Source Code",
	KindDoc:            "Document",
	KindImage:          "Image",
	KindArchive:        "Archive",
	KindFile:           "File",
	LoadingDir:         "Loading folder...",
	EmptyDir:           "This folder is empty",
	EmptyFilterDir:     "No matching items",
	ReadDirError:       "Cannot open folder",
	Retry:              "Retry",
	EditPath:           "Edit Path (Cmd/Ctrl+L)",
	PathPlaceholder:    "Enter path and press Enter...",
	RefreshDir:         "Refresh",
	GridComingSoon:     "Grid view arrives in M3; showing Detailed List view",
	ItemsUnit:          "items",
	SelectedPrefix:     "Selected",
	SelectedUnit:       "items",
}

// T 返回指定语言和键对应的静态文案。
func T(lang Lang, k Key) string {
	if int(k) >= int(keyCount) {
		return ""
	}
	if lang == LangEN {
		return enTable[k]
	}
	return zhTable[k]
}

// Toggle 在中文与英文之间切换。
func Toggle(lang Lang) Lang {
	if lang == LangZH {
		return LangEN
	}
	return LangZH
}
