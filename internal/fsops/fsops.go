package fsops

import (
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"zfm/internal/platform"
)

// EntryKind 表示文件条目的语义分类，用于图标形态、语义着色、类型列展示与按类型排序。
type EntryKind uint8

const (
	KindFolder EntryKind = iota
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
)

// SortField 表示详细列表的排序字段。
type SortField uint8

const (
	SortName SortField = iota
	SortModTime
	SortKind
	SortSize
)

// String 返回排序字段的稳定持久化标识（写入 settings.json 时使用）。
func (f SortField) String() string {
	switch f {
	case SortModTime:
		return "modified"
	case SortKind:
		return "kind"
	case SortSize:
		return "size"
	default:
		return "name"
	}
}

// ParseSortField 将持久化标识解析为排序字段；未知或空值回退名称排序，保证旧配置平滑迁移。
func ParseSortField(s string) SortField {
	switch s {
	case "modified":
		return SortModTime
	case "kind":
		return SortKind
	case "size":
		return SortSize
	default:
		return SortName
	}
}

// Entry 保存单个目录项的只读展示快照。
// 在后台扫描阶段一次性预计算 NameLower / Badge / SizeText / ModTimeText，避免渲染帧内重复分配与格式化。
type Entry struct {
	Name        string
	NameLower   string
	Path        string
	Ext         string
	Badge       string // 网格视图图标底板使用的极简大写后缀角标（≤4 ASCII 字符，文件夹/应用/过长后缀为空）
	Kind        EntryKind
	Size        int64
	ModTime     int64 // Unix 秒时间戳，比 time.Time 更紧凑且便于直接比较
	SizeText    string
	ModTimeText string
	// Location 仅在跨目录虚拟视图（如「最近打开」）中预计算，保存精简父目录路径，渲染帧零字符串拼接。
	Location   string
	IsDir      bool
	Hidden      bool
	// Executable 表示该条目是否为带执行位的普通文件（软链取目标文件判定）。
	// 在后台扫描阶段一次性算好，供「直接运行」入口零 I/O 判断。
	Executable bool
}

// ReadDir 分批读取指定目录，每批次检测 ctx 取消信号。
// 相比一次性 os.ReadDir，快速切换大目录时可以及时中止过期任务并释放内存。
func ReadDir(ctx context.Context, dirPath string) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if platform.IsVirtualTrash(dirPath) {
		return ReadVirtualTrash(ctx)
	}

	f, err := os.Open(dirPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	// 预计算已规范化的目录前缀，替代循环内逐条 filepath.Join（避免每条条目重复 filepath.Clean 扫描与分配）。
	dirPrefix := dirJoinPrefix(dirPath)

	const batchSize = 512
	var entries []Entry

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		dirEntries, readErr := f.ReadDir(batchSize)
		if len(dirEntries) > 0 {
			if entries == nil {
				entries = make([]Entry, 0, len(dirEntries))
			}
			for _, de := range dirEntries {
				entries = append(entries, buildEntry(dirPrefix, de))
			}
		}

		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return nil, readErr
		}
	}

	return entries, nil
}

// dirJoinPrefix 计算与 filepath.Join(dirPath, name) 等价的拼接前缀。
func dirJoinPrefix(dirPath string) string {
	clean := filepath.Clean(dirPath)
	if clean == "." {
		return ""
	}
	sep := string(filepath.Separator)
	if strings.HasSuffix(clean, sep) {
		return clean
	}
	return clean + sep
}

