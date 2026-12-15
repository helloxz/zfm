package config

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

// Paths 统一管理应用的配置、持久业务数据（如索引库）与可重建缓存目录。
// 生产环境遵循各平台系统标准路径；dev 开发模式自动隔离在项目根目录的 data/ 下，避免与正式版冲突。
type Paths struct {
	ConfigDir     string // 轻量配置目录（settings.json、bookmarks.json、快捷键等）
	DataDir       string // 持久业务数据目录（搜索索引、历史库等）
	CacheDir      string // 可随时清空重建的缓存目录（缩略图、图标磁盘缓存等）
	LogDir        string // 本地日志目录（错误与复制/移动/删除操作概要，仅供用户自查）
	SettingsPath  string // 主设置文件完整路径
	BookmarksPath string // 个人收藏独立存储文件（有序列表 + 颜色 + 别名）
	ImgURLPath    string // ImgURL 图床独立配置文件（明文 Token，0600 权限，按需创建）
	SessionPath   string // 上次关闭前的标签页会话快照（按开关启停，放 DataDir）
	RecentPath    string // 跨平台「最近打开」文件历史（最多 100 条 LRU，放 DataDir）
	IsDev         bool   // 当前是否处于开发隔离模式
}

// Settings 表示需要跨会话持久化的轻量用户设置。
type Settings struct {
	Theme        string `json:"theme"`         // "system" | "light" | "dark"
	Lang         string `json:"lang"`          // "zh" | "en"
	ViewMode     string `json:"view_mode"`     // "list" | "grid"
	ShowHidden   bool   `json:"show_hidden"`   // 是否显示隐藏文件
	FoldersFirst bool   `json:"folders_first"` // 是否保持文件夹置顶（默认 false：混合排序）
	SortBy       string `json:"sort_by"`       // "name" | "modified" | "kind" | "size"
	SortAsc      bool   `json:"sort_asc"`      // true 升序；false 降序
	// EditorWordWrap 是内置文本编辑器的默认自动换行偏好（跨文件、跨会话生效）。
	EditorWordWrap bool `json:"editor_word_wrap"`
	// AnonymousStats 是匿名使用统计开关（默认开启，仅上报版本/系统/架构等非个人信息）。
	AnonymousStats bool `json:"anonymous_stats"`
	// BookmarksCollapsed 记忆侧边栏「个人收藏」分组的折叠状态（默认展开）。
	BookmarksCollapsed bool `json:"bookmarks_collapsed"`
	// QuickAccessCollapsed 记忆侧边栏「快速访问」分组的折叠状态（默认展开）。
	QuickAccessCollapsed bool `json:"quick_access_collapsed"`
	// QuickAccessHidden 是用户在设置中隐藏的快速访问入口选项 ID 列表（如 recent/home/onedrive/desktop…），
	// 缺省为空表示全部显示；只保存稳定 ID，不受界面语言或平台展示名影响。
	QuickAccessHidden []string `json:"quick_access_hidden,omitempty"`
	// LocationsCollapsed 记忆侧边栏「位置与设备」分组的折叠状态（默认展开）。
	LocationsCollapsed bool `json:"locations_collapsed"`
	// SidebarWidth 是左侧边栏的用户拖拽宽度（DIP），越界值加载时统一钳制。
	SidebarWidth float32 `json:"sidebar_width"`
	// AudioVolume 是音频迷你播放器记住的音量（0~1）；缺省字段回退内置默认值。
	AudioVolume float64 `json:"audio_volume"`
	// RestoreTabs 控制启动时是否自动恢复上次关闭前的标签页与分栏布局（默认关闭）。
	RestoreTabs bool `json:"restore_tabs"`
}

