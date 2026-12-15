package i18n

import "runtime"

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
	OneDrive
	Desktop
	Documents
	Downloads
	Pictures
	Music
	Movies
	Trash
	LocalDisk
	NewTab
	CloseTab
	DuplicateTab
	CloseLeftTabs
	CloseRightTabs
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
	KindPDF
	KindDoc
	KindSpreadsheet
	KindPresentation
	KindMarkdown
	KindText
	KindCode
	KindConfig
	KindImage
	KindVideo
	KindAudio
	KindArchive
	KindDiskImage
	KindExecutable
	KindFile
	LoadingDir
	EmptyDir
	EmptyFilterDir
	ReadDirError
	Retry
	ErrBackToLastGood
	ErrGoHome
	DirNotExistTitle
	DirNotExistHint
	DirPermissionTitle
	DirPermissionHint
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
	TrashPermTitle
	TrashPermDesc
	OpenSystemSettings
	OpenInSystemTrash
	EmptyTrashDir
	MenuEdit
	EditorSave
	EditorSaving
	EditorSaved
	EditorSaveFailed
	EditorReadOnly
	EditorLoading
	EditorPlainText
	EditorWrap
	EditorFind
	EditorTooLarge
	EditorBinaryFile
	EditorOpenFailed
	EditorReopenEncoding
	EditorSaveEncoding
	EditorReopenDirtyTip
	EditorLineEnding
	EditorSyntax
	EditorUnsavedTitle
	EditorUnsavedDesc
	EditorDontSave
	EditorLineLabel
	EditorColLabel
	EditorMixed
	OpenIn
	OpenInFileManager
	OpenInTerminal
	OpenInVSCode
	OpenInZed
	AppFileManager
	AppTerminal
	AppVSCode
	AppZed
	MenuOpenWith
	MenuOpenWithOther
	MenuOpenWithDefaultSuffix
	MenuCopyPath
	ToastPathCopied
	ToastTextCopied
	PickAppTitle
	SortFoldersFirst
	SysMenuAbout
	SysMenuSettings
	SysMenuServices
	SysMenuHide
	SysMenuHideOthers
	SysMenuShowAll
	SysMenuQuit
	SysMenuFile
	SysMenuEdit
	SysMenuUndo
	SysMenuRedo
	SysMenuSelectAll
	SysMenuView
	SysMenuFullScreen
	SysMenuWindow
	SysMenuMinimize
	SysMenuZoom
	SysMenuFront
	ImgViewerPrev
	ImgViewerNext
	ImgViewerToggleThumbs
	ImgViewerInfo
	ImgViewerLoading
	ImgViewerOpenDefault
	ImgViewerTooLargeTitle
	ImgViewerTooLargeDesc
	ImgViewerTooManyPixelsTitle
	ImgViewerTooManyPixelsDesc
	ImgViewerUnsupportedTitle
	ImgViewerLoadFailedTitle
	ImgViewerInfoBasic
	ImgViewerInfoExif
	ImgViewerInfoNoExif
	ImgViewerFieldName
	ImgViewerFieldFormat
	ImgViewerFieldMIME
	ImgViewerFieldDimensions
	ImgViewerFieldAspect
	ImgViewerFieldColor
	ImgViewerFieldSize
	ImgViewerFieldModified
	ImgViewerFieldPath
	ImgViewerFieldTakenAt
	ImgViewerFieldCamera
	ImgViewerFieldLens
	ImgViewerFieldFocal
	ImgViewerFieldAperture
	ImgViewerFieldShutter
	ImgViewerFieldISO
	ImgViewerFieldOrientation
	ImgViewerFieldSoftware
	ImgViewerFieldGPS
	ImgViewerOCR
	ImgViewerOCRTitle
	ImgViewerOCRLoading
	ImgViewerOCREmpty
	ImgViewerOCRFailed
	ImgViewerOCRCopy
	About
	AboutIntro
	Version
	CheckForUpdates
	More
	AboutResources
	AboutWebsite
	AboutGitHub
	AboutPrivacyZH
	AboutPrivacyEN
	AboutFeedback
	AboutContact
	AboutBlog
	MenuProperties
	PropertiesTitle
	PropGeneral
	PropLocation
	PropCreated
	PropPermissions
	PropPath
	PropSymlink
	PropCalculating
	PropPartial
	PropUnavailable
	PropFiles
	PropFolders
	SettingsSystem
	SettingsTakeOverFinder
	SettingsTakeOverFinderDesc
	TakeOverConfirmDesc
	TakeOverEnable
	ToastTakeOverEnabled
	ToastTakeOverEnabledDesc
	ToastTakeOverRestored
	ToastTakeOverRestoredDesc
	ToastTakeOverNotInstalledDesc
	ToastOpenFailed
	SplitView
	CloseSplit
	ClosePane
	LeftPane
	RightPane
	SwitchPane
	ToggleSidebar
	SearchLeftPlaceholder
	SearchRightPlaceholder
	MenuCopyToOtherPane
	MenuMoveToOtherPane
	MenuOpenInOtherPane
	ToastMoved
	ToastSkipped
	ConflictTitle
	ConflictDescSingle
	ConflictDescMulti
	ConflictSkip
	ConflictKeepBoth
	ConflictReplace
	ConflictReplaceAll
	DragActionMove
	DragActionCopy
	DragMoveTo
	DragCopyTo
	DragHintCopyMac
	DragHintMoveMac
	DragHintCopyWin
	DragHintMoveWin
	// 根目录角色标记（仅 macOS）：用于在类型列/网格副标题标明系统目录用途，不改变真实名称。
	RootApplications
	RootLibrary
	RootSystem
	RootUsers
	// 文本预览：编辑器顶栏的预览开关与状态栏提示。
	EditorPreview
	EditorPreviewExit
	// 复制/移动传输进度：底部状态栏概要与轻量详情浮层。
	TransferCopyingSingle
	TransferMovingSingle
	TransferCopyingMulti
	TransferMovingMulti
	TransferMultiSummary
	TransferPreparing
	TransferCanceling
	TransferPopoverTitle
	TransferCancel
	ToastTransferCanceled
	// 永久删除进度：底部状态栏胶囊与部分失败的汇总提示。
	DeleteInProgressSingle
	DeleteInProgressMulti
	ToastDeletedPartial
	// 启动：恢复上次打开的标签页开关。
	SettingsStartup
	SettingsRestoreTabs
	SettingsRestoreTabsDesc
	// 设置：侧边栏快速访问入口的显示/隐藏。
	SettingsQuickAccess
	// 隐私：匿名使用统计开关。
	SettingsPrivacy
	SettingsAnonymousStats
	SettingsAnonymousStatsDesc
	// 目录自动监听：当前浏览目录被外部删除或移走时的轻量提示。
	ToastDirRemoved
	ToastDirRemovedFallback
	// 手动刷新（工具栏 / 右键 / 快捷键）完成或失败的结果提示。
	ToastDirRefreshed
	ToastRefreshFailed
	// 个人收藏（用户自选目录）：侧边栏分组、右键动作、颜色与失效提示。
	QuickAccess
	MenuAddBookmark
	MenuRemoveBookmark
	MenuOpenInNewTab
	MenuBookmarkColor
	BookmarkColorNone
	BookmarkColorRed
	BookmarkColorOrange
	BookmarkColorYellow
	BookmarkColorGreen
	BookmarkColorBlue
	BookmarkColorPurple
	BookmarkColorGray
	BookmarkColorGrayDefault
	BookmarkInQuickAccess
	BookmarkDuplicate
	BookmarkLimitReached
	BookmarkLimitDesc
	BookmarkInvalidPath
	BookmarkMissing
	BookmarkAdded
	BookmarkRemoved
	// 卷列表：Linux 根卷的展示名（macOS/Windows 由系统提供卷名，无需此键）。
	RootVolume
	// 卷容量行格式：可用容量 / 总容量，数值由 fsops 格式化后填入。
	SpaceLine
	// 音频迷你播放器：折叠条与展开播放列表的按钮文案与错误提示。
	AudioPlay
	AudioPause
	AudioPrev
	AudioNext
	AudioLoading
	AudioExpand
	AudioCollapse
	AudioVolume
	AudioPlayFailed
	AudioClose
	// 直接运行可执行文件（Linux）：白名单类型（.appimage/.run/.bin）双击直接拉起，
	// 缺少执行位时先二次确认再补齐权限运行。
	MenuRun
	MenuRunMakeExec
	ConfirmRunTitle
	ConfirmRunDesc
	ConfirmRunOK
	ToastRunFailed
	// 大目录快捷跳转：右侧悬浮的「回到顶部 / 回到底部」按钮提示。
	ScrollToTop
	ScrollToBottom
	// 本地日志：设置入口、日志弹窗的筛选/操作类型与状态文案。
	Logs
	LogsActionTitle
	LogsOpenDir
	LogsClear
	LogsClearConfirm
	LogsFilterAll
	LogsFilterOps
	LogsFilterErrors
	LogsEmpty
	LogsCleared
	LogsOpCopy
	LogsOpMove
	LogsOpPaste
	LogsOpTrash
	LogsOpDelete
	LogsOpUpload
	LogsOpError
	LogsOpSystem
	LogsOpPanic
	LogsStatusOK
	LogsStatusPartial
	LogsStatusFailed
	LogsStatusSkipped
	LogsStatusWarn
	LogsStatusCanceled
	// 最近打开：跨平台文件访问历史虚拟视图、列头与菜单文案。
	Recent
	EmptyRecentDir
	ColLocation
	ColOpenedAt
	MenuRevealInFolder
	MenuRemoveRecent
	MenuClearRecent
	ToastRecentCleared
	ToastRecentRemoved
	// ImgURL 图床设置、右键上传与底部状态栏进度文案。
	ImgURLMenuEntry
	ImgURLModalTitle
	ImgURLEnable
	ImgURLEnableDesc
	ImgURLTokenLabel
	ImgURLTokenPlaceholder
	ImgURLGetToken
	ImgURLShowToken
	ImgURLHideToken
	ImgURLFetchAlbums
	ImgURLFetchingAlbums
	ImgURLAlbumsFetched
	ImgURLAlbumsEmpty
	ImgURLTokenRequired
	ImgURLAlbumLabel
	ImgURLDefaultAlbum
	ImgURLOptionsLabel
	ImgURLCompress
	ImgURLCompressDesc
	ImgURLDedup
	ImgURLDedupDesc
	ImgURLCopyFormatLabel
	ImgURLFormatURL
	ImgURLFormatMarkdown
	ImgURLFormatHTML
	ImgURLFormatBBCode
	ImgURLSave
	MenuUploadImgURL
	ImgURLUploading
	ImgURLProcessing
	ImgURLCanceling
	ImgURLCancelUpload
	ToastImgURLSaved
	ToastImgURLUploaded
	ToastImgURLUploadFailed
	ToastImgURLUploadCanceled
	ToastImgURLBusy
	ToastImgURLCopyFailed
	ToastImgURLTooLarge
	ToastImgURLEmptyFile
	ArchiveLoading
	ArchiveEmpty
	ArchiveDirEmpty
	ArchiveReadFailed
	ArchiveTooLargeTitle
	ArchiveTooLargeDesc
	ArchiveTruncatedNotice
	ArchiveEncryptedNotice
	ArchiveTrashNotice
	ArchiveGoUp
	ArchiveExtractHere
	ArchiveExtractToFolder
	ArchiveSelectAll
	ArchiveSelectedCount
	ArchiveClearSelection
	ArchiveMenuExtractHere
	ArchiveExtractSelectedHere
	ArchiveExtractSelectedFolder
	ArchiveSummaryFilesDirs
	ArchiveSummaryUnpacked
	ArchiveSummaryItems
	TransferExtractingSingle
	LogsOpExtract
	ToastExtracted
	ToastExtractedItem
	ToastExtractCanceled
	ToastExtractFailed
	ToastExtractEncrypted
	MenuEmptyTrash
	EmptyTrashConfirmTitle
	EmptyTrashConfirmOK
	EmptyTrashConfirmOne
	EmptyTrashConfirmMany
	keyCount
)