func buildEntry(dirPrefix string, de os.DirEntry) Entry {
	name := de.Name()
	fullPath := dirPrefix + name
	isDir := de.IsDir()

	var size int64
	var modUnix int64
	var modText string
	var entryInfo os.FileInfo
	// execInfo 仅用于判定执行位：软链必须取 os.Stat 的目标信息，
	// 因为 Lstat 返回的链接自身权限位恒为 0777，直接用会把所有软链误判成可执行。
	var execInfo os.FileInfo

	// 对符号链接尝试跟随 Stat，以准确识别指向目录的软链；损坏软链则回退到 Lstat 信息。
	// 隐藏标志必须取「链接自身」的 Lstat 信息：macOS 的 /etc、/var、/tmp 是带 hidden 标志的软链，
	// 而目标 /private/etc 等反而没有标志，跟随目标会让它们误判为可见。
	isSymlink := de.Type()&os.ModeSymlink != 0
	if isSymlink {
		if linkInfo, err := de.Info(); err == nil {
			entryInfo = linkInfo
		}
		if targetInfo, err := os.Stat(fullPath); err == nil {
			execInfo = targetInfo
			isDir = targetInfo.IsDir()
			if !isDir {
				size = targetInfo.Size()
			}
			mt := targetInfo.ModTime()
			modUnix = mt.Unix()
			modText = formatModTime(mt)
		}
	}

	if modText == "" {
		if info, err := de.Info(); err == nil {
			entryInfo = info
			if !isSymlink {
				execInfo = info
			}
			if !isDir {
				size = info.Size()
			}
			mt := info.ModTime()
			modUnix = mt.Unix()
			modText = formatModTime(mt)
		} else {
			modText = "--"
		}
	}

	nameLower := strings.ToLower(name)
	ext := ""
	badge := ""
	sizeText := "--"
	kind := KindFolder
	// macOS .app 实质为目录包，将其识别为应用程序条目（IsDir=false），使双击/回车直接启动应用而非钻入 Contents/。
	if platform.IsAppBundle(name, isDir) {
		isDir = false
		ext = "app"
		kind = KindApp
	} else if !isDir {
		if rawExt := filepath.Ext(name); len(rawExt) > 1 {
			ext = strings.ToLower(rawExt[1:])
		}
		kind = classifyFile(nameLower, ext)
		badge = buildExtBadge(nameLower, ext)
		sizeText = FormatSize(size)
	}

	// 执行位只在「普通文件」上判定：目录、FIFO、套接字等即使带 x 位也不应作为可运行目标。
	executable := false
	if !isDir && execInfo != nil && execInfo.Mode().IsRegular() && execInfo.Mode().Perm()&0o111 != 0 {
		executable = true
	}

	return Entry{
		Name:        name,
		NameLower:   nameLower,
		Path:        fullPath,
		Ext:         ext,
		Badge:       badge,
		Kind:        kind,
		Size:        size,
		ModTime:     modUnix,
		SizeText:    sizeText,
		ModTimeText: modText,
		IsDir:       isDir,
		Hidden:      platform.IsHiddenWithInfo(name, fullPath, entryInfo),
		Executable:  executable,
	}
}

// StatFileEntry 为单条绝对文件路径构造只读展示快照，专供「最近打开」等跨目录虚拟视图在后台 goroutine 组装列表。
// 目标不存在、无权访问或为普通目录（macOS .app 包除外）时返回 ok=false，由调用方过滤隐藏。
// openedAt > 0 时用打开时间填充 ModTime / ModTimeText，使默认时间排序直接对齐「最近打开时间倒序」。
func StatFileEntry(fullPath string, openedAt int64, homeDir string) (Entry, bool) {
	clean := platform.CleanPath(fullPath)
	if clean == "" || platform.IsVirtualPath(clean) {
		return Entry{}, false
	}
	linkInfo, err := os.Lstat(clean)
	if err != nil {
		return Entry{}, false
	}

	isSymlink := linkInfo.Mode()&os.ModeSymlink != 0
	targetInfo := linkInfo
	if isSymlink {
		statInfo, statErr := os.Stat(clean)
		if statErr != nil {
			// 失效软链直接隐藏，避免最近打开里出现点击必报错的死项
			return Entry{}, false
		}
		targetInfo = statInfo
	}

	name := filepath.Base(clean)
	isDir := targetInfo.IsDir()
	// 「最近打开」只展示文件与 macOS .app 应用包，普通目录一律过滤。
	if isDir && !platform.IsAppBundle(name, true) {
		return Entry{}, false
	}

	nameLower := strings.ToLower(name)
	ext := ""
	badge := ""
	size := int64(0)
	sizeText := "--"
	kind := KindFile

	if platform.IsAppBundle(name, isDir) {
		isDir = false
		ext = "app"
		kind = KindApp
	} else {
		size = targetInfo.Size()
		if rawExt := filepath.Ext(name); len(rawExt) > 1 {
			ext = strings.ToLower(rawExt[1:])
		}
		kind = classifyFile(nameLower, ext)
		badge = buildExtBadge(nameLower, ext)
		sizeText = FormatSize(size)
	}

	modUnix := openedAt
	var modText string
	if modUnix > 0 {
		modText = formatModTime(time.Unix(modUnix, 0))
	} else {
		mt := targetInfo.ModTime()
		modUnix = mt.Unix()
		modText = formatModTime(mt)
	}

	executable := false
	if !isDir && targetInfo.Mode().IsRegular() && targetInfo.Mode().Perm()&0o111 != 0 {
		executable = true
	}

	return Entry{
		Name:        name,
		NameLower:   nameLower,
		Path:        clean,
		Ext:         ext,
		Badge:       badge,
		Kind:        kind,
		Size:        size,
		ModTime:     modUnix,
		SizeText:    sizeText,
		ModTimeText: modText,
		Location:    FormatLocation(filepath.Dir(clean), homeDir),
		IsDir:       false,
		Hidden:      platform.IsHiddenWithInfo(name, clean, linkInfo),
		Executable:  executable,
	}, true
}

