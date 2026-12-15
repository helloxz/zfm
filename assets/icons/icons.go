package icons

import (
	"embed"
	"sync"

	"github.com/egoist/mygo/ui"
)

// 将精简矢量图标直接编译进二进制，避免运行时依赖外部文件路径。
// 图标统一来源于 Tabler Icons（outline 统一 stroke-width="1.8"，folder 使用 filled/folder）。
//
//go:embed *.svg
var svgFS embed.FS

// Name 表示内嵌图标的唯一标识。
type Name uint8

const (
	Folder Name = iota
	File
	Home
	Desktop
	Download
	HardDrive
	Trash
	ChevronLeft
	ChevronRight
	ChevronDown
	ChevronUp
	ArrowUp
	Search
	List
	Grid
	Plus
	Close
	Eye
	EyeOff
	Sun
	Moon
	Globe
	FolderPlus
	Settings
	FileCode
	Image
	Archive
	Edit
	Refresh
	Eject
	ArrowUpDown
	Save
	WrapText
	ExternalLink
	AppWindow
	FilePDF
	FileDoc
	FileSheet
	Presentation
	FileMarkdown
	FileText
	FileConfig
	Film
	Music
	Disc
	Executable
	InfoCircle
	LayoutSidebar
	LayoutColumns
	Copy
	TextRecognition
	Terminal
	Hamburger
	PlayerPlay
	PlayerPause
	PlayerPrev
	PlayerNext
	Volume
	Clock
	Cloud
	CloudUpload
	iconCount
)

var fileNames = [iconCount]string{
	Folder:          "folder.svg",
	File:            "file.svg",
	Home:            "home.svg",
	Desktop:         "desktop.svg",
	Download:        "download.svg",
	HardDrive:       "hard-drive.svg",
	Trash:           "trash.svg",
	ChevronLeft:     "chevron-left.svg",
	ChevronRight:    "chevron-right.svg",
	ChevronDown:     "chevron-down.svg",
	ArrowUp:         "arrow-up.svg",
	Search:          "search.svg",
	List:            "list.svg",
	Grid:            "grid.svg",
	Plus:            "plus.svg",
	Close:           "x.svg",
	Eye:             "eye.svg",
	EyeOff:          "eye-off.svg",
	Sun:             "sun.svg",
	Moon:            "moon.svg",
	Globe:           "globe.svg",
	FolderPlus:      "folder-plus.svg",
	Settings:        "settings.svg",
	FileCode:        "file-code.svg",
	Image:           "image.svg",
	Archive:         "archive.svg",
	Edit:            "edit.svg",
	Refresh:         "refresh.svg",
	Eject:           "eject.svg",
	ArrowUpDown:     "arrow-up-down.svg",
	Save:            "save.svg",
	WrapText:        "wrap-text.svg",
	ExternalLink:    "external-link.svg",
	AppWindow:       "app-window.svg",
	FilePDF:         "file-pdf.svg",
	FileDoc:         "file-doc.svg",
	FileSheet:       "file-sheet.svg",
	Presentation:    "presentation.svg",
	FileMarkdown:    "file-markdown.svg",
	FileText:        "file-text.svg",
	FileConfig:      "file-config.svg",
	Film:            "film.svg",
	Music:           "music.svg",
	Disc:            "disc.svg",
	Executable:      "executable.svg",
	InfoCircle:      "info-circle.svg",
	LayoutSidebar:   "layout-sidebar.svg",
	LayoutColumns:   "layout-columns.svg",
	Copy:            "copy.svg",
	TextRecognition: "text-recognition.svg",
	Terminal:        "terminal.svg",
	Hamburger:       "menu-2.svg",
	PlayerPlay:      "player-play.svg",
	PlayerPause:     "player-pause.svg",
	PlayerPrev:      "player-prev.svg",
	PlayerNext:      "player-next.svg",
	Volume:          "volume.svg",
	ChevronUp:       "chevron-up.svg",
	Clock:           "clock.svg",
	Cloud:           "cloud.svg",
	CloudUpload:     "cloud-upload.svg",
}

// 使用固定数组 + sync.Once 全局缓存解析结果：
// MyGo 会按渲染尺寸把同一 *ui.SVG 光栅化进 GPU 纹理图集复用，禁止在每帧重新 ParseSVG。
var (
	loadOnce sync.Once
	cache    [iconCount]*ui.SVG
)

// Get 返回已解析并缓存的 *ui.SVG 实例。
func Get(name Name) *ui.SVG {
	if int(name) >= int(iconCount) {
		return nil
	}
	loadOnce.Do(loadAll)
	return cache[name]
}

func loadAll() {
	for i := Name(0); i < iconCount; i++ {
		data, err := svgFS.ReadFile(fileNames[i])
		if err != nil {
			panic("icons: missing embedded svg " + fileNames[i] + ": " + err.Error())
		}
		cache[i] = ui.MustParseSVG(data)
	}
}