var zhTable = [keyCount]string{
	AppName:                     "ZFM",
	Favorites:                   "个人收藏",
	Locations:                   "位置与设备",
	Home:                        "主目录",
	OneDrive:                    "OneDrive",
	Desktop:                     "桌面",
	Documents:                   "文稿",
	Downloads:                   "下载",
	Pictures:                    "图片",
	Music:                       "音乐",
	Movies:                      "影片",
	Trash:                       "废纸篓",
	LocalDisk:                   "本地磁盘",
	RootVolume:                  "根目录",
	SpaceLine:                   "可用 %s / 共 %s",
	NewTab:                      "新建标签页",
	CloseTab:                    "关闭标签页",
	DuplicateTab:                "复制标签页",
	CloseLeftTabs:               "关闭左侧标签页",
	CloseRightTabs:              "关闭右侧标签页",
	AllTabs:                     "所有标签页",
	Back:                        "后退",
	Forward:                     "前进",
	Up:                          "返回上级",
	SearchPlaceholder:           "过滤当前目录...",
	ListView:                    "详细列表视图",
	GridView:                    "网格视图",
	NewFolder:                   "新建文件夹",
	HiddenFiles:                 "隐藏文件",
	ThemeDark:                   "暗色",
	ThemeLight:                  "亮色",
	ThemeSystem:                 "跟随系统",
	Settings:                    "设置",
	SettingsAppearance:          "外观主题",
	SettingsLanguage:            "界面语言",
	LangZHName:                  "简体中文",
	LangENName:                  "English",
	Close:                       "关闭",
	ColName:                     "名称",
	ColModified:                 "修改日期",
	ColKind:                     "类型",
	ColSize:                     "大小",
	KindFolder:                  "文件夹",
	KindApp:                     "应用程序",
	KindPDF:                     "PDF 文档",
	KindDoc:                     "文档",
	KindSpreadsheet:             "电子表格",
	KindPresentation:            "演示文稿",
	KindMarkdown:                "Markdown",
	KindText:                    "纯文本",
	KindCode:                    "源代码",
	KindConfig:                  "配置文件",
	KindImage:                   "图像",
	KindVideo:                   "视频",
	KindAudio:                   "音频",
	KindArchive:                 "归档文件",
	KindDiskImage:               "磁盘镜像",
	KindExecutable:              "可执行文件",
	KindFile:                    "文件",
	LoadingDir:                  "正在读取目录...",
	EmptyDir:                    "此文件夹为空",
	EmptyFilterDir:              "当前目录没有匹配项",
	ReadDirError:                "无法读取该目录",
	Retry:                       "重试",
	ErrBackToLastGood:           "返回上一位置",
	ErrGoHome:                   "回到主目录",
	DirNotExistTitle:            "此位置不存在",
	DirNotExistHint:             "路径可能已删除、拼写有误，或所在磁盘未连接",
	DirPermissionTitle:          "没有访问权限",
	DirPermissionHint:           "请在系统设置中授予完全磁盘访问权限后重试",
	EditPath:                    "编辑路径 (Cmd/Ctrl+L)",
	PathPlaceholder:             "输入路径并按回车跳转...",
	RefreshDir:                  "刷新目录",
	ClearSearch:                 "清空过滤",
	ItemsUnit:                   "个项目",
	MatchedPrefix:               "匹配",
	SelectedPrefix:              "已选",
	SelectedUnit:                "项",
	NewFile:                     "新建文件",
	DefaultFolderName:           "新建文件夹",
	DefaultFileName:             "未命名文件.txt",
	MenuOpen:                    "打开",
	MenuRename:                  "重命名",
	MenuCopy:                    "复制",
	MenuCut:                     "剪切",
	MenuPaste:                   "粘贴",
	MenuMoveToTrash:             "移入废纸篓",
	MenuDeletePerm:              "永久删除…",
	ConfirmDeleteTitle:          "确认永久删除？",
	ConfirmDeleteSingle:         "将被彻底删除，且无法从废纸篓恢复。",
	ConfirmDeleteMulti:          "个项目将被彻底删除，且无法从废纸篓恢复。",
	Cancel:                      "取消",
	DeletePermanently:           "永久删除",
	ToastCopied:                 "已复制 %s",
	ToastCut:                    "已剪切",
	ToastPasted:                 "已粘贴 %s",
	ToastMovedTrash:             "已将 %s 移入废纸篓",
	ToastDeleted:                "已永久删除 %s",
	ToastRenamed:                "重命名成功",
	ToastInvalidName:            "文件名包含非法字符或为空",
	ToastAlreadyExists:          "目标名称已存在",
	ToastOpFailed:               "操作失败",
	SortBy:                      "排序方式",
	SortAscending:               "升序",
	SortDescending:              "降序",
	EjectVolume:                 "弹出",
	ToastEjectFailed:            "无法弹出磁盘",
	TrashPermTitle:              "需要「完全磁盘访问权限」",
	TrashPermDesc:               "macOS 限制第三方应用直接读取废纸篓。请在「系统设置 → 隐私与安全性 → 完全磁盘访问权限」中启用 ZFM，授权后重启应用生效。",
	OpenSystemSettings:          "打开系统设置",
	OpenInSystemTrash:           "在访达中打开",
	EmptyTrashDir:               "废纸篓为空",
	MenuEdit:                    "编辑",
	EditorSave:                  "保存",
	EditorSaving:                "保存中...",
	EditorSaved:                 "已保存 %s",
	EditorSaveFailed:            "保存失败",
	EditorReadOnly:              "只读",
	EditorLoading:               "正在读取文件...",
	EditorPlainText:             "纯文本",
	EditorWrap:                  "自动换行",
	EditorFind:                  "查找与替换",
	EditorTooLarge:              "文件超过 10 MB，暂不支持内置编辑",
	EditorBinaryFile:            "该文件为二进制文件，不支持文本编辑",
	EditorOpenFailed:            "无法打开文件",
	EditorReopenEncoding:        "以编码重新打开",
	EditorSaveEncoding:          "以编码保存",
	EditorReopenDirtyTip:        "请先保存或放弃当前修改再切换解码方式",
	EditorLineEnding:            "行尾序列",
	EditorSyntax:                "语法高亮",
	EditorUnsavedTitle:          "保存对此文件的更改？",
	EditorUnsavedDesc:           "如果不保存，当前未保存的修改将会丢失。",
	EditorDontSave:              "不保存",
	EditorLineLabel:             "行",
	EditorColLabel:              "列",
	EditorMixed:                 "混合",
	OpenIn:                      "在…中打开",
	OpenInFileManager:           "在访达中打开",
	OpenInTerminal:              "在终端中打开",
	OpenInVSCode:                "在 VS Code 中打开",
	OpenInZed:                   "在 Zed 中打开",
	AppFileManager:              "访达",
	AppTerminal:                 "终端",
	AppVSCode:                   "VS Code",
	AppZed:                      "Zed",
	MenuOpenWith:                "打开方式",
	MenuOpenWithOther:           "其他…",
	MenuOpenWithDefaultSuffix:   " (默认)",
	MenuCopyPath:                "复制路径",
	ToastPathCopied:             "已复制路径",
	ToastTextCopied:             "已复制文字",
	PickAppTitle:                "选择应用程序",
	SortFoldersFirst:            "文件夹置顶",
	SysMenuAbout:                "关于",
	SysMenuSettings:             "设置…",
	SysMenuServices:             "服务",
	SysMenuHide:                 "隐藏",
	SysMenuHideOthers:           "隐藏其他",
	SysMenuShowAll:              "全部显示",
	SysMenuQuit:                 "退出",
	SysMenuFile:                 "文件",
	SysMenuEdit:                 "编辑",
	SysMenuUndo:                 "撤销",
	SysMenuRedo:                 "重做",
	SysMenuSelectAll:            "全选",
	SysMenuView:                 "显示",
	SysMenuFullScreen:           "进入全屏幕",
	SysMenuWindow:               "窗口",
	SysMenuMinimize:             "最小化",
	SysMenuZoom:                 "缩放",
	SysMenuFront:                "前置全部窗口",
	ImgViewerPrev:               "上一张 (←)",
	ImgViewerNext:               "下一张 (→)",
	ImgViewerToggleThumbs:       "缩略图栏",
	ImgViewerInfo:               "图片信息 (I)",
	ImgViewerLoading:            "正在加载图片...",
	ImgViewerOpenDefault:        "使用默认应用打开",
	ImgViewerTooLargeTitle:      "图片超过 15 MB，暂不支持内置预览",
	ImgViewerTooLargeDesc:       "为保持轻量低内存，超过 15 MB 的图片请使用外部应用查看。",
	ImgViewerTooManyPixelsTitle: "图片像素过高，暂不支持内置预览",
	ImgViewerTooManyPixelsDesc:  "单边超过 6000 px 或总像素超过 2500 万的图片请使用外部应用查看。",
	ImgViewerUnsupportedTitle:   "暂不支持内置预览此图片格式",
	ImgViewerLoadFailedTitle:    "无法预览该图片",
	ImgViewerInfoBasic:          "基本信息",
	ImgViewerInfoExif:           "EXIF 信息",
	ImgViewerInfoNoExif:         "该图片未包含 EXIF 拍摄信息",
	ImgViewerFieldName:          "文件名",
	ImgViewerFieldFormat:        "格式",
	ImgViewerFieldMIME:          "MIME 类型",
	ImgViewerFieldDimensions:    "分辨率",
	ImgViewerFieldAspect:        "宽高比",
	ImgViewerFieldColor:         "色彩模型",
	ImgViewerFieldSize:          "文件大小",
	ImgViewerFieldModified:      "修改日期",
	ImgViewerFieldPath:          "路径",
	ImgViewerFieldTakenAt:       "拍摄时间",
	ImgViewerFieldCamera:        "相机",
	ImgViewerFieldLens:          "镜头",
	ImgViewerFieldFocal:         "焦距",
	ImgViewerFieldAperture:      "光圈",
	ImgViewerFieldShutter:       "快门速度",
	ImgViewerFieldISO:           "ISO",
	ImgViewerFieldOrientation:   "方向",
	ImgViewerFieldSoftware:      "软件",
	ImgViewerFieldGPS:           "位置",
	ImgViewerOCR:                "提取文字 (OCR)",
	ImgViewerOCRTitle:           "识别出的文字",
	ImgViewerOCRLoading:         "正在识别文字…",
	ImgViewerOCREmpty:           "未识别到文字",
	ImgViewerOCRFailed:          "文字识别失败",
	ImgViewerOCRCopy:            "复制文字",
	About:                       "关于 ZFM",
	AboutIntro:                  "轻量、原生、零 WebView 的桌面文件管理器。",
	Version:                     "版本",
	CheckForUpdates:             "检查更新",
	More:                        "更多",
	AboutResources:              "资源",
	AboutWebsite:                "官网",
	AboutGitHub:                 "GitHub",
	AboutPrivacyZH:              "隐私政策",
	AboutPrivacyEN:              "隐私政策（英文）",
	AboutFeedback:               "问题反馈",
	AboutContact:                "联系作者",
	AboutBlog:                   "博客",
	MenuProperties:              "属性",
	PropertiesTitle:             "属性",
	PropGeneral:                 "基本信息",
	PropLocation:                "位置",
	PropCreated:                 "创建时间",
	PropPermissions:             "权限",
	PropPath:                    "路径",
	PropSymlink:                 "链接目标",
	PropCalculating:             "计算中…",
	PropPartial:                 "部分内容无法读取，大小可能不完整",
	PropUnavailable:             "无法读取该项目的详细信息",
	PropFiles:                   "文件",
	PropFolders:                 "文件夹",
	SettingsSystem:              "系统集成",
	SettingsTakeOverFinder:      "接管访达打开（Beta）",
	SettingsTakeOverFinderDesc:  "其他应用的「打开文件夹」「在访达中显示」直接打开 ZFM",
	TakeOverConfirmDesc:         "将修改系统对文件夹的默认打开方式（LaunchServices 与全局 NSFileViewer），重启相关应用后生效。可随时在此还原为访达。",
	TakeOverEnable:              "确认接管",
	ToastTakeOverEnabled:        "已接管访达打开",
	ToastTakeOverEnabledDesc:    "重启其他应用后，「打开文件夹」「在访达中显示」将打开 ZFM",
	ToastTakeOverRestored:         "已还原为访达",
	ToastTakeOverRestoredDesc:     "文件夹默认打开方式已恢复为访达",
	ToastTakeOverNotInstalledDesc: "请先将 ZFM 移入「应用程序」文件夹后再开启接管",
	ToastOpenFailed:               "无法打开该位置",
	SplitView:                   "左右分栏",
	CloseSplit:                  "关闭分栏",
	ClosePane:                   "关闭此栏",
	LeftPane:                    "左栏",
	RightPane:                   "右栏",
	SwitchPane:                  "切换分栏焦点",
	ToggleSidebar:               "隐藏/显示侧边栏",
	SearchLeftPlaceholder:       "过滤左栏...",
	SearchRightPlaceholder:      "过滤右栏...",
	MenuCopyToOtherPane:         "复制到另一栏",
	MenuMoveToOtherPane:         "移动到另一栏",
	MenuOpenInOtherPane:         "在另一栏打开",
	ToastMoved:                  "已移动 %s",
	ToastSkipped:                "已跳过同名项目",
	ConflictTitle:               "存在同名项目",
	ConflictDescSingle:          "目标位置已存在“%s”。替换将覆盖原有内容。",
	ConflictDescMulti:           "目标位置已存在 %d 个同名项目（含“%s”）。替换将覆盖原有内容。",
	ConflictSkip:                "跳过冲突",
	ConflictKeepBoth:            "保留两者",
	ConflictReplace:             "替换",
	ConflictReplaceAll:          "全部替换",
	DragActionMove:              "移动",
	DragActionCopy:              "复制",
	DragMoveTo:                  "松手移动到“%s”",
	DragCopyTo:                  "松手复制到“%s”",
	DragHintCopyMac:             "按住 Option 改为复制",
	DragHintMoveMac:             "按住 Cmd 改为移动",
	DragHintCopyWin:             "按住 Ctrl 改为复制",
	DragHintMoveWin:             "按住 Shift 改为移动",
	RootApplications:            "应用程序",
	RootLibrary:                 "资源库",
	RootSystem:                  "系统",
	RootUsers:                   "用户",
	EditorPreview:               "预览",
	EditorPreviewExit:           "退出预览",
	TransferCopyingSingle:       "复制 %s 中",
	TransferMovingSingle:        "移动 %s 中",
	TransferCopyingMulti:        "复制 %d 个项目中",
	TransferMovingMulti:         "移动 %d 个项目中",
	TransferMultiSummary:        "正在传输 %d 项任务",
	TransferPreparing:           "正在准备…",
	TransferCanceling:           "正在取消…",
	TransferPopoverTitle:        "正在传输",
	TransferCancel:              "取消传输",
	ToastTransferCanceled:       "已取消传输",
	DeleteInProgressSingle:      "正在永久删除 %s…",
	DeleteInProgressMulti:       "正在永久删除 %d 项…",
	ToastDeletedPartial:         "已删除 %d 项，%d 项未能删除",
	SettingsStartup:             "启动",
	SettingsRestoreTabs:         "恢复上次打开的标签页",
	SettingsRestoreTabsDesc:     "启动时自动打开上次关闭前的标签页与分栏布局。",
	SettingsQuickAccess:         "快速访问入口",
	SettingsPrivacy:             "隐私",
	SettingsAnonymousStats:      "匿名使用统计",
	SettingsAnonymousStatsDesc:  "启用后会上报应用版本、操作系统版本和架构信息，仅用于评估安装量、日活设备数和版本分布。不会发送其它内容，关闭后不再上报。",
	ToastDirRemoved:             "当前目录已不存在",
	ToastDirRemovedFallback:     "已返回上级目录：%s",
	ToastDirRefreshed:           "刷新完成",
	ToastRefreshFailed:          "刷新失败",
	QuickAccess:                 "快速访问",
	MenuAddBookmark:             "添加到个人收藏",
	MenuRemoveBookmark:          "从个人收藏中移除",
	MenuOpenInNewTab:            "在新标签页打开",
	MenuBookmarkColor:           "颜色",
	BookmarkColorNone:           "无颜色",
	BookmarkColorRed:            "红色",
	BookmarkColorOrange:         "橙色",
	BookmarkColorYellow:         "黄色",
	BookmarkColorGreen:          "绿色",
	BookmarkColorBlue:           "蓝色",
	BookmarkColorPurple:         "紫色",
	BookmarkColorGray:           "灰色",
	BookmarkColorGrayDefault:    "灰色（默认）",
	BookmarkInQuickAccess:       "该位置已在快速访问中",
	BookmarkDuplicate:           "已在个人收藏中",
	BookmarkLimitReached:        "个人收藏已满",
	BookmarkLimitDesc:           "最多可收藏 %d 个文件夹",
	BookmarkInvalidPath:         "无法收藏该位置",
	BookmarkMissing:             "文件夹已不存在",
	BookmarkAdded:               "已添加到个人收藏",
	BookmarkRemoved:             "%s 已移除",
	AudioPlay:                   "播放",
	AudioPause:                  "暂停",
	AudioPrev:                   "上一首",
	AudioNext:                   "下一首",
	AudioLoading:                "正在载入…",
	AudioExpand:                 "展开播放列表",
	AudioCollapse:               "收起播放列表",
	AudioVolume:                 "音量",
	AudioPlayFailed:             "无法播放该音频",
	AudioClose:                  "关闭播放器",
	MenuRun:                     "运行",
	MenuRunMakeExec:             "设为可执行并运行",
	ConfirmRunTitle:             "设为可执行并运行？",
	ConfirmRunDesc:              "“%s” 没有可执行权限，运行时将先为其添加执行权限。",
	ConfirmRunOK:                "设为可执行并运行",
	ToastRunFailed:              "运行失败",
	ScrollToTop:                 "回到顶部",
	ScrollToBottom:              "回到底部",
	Logs:                        "日志",
	LogsActionTitle:             "操作日志",
	LogsOpenDir:                 "打开日志目录",
	LogsClear:                   "清除日志",
	LogsClearConfirm:            "再次点击清除",
	LogsFilterAll:               "全部",
	LogsFilterOps:               "操作",
	LogsFilterErrors:            "错误",
	LogsEmpty:                   "暂无日志记录",
	LogsCleared:                 "已清除日志",
	LogsOpCopy:                  "复制",
	LogsOpMove:                  "移动",
	LogsOpPaste:                 "粘贴",
	LogsOpTrash:                 "移入废纸篓",
	LogsOpDelete:                "永久删除",
	LogsOpUpload:                "图床上传",
	LogsOpError:                 "错误",
	LogsOpSystem:                "系统",
	LogsOpPanic:                 "崩溃",
	LogsStatusOK:                "完成",
	LogsStatusPartial:           "部分完成",
	LogsStatusFailed:            "失败",
	LogsStatusSkipped:           "已跳过",
	LogsStatusWarn:              "警告",
	LogsStatusCanceled:          "已取消",
	Recent:                      "最近打开",
	EmptyRecentDir:              "暂无最近打开的文件",
	ColLocation:                 "位置",
	ColOpenedAt:                 "打开时间",
	MenuRevealInFolder:          "打开所在文件夹",
	MenuRemoveRecent:            "从最近打开中移除",
	MenuClearRecent:             "清空最近打开",
	ToastRecentCleared:          "已清空最近打开",
	ToastRecentRemoved:          "已从最近打开中移除",
	ImgURLMenuEntry:             "图床设置",
	ImgURLModalTitle:            "ImgURL 图床设置",
	ImgURLEnable:                "启用 ImgURL 图床",
	ImgURLEnableDesc:            "开启并填写 Token 后，支持在图片右键菜单一键上传并复制链接。",
	ImgURLTokenLabel:            "API Token",
	ImgURLTokenPlaceholder:      "输入 sk- 开头的 API Token",
	ImgURLGetToken:              "获取 Token",
	ImgURLShowToken:             "显示 Token",
	ImgURLHideToken:             "隐藏 Token",
	ImgURLFetchAlbums:           "获取相册",
	ImgURLFetchingAlbums:        "获取中…",
	ImgURLAlbumsFetched:         "验证成功，已获取 %d 个相册",
	ImgURLAlbumsEmpty:           "验证成功，当前无自定义相册（将使用默认相册）",
	ImgURLTokenRequired:         "请先填写 API Token",
	ImgURLAlbumLabel:            "上传相册",
	ImgURLDefaultAlbum:          "默认相册",
	ImgURLOptionsLabel:          "上传选项",
	ImgURLCompress:              "上传时压缩图片",
	ImgURLCompressDesc:          "由 ImgURL 服务端自动压缩图片以减小体积。",
	ImgURLDedup:                 "启用内容去重",
	ImgURLDedupDesc:             "相同内容图片直接复用已有链接，避免重复占用空间。",
	ImgURLCopyFormatLabel:       "上传成功后自动复制格式",
	ImgURLFormatURL:             "URL",
	ImgURLFormatMarkdown:        "Markdown",
	ImgURLFormatHTML:            "HTML",
	ImgURLFormatBBCode:          "BBCode",
	ImgURLSave:                  "保存",
	MenuUploadImgURL:            "上传到 ImgURL",
	ImgURLUploading:             "正在上传 %s",
	ImgURLProcessing:            "处理中…",
	ImgURLCanceling:             "正在取消…",
	ImgURLCancelUpload:          "取消上传",
	ToastImgURLSaved:            "图床设置已保存",
	ToastImgURLUploaded:         "已上传 %s 并复制 %s 链接",
	ToastImgURLUploadFailed:     "上传到 ImgURL 失败",
	ToastImgURLUploadCanceled:   "已取消上传",
	ToastImgURLBusy:             "当前已有图片正在上传，请稍候",
	ToastImgURLCopyFailed:       "图片已上传，但写入剪贴板失败",
	ToastImgURLTooLarge:         "图片超过 10 MB 上限，无法上传",
	ToastImgURLEmptyFile:        "图片文件为空，无法上传",
	ArchiveLoading:              "正在读取压缩包内容…",
	ArchiveEmpty:                "压缩包为空",
	ArchiveDirEmpty:             "此目录为空",
	ArchiveReadFailed:           "无法读取压缩包",
	ArchiveTooLargeTitle:        "文件较大，已跳过内容预览",
	ArchiveTooLargeDesc:         "该流式压缩包大小为 %s，超过 %s 预览上限。你仍可直接点击下方按钮进行解压。",
	ArchiveTruncatedNotice:      "条目较多，仅展示前 %d 项（解压仍会提取全部内容）",
	ArchiveEncryptedNotice:      "检测到加密条目，暂不支持解压加密压缩包",
	ArchiveTrashNotice:          "废纸篓中无法直接解压",
	ArchiveGoUp:                 "返回上一级",
	ArchiveExtractHere:           "解压到当前目录",
	ArchiveExtractToFolder:       "解压到同名文件夹",
	ArchiveSelectAll:             "全选当前目录",
	ArchiveSelectedCount:         "已选 %d 项",
	ArchiveClearSelection:        "清空",
	ArchiveMenuExtractHere:       "提取到当前目录",
	ArchiveExtractSelectedHere:   "提取选中到当前目录 (%d)",
	ArchiveExtractSelectedFolder: "提取选中到同名文件夹 (%d)",
	ArchiveSummaryFilesDirs:      "%d 个文件，%d 个文件夹",
	ArchiveSummaryUnpacked:       "解压后 %s",
	ArchiveSummaryItems:          "%d 项",
	TransferExtractingSingle:     "解压 %s 中",
	LogsOpExtract:                "解压",
	ToastExtracted:               "已解压 %s",
	ToastExtractedItem:           "已提取 %s",
	ToastExtractCanceled:         "已取消解压",
	ToastExtractFailed:           "解压失败",
	ToastExtractEncrypted:        "暂不支持解压加密压缩包",
	MenuEmptyTrash:               "清空废纸篓…",
	EmptyTrashConfirmTitle:       "清空废纸篓？",
	EmptyTrashConfirmOK:          "清空废纸篓",
	EmptyTrashConfirmOne:         "将永久删除废纸篓中的 1 个项目，且无法恢复。",
	EmptyTrashConfirmMany:        "将永久删除废纸篓中的 %d 个项目，且无法恢复。",
}