// FormatLocation 将父目录绝对路径精简为更易扫读的展示串：主目录前缀折叠为 "~"。
func FormatLocation(dir, homeDir string) string {
	cleanDir := platform.CleanPath(dir)
	if cleanDir == "" {
		return ""
	}
	cleanHome := platform.CleanPath(homeDir)
	if cleanHome == "" {
		return cleanDir
	}
	if cleanDir == cleanHome {
		return "~"
	}
	sep := string(filepath.Separator)
	prefix := cleanHome
	if !strings.HasSuffix(prefix, sep) {
		prefix += sep
	}
	if strings.HasPrefix(cleanDir, prefix) {
		return "~" + sep + strings.TrimPrefix(cleanDir, prefix)
	}
	return cleanDir
}

// formatModTime 将时间格式化为 "2006-01-02 15:04"，使用固定栈数组直接写入避免 time.Format 的 layout 解析开销。
func formatModTime(t time.Time) string {
	y, m, d := t.Date()
	if y < 0 || y > 9999 {
		return t.Format("2006-01-02 15:04")
	}
	h, min, _ := t.Clock()
	var buf [16]byte
	buf[0] = byte('0' + y/1000)
	buf[1] = byte('0' + (y/100)%10)
	buf[2] = byte('0' + (y/10)%10)
	buf[3] = byte('0' + y%10)
	buf[4] = '-'
	buf[5] = byte('0' + int(m)/10)
	buf[6] = byte('0' + int(m)%10)
	buf[7] = '-'
	buf[8] = byte('0' + d/10)
	buf[9] = byte('0' + d%10)
	buf[10] = ' '
	buf[11] = byte('0' + h/10)
	buf[12] = byte('0' + h%10)
	buf[13] = ':'
	buf[14] = byte('0' + min/10)
	buf[15] = byte('0' + min%10)
	return string(buf[:])
}

// Subdir 表示一个直属子目录的名称与隐藏标记，专供路径输入框的自动补全使用。
// 相比完整 Entry 不携带大小、修改时间与图标分类，补全列表无需展示这些字段。
type Subdir struct {
	Name      string
	NameLower string // 预先小写化，供输入时高频前缀匹配复用，避免重复转换
	Hidden    bool
}

// CollectSubdirs 从已读取的目录条目中提取直属子目录并按名称（不区分大小写）排序。
// 在后台目录扫描完成时调用一次，之后渲染帧与输入时只做内存前缀过滤，零磁盘访问。
func CollectSubdirs(entries []Entry) []Subdir {
	count := 0
	for i := range entries {
		if entries[i].IsDir {
			count++
		}
	}
	if count == 0 {
		return nil
	}
	// 先精确计数再分配，避免大纯文件目录（0 子目录）在 PaneState.Subdirs 上长期滞留大块空容量。
	out := make([]Subdir, 0, count)
	for i := range entries {
		if !entries[i].IsDir {
			continue
		}
		out = append(out, Subdir{Name: entries[i].Name, NameLower: entries[i].NameLower, Hidden: entries[i].Hidden})
	}
	slices.SortFunc(out, func(a, b Subdir) int {
		return cmp.Compare(a.NameLower, b.NameLower)
	})
	return out
}

