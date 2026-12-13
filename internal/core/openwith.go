package core

import (
	"path/filepath"
	"strings"

	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// CopyPathText 将选中条目（或当前目录）的完整绝对路径写入系统剪贴板，多选时按换行拼接。
// 与「复制」「剪切」保持一致：写入成功时静默不弹 Toast，仅失败时弹出错误提示。
func (s *AppState) CopyPathText(paths []string) {
	if len(paths) == 0 {
		return
	}
	cleanPaths := make([]string, 0, len(paths))
	for _, p := range paths {
		if p == "" || platform.IsVirtualPath(p) {
			continue
		}
		cleanPaths = append(cleanPaths, platform.CleanPath(p))
	}
	if len(cleanPaths) == 0 {
		return
	}

	lang := s.Lang
	text := strings.Join(cleanPaths, "\n")
	if err := platform.WriteClipboardText(text); err != nil {
		s.pushToast(i18n.T(lang, i18n.ToastOpFailed), err.Error(), true)
	}
}

// RefreshInstalledAppsAsync 在后台 goroutine 异步枚举本机已安装应用（用于 macOS「打开方式」推荐子菜单，带并发去重）。
func (s *AppState) RefreshInstalledAppsAsync() {
	if platform.SupportsSystemOpenWithDialog() {
		return
	}
	s.asyncMu.Lock()
	if s.installedAppsLoading {
		s.asyncMu.Unlock()
		return
	}
	s.installedAppsLoading = true
	s.asyncMu.Unlock()

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		apps, err := platform.InstalledApps()
		s.asyncMu.Lock()
		s.installedAppsLoading = false
		if err == nil {
			s.pendingOps = append(s.pendingOps, opResult{installedApps: &apps})
		}
		wake := s.onWake
		s.asyncMu.Unlock()
		if wake != nil {
			wake()
		}
	}()
}

// OpenWithApp 在后台使用指定外部应用程序打开目标文件。
func (s *AppState) OpenWithApp(filePath, appPath string) {
	if filePath == "" || appPath == "" {
		return
	}
	lang := s.Lang
	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		if err := platform.OpenWithApp(filePath, appPath); err != nil {
			s.pushToast(i18n.T(lang, i18n.ToastOpFailed), err.Error(), true)
			return
		}
		s.enqueueOpResult(opResult{recordRecent: filePath})
	}()
}

// OpenWithOther 弹出原生应用选择器（如 macOS /Applications 面板），用户选定后以该应用打开目标文件。
func (s *AppState) OpenWithOther(filePath string) {
	if filePath == "" {
		return
	}
	lang := s.Lang
	title := i18n.T(lang, i18n.PickAppTitle)
	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		appPath, err := platform.PickOpenWithApp(title)
		if err != nil {
			s.pushToast(i18n.T(lang, i18n.ToastOpFailed), err.Error(), true)
			return
		}
		if appPath == "" {
			return
		}
		if err := platform.OpenWithApp(filePath, appPath); err != nil {
			s.pushToast(i18n.T(lang, i18n.ToastOpFailed), err.Error(), true)
			return
		}
		s.enqueueOpResult(opResult{recordRecent: filePath})
	}()
}

// OpenWithSystemDialog 唤起系统原生「打开方式」对话框（Windows 专用）。
func (s *AppState) OpenWithSystemDialog(filePath string) {
	if filePath == "" {
		return
	}
	lang := s.Lang
	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		if err := platform.ShowSystemOpenWithDialog(filePath); err != nil {
			s.pushToast(i18n.T(lang, i18n.ToastOpFailed), err.Error(), true)
			return
		}
		s.enqueueOpResult(opResult{recordRecent: filePath})
	}()
}

