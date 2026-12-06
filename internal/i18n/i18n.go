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
	M1BannerTitle
	M1BannerDesc
	M1IMELabel
	M1IMEPlaceholder
	M1IMEPreviewPrefix
	M1StatusReady
	M1PhaseHint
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
	M1BannerTitle:      "M1 骨架与基础能力已就绪",
	M1BannerDesc:       "当前为方案 A（原生极简）外壳阶段：已接入自定义标题栏、多标签、侧边栏、暗/亮色主题与中英文双语。下一步 M2 将接入真实异步文件系统与详细列表视图。",
	M1IMELabel:         "中文输入法（IME）实测区",
	M1IMEPlaceholder:   "请在此输入中文、英文或标点，验证候选框跟随与光标定位...",
	M1IMEPreviewPrefix: "当前输入内容：",
	M1StatusReady:      "M1 就绪",
	M1PhaseHint:        "方案 A · 原生 GPU 渲染（零 WebView）",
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
	M1BannerTitle:      "M1 Shell & Foundations Ready",
	M1BannerDesc:       "Scheme A (Native Minimalist) shell is running with custom titlebar, tabs, sidebar, light/dark themes, and bilingual support. M2 will connect async local filesystem and virtualized list view.",
	M1IMELabel:         "IME / Text Input Verification",
	M1IMEPlaceholder:   "Type Chinese, English, or symbols here to verify IME composition...",
	M1IMEPreviewPrefix: "Current input: ",
	M1StatusReady:      "M1 Ready",
	M1PhaseHint:        "Scheme A · Native GPU Rendering (Zero WebView)",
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