// ListSubdirs 轻量读取指定目录的直属子目录（不递归），只返回名称与隐藏标记。
// 与 ReadDir 相同地分批读取并检测 ctx 取消，但跳过大小、修改时间与类型分类计算，
// 供路径栏补全在后台按需低开销调用。
func ListSubdirs(ctx context.Context, dirPath string) ([]Subdir, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := os.Open(dirPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	dirPrefix := dirJoinPrefix(dirPath)

	const batchSize = 512
	var out []Subdir
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dirEntries, readErr := f.ReadDir(batchSize)
		for _, de := range dirEntries {
			name := de.Name()
			fullPath := dirPrefix + name
			isDir := de.IsDir()
			var info os.FileInfo
			// 软链目录在补全中应可用，因此仅在类型为软链时额外 Stat 一次
			if !isDir && de.Type()&os.ModeSymlink != 0 {
				if target, statErr := os.Stat(fullPath); statErr == nil {
					isDir = target.IsDir()
					info = target
				}
			}
			if !isDir {
				continue
			}
			out = append(out, Subdir{
				Name:      name,
				NameLower: strings.ToLower(name),
				Hidden:    platform.IsHiddenWithInfo(name, fullPath, info),
			})
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return nil, readErr
		}
	}
	slices.SortFunc(out, func(a, b Subdir) int {
		return cmp.Compare(a.NameLower, b.NameLower)
	})
	return out, nil
}