var enTable = [keyCount]string{
	AppName:                     "ZFM",
	Favorites:                   "Favorites",
	Locations:                   "Locations",
	Home:                        "Home",
	OneDrive:                    "OneDrive",
	Desktop:                     "Desktop",
	Documents:                   "Documents",
	Downloads:                   "Downloads",
	Pictures:                    "Pictures",
	Music:                       "Music",
	Movies:                      "Movies",
	Trash:                       "Trash",
	LocalDisk:                   "Local Disk",
	RootVolume:                  "Root",
	SpaceLine:                   "%s free of %s",
	NewTab:                      "New Tab",
	CloseTab:                    "Close Tab",
	DuplicateTab:                "Duplicate Tab",
	CloseLeftTabs:               "Close Tabs to the Left",
	CloseRightTabs:              "Close Tabs to the Right",
	AllTabs:                     "All Tabs",
	Back:                        "Back",
	Forward:                     "Forward",
	Up:                          "Parent Folder",
	SearchPlaceholder:           "Filter folder...",
	ListView:                    "Detailed List View",
	GridView:                    "Grid View",
	NewFolder:                   "New Folder",
	HiddenFiles:                 "Hidden Files",
	ThemeDark:                   "Dark",
	ThemeLight:                  "Light",
	ThemeSystem:                 "System",
	Settings:                    "Settings",
	SettingsAppearance:          "Appearance",
	SettingsLanguage:            "Language",
	LangZHName:                  "简体中文",
	LangENName:                  "English",
	Close:                       "Close",
	ColName:                     "Name",
	ColModified:                 "Date Modified",
	ColKind:                     "Kind",
	ColSize:                     "Size",
	KindFolder:                  "Folder",
	KindApp:                     "Application",
	KindPDF:                     "PDF",
	KindDoc:                     "Document",
	KindSpreadsheet:             "Spreadsheet",
	KindPresentation:            "Presentation",
	KindMarkdown:                "Markdown",
	KindText:                    "Plain Text",
	KindCode:                    "Source Code",
	KindConfig:                  "Config",
	KindImage:                   "Image",
	KindVideo:                   "Video",
	KindAudio:                   "Audio",
	KindArchive:                 "Archive",
	KindDiskImage:               "Disk Image",
	KindExecutable:              "Executable",
	KindFile:                    "File",
	LoadingDir:                  "Loading folder...",
	EmptyDir:                    "This folder is empty",
	EmptyFilterDir:              "No matching items",
	ReadDirError:                "Cannot open folder",
	Retry:                       "Retry",
	ErrBackToLastGood:           "Back to Previous Folder",
	ErrGoHome:                   "Go to Home",
	DirNotExistTitle:            "This folder doesn't exist",
	DirNotExistHint:             "It may have been deleted, misspelled, or the disk is disconnected",
	DirPermissionTitle:          "Permission denied",
	DirPermissionHint:           "Grant Full Disk Access in System Settings, then try again",
	EditPath:                    "Edit Path (Cmd/Ctrl+L)",
	PathPlaceholder:             "Enter path and press Enter...",
	RefreshDir:                  "Refresh",
	ClearSearch:                 "Clear Filter",
	ItemsUnit:                   "items",
	MatchedPrefix:               "Showing",
	SelectedPrefix:              "Selected",
	SelectedUnit:                "items",
	NewFile:                     "New File",
	DefaultFolderName:           "New Folder",
	DefaultFileName:             "Untitled.txt",
	MenuOpen:                    "Open",
	MenuRename:                  "Rename",
	MenuCopy:                    "Copy",
	MenuCut:                     "Cut",
	MenuPaste:                   "Paste",
	MenuMoveToTrash:             "Move to Trash",
	MenuDeletePerm:              "Delete Permanently…",
	ConfirmDeleteTitle:          "Delete Permanently?",
	ConfirmDeleteSingle:         "will be permanently deleted and cannot be recovered from Trash.",
	ConfirmDeleteMulti:          "items will be permanently deleted and cannot be recovered from Trash.",
	Cancel:                      "Cancel",
	DeletePermanently:           "Delete",
	ToastCopied:                 "Copied %s",
	ToastCut:                    "Cut",
	ToastPasted:                 "Pasted %s",
	ToastMovedTrash:             "Moved %s to Trash",
	ToastDeleted:                "Permanently deleted %s",
	ToastRenamed:                "Renamed",
	ToastInvalidName:            "Invalid or empty file name",
	ToastAlreadyExists:          "A file with that name already exists",
	ToastOpFailed:               "Operation failed",
	SortBy:                      "Sort By",
	SortAscending:               "Ascending",
	SortDescending:              "Descending",
	EjectVolume:                 "Eject",
	ToastEjectFailed:            "Failed to eject volume",
	TrashPermTitle:              "Full Disk Access Required",
	TrashPermDesc:               "macOS restricts apps from reading Trash directly. Enable ZFM in System Settings → Privacy & Security → Full Disk Access, then restart the app.",
	OpenSystemSettings:          "Open System Settings",
	OpenInSystemTrash:           "Open in Finder",
	EmptyTrashDir:               "Trash is empty",
	MenuEdit:                    "Edit",
	EditorSave:                  "Save",
	EditorSaving:                "Saving...",
	EditorSaved:                 "Saved %s",
	EditorSaveFailed:            "Save failed",
	EditorReadOnly:              "Read-only",
	EditorLoading:               "Loading file...",
	EditorPlainText:             "Plain Text",
	EditorWrap:                  "Word Wrap",
	EditorFind:                  "Find & Replace",
	EditorTooLarge:              "File exceeds 10 MB limit for built-in editor",
	EditorBinaryFile:            "Binary files are not supported in text editor",
	EditorOpenFailed:            "Cannot open file",
	EditorReopenEncoding:        "Reopen with Encoding",
	EditorSaveEncoding:          "Save with Encoding",
	EditorReopenDirtyTip:        "Save or discard changes before reopening with another encoding",
	EditorLineEnding:            "Line Ending",
	EditorSyntax:                "Syntax Highlighting",
	EditorUnsavedTitle:          "Save changes to this file?",
	EditorUnsavedDesc:           "Your changes will be lost if you don't save them.",
	EditorDontSave:              "Don't Save",
	EditorLineLabel:             "Ln",
	EditorColLabel:              "Col",
	EditorMixed:                 "Mixed",
	OpenIn:                      "Open In…",
	OpenInFileManager:           "Open in Finder",
	OpenInTerminal:              "Open in Terminal",
	OpenInVSCode:                "Open in VS Code",
	OpenInZed:                   "Open in Zed",
	AppFileManager:              "Finder",
	AppTerminal:                 "Terminal",
	AppVSCode:                   "VS Code",
	AppZed:                      "Zed",
	MenuOpenWith:                "Open With",
	MenuOpenWithOther:           "Other…",
	MenuOpenWithDefaultSuffix:   " (Default)",
	MenuCopyPath:                "Copy Path",
	ToastPathCopied:             "Path copied",
	ToastTextCopied:             "Text copied",
	PickAppTitle:                "Choose Application",
	SortFoldersFirst:            "Keep Folders on Top",
	SysMenuAbout:                "About",
	SysMenuSettings:             "Settings…",
	SysMenuServices:             "Services",
	SysMenuHide:                 "Hide",
	SysMenuHideOthers:           "Hide Others",
	SysMenuShowAll:              "Show All",
	SysMenuQuit:                 "Quit",
	SysMenuFile:                 "File",
	SysMenuEdit:                 "Edit",
	SysMenuUndo:                 "Undo",
	SysMenuRedo:                 "Redo",
	SysMenuSelectAll:            "Select All",
	SysMenuView:                 "View",
	SysMenuFullScreen:           "Toggle Full Screen",
	SysMenuWindow:               "Window",
	SysMenuMinimize:             "Minimize",
	SysMenuZoom:                 "Zoom",
	SysMenuFront:                "Bring All to Front",
	ImgViewerPrev:               "Previous (←)",
	ImgViewerNext:               "Next (→)",
	ImgViewerToggleThumbs:       "Thumbnails",
	ImgViewerInfo:               "Image Info (I)",
	ImgViewerLoading:            "Loading image...",
	ImgViewerOpenDefault:        "Open in Default App",
	ImgViewerTooLargeTitle:      "Image exceeds 15 MB preview limit",
	ImgViewerTooLargeDesc:       "To keep memory usage low, images larger than 15 MB should be opened externally.",
	ImgViewerTooManyPixelsTitle: "Image resolution exceeds preview limit",
	ImgViewerTooManyPixelsDesc:  "Images over 6000 px on a side or 25 MP should be opened externally.",
	ImgViewerUnsupportedTitle:   "Format not supported for built-in preview",
	ImgViewerLoadFailedTitle:    "Cannot preview image",
	ImgViewerInfoBasic:          "General",
	ImgViewerInfoExif:           "EXIF Details",
	ImgViewerInfoNoExif:         "No EXIF metadata found",
	ImgViewerFieldName:          "Name",
	ImgViewerFieldFormat:        "Format",
	ImgViewerFieldMIME:          "MIME Type",
	ImgViewerFieldDimensions:    "Dimensions",
	ImgViewerFieldAspect:        "Aspect Ratio",
	ImgViewerFieldColor:         "Color Model",
	ImgViewerFieldSize:          "File Size",
	ImgViewerFieldModified:      "Modified",
	ImgViewerFieldPath:          "Path",
	ImgViewerFieldTakenAt:       "Date Taken",
	ImgViewerFieldCamera:        "Camera",
	ImgViewerFieldLens:          "Lens",
	ImgViewerFieldFocal:         "Focal Length",
	ImgViewerFieldAperture:      "Aperture",
	ImgViewerFieldShutter:       "Shutter Speed",
	ImgViewerFieldISO:           "ISO",
	ImgViewerFieldOrientation:   "Orientation",
	ImgViewerFieldSoftware:      "Software",
	ImgViewerFieldGPS:           "GPS",
	ImgViewerOCR:                "Extract Text (OCR)",
	ImgViewerOCRTitle:           "Recognized Text",
	ImgViewerOCRLoading:         "Recognizing text…",
	ImgViewerOCREmpty:           "No text found",
	ImgViewerOCRFailed:          "Text recognition failed",
	ImgViewerOCRCopy:            "Copy Text",
	About:                       "About ZFM",
	AboutIntro:                  "A lightweight, native desktop file manager with no webview.",
	Version:                     "Version",
	CheckForUpdates:             "Check for Updates",
	More:                        "More",
	AboutResources:              "Resources",
	AboutWebsite:                "Website",
	AboutGitHub:                 "GitHub",
	AboutPrivacyZH:              "Privacy Policy (Chinese)",
	AboutPrivacyEN:              "Privacy Policy",
	AboutFeedback:               "Feedback",
	AboutContact:                "Contact",
	AboutBlog:                   "Blog",
	MenuProperties:              "Properties",
	PropertiesTitle:             "Properties",
	PropGeneral:                 "General",
	PropLocation:                "Where",
	PropCreated:                 "Created",
	PropPermissions:             "Permissions",
	PropPath:                    "Path",
	PropSymlink:                 "Link Target",
	PropCalculating:             "Calculating…",
	PropPartial:                 "Some contents couldn't be read; the size may be incomplete",
	PropUnavailable:             "Could not read details for this item",
	PropFiles:                   "Files",
	PropFolders:                 "Folders",
	SettingsSystem:              "System",
	SettingsTakeOverFinder:      "Replace Finder Opening (Beta)",
	SettingsTakeOverFinderDesc:  "Other apps' “Open Folder” and “Reveal in Finder” open ZFM",
	TakeOverConfirmDesc:         "This changes the system default for folders (LaunchServices and the global NSFileViewer), and takes effect after the other apps restart. You can restore Finder here at any time.",
	TakeOverEnable:              "Enable",
	ToastTakeOverEnabled:        "Finder opening taken over",
	ToastTakeOverEnabledDesc:    "After other apps restart, “Open Folder” and “Reveal in Finder” open ZFM",
	ToastTakeOverRestored:         "Restored to Finder",
	ToastTakeOverRestoredDesc:     "Folders open in Finder again",
	ToastTakeOverNotInstalledDesc: "Move ZFM to the Applications folder before enabling takeover",
	ToastOpenFailed:               "Cannot open that location",
	SplitView:                   "Split View",
	CloseSplit:                  "Close Split",
	ClosePane:                   "Close Pane",
	LeftPane:                    "Left",
	RightPane:                   "Right",
	SwitchPane:                  "Switch Active Pane",
	ToggleSidebar:               "Toggle Sidebar",
	SearchLeftPlaceholder:       "Filter left pane...",
	SearchRightPlaceholder:      "Filter right pane...",
	MenuCopyToOtherPane:         "Copy to Other Pane",
	MenuMoveToOtherPane:         "Move to Other Pane",
	MenuOpenInOtherPane:         "Open in Other Pane",
	ToastMoved:                  "Moved %s",
	ToastSkipped:                "Skipped existing items",
	ConflictTitle:               "Item Already Exists",
	ConflictDescSingle:          "“%s” already exists in this location. Replacing will overwrite its contents.",
	ConflictDescMulti:           "%d items including “%s” already exist in this location. Replacing will overwrite their contents.",
	ConflictSkip:                "Skip",
	ConflictKeepBoth:            "Keep Both",
	ConflictReplace:             "Replace",
	ConflictReplaceAll:          "Replace All",
	DragActionMove:              "Move",
	DragActionCopy:              "Copy",
	DragMoveTo:                  "Drop to move into “%s”",
	DragCopyTo:                  "Drop to copy into “%s”",
	DragHintCopyMac:             "Hold Option to copy",
	DragHintMoveMac:             "Hold Cmd to move",
	DragHintCopyWin:             "Hold Ctrl to copy",
	DragHintMoveWin:             "Hold Shift to move",
	RootApplications:            "App folder",
	RootLibrary:                 "Library folder",
	RootSystem:                  "System folder",
	RootUsers:                   "Users folder",
	EditorPreview:               "Preview",
	EditorPreviewExit:           "Exit preview",
	TransferCopyingSingle:       "Copying %s",
	TransferMovingSingle:        "Moving %s",
	TransferCopyingMulti:        "Copying %d items",
	TransferMovingMulti:         "Moving %d items",
	TransferMultiSummary:        "%d transfers",
	TransferPreparing:           "Preparing...",
	TransferCanceling:           "Canceling...",
	TransferPopoverTitle:        "Transfers",
	TransferCancel:              "Cancel transfer",
	ToastTransferCanceled:       "Transfer canceled",
	DeleteInProgressSingle:      "Permanently deleting %s…",
	DeleteInProgressMulti:       "Permanently deleting %d items…",
	ToastDeletedPartial:         "Deleted %d items, %d could not be deleted",
	SettingsStartup:             "Startup",
	SettingsRestoreTabs:         "Reopen previous tabs",
	SettingsRestoreTabsDesc:     "Automatically reopen tabs and split panes from your last session on launch.",
	SettingsQuickAccess:         "Quick Access Items",
	SettingsPrivacy:             "Privacy",
	SettingsAnonymousStats:      "Anonymous Usage Statistics",
	SettingsAnonymousStatsDesc:  "Sends the app version, OS version and architecture only, to estimate installs, daily active devices and version distribution. Nothing else is sent; turning it off stops all reporting.",
	ToastDirRemoved:             "Folder no longer exists",
	ToastDirRemovedFallback:     "Returned to %s",
	ToastDirRefreshed:           "Refreshed",
	ToastRefreshFailed:          "Refresh failed",
	QuickAccess:                 "Quick Access",
	MenuAddBookmark:             "Add to Favorites",
	MenuRemoveBookmark:          "Remove from Favorites",
	MenuOpenInNewTab:            "Open in New Tab",
	MenuBookmarkColor:           "Color",
	BookmarkColorNone:           "No Color",
	BookmarkColorRed:            "Red",
	BookmarkColorOrange:         "Orange",
	BookmarkColorYellow:         "Yellow",
	BookmarkColorGreen:          "Green",
	BookmarkColorBlue:           "Blue",
	BookmarkColorPurple:         "Purple",
	BookmarkColorGray:           "Gray",
	BookmarkColorGrayDefault:    "Gray (Default)",
	BookmarkInQuickAccess:       "This location is already in Quick Access",
	BookmarkDuplicate:           "Already in Favorites",
	BookmarkLimitReached:        "Favorites is full",
	BookmarkLimitDesc:           "You can save up to %d folders",
	BookmarkInvalidPath:         "This location cannot be saved",
	BookmarkMissing:             "Folder no longer exists",
	BookmarkAdded:               "Added to Favorites",
	BookmarkRemoved:             "Removed %s",
	AudioPlay:                   "Play",
	AudioPause:                  "Pause",
	AudioPrev:                   "Previous track",
	AudioNext:                   "Next track",
	AudioLoading:                "Loading…",
	AudioExpand:                 "Show playlist",
	AudioCollapse:               "Hide playlist",
	AudioVolume:                 "Volume",
	AudioPlayFailed:             "Cannot play this audio",
	AudioClose:                  "Close player",
	MenuRun:                     "Run",
	MenuRunMakeExec:             "Make Executable and Run",
	ConfirmRunTitle:             "Make Executable and Run?",
	ConfirmRunDesc:              "“%s” is not executable. It will be made executable before running.",
	ConfirmRunOK:                "Make Executable and Run",
	ToastRunFailed:              "Failed to Run",
	ScrollToTop:                 "Scroll to Top",
	ScrollToBottom:              "Scroll to Bottom",
	Logs:                        "Logs",
	LogsActionTitle:             "Action Log",
	LogsOpenDir:                 "Open Log Folder",
	LogsClear:                   "Clear Logs",
	LogsClearConfirm:            "Click again to clear",
	LogsFilterAll:               "All",
	LogsFilterOps:               "Actions",
	LogsFilterErrors:            "Errors",
	LogsEmpty:                   "No log entries yet",
	LogsCleared:                 "Logs cleared",
	LogsOpCopy:                  "Copy",
	LogsOpMove:                  "Move",
	LogsOpPaste:                 "Paste",
	LogsOpTrash:                 "Move to Trash",
	LogsOpDelete:                "Permanently Delete",
	LogsOpUpload:                "Image Upload",
	LogsOpError:                 "Error",
	LogsOpSystem:                "System",
	LogsOpPanic:                 "Crash",
	LogsStatusOK:                "Done",
	LogsStatusPartial:           "Partly done",
	LogsStatusFailed:            "Failed",
	LogsStatusSkipped:           "Skipped",
	LogsStatusWarn:              "Warning",
	LogsStatusCanceled:          "Canceled",
	Recent:                      "Recent",
	EmptyRecentDir:              "No recent files yet",
	ColLocation:                 "Location",
	ColOpenedAt:                 "Date Opened",
	MenuRevealInFolder:          "Open Containing Folder",
	MenuRemoveRecent:            "Remove from Recent",
	MenuClearRecent:             "Clear Recent",
	ToastRecentCleared:          "Recent list cleared",
	ToastRecentRemoved:          "Removed from Recent",
	ImgURLMenuEntry:             "Image Hosting",
	ImgURLModalTitle:            "ImgURL Settings",
	ImgURLEnable:                "Enable ImgURL Upload",
	ImgURLEnableDesc:            "When enabled with a valid token, right-click supported images to upload and copy link.",
	ImgURLTokenLabel:            "API Token",
	ImgURLTokenPlaceholder:      "Enter API Token starting with sk-",
	ImgURLGetToken:              "Get Token",
	ImgURLShowToken:             "Show Token",
	ImgURLHideToken:             "Hide Token",
	ImgURLFetchAlbums:           "Fetch Albums",
	ImgURLFetchingAlbums:        "Fetching…",
	ImgURLAlbumsFetched:         "Verified, loaded %d albums",
	ImgURLAlbumsEmpty:           "Verified, no custom albums (default album will be used)",
	ImgURLTokenRequired:         "Please enter an API Token first",
	ImgURLAlbumLabel:            "Target Album",
	ImgURLDefaultAlbum:          "Default Album",
	ImgURLOptionsLabel:          "Upload Options",
	ImgURLCompress:              "Compress on upload",
	ImgURLCompressDesc:          "Let ImgURL compress images on the server to reduce file size.",
	ImgURLDedup:                 "Enable deduplication",
	ImgURLDedupDesc:             "Reuse existing links for identical images to save storage.",
	ImgURLCopyFormatLabel:       "Copy Format After Upload",
	ImgURLFormatURL:             "URL",
	ImgURLFormatMarkdown:        "Markdown",
	ImgURLFormatHTML:            "HTML",
	ImgURLFormatBBCode:          "BBCode",
	ImgURLSave:                  "Save",
	MenuUploadImgURL:            "Upload to ImgURL",
	ImgURLUploading:             "Uploading %s",
	ImgURLProcessing:            "Processing…",
	ImgURLCanceling:             "Canceling…",
	ImgURLCancelUpload:          "Cancel upload",
	ToastImgURLSaved:            "Image hosting settings saved",
	ToastImgURLUploaded:         "Uploaded %s and copied %s link",
	ToastImgURLUploadFailed:     "ImgURL upload failed",
	ToastImgURLUploadCanceled:   "Upload canceled",
	ToastImgURLBusy:             "Another image upload is in progress",
	ToastImgURLCopyFailed:       "Uploaded, but failed to copy link",
	ToastImgURLTooLarge:         "Image exceeds the 10 MB upload limit",
	ToastImgURLEmptyFile:        "Image file is empty",
	ArchiveLoading:              "Reading archive contents…",
	ArchiveEmpty:                "Archive is empty",
	ArchiveDirEmpty:             "Folder is empty",
	ArchiveReadFailed:           "Unable to read archive",
	ArchiveTooLargeTitle:        "Preview skipped for large archive",
	ArchiveTooLargeDesc:         "This stream archive is %s, exceeding the %s preview limit. You can still extract it directly below.",
	ArchiveTruncatedNotice:      "Showing first %d entries only (extraction still unpacks everything)",
	ArchiveEncryptedNotice:      "Encrypted entries detected; extracting encrypted archives is not supported",
	ArchiveTrashNotice:          "Cannot extract directly inside Trash",
	ArchiveGoUp:                 "Parent Folder",
	ArchiveExtractHere:           "Extract Here",
	ArchiveExtractToFolder:       "Extract to Folder",
	ArchiveSelectAll:             "Select all in folder",
	ArchiveSelectedCount:         "%d selected",
	ArchiveClearSelection:        "Clear",
	ArchiveMenuExtractHere:       "Extract Here",
	ArchiveExtractSelectedHere:   "Extract Selected Here (%d)",
	ArchiveExtractSelectedFolder: "Extract Selected to Folder (%d)",
	ArchiveSummaryFilesDirs:      "%d files, %d folders",
	ArchiveSummaryUnpacked:       "%s unpacked",
	ArchiveSummaryItems:          "%d items",
	TransferExtractingSingle:     "Extracting %s",
	LogsOpExtract:                "Extract",
	ToastExtracted:               "Extracted %s",
	ToastExtractedItem:           "Extracted %s",
	ToastExtractCanceled:         "Extraction canceled",
	ToastExtractFailed:           "Extraction failed",
	ToastExtractEncrypted:        "Encrypted archives are not supported",
	MenuEmptyTrash:               "Empty Trash…",
	EmptyTrashConfirmTitle:       "Empty Trash?",
	EmptyTrashConfirmOK:          "Empty Trash",
	EmptyTrashConfirmOne:         "This will permanently delete the item in Trash and cannot be undone.",
	EmptyTrashConfirmMany:        "This will permanently delete %d items in Trash and cannot be undone.",
}