// OpenWithCandidateAppPaths 返回所有可能出现在「在…中打开」与「打开方式」菜单中的应用路径，
// 供 UI 层在后台一次性预热原生 16pt 菜单图标（仅预热匹配候选，避免扫描无关应用）。
func (s *AppState) OpenWithCandidateAppPaths() []string {
	seen := make(map[string]struct{}, 24)
	var out []string
	add := func(p string) {
		if p == "" {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	for _, t := range s.OpenInTargets {
		if p := s.OpenInIconPaths[t]; p != "" {
			add(p)
		}
	}
	for _, rule := range allOpenWithRules {
		for _, app := range s.InstalledApps {
			if app.Path != "" && matchInstalledApp(app, rule) {
				add(app.Path)
				break
			}
		}
	}
	return out
}

// allOpenWithRules 汇总全部「打开方式」推荐候选规则，供后台图标预热复用。
var allOpenWithRules = []appMatchRule{
	ruleVSCode, ruleVSCodeInsiders, ruleZed, ruleCursor, ruleSublime,
	ruleTextEdit, ruleCotEditor, ruleXcode, ruleTypora, ruleObsidian,
	rulePreview, rulePhotos, ruleSafari, ruleChrome, ruleArc, ruleFirefox,
	ruleFigma, rulePhotoshop, rulePixelmator, ruleQuickTime, ruleIINA,
	ruleVLC, ruleMusic, ruleWord, ruleExcel, rulePowerPoint,
	rulePages, ruleNumbers, ruleKeynote, ruleWPS, rulePDFExpert,
	ruleAcrobat, ruleArchiveUtil, ruleKeka, ruleUnarchiver,
}

// RecommendOpenWithApps 根据文件类型与扩展名，从内存缓存的已安装应用列表中按优先级筛选推荐应用（零 I/O）。
func (s *AppState) RecommendOpenWithApps(entry fsops.Entry) []platform.InstalledApp {
	if len(s.InstalledApps) == 0 || entry.IsDir || entry.Kind == fsops.KindApp {
		return nil
	}
	rules := openWithRulesFor(entry)
	if len(rules) == 0 {
		return nil
	}

	const maxRecommended = 10
	out := make([]platform.InstalledApp, 0, min(len(rules), maxRecommended))
	seen := make(map[string]struct{}, maxRecommended)

	for _, rule := range rules {
		if len(out) >= maxRecommended {
			break
		}
		for _, app := range s.InstalledApps {
			if app.Path == "" || app.Name == "" {
				continue
			}
			if _, ok := seen[app.Path]; ok {
				continue
			}
			if matchInstalledApp(app, rule) {
				seen[app.Path] = struct{}{}
				out = append(out, app)
				break
			}
		}
	}
	return out
}

type appMatchRule struct {
	bundleID string // 小写 Bundle ID（优先精确匹配）
	name     string // 小写应用名或 .app 文件名（无后缀）
}

var (
	ruleVSCode         = appMatchRule{bundleID: "com.microsoft.vscode", name: "visual studio code"}
	ruleVSCodeInsiders = appMatchRule{bundleID: "com.microsoft.vscodeinsiders", name: "visual studio code - insiders"}
	ruleZed            = appMatchRule{bundleID: "dev.zed.zed", name: "zed"}
	ruleCursor         = appMatchRule{bundleID: "com.todesktop.230313mzl4w4u92", name: "cursor"}
	ruleSublime        = appMatchRule{bundleID: "com.sublimetext.4", name: "sublime text"}
	ruleTextEdit       = appMatchRule{bundleID: "com.apple.textedit", name: "textedit"}
	ruleCotEditor      = appMatchRule{bundleID: "com.coteditor.coteditor", name: "coteditor"}
	ruleXcode          = appMatchRule{bundleID: "com.apple.dt.xcode", name: "xcode"}
	ruleTypora         = appMatchRule{bundleID: "abnerworks.typora", name: "typora"}
	ruleObsidian       = appMatchRule{bundleID: "md.obsidian", name: "obsidian"}
	rulePreview        = appMatchRule{bundleID: "com.apple.preview", name: "preview"}
	rulePhotos         = appMatchRule{bundleID: "com.apple.photos", name: "photos"}
	ruleSafari         = appMatchRule{bundleID: "com.apple.safari", name: "safari"}
	ruleChrome         = appMatchRule{bundleID: "com.google.chrome", name: "google chrome"}
	ruleArc            = appMatchRule{bundleID: "company.thebrowser.browser", name: "arc"}
	ruleFirefox        = appMatchRule{bundleID: "org.mozilla.firefox", name: "firefox"}
	ruleFigma          = appMatchRule{bundleID: "com.figma.desktop", name: "figma"}
	rulePhotoshop      = appMatchRule{bundleID: "com.adobe.photoshop", name: "adobe photoshop"}
	rulePixelmator     = appMatchRule{bundleID: "com.pixelmatorteam.pixelmator.x", name: "pixelmator pro"}
	ruleQuickTime      = appMatchRule{bundleID: "com.apple.quicktimeplayerx", name: "quicktime player"}
	ruleIINA           = appMatchRule{bundleID: "com.colliderli.iina", name: "iina"}
	ruleVLC            = appMatchRule{bundleID: "org.videolan.vlc", name: "vlc"}
	ruleMusic          = appMatchRule{bundleID: "com.apple.music", name: "music"}
	ruleWord           = appMatchRule{bundleID: "com.microsoft.word", name: "microsoft word"}
	ruleExcel          = appMatchRule{bundleID: "com.microsoft.excel", name: "microsoft excel"}
	rulePowerPoint     = appMatchRule{bundleID: "com.microsoft.powerpoint", name: "microsoft powerpoint"}
	rulePages          = appMatchRule{bundleID: "com.apple.iwork.pages", name: "pages"}
	ruleNumbers        = appMatchRule{bundleID: "com.apple.iwork.numbers", name: "numbers"}
	ruleKeynote        = appMatchRule{bundleID: "com.apple.iwork.keynote", name: "keynote"}
	ruleWPS            = appMatchRule{bundleID: "com.kingsoft.wpsoffice.mac", name: "wpsoffice"}
	rulePDFExpert      = appMatchRule{bundleID: "com.readdle.pdfexpert-mac", name: "pdf expert"}
	ruleAcrobat        = appMatchRule{bundleID: "com.adobe.reader", name: "adobe acrobat"}
	ruleArchiveUtil    = appMatchRule{bundleID: "com.apple.archiveutility", name: "archive utility"}
	ruleKeka           = appMatchRule{bundleID: "com.aone.keka", name: "keka"}
	ruleUnarchiver     = appMatchRule{bundleID: "cx.c3.theunarchiver", name: "the unarchiver"}
)

func openWithRulesFor(entry fsops.Entry) []appMatchRule {
	ext := strings.ToLower(entry.Ext)
	switch ext {
	case "pdf":
		return []appMatchRule{rulePreview, rulePDFExpert, ruleAcrobat, ruleSafari, ruleChrome, ruleArc, ruleFirefox}
	case "md", "markdown":
		return []appMatchRule{ruleVSCode, ruleZed, ruleCursor, ruleTypora, ruleObsidian, ruleTextEdit, ruleSublime, ruleCotEditor}
	case "html", "htm":
		return []appMatchRule{ruleSafari, ruleChrome, ruleArc, ruleFirefox, ruleVSCode, ruleZed, ruleCursor, ruleTextEdit}
	case "svg":
		return []appMatchRule{ruleSafari, ruleChrome, rulePreview, ruleFigma, ruleVSCode, ruleZed, ruleTextEdit}
	case "doc", "docx", "rtf", "pages":
		return []appMatchRule{ruleWord, rulePages, ruleWPS, ruleTextEdit, rulePreview}
	case "xls", "xlsx", "numbers":
		return []appMatchRule{ruleExcel, ruleNumbers, ruleWPS, rulePreview}
	case "ppt", "pptx", "key":
		return []appMatchRule{rulePowerPoint, ruleKeynote, ruleWPS, rulePreview}
	case "mp4", "mov", "mkv", "avi", "webm", "m4v", "flv":
		return []appMatchRule{ruleIINA, ruleVLC, ruleQuickTime, ruleChrome, ruleSafari}
	case "mp3", "wav", "flac", "m4a", "aac", "ogg":
		return []appMatchRule{ruleIINA, ruleVLC, ruleQuickTime, ruleMusic}
	}

	switch entry.Kind {
	case fsops.KindCode, fsops.KindConfig:
		return []appMatchRule{ruleVSCode, ruleVSCodeInsiders, ruleZed, ruleCursor, ruleSublime, ruleCotEditor, ruleXcode, ruleTextEdit}
	case fsops.KindPDF:
		return []appMatchRule{rulePreview, rulePDFExpert, ruleAcrobat, ruleSafari, ruleChrome, ruleArc, ruleFirefox}
	case fsops.KindMarkdown:
		return []appMatchRule{ruleVSCode, ruleZed, ruleCursor, ruleTypora, ruleObsidian, ruleTextEdit, ruleSublime, ruleCotEditor}
	case fsops.KindDoc, fsops.KindSpreadsheet, fsops.KindPresentation, fsops.KindText:
		return []appMatchRule{ruleTextEdit, ruleVSCode, ruleZed, ruleCursor, ruleSublime, ruleCotEditor, rulePreview}
	case fsops.KindImage:
		return []appMatchRule{rulePreview, rulePhotos, rulePhotoshop, rulePixelmator, ruleFigma, ruleSafari, ruleChrome, ruleFirefox}
	case fsops.KindVideo:
		return []appMatchRule{ruleIINA, ruleVLC, ruleQuickTime, ruleChrome, ruleSafari}
	case fsops.KindAudio:
		return []appMatchRule{ruleIINA, ruleVLC, ruleQuickTime, ruleMusic}
	case fsops.KindArchive, fsops.KindDiskImage:
		return []appMatchRule{ruleArchiveUtil, ruleKeka, ruleUnarchiver}
	default:
		return []appMatchRule{ruleTextEdit, ruleVSCode, ruleZed, ruleCursor, ruleSublime, rulePreview, ruleQuickTime, ruleSafari, ruleChrome}
	}
}

func matchInstalledApp(app platform.InstalledApp, rule appMatchRule) bool {
	if rule.bundleID != "" && strings.EqualFold(app.ID, rule.bundleID) {
		return true
	}
	if rule.name == "" {
		return false
	}
	if strings.EqualFold(app.Name, rule.name) {
		return true
	}
	// 同时兼容按英文 .app 包名匹配（如系统语言为中文时 app.Name="文本编辑"，而 Path 仍为 ".../TextEdit.app"）
	base := filepath.Base(app.Path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if strings.EqualFold(stem, rule.name) {
		return true
	}
	// 兼容带版本号的应用名（如 "Adobe Photoshop 2025"）
	if strings.HasPrefix(strings.ToLower(stem), rule.name+" ") {
		return true
	}
	return false
}
