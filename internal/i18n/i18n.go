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
	AllTabs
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
	KindApp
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
	ClearSearch
	ItemsUnit
	MatchedPrefix
	SelectedPrefix
	SelectedUnit
	NewFile
	DefaultFolderName
	DefaultFileName
	MenuOpen
	MenuRename
	MenuCopy
	MenuCut
	MenuPaste
	MenuMoveToTrash
	MenuDeletePerm
	ConfirmDeleteTitle
	ConfirmDeleteSingle
	ConfirmDeleteMulti
	Cancel
	DeletePermanently
	ToastCopied
	ToastCut
	ToastPasted
	ToastMovedTrash
	ToastDeleted
	ToastRenamed
	ToastInvalidName
	ToastAlreadyExists
	ToastOpFailed
	SortBy
	SortAscending
	SortDescending
	EjectVolume
	ToastEjectFailed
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
	AllTabs:            "所有标签页",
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
	KindApp:            "应用程序",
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
	ClearSearch:        "清空过滤",
	ItemsUnit:          "个项目",
	MatchedPrefix:       "匹配",
	SelectedPrefix:      "已选",
	SelectedUnit:        "项",
	NewFile:             "新建文件",
	DefaultFolderName:   "新建文件夹",
	DefaultFileName:     "未命名文件.txt",
	MenuOpen:            "打开",
	MenuRename:          "重命名",
	MenuCopy:            "复制",
	MenuCut:             "剪切",
	MenuPaste:           "粘贴",
	MenuMoveToTrash:     "移入回收站",
	MenuDeletePerm:      "永久删除…",
	ConfirmDeleteTitle:  "确认永久删除？",
	ConfirmDeleteSingle: "将被彻底删除，且无法从回收站恢复。",
	ConfirmDeleteMulti:  "个项目将被彻底删除，且无法从回收站恢复。",
	Cancel:              "取消",
	DeletePermanently:   "永久删除",
	ToastCopied:         "已复制",
	ToastCut:            "已剪切",
	ToastPasted:         "粘贴完成",
	ToastMovedTrash:     "已移入回收站",
	ToastDeleted:        "已永久删除",
	ToastRenamed:        "重命名成功",
	ToastInvalidName:    "文件名包含非法字符或为空",
	ToastAlreadyExists:  "目标名称已存在",
	ToastOpFailed:       "操作失败",
	SortBy:              "排序方式",
	SortAscending:       "升序",
	SortDescending:      "降序",
	EjectVolume:         "弹出",
	ToastEjectFailed:    "无法弹出磁盘",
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
	AllTabs:            "All Tabs",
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
	KindApp:            "Application",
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
	ClearSearch:        "Clear Filter",
	ItemsUnit:          "items",
	MatchedPrefix:       "Showing",
	SelectedPrefix:      "Selected",
	SelectedUnit:        "items",
	NewFile:             "New File",
	DefaultFolderName:   "New Folder",
	DefaultFileName:     "Untitled.txt",
	MenuOpen:            "Open",
	MenuRename:          "Rename",
	MenuCopy:            "Copy",
	MenuCut:             "Cut",
	MenuPaste:           "Paste",
	MenuMoveToTrash:     "Move to Trash",
	MenuDeletePerm:      "Delete Permanently…",
	ConfirmDeleteTitle:  "Delete Permanently?",
	ConfirmDeleteSingle: "will be permanently deleted and cannot be recovered from Trash.",
	ConfirmDeleteMulti:  "items will be permanently deleted and cannot be recovered from Trash.",
	Cancel:              "Cancel",
	DeletePermanently:   "Delete",
	ToastCopied:         "Copied",
	ToastCut:            "Cut",
	ToastPasted:         "Paste complete",
	ToastMovedTrash:     "Moved to Trash",
	ToastDeleted:        "Permanently deleted",
	ToastRenamed:        "Renamed",
	ToastInvalidName:    "Invalid or empty file name",
	ToastAlreadyExists:  "A file with that name already exists",
	ToastOpFailed:       "Operation failed",
	SortBy:              "Sort By",
	SortAscending:       "Ascending",
	SortDescending:      "Descending",
	EjectVolume:         "Eject",
	ToastEjectFailed:    "Failed to eject volume",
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