func init() {
	applyPlatformStrings(runtime.GOOS)
}

// applyPlatformStrings 按操作系统术语在启动时一次性修正回收站/废纸篓与文件管理器词表，
// 保持渲染帧 O(1) 零分配查表。
// darwin 与 windows 两条分支的文案与历史行为逐字一致；linux 使用 freedesktop 通用术语，
// 避免界面出现「访达」「废纸篓」这类其它平台的专有名词。
func applyPlatformStrings(goos string) {
	switch goos {
	case "windows":
		zhTable[Trash] = "回收站"
		zhTable[MenuMoveToTrash] = "移入回收站"
		zhTable[ConfirmDeleteSingle] = "将被彻底删除，且无法从回收站恢复。"
		zhTable[ConfirmDeleteMulti] = "个项目将被彻底删除，且无法从回收站恢复。"
		zhTable[ToastMovedTrash] = "已将 %s 移入回收站"
		zhTable[OpenInSystemTrash] = "在资源管理器中打开"
		zhTable[OpenInFileManager] = "在资源管理器中打开"
		zhTable[AppFileManager] = "资源管理器"
		zhTable[EmptyTrashDir] = "回收站为空"
		zhTable[MenuEmptyTrash] = "清空回收站…"
		zhTable[EmptyTrashConfirmTitle] = "清空回收站？"
		zhTable[EmptyTrashConfirmOK] = "清空回收站"
		zhTable[EmptyTrashConfirmOne] = "将永久删除回收站中的 1 个项目，且无法恢复。"
		zhTable[EmptyTrashConfirmMany] = "将永久删除回收站中的 %d 个项目，且无法恢复。"
		// Windows 资源管理器将视频目录称为「视频」，这里按平台术语覆盖，保持与系统一致。
		zhTable[Movies] = "视频"

		enTable[Trash] = "Recycle Bin"
		enTable[MenuMoveToTrash] = "Move to Recycle Bin"
		enTable[ConfirmDeleteSingle] = "will be permanently deleted and cannot be recovered from Recycle Bin."
		enTable[ConfirmDeleteMulti] = "items will be permanently deleted and cannot be recovered from Recycle Bin."
		enTable[ToastMovedTrash] = "Moved %s to Recycle Bin"
		enTable[OpenInSystemTrash] = "Open in Explorer"
		enTable[OpenInFileManager] = "Open in Explorer"
		enTable[AppFileManager] = "Explorer"
		enTable[EmptyTrashDir] = "Recycle Bin is empty"
		enTable[MenuEmptyTrash] = "Empty Recycle Bin…"
		enTable[EmptyTrashConfirmTitle] = "Empty Recycle Bin?"
		enTable[EmptyTrashConfirmOK] = "Empty Recycle Bin"
		enTable[EmptyTrashConfirmOne] = "This will permanently delete the item in Recycle Bin and cannot be undone."
		enTable[EmptyTrashConfirmMany] = "This will permanently delete %d items in Recycle Bin and cannot be undone."
		zhTable[MenuProperties] = "属性"
		zhTable[PropertiesTitle] = "属性"
		enTable[MenuProperties] = "Properties"
		enTable[PropertiesTitle] = "Properties"
	case "linux":
		// freedesktop 术语：Trash / File Manager；不出现 Finder、废纸篓。
		zhTable[Trash] = "回收站"
		zhTable[MenuMoveToTrash] = "移入回收站"
		zhTable[ConfirmDeleteSingle] = "将被彻底删除，且无法从回收站恢复。"
		zhTable[ConfirmDeleteMulti] = "个项目将被彻底删除，且无法从回收站恢复。"
		zhTable[ToastMovedTrash] = "已将 %s 移入回收站"
		zhTable[OpenInSystemTrash] = "在文件管理器中打开"
		zhTable[OpenInFileManager] = "在文件管理器中打开"
		zhTable[AppFileManager] = "文件管理器"
		zhTable[EmptyTrashDir] = "回收站为空"
		zhTable[MenuEmptyTrash] = "清空回收站…"
		zhTable[EmptyTrashConfirmTitle] = "清空回收站？"
		zhTable[EmptyTrashConfirmOK] = "清空回收站"
		zhTable[EmptyTrashConfirmOne] = "将永久删除回收站中的 1 个项目，且无法恢复。"
		zhTable[EmptyTrashConfirmMany] = "将永久删除回收站中的 %d 个项目，且无法恢复。"
		zhTable[Movies] = "视频"

		enTable[Trash] = "Trash"
		enTable[MenuMoveToTrash] = "Move to Trash"
		enTable[ConfirmDeleteSingle] = "will be permanently deleted and cannot be recovered from Trash."
		enTable[ConfirmDeleteMulti] = "items will be permanently deleted and cannot be recovered from Trash."
		enTable[ToastMovedTrash] = "Moved %s to Trash"
		enTable[OpenInSystemTrash] = "Open in File Manager"
		enTable[OpenInFileManager] = "Open in File Manager"
		enTable[AppFileManager] = "File Manager"
		enTable[EmptyTrashDir] = "Trash is empty"
		enTable[MenuEmptyTrash] = "Empty Trash…"
		enTable[EmptyTrashConfirmTitle] = "Empty Trash?"
		enTable[EmptyTrashConfirmOK] = "Empty Trash"
		enTable[EmptyTrashConfirmOne] = "This will permanently delete the item in Trash and cannot be undone."
		enTable[EmptyTrashConfirmMany] = "This will permanently delete %d items in Trash and cannot be undone."
		zhTable[MenuProperties] = "属性"
		zhTable[PropertiesTitle] = "属性"
		enTable[MenuProperties] = "Properties"
		enTable[PropertiesTitle] = "Properties"
	default:
		// darwin 及其它类 Unix：沿用访达/废纸篓词表。
		zhTable[Trash] = "废纸篓"
		zhTable[MenuMoveToTrash] = "移入废纸篓"
		zhTable[ConfirmDeleteSingle] = "将被彻底删除，且无法从废纸篓恢复。"
		zhTable[ConfirmDeleteMulti] = "个项目将被彻底删除，且无法从废纸篓恢复。"
		zhTable[ToastMovedTrash] = "已将 %s 移入废纸篓"
		zhTable[OpenInSystemTrash] = "在访达中打开"
		zhTable[OpenInFileManager] = "在访达中打开"
		zhTable[AppFileManager] = "访达"
		zhTable[EmptyTrashDir] = "废纸篓为空"
		zhTable[MenuEmptyTrash] = "清空废纸篓…"
		zhTable[EmptyTrashConfirmTitle] = "清空废纸篓？"
		zhTable[EmptyTrashConfirmOK] = "清空废纸篓"
		zhTable[EmptyTrashConfirmOne] = "将永久删除废纸篓中的 1 个项目，且无法恢复。"
		zhTable[EmptyTrashConfirmMany] = "将永久删除废纸篓中的 %d 个项目，且无法恢复。"
		zhTable[Movies] = "影片"

		enTable[Trash] = "Trash"
		enTable[MenuMoveToTrash] = "Move to Trash"
		enTable[ConfirmDeleteSingle] = "will be permanently deleted and cannot be recovered from Trash."
		enTable[ConfirmDeleteMulti] = "items will be permanently deleted and cannot be recovered from Trash."
		enTable[ToastMovedTrash] = "Moved %s to Trash"
		enTable[OpenInSystemTrash] = "Open in Finder"
		enTable[OpenInFileManager] = "Open in Finder"
		enTable[AppFileManager] = "Finder"
		enTable[EmptyTrashDir] = "Trash is empty"
		enTable[MenuEmptyTrash] = "Empty Trash…"
		enTable[EmptyTrashConfirmTitle] = "Empty Trash?"
		enTable[EmptyTrashConfirmOK] = "Empty Trash"
		enTable[EmptyTrashConfirmOne] = "This will permanently delete the item in Trash and cannot be undone."
		enTable[EmptyTrashConfirmMany] = "This will permanently delete %d items in Trash and cannot be undone."
		zhTable[MenuProperties] = "显示简介"
		zhTable[PropertiesTitle] = "显示简介"
		enTable[MenuProperties] = "Get Info"
		enTable[PropertiesTitle] = "Get Info"
	}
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