// DefaultSettings 返回默认设置。
func DefaultSettings() Settings {
	return Settings{
		Theme:        "system",
		Lang:         "zh",
		ViewMode:     "list",
		ShowHidden:   false,
		FoldersFirst: false,
		SortBy:       "modified",
		SortAsc:      false,
		// 匿名统计默认开启（用户可在设置弹窗中随时关闭）
		AnonymousStats: true,
		// 侧边栏默认宽度（与最小值一致，只能向右拖宽）
		SidebarWidth: core.DefaultSidebarWidth,
		// 音频迷你播放器默认音量
		AudioVolume: core.DefaultAudioVolume,
	}
}

// IsDevMode 判断当前进程是否由 `go tool mygo dev` 以开发模式启动。
func IsDevMode() bool {
	return os.Getenv("MYGO_DEV") == "1" || strings.EqualFold(os.Getenv("MYGO_ENV"), "development")
}

// ResolvePaths 按优先级解析配置/数据/缓存目录：
//  1. 显式环境变量 ZFM_DATA_DIR（便于便携部署或多实例调试）
//  2. 开发模式（MYGO_DEV=1 / MYGO_ENV=development）：隔离到 <project>/data/{config,data,cache}
//  3. 生产环境：按平台标准分层（macOS: Application Support + Caches；Windows: %AppData% + %LocalAppData%）
func ResolvePaths() (Paths, error) {
	if custom := strings.TrimSpace(os.Getenv("ZFM_DATA_DIR")); custom != "" {
		return buildScopedPaths(filepath.Clean(custom), IsDevMode()), nil
	}

	if IsDevMode() {
		root := findProjectRoot()
		if root == "" {
			var err error
			root, err = os.Getwd()
			if err != nil {
				return Paths{}, err
			}
		}
		return buildScopedPaths(filepath.Join(root, "data"), true), nil
	}

	cfgBase, err := os.UserConfigDir()
	if err != nil {
		return Paths{}, err
	}
	configDir := filepath.Join(cfgBase, "zfm")
	cacheBase, cacheErr := os.UserCacheDir()

	dataDir := configDir
	cacheDir := filepath.Join(configDir, "cache")
	if cacheErr == nil && cacheBase != "" {
		if runtime.GOOS == "windows" {
			// Windows 下索引与大缓存放入 %LocalAppData%，避免拖慢 Roaming 配置同步
			dataDir = filepath.Join(cacheBase, "zfm")
			cacheDir = filepath.Join(cacheBase, "zfm", "cache")
		} else {
			cacheDir = filepath.Join(cacheBase, "zfm")
		}
	}

	return Paths{
		ConfigDir:     configDir,
		DataDir:       dataDir,
		CacheDir:      cacheDir,
		LogDir:        resolveProdLogDir(dataDir),
		SettingsPath:  filepath.Join(configDir, "settings.json"),
		BookmarksPath: filepath.Join(configDir, "bookmarks.json"),
		ImgURLPath:    filepath.Join(configDir, "imgurl.json"),
		SessionPath:   filepath.Join(dataDir, "session.json"),
		RecentPath:    filepath.Join(dataDir, "recent.json"),
		IsDev:         false,
	}, nil
}

// resolveProdLogDir 返回正式版的本地日志目录：
// macOS 遵循系统惯例放到 ~/Library/Logs/zfm，Windows 放到 %LocalAppData%\zfm\logs，
// Linux 遵循 XDG 规范（$XDG_STATE_HOME/zfm/logs，缺省 ~/.local/state/zfm/logs）。
// 解析失败时退回数据目录下的 logs，保证日志功能不会因为路径不可得而整体失效。
func resolveProdLogDir(dataDir string) string {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		if home != "" {
			return filepath.Join(home, "Library", "Logs", "zfm")
		}
	case "windows":
		if base, err := os.UserCacheDir(); err == nil && base != "" {
			return filepath.Join(base, "zfm", "logs")
		}
	default:
		if state := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); state != "" {
			return filepath.Join(state, "zfm", "logs")
		}
		if home != "" {
			return filepath.Join(home, ".local", "state", "zfm", "logs")
		}
	}
	return filepath.Join(dataDir, "logs")
}

