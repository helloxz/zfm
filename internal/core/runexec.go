package core

import (
	"path/filepath"
	"strings"

	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// CanRunEntry 判断条目是否属于「双击直接运行」的白名单（Linux 上的独立可执行包）。
//
// 背景：Linux 的 xdg-open（以及 GNOME 的 gio open、XFCE 的 exo-open）只按 MIME 查找已注册的
// .desktop，不会执行可执行文件，AppImage 这类文件双击必然失败且毫无提示，因此需要应用自己拉起。
// 白名单只收录 .appimage / .run / .bin，其余类型一律保持走系统默认关联，避免行为突变。
// macOS / Windows 由系统负责运行可执行文件，这里直接返回 false，行为零变化。
func CanRunEntry(entry fsops.Entry) bool {
	if entry.IsDir || entry.Path == "" || entry.Kind == fsops.KindApp {
		return false
	}
	if platform.IsVirtualPath(entry.Path) || inSystemTrash(entry.Path) {
		return false
	}
	if !platform.SupportsDirectExec() {
		return false
	}
	return platform.IsDirectExecExt(entry.Ext)
}

// inSystemTrash 判断路径是否位于系统回收站目录内（与右键菜单在回收站内隐藏「运行」保持一致）。
func inSystemTrash(path string) bool {
	trashDir := platform.TrashDir()
	if trashDir == "" || platform.IsVirtualTrash(trashDir) {
		return false
	}
	clean := platform.CleanPath(path)
	prefix := platform.CleanPath(trashDir)
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	return strings.HasPrefix(clean, prefix)
}

// RunEntry 运行白名单内的可执行文件：已有执行位时直接运行，缺少执行位时先弹二次确认。
func (s *AppState) RunEntry(entry fsops.Entry) {
	if !CanRunEntry(entry) {
		return
	}
	if entry.Executable {
		s.launchExecutable(entry.Path, false)
		return
	}
	s.RunConfirmPath = entry.Path
	s.RunConfirmName = entry.Name
	s.RunConfirmOpen = true
}

// ConfirmRunExecutable 用户确认后补齐执行位并运行目标文件。
func (s *AppState) ConfirmRunExecutable() {
	path := s.RunConfirmPath
	s.CancelRunExecutable()
	if path == "" {
		return
	}
	s.launchExecutable(path, true)
}

// CancelRunExecutable 关闭「设为可执行并运行」确认弹窗并释放会话数据。
func (s *AppState) CancelRunExecutable() {
	s.RunConfirmOpen = false
	s.RunConfirmPath = ""
	s.RunConfirmName = ""
}

// launchExecutable 在后台补齐执行位（可选）并直接运行目标文件；任何失败都弹错误 Toast，
// 避免出现「点了没反应」的静默失败。
func (s *AppState) launchExecutable(path string, makeExec bool) {
	lang := s.Lang
	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		if makeExec {
			if err := platform.MakeExecutable(path); err != nil {
				s.pushToast(i18n.T(lang, i18n.ToastRunFailed), err.Error(), true)
				return
			}
		}
		if err := platform.RunExecutable(path); err != nil {
			s.pushToast(i18n.T(lang, i18n.ToastRunFailed), err.Error(), true)
			return
		}
		s.enqueueOpResult(opResult{recordRecent: path})
	}()
}
