package zfmui

import (
	"path/filepath"
	"runtime"
	"strings"

	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// rootEntryRoles 定义 macOS 系统盘根目录下关键系统目录的用途文案（键为小写目录名）。
// 仅用于「类型」列与网格副标题，不改变条目真实名称、排序与搜索：
// 应用内依旧按真实文件名展示与跳转，避免出现“显示中文名、输入英文路径”的割裂。
var rootEntryRoles = map[string]i18n.Key{
	"applications": i18n.RootApplications,
	"library":      i18n.RootLibrary,
	"system":       i18n.RootSystem,
	"users":        i18n.RootUsers,
}

// rootEntryRoleLabel 返回系统盘根目录下关键目录的用途文案；
// 非 macOS、非系统盘根目录或未收录的目录返回空串，由调用方回退到常规类型文案。
func rootEntryRoleLabel(lang i18n.Lang, pane *core.PaneState, entry fsops.Entry) string {
	if runtime.GOOS != "darwin" || pane == nil || !entry.IsDir {
		return ""
	}
	if filepath.Clean(pane.Path) != platform.RootDir() {
		return ""
	}
	key, ok := rootEntryRoles[strings.ToLower(entry.Name)]
	if !ok {
		return ""
	}
	return i18n.T(lang, key)
}