// DefaultPath 返回当前运行模式下主设置文件（settings.json）的完整路径。
func DefaultPath() (string, error) {
	p, err := ResolvePaths()
	if err != nil {
		return "", err
	}
	return p.SettingsPath, nil
}

func buildScopedPaths(root string, isDev bool) Paths {
	cfgDir := filepath.Join(root, "config")
	dataDir := filepath.Join(root, "data")
	return Paths{
		ConfigDir:     cfgDir,
		DataDir:       dataDir,
		CacheDir:      filepath.Join(root, "cache"),
		LogDir:        filepath.Join(dataDir, "logs"),
		SettingsPath:  filepath.Join(cfgDir, "settings.json"),
		BookmarksPath: filepath.Join(cfgDir, "bookmarks.json"),
		ImgURLPath:    filepath.Join(cfgDir, "imgurl.json"),
		SessionPath:   filepath.Join(dataDir, "session.json"),
		RecentPath:    filepath.Join(dataDir, "recent.json"),
		IsDev:         isDev,
	}
}

// findProjectRoot 从当前工作目录或可执行文件路径向上查找包含 go.mod 的项目根目录，
// 确保 macOS 下从 .mygo/*.app 启动开发版时仍能准确定位到项目根下的 data/ 目录。
func findProjectRoot() string {
	if wd, err := os.Getwd(); err == nil {
		if root := walkUpForGoMod(wd); root != "" {
			return root
		}
	}
	if exe, err := os.Executable(); err == nil {
		if root := walkUpForGoMod(filepath.Dir(exe)); root != "" {
			return root
		}
	}
	return ""
}

func walkUpForGoMod(start string) string {
	dir := filepath.Clean(start)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// LoadFrom 从指定 JSON 文件读取设置；文件不存在或格式损坏时静默回退到默认值，不阻塞启动。
func LoadFrom(path string) Settings {
	def := DefaultSettings()
	if path == "" {
		return def
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return def
	}
	var p Settings
	if err := json.Unmarshal(data, &p); err != nil {
		return def
	}
	if p.Theme == "" {
		p.Theme = def.Theme
	}
	if p.Lang == "" {
		p.Lang = def.Lang
	}
	if p.ViewMode == "" {
		p.ViewMode = def.ViewMode
	}
	// 配置缺少 sort_by 字段时回退到新的默认排序（修改时间降序）；
	// sort_asc 缺省为零值 false，恰好与降序默认一致。
	if p.SortBy == "" {
		p.SortBy = def.SortBy
	}
	// 侧边栏宽度：旧配置没有该字段（零值）时回退默认宽度，异常值钳制到合法区间。
	p.SidebarWidth = core.ClampSidebarWidth(p.SidebarWidth)
	// 音频音量：非法值（NaN/负数）回退默认，超过 1 钳制到 1；缺省字段在下面按默认处理。
	switch {
	case math.IsNaN(p.AudioVolume) || p.AudioVolume < 0:
		p.AudioVolume = def.AudioVolume
	case p.AudioVolume > 1:
		p.AudioVolume = 1
	}
	// anonymous_stats 默认 true：老版本配置文件没有该字段时必须按「开启」处理，
	// 否则 bool 零值会让所有老用户被静默当成已关闭，统计数据直接归零。
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) == nil {
		if _, ok := fields["anonymous_stats"]; !ok {
			p.AnonymousStats = def.AnonymousStats
		}
		// audio_volume 缺省时回退默认音量；显式写入 0 表示静音，需要保留。
		if _, ok := fields["audio_volume"]; !ok {
			p.AudioVolume = def.AudioVolume
		}
	}
	return p
}