// FilterSubdirs 按已小写化的前缀过滤直属子目录，遵循隐藏文件开关并限制返回条数。
// 返回的名称用于直接拼接用户输入的目录部分，因此保持原始大小写。
//
// 点开头目录只在用户输入点前缀时才参与：主目录里点目录往往远超候选上限，空前缀时会把正常目录
// 全部挤掉；而输入 "." 或 ".s" 时用户明确想找隐藏目录，此时正常放行。
// 系统隐藏目录（如 /usr、~/Library，macOS 由 UF_HIDDEN 标记而非点前缀）仍按 showHidden 控制，
// 保证手动输路径时系统目录依然可以补全。
func FilterSubdirs(all []Subdir, lowerPrefix string, showHidden bool, limit int) []string {
	if len(all) == 0 {
		return nil
	}
	wantDotDirs := strings.HasPrefix(lowerPrefix, ".")
	out := make([]string, 0, min(len(all), limit))
	for _, sd := range all {
		if strings.HasPrefix(sd.Name, ".") && !wantDotDirs {
			continue
		}
		if sd.Hidden && !showHidden {
			continue
		}
		if lowerPrefix != "" && !strings.HasPrefix(sd.NameLower, lowerPrefix) {
			continue
		}
		out = append(out, sd.Name)
		if len(out) >= limit {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// FilterAndSort 根据隐藏文件开关、搜索关键字、排序条件与是否文件夹置顶生成新的可视快照切片。
// foldersFirst=true 时文件夹始终排在文件之前；false 时文件夹与文件按排序字段混合排列。
func FilterAndSort(all []Entry, showHidden bool, query string, field SortField, asc, foldersFirst bool) []Entry {
	out, _ := FilterAndSortInto(nil, all, showHidden, query, field, asc, foldersFirst)
	return out
}

// FilterAndSortInto 复用已有切片容量执行过滤与排序，减少高频搜索输入时的堆分配；
// 同时返回忽略搜索关键字但遵循 showHidden 的总条目数（供状态栏展示“匹配 X / Y”）。
func FilterAndSortInto(dst, all []Entry, showHidden bool, query string, field SortField, asc, foldersFirst bool) ([]Entry, int) {
	if len(all) == 0 {
		return nil, 0
	}
	q := strings.ToLower(strings.TrimSpace(query))

	out := dst[:0]
	if cap(out) < len(all) && q == "" {
		out = make([]Entry, 0, len(all))
	}

	unfilteredCount := 0
	for _, e := range all {
		if e.Hidden && !showHidden {
			continue
		}
		unfilteredCount++
		if q != "" && !strings.Contains(e.NameLower, q) {
			continue
		}
		out = append(out, e)
	}

	slices.SortFunc(out, func(a, b Entry) int {
		// 开启「文件夹置顶」时，文件夹始终排在文件之前；关闭时与文件完全混合排序
		if foldersFirst && a.IsDir != b.IsDir {
			if a.IsDir {
				return -1
			}
			return 1
		}

		var c int
		switch field {
		case SortModTime:
			c = cmp.Compare(a.ModTime, b.ModTime)
		case SortKind:
			if c = cmp.Compare(a.Kind, b.Kind); c == 0 {
				c = cmp.Compare(a.Ext, b.Ext)
			}
		case SortSize:
			c = cmp.Compare(a.Size, b.Size)
		default:
			c = cmp.Compare(a.NameLower, b.NameLower)
		}

		if c == 0 {
			c = cmp.Compare(a.NameLower, b.NameLower)
		}
		if !asc {
			return -c
		}
		return c
	})

	return out, unfilteredCount
}

// FormatSize 将字节数格式化为简洁易读的文件大小文本（基于栈上固定缓冲零反射格式化）。
func FormatSize(b int64) string {
	if b < 0 {
		return "--"
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
		tb = 1024 * gb
	)
	var buf [32]byte
	switch {
	case b < kb:
		out := strconv.AppendInt(buf[:0], b, 10)
		out = append(out, " B"...)
		return string(out)
	case b < mb:
		out := strconv.AppendFloat(buf[:0], float64(b)/kb, 'f', 1, 64)
		out = append(out, " KB"...)
		return string(out)
	case b < gb:
		out := strconv.AppendFloat(buf[:0], float64(b)/mb, 'f', 1, 64)
		out = append(out, " MB"...)
		return string(out)
	case b < tb:
		out := strconv.AppendFloat(buf[:0], float64(b)/gb, 'f', 2, 64)
		out = append(out, " GB"...)
		return string(out)
	default:
		out := strconv.AppendFloat(buf[:0], float64(b)/tb, 'f', 2, 64)
		out = append(out, " TB"...)
		return string(out)
	}
}

// FormatCapacity 把卷容量格式化为紧凑文本（如 "128.4 GB"、"2 TB"）。
// 与 FormatSize 的区别：小数位随量级收减并去掉末尾 0，避免侧边栏出现 "512.00 GB" 这类噪声。
func FormatCapacity(b uint64) string {
	value, unit := capacityValue(b)
	return value + " " + unit
}

// capacityValue 拆分出紧凑展示的「数值 + 单位」：按 1024 进制选单位，
// 数值 ≥100 取整、≥10 保留一位小数、其余两位，并去掉末尾多余的 0。
func capacityValue(b uint64) (value, unit string) {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
		tb = 1024 * gb
		pb = 1024 * tb
	)
	div := uint64(1)
	unit = "B"
	switch {
	case b >= pb:
		div, unit = pb, "PB"
	case b >= tb:
		div, unit = tb, "TB"
	case b >= gb:
		div, unit = gb, "GB"
	case b >= mb:
		div, unit = mb, "MB"
	case b >= kb:
		div, unit = kb, "KB"
	}
	v := float64(b) / float64(div)
	digits := 2
	if v >= 100 {
		digits = 0
	} else if v >= 10 {
		digits = 1
	}
	var buf [32]byte
	out := strconv.AppendFloat(buf[:0], v, 'f', digits, 64)
	// 去掉小数末尾的 0 与孤立的小数点（"2.00" → "2"、"128.40" → "128.4"）。
	dot := -1
	for i := 0; i < len(out); i++ {
		if out[i] == '.' {
			dot = i
			break
		}
	}
	if dot >= 0 {
		end := len(out)
		for end > dot+1 && out[end-1] == '0' {
			end--
		}
		if end == dot+1 {
			end = dot
		}
		out = out[:end]
	}
	return string(out), unit
}

// classifyFile 根据小写文件名与扩展名判定语义分类，在后台扫描阶段一次性计算。
func classifyFile(nameLower, ext string) EntryKind {
	// 优先识别常见无后缀构建/配置文件与多段 .env.* 配置文件
	switch nameLower {
	case "makefile", "dockerfile", "cmakelists.txt", "justfile", "rakefile", "gemfile", "vagrantfile", "procfile":
		return KindCode
	case ".env", ".gitignore", ".gitattributes", ".gitmodules", ".editorconfig", ".dockerignore",
		".npmrc", ".yarnrc", ".nvmrc", ".eslintrc", ".prettierrc", ".babelrc":
		return KindConfig
	case "license", "copying", "readme", "changelog", "authors", "notice":
		return KindText
	}
	if strings.HasPrefix(nameLower, ".env.") {
		return KindConfig
	}

	switch ext {
	case "pdf":
		return KindPDF
	case "doc", "docx", "pages", "odt", "rtf", "wps", "epub":
		return KindDoc
	case "xls", "xlsx", "xlsm", "xlsb", "numbers", "ods", "csv", "tsv":
		return KindSpreadsheet
	case "ppt", "pptx", "pptm", "key", "odp":
		return KindPresentation
	case "md", "markdown", "mdx", "mkd":
		return KindMarkdown
	case "txt", "log", "srt", "vtt", "ass", "nfo":
		return KindText
	case "go", "js", "mjs", "cjs", "ts", "mts", "cts", "tsx", "jsx",
		"py", "pyw", "rs", "c", "h", "cpp", "cc", "cxx", "hpp", "hh",
		"java", "kt", "kts", "swift", "m", "mm", "cs", "rb", "php",
		"sh", "zsh", "bash", "fish", "ps1", "lua", "r", "dart", "zig", "scala", "pl",
		"html", "htm", "css", "scss", "sass", "less", "vue", "svelte",
		"sql", "graphql", "gql", "proto", "mod", "sum", "diff", "patch",
		"dockerfile", "mk", "cmake", "tf", "hcl", "nix":
		return KindCode
	case "json", "jsonc", "json5", "yaml", "yml", "toml", "xml", "ini",
		"cfg", "conf", "config", "env", "plist", "properties", "lock",
		"editorconfig", "gitignore", "gitattributes", "dockerignore", "npmrc":
		return KindConfig
	case "png", "jpg", "jpeg", "gif", "webp", "svg", "bmp", "ico", "icns",
		"heic", "heif", "tiff", "tif", "avif", "psd", "ai", "fig", "raw", "cr2", "nef", "dng":
		return KindImage
	case "mp4", "mov", "mkv", "avi", "webm", "m4v", "flv", "wmv", "mpg", "mpeg", "3gp", "rmvb", "ogv":
		return KindVideo
	case "mp3", "wav", "flac", "m4a", "aac", "ogg", "opus", "wma", "aiff", "aif", "mid", "midi", "amr":
		return KindAudio
	case "zip", "tar", "gz", "tgz", "bz2", "tbz2", "xz", "txz", "7z", "rar", "zst", "lz4", "cab", "jar", "war":
		return KindArchive
	case "dmg", "iso", "img", "vhd", "vhdx", "vmdk", "qcow2", "toast", "cdr":
		return KindDiskImage
	case "exe", "msi", "pkg", "deb", "rpm", "appimage", "apk", "ipa",
		"bat", "cmd", "com", "bin", "run", "command", "dll", "so", "dylib":
		return KindExecutable
	default:
		return KindFile
	}
}

// buildExtBadge 为网格视图 56px 图标底板生成极简大写扩展名角标（限制 1~4 个 ASCII 字母/数字）。
// 常见长后缀收敛为约定简称，其余超长或无后缀文件返回空字符串以保持图标居中克制。
func buildExtBadge(nameLower, ext string) string {
	if strings.HasPrefix(nameLower, ".env.") {
		return "ENV"
	}
	switch ext {
	case "markdown":
		return "MD"
	case "jpeg":
		return "JPG"
	case "tiff":
		return "TIF"
	case "jsonc", "json5":
		return "JSON"
	}
	if len(ext) == 0 || len(ext) > 4 {
		return ""
	}
	var buf [4]byte
	for i := 0; i < len(ext); i++ {
		ch := ext[i]
		switch {
		case ch >= 'a' && ch <= 'z':
			buf[i] = ch - ('a' - 'A')
		case ch >= '0' && ch <= '9':
			buf[i] = ch
		default:
			return ""
		}
	}
	return string(buf[:len(ext)])
}