// SaveTo 以“写临时文件 + 原子重命名”的方式保存设置，防止异常退出导致配置文件损坏。
func SaveTo(path string, p Settings) error {
	if path == "" {
		return nil
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

// writeFileAtomic 以同目录临时文件 + rename 的方式落盘：任何时刻磁盘上都是一份完整文件，
// 进程异常退出也不会留下半截 JSON。
func writeFileAtomic(path string, data []byte) error {
	return writeFileAtomicMode(path, data, 0o644)
}

func writeFileAtomicMode(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	// 显式调整权限，避免已存在的同名 .tmp 沿用旧权限。
	_ = os.Chmod(tmp, perm)
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Apply 将已加载的设置应用到 core.AppState。
func Apply(s *core.AppState, p Settings) {
	if s == nil {
		return
	}
	switch p.Theme {
	case "light":
		s.ThemeMode = theme.ModeLight
	case "dark":
		s.ThemeMode = theme.ModeDark
	default:
		s.ThemeMode = theme.ModeSystem
	}

	if p.Lang == "en" {
		s.Lang = i18n.LangEN
	} else {
		s.Lang = i18n.LangZH
	}

	if p.ViewMode == "grid" {
		s.ViewMode = core.ViewGrid
	} else {
		s.ViewMode = core.ViewList
	}

	s.ShowHidden = p.ShowHidden
	s.FoldersFirst = p.FoldersFirst
	s.EditorWordWrap = p.EditorWordWrap
	s.AnonymousStats = p.AnonymousStats
	s.BookmarksCollapsed = p.BookmarksCollapsed
	s.QuickAccessCollapsed = p.QuickAccessCollapsed
	s.ApplyQuickAccessHidden(p.QuickAccessHidden)
	s.LocationsCollapsed = p.LocationsCollapsed
	s.SidebarWidth = core.ClampSidebarWidth(p.SidebarWidth)
	s.SetAudioVolume(p.AudioVolume)
	s.RestoreTabs = p.RestoreTabs

	// 排序作为「最近使用的排序」全局偏好：同步到所有已打开面板；
	// 首屏目录此时可能仍在后台扫描，扫描结果应用阶段会检测条件不一致并按最新排序重建。
	s.SortBy = fsops.ParseSortField(p.SortBy)
	s.SortAsc = p.SortAsc
	for _, tb := range s.Tabs {
		for _, pane := range tb.Panes {
			pane.SortBy = s.SortBy
			pane.SortAsc = s.SortAsc
			pane.RebuildVisible(s.ShowHidden, s.FoldersFirst)
		}
	}
}

// Snapshot 从 core.AppState 提取当前设置快照用于持久化保存。
func Snapshot(s *core.AppState) Settings {
	p := DefaultSettings()
	if s == nil {
		return p
	}
	switch s.ThemeMode {
	case theme.ModeLight:
		p.Theme = "light"
	case theme.ModeDark:
		p.Theme = "dark"
	default:
		p.Theme = "system"
	}

	if s.Lang == i18n.LangEN {
		p.Lang = "en"
	} else {
		p.Lang = "zh"
	}

	if s.ViewMode == core.ViewGrid {
		p.ViewMode = "grid"
	} else {
		p.ViewMode = "list"
	}

	p.ShowHidden = s.ShowHidden
	p.FoldersFirst = s.FoldersFirst
	p.EditorWordWrap = s.EditorWordWrap
	p.AnonymousStats = s.AnonymousStats
	p.BookmarksCollapsed = s.BookmarksCollapsed
	p.QuickAccessCollapsed = s.QuickAccessCollapsed
	p.QuickAccessHidden = s.QuickAccessHiddenIDs()
	p.LocationsCollapsed = s.LocationsCollapsed
	p.SidebarWidth = core.ClampSidebarWidth(s.SidebarWidth)
	p.AudioVolume = s.AudioVolumePreference()
	p.RestoreTabs = s.RestoreTabs
	p.SortBy = s.SortBy.String()
	p.SortAsc = s.SortAsc
	return p
}
