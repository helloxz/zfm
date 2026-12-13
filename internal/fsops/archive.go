package fsops

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ulikunitz/xz"
	"golang.org/x/text/encoding/simplifiedchinese"
)

const (
	// ArchiveStreamPreviewMaxBytes 是 gzip/bzip2 流式归档（.tar.gz / .tgz / .tar.bz2）的预览体积上限（256 MB）。
	// 流式压缩没有目录索引，列目录必须完整解压一遍流；超过此上限时跳过内容预览但仍允许直接解压。
	ArchiveStreamPreviewMaxBytes int64 = 256 << 20

	// ArchiveXZPreviewMaxBytes 是 .tar.xz / .txz 流式归档的预览体积上限（64 MB）。
	// LZMA2 压缩率更高且纯 Go 解压吞吐低于 gzip，采用更保守上限避免长时间等待。
	ArchiveXZPreviewMaxBytes int64 = 64 << 20

	// ArchiveMaxPreviewEntries 是预览索引的最大收集条目数。
	// .zip 与未压缩 .tar 不限文件体积，但仍通过条目上限防止数十万小文件撑爆内存或拖慢建树。
	ArchiveMaxPreviewEntries = 20_000

	// archiveExtractBufSize 是流式解压单次拷贝缓冲区大小（64KB，与文件传输保持一致）。
	archiveExtractBufSize = 64 << 10
)

var (
	// ErrArchiveUnsupported 表示文件不属于当前支持的纯标准库压缩格式。
	ErrArchiveUnsupported = errors.New("unsupported archive format")
	// ErrArchiveEncrypted 表示压缩包包含加密条目，标准库无法直接解密解压。
	ErrArchiveEncrypted = errors.New("encrypted archive is not supported")
)

// ArchiveFormat 标识支持预览与解压的压缩包格式（纯 Go 实现，零 CGO、零外部命令依赖）。
type ArchiveFormat uint8

const (
	ArchiveFormatNone ArchiveFormat = iota
	ArchiveFormatZip
	ArchiveFormatTar
	ArchiveFormatTarGz
	ArchiveFormatTarBz2
	ArchiveFormatTarXz
	ArchiveFormatGz
)

// Label 返回界面展示用的简短格式标签。
func (f ArchiveFormat) Label() string {
	switch f {
	case ArchiveFormatZip:
		return "ZIP"
	case ArchiveFormatTar:
		return "TAR"
	case ArchiveFormatTarGz:
		return "TAR.GZ"
	case ArchiveFormatTarBz2:
		return "TAR.BZ2"
	case ArchiveFormatTarXz:
		return "TAR.XZ"
	case ArchiveFormatGz:
		return "GZIP"
	default:
		return ""
	}
}

// StreamPreviewLimit 返回该格式流式预览的压缩包体积上限；返回 0 表示无需限制压缩包体积。
func (f ArchiveFormat) StreamPreviewLimit() int64 {
	switch f {
	case ArchiveFormatTarGz, ArchiveFormatTarBz2:
		return ArchiveStreamPreviewMaxBytes
	case ArchiveFormatTarXz:
		return ArchiveXZPreviewMaxBytes
	default:
		return 0
	}
}

// IsStreamCompressed 返回该格式是否属于无中央索引的流式归档，需要受体积预览上限约束。
func (f ArchiveFormat) IsStreamCompressed() bool {
	return f.StreamPreviewLimit() > 0
}

// DetectArchiveFormat 按文件名扩展名识别支持的压缩包格式（忽略大小写）。
// 优先匹配复合后缀（.tar.gz/.tar.bz2/.tar.xz），最后匹配单文件 .gz；.7z / .rar 明确不支持。
func DetectArchiveFormat(name string) ArchiveFormat {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		return ArchiveFormatTarGz
	case strings.HasSuffix(lower, ".tar.bz2"), strings.HasSuffix(lower, ".tbz2"):
		return ArchiveFormatTarBz2
	case strings.HasSuffix(lower, ".tar.xz"), strings.HasSuffix(lower, ".txz"):
		return ArchiveFormatTarXz
	case strings.HasSuffix(lower, ".zip"):
		return ArchiveFormatZip
	case strings.HasSuffix(lower, ".tar"):
		return ArchiveFormatTar
	case strings.HasSuffix(lower, ".gz"):
		return ArchiveFormatGz
	default:
		return ArchiveFormatNone
	}
}

// CanPreviewArchiveEntry 判断目录条目是否可通过空格打开内置压缩包预览弹窗。
func CanPreviewArchiveEntry(entry Entry) bool {
	if entry.IsDir || entry.Kind == KindApp || entry.Path == "" {
		return false
	}
	return DetectArchiveFormat(entry.Name) != ArchiveFormatNone
}

// ArchiveBaseDirName 去掉压缩包扩展名，生成「解压到同名文件夹」的默认文件夹名。
// 优先剥离 .tar.gz / .tar.bz2 / .tar.xz 这类复合后缀，避免残留 .tar。
func ArchiveBaseDirName(name string) string {
	base := strings.TrimSpace(filepath.Base(name))
	lower := strings.ToLower(base)
	for _, suf := range []string{".tar.gz", ".tar.bz2", ".tar.xz", ".tgz", ".tbz2", ".txz", ".zip", ".tar", ".gz"} {
		if strings.HasSuffix(lower, suf) {
			stem := strings.TrimSpace(base[:len(base)-len(suf)])
			if stem != "" && stem != "." && stem != ".." {
				return stem
			}
			break
		}
	}
	if base == "" || base == "." || base == ".." {
		return "extracted"
	}
	return base + "_extracted"
}

// ArchiveNode 描述压缩包内某一目录层级下的单个文件或子文件夹只读快照。
// 所有展示字段均在后台扫描时预格式化，渲染帧零计算、零分配。
type ArchiveNode struct {
	Name        string
	NameLower   string
	Path        string // 相对压缩包根的斜杠路径（如 "src/ui"）
	IsDir       bool
	Kind        EntryKind
	Size        int64
	SizeText    string
	ModTime     int64
	ModTimeText string
}

// ArchiveIndex 保存压缩包内容的只读目录索引，供弹窗按目录层级 O(1) 切换浏览。
type ArchiveIndex struct {
	Format       ArchiveFormat
	ArchiveSize  int64
	PreviewLimit int64 // 触发 TooLarge 时的格式预览体积上限（如 64MB / 256MB）
	TotalFiles   int
	TotalDirs    int
	UnpackedSize int64 // 已扫描文件的解压后总字节数
	Truncated    bool  // 超过条目数上限停止继续扫描（不影响完整解压）
	TooLarge     bool  // 流式压缩包超过体积上限跳过扫描（不影响直接解压）
	Encrypted    bool  // 检测到加密条目，解压将被拒绝
	Children     map[string][]ArchiveNode
}

// InspectArchive 在后台读取压缩包目录结构并构建层级索引（不解压到磁盘）。
// 支持通过 ctx 随时取消扫描。
func InspectArchive(ctx context.Context, archivePath string) (*ArchiveIndex, error) {
	format := DetectArchiveFormat(filepath.Base(archivePath))
	return inspectArchiveWithLimits(ctx, archivePath, format.StreamPreviewLimit(), ArchiveMaxPreviewEntries)
}

func inspectArchiveWithLimits(ctx context.Context, archivePath string, maxStreamBytes int64, maxEntries int) (*ArchiveIndex, error) {
	format := DetectArchiveFormat(filepath.Base(archivePath))
	if format == ArchiveFormatNone {
		return nil, ErrArchiveUnsupported
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	info, err := os.Stat(archivePath)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, ErrArchiveUnsupported
	}

	// 流式归档（.tar.gz / .tgz / .tar.bz2 / .tar.xz / .txz）超限时直接返回跳过状态，避免长时间全流解压等待。
	if format.IsStreamCompressed() && maxStreamBytes > 0 && info.Size() > maxStreamBytes {
		return &ArchiveIndex{
			Format:       format,
			ArchiveSize:  info.Size(),
			PreviewLimit: maxStreamBytes,
			TooLarge:     true,
		}, nil
	}

	b := newArchiveIndexBuilder(format, info.Size(), maxEntries)
	switch format {
	case ArchiveFormatZip:
		if err := inspectZip(ctx, archivePath, b); err != nil {
			return nil, err
		}
	case ArchiveFormatTar, ArchiveFormatTarGz, ArchiveFormatTarBz2, ArchiveFormatTarXz:
		if err := inspectTar(ctx, archivePath, format, b); err != nil {
			return nil, err
		}
	case ArchiveFormatGz:
		if err := inspectGz(ctx, archivePath, info, b); err != nil {
			return nil, err
		}
	default:
		return nil, ErrArchiveUnsupported
	}

	return b.build(), nil
}

type archiveIndexBuilder struct {
	format       ArchiveFormat
	archiveSize  int64
	maxEntries   int
	seenEntries  int
	totalFiles   int
	unpackedSize int64
	truncated    bool
	encrypted    bool
	dirs         map[string]map[string]ArchiveNode
	createdDirs  map[string]struct{}
}

func newArchiveIndexBuilder(format ArchiveFormat, archiveSize int64, maxEntries int) *archiveIndexBuilder {
	return &archiveIndexBuilder{
		format:      format,
		archiveSize: archiveSize,
		maxEntries:  maxEntries,
		dirs:        make(map[string]map[string]ArchiveNode, 16),
		createdDirs: make(map[string]struct{}, 16),
	}
}

// addEntry 将清洗后的单个条目合入目录树；超过 maxEntries 时标记 Truncated 并返回 false 提示停止扫描。
func (b *archiveIndexBuilder) addEntry(rawPath string, isDir bool, size int64, modTime time.Time) bool {
	rel, ok := cleanArchiveEntryPath(rawPath)
	if !ok || rel == "" {
		return true
	}
	if b.maxEntries > 0 && b.seenEntries >= b.maxEntries {
		b.truncated = true
		return false
	}
	b.seenEntries++

	parts := strings.Split(rel, "/")
	// 确保所有祖先目录节点均已存在，兼容未显式写入目录头的压缩包。
	parent := ""
	for i := 0; i < len(parts)-1; i++ {
		seg := parts[i]
		cur := seg
		if parent != "" {
			cur = parent + "/" + seg
		}
		b.ensureDirNode(parent, cur, seg, time.Time{})
		parent = cur
	}

	leaf := parts[len(parts)-1]
	if isDir {
		b.ensureDirNode(parent, rel, leaf, modTime)
		return true
	}

	if size < 0 {
		size = 0
	}
	dirMap := b.dirChildren(parent)
	// 若同路径已被隐式当成目录（畸形包），不覆盖目录节点，避免导航错乱。
	if existing, exists := dirMap[leaf]; exists && existing.IsDir {
		return true
	}
	if _, exists := dirMap[leaf]; !exists {
		b.totalFiles++
		b.unpackedSize += size
	}

	nameLower := strings.ToLower(leaf)
	ext := ""
	if rawExt := filepath.Ext(leaf); len(rawExt) > 1 {
		ext = strings.ToLower(rawExt[1:])
	}
	modUnix := int64(0)
	modText := "--"
	if !modTime.IsZero() {
		modUnix = modTime.Unix()
		modText = formatModTime(modTime)
	}
	dirMap[leaf] = ArchiveNode{
		Name:        leaf,
		NameLower:   nameLower,
		Path:        rel,
		IsDir:       false,
		Kind:        classifyFile(nameLower, ext),
		Size:        size,
		SizeText:    FormatSize(size),
		ModTime:     modUnix,
		ModTimeText: modText,
	}
	return true
}

func (b *archiveIndexBuilder) ensureDirNode(parent, fullPath, name string, modTime time.Time) {
	dirMap := b.dirChildren(parent)
	existing, exists := dirMap[name]
	if exists && existing.IsDir {
		if existing.ModTime == 0 && !modTime.IsZero() {
			existing.ModTime = modTime.Unix()
			existing.ModTimeText = formatModTime(modTime)
			dirMap[name] = existing
		}
		return
	}
	modUnix := int64(0)
	modText := "--"
	if !modTime.IsZero() {
		modUnix = modTime.Unix()
		modText = formatModTime(modTime)
	}
	dirMap[name] = ArchiveNode{
		Name:        name,
		NameLower:   strings.ToLower(name),
		Path:        fullPath,
		IsDir:       true,
		Kind:        KindFolder,
		SizeText:    "--",
		ModTime:     modUnix,
		ModTimeText: modText,
	}
	b.createdDirs[fullPath] = struct{}{}
}

func (b *archiveIndexBuilder) dirChildren(parent string) map[string]ArchiveNode {
	m := b.dirs[parent]
	if m == nil {
		m = make(map[string]ArchiveNode, 8)
		b.dirs[parent] = m
	}
	return m
}

func (b *archiveIndexBuilder) build() *ArchiveIndex {
	children := make(map[string][]ArchiveNode, len(b.dirs))
	for dir, entries := range b.dirs {
		list := make([]ArchiveNode, 0, len(entries))
		for _, node := range entries {
			list = append(list, node)
		}
		slices.SortFunc(list, func(a, b ArchiveNode) int {
			if a.IsDir != b.IsDir {
				if a.IsDir {
					return -1
				}
				return 1
			}
			if c := strings.Compare(a.NameLower, b.NameLower); c != 0 {
				return c
			}
			return strings.Compare(a.Name, b.Name)
		})
		children[dir] = list
	}
	return &ArchiveIndex{
		Format:       b.format,
		ArchiveSize:  b.archiveSize,
		TotalFiles:   b.totalFiles,
		TotalDirs:    len(b.createdDirs),
		UnpackedSize: b.unpackedSize,
		Truncated:    b.truncated,
		Encrypted:    b.encrypted,
		Children:     children,
	}
}

func inspectZip(ctx context.Context, archivePath string, b *archiveIndexBuilder) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer zr.Close()

	for i, f := range zr.File {
		if i&255 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if f.Flags&0x1 != 0 {
			b.encrypted = true
		}
		name := decodeZipEntryName(f.Name, f.NonUTF8)
		isDir := f.FileInfo().IsDir() || strings.HasSuffix(name, "/") || strings.HasSuffix(name, `\`)
		size := int64(f.UncompressedSize64)
		if !b.addEntry(name, isDir, size, f.Modified) {
			break
		}
	}
	return nil
}

func inspectTar(ctx context.Context, archivePath string, format ArchiveFormat, b *archiveIndexBuilder) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	var reader io.Reader = f
	switch format {
	case ArchiveFormatTarGz:
		gz, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		defer gz.Close()
		reader = gz
	case ArchiveFormatTarBz2:
		reader = bzip2.NewReader(f)
	case ArchiveFormatTarXz:
		xr, err := xz.NewReader(f)
		if err != nil {
			return err
		}
		reader = xr
	}

	tr := tar.NewReader(reader)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if !b.addEntry(hdr.Name, true, 0, hdr.ModTime) {
				return nil
			}
		case tar.TypeReg, tar.TypeRegA:
			if !b.addEntry(hdr.Name, false, hdr.Size, hdr.ModTime) {
				return nil
			}
		default:
			// 符号链接、硬链接、设备文件与扩展头不纳入普通文件统计，保持预览与安全解压口径一致。
		}
	}
	return nil
}

// inspectGz 仅读取 gzip 头部与尾部 ISIZE，不解压正文，因此单文件 .gz 无论体积多大都可毫秒级预览。
func inspectGz(ctx context.Context, archivePath string, info os.FileInfo, b *archiveIndexBuilder) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	entryName := gzipEntryName(archivePath, gz.Header.Name)
	modTime := gz.Header.ModTime
	if modTime.IsZero() && info != nil {
		modTime = info.ModTime()
	}

	// RFC 1952 尾部 4 字节记录未压缩大小 mod 2^32；压缩文件大于 1 GB 时可能已回绕，保守回退为未知。
	unpackedSize := int64(0)
	sizeUnknown := true
	if info != nil && info.Size() >= 18 && info.Size() < (1<<30) {
		var tail [4]byte
		if _, rerr := f.ReadAt(tail[:], info.Size()-4); rerr == nil {
			isize := int64(binary.LittleEndian.Uint32(tail[:]))
			if isize > 0 {
				unpackedSize = isize
				sizeUnknown = false
			}
		}
	}

	b.addEntry(entryName, false, unpackedSize, modTime)
	if sizeUnknown {
		if rootMap := b.dirs[""]; rootMap != nil {
			if node, ok := rootMap[entryName]; ok {
				node.SizeText = "--"
				rootMap[entryName] = node
			}
		}
	}
	return nil
}

// gzipEntryName 优先使用 gzip 头部记录的原始文件名（取安全基名），缺失时去掉 .gz 后缀。
func gzipEntryName(archivePath, headerName string) string {
	if raw := strings.TrimSpace(headerName); raw != "" {
		norm := strings.ReplaceAll(raw, `\`, "/")
		base := filepath.Base(norm)
		if rel, ok := cleanArchiveEntryPath(base); ok && rel != "" && !strings.ContainsRune(rel, '/') {
			return rel
		}
	}
	base := filepath.Base(archivePath)
	lower := strings.ToLower(base)
	if strings.HasSuffix(lower, ".gz") {
		if stem := strings.TrimSpace(base[:len(base)-3]); stem != "" && stem != "." && stem != ".." {
			return stem
		}
	}
	return "extracted"
}

// decodeZipEntryName 处理旧版 Windows 压缩工具未设置 UTF-8 标志位时的 GB18030 文件名。
func decodeZipEntryName(raw string, nonUTF8 bool) string {
	if !nonUTF8 && utf8.ValidString(raw) {
		return raw
	}
	decoded, err := simplifiedchinese.GB18030.NewDecoder().String(raw)
	if err == nil && decoded != "" && utf8.ValidString(decoded) {
		return decoded
	}
	return raw
}

// cleanArchiveEntryPath 将压缩包内路径归一化为安全的相对斜杠路径。
// 拒绝 NUL 字节、Windows 盘符前缀以及任何 ".." 目录穿越段；根目录自身返回 ("", true)。
func cleanArchiveEntryPath(raw string) (string, bool) {
	if strings.ContainsRune(raw, '\x00') {
		return "", false
	}
	s := strings.ReplaceAll(raw, `\`, "/")
	// 拦截 Windows 绝对驱动器路径（如 "C:/Windows/..."）
	if len(s) >= 2 && s[1] == ':' && ((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= 'A' && s[0] <= 'Z')) {
		return "", false
	}
	s = strings.TrimLeft(s, "/")
	if s == "" {
		return "", true
	}

	rawParts := strings.Split(s, "/")
	parts := make([]string, 0, len(rawParts))
	for _, seg := range rawParts {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return "", false
		}
		parts = append(parts, seg)
	}
	if len(parts) == 0 {
		return "", true
	}
	return strings.Join(parts, "/"), true
}

// safeExtractJoin 将相对路径拼接到 baseDir，并二次断言结果严格落在 baseDir 内部，彻底杜绝 Zip Slip。
func safeExtractJoin(baseDir, relPath string) (string, bool) {
	cleanBase := filepath.Clean(baseDir)
	target := filepath.Join(cleanBase, filepath.FromSlash(relPath))
	rel, err := filepath.Rel(cleanBase, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return target, true
}

// ExtractFilter 控制压缩包的局部提取范围。
// Paths 为空时表示整包解压；非空时仅提取与 Paths 匹配的文件或目录（含匹配目录下的全部子孙），
// 并始终保持压缩包内的原有目录结构。
type ExtractFilter struct {
	Paths []string
}

type archiveExtractMatcher struct {
	active      bool
	exact       map[string]struct{}
	dirPrefixes []string
}

func newArchiveExtractMatcher(filter *ExtractFilter) archiveExtractMatcher {
	if filter == nil || len(filter.Paths) == 0 {
		return archiveExtractMatcher{}
	}
	m := archiveExtractMatcher{
		active:      true,
		exact:       make(map[string]struct{}, len(filter.Paths)),
		dirPrefixes: make([]string, 0, len(filter.Paths)),
	}
	for _, raw := range filter.Paths {
		rel, ok := cleanArchiveEntryPath(raw)
		if !ok || rel == "" {
			continue
		}
		if _, exists := m.exact[rel]; exists {
			continue
		}
		m.exact[rel] = struct{}{}
		m.dirPrefixes = append(m.dirPrefixes, rel+"/")
	}
	if len(m.exact) == 0 {
		return archiveExtractMatcher{}
	}
	return m
}

func (m archiveExtractMatcher) match(rel string) bool {
	if !m.active {
		return true
	}
	if _, ok := m.exact[rel]; ok {
		return true
	}
	for _, p := range m.dirPrefixes {
		if strings.HasPrefix(rel, p) {
			return true
		}
	}
	return false
}

// ExtractResult 汇总一次压缩包解压的结果。
type ExtractResult struct {
	DestDir        string   // 最终解压落盘目录（解压到同名文件夹时为新建子目录）
	CreatedPaths   []string // 顶层产物路径，用于解压完成后自动选中高亮
	FilesExtracted int
	DirsCreated    int
	SkippedLinks   int // 跳过的符号链接、硬链接或特殊条目数
}

// ExtractArchive 将压缩包完整安全解压到 destDir（intoSubfolder=true 时自动在 destDir 下建不冲突的同名文件夹）。
// 支持 ctx 随时取消（取消时会清理当前正在写入的半成品文件），并通过 onProgress 按节流间隔回报进度。
func ExtractArchive(
	ctx context.Context,
	archivePath string,
	destDir string,
	intoSubfolder bool,
	onProgress func(TransferProgress),
) (ExtractResult, error) {
	return ExtractArchiveWithFilter(ctx, archivePath, destDir, intoSubfolder, nil, onProgress)
}

// ExtractArchiveWithFilter 按可选过滤条件安全解压整个压缩包或仅提取选中的文件/目录。
func ExtractArchiveWithFilter(
	ctx context.Context,
	archivePath string,
	destDir string,
	intoSubfolder bool,
	filter *ExtractFilter,
	onProgress func(TransferProgress),
) (ExtractResult, error) {
	format := DetectArchiveFormat(filepath.Base(archivePath))
	if format == ArchiveFormatNone {
		return ExtractResult{}, ErrArchiveUnsupported
	}
	if err := ctx.Err(); err != nil {
		return ExtractResult{}, err
	}

	matcher := newArchiveExtractMatcher(filter)

	targetBase := filepath.Clean(destDir)
	var res ExtractResult
	if intoSubfolder {
		folderName := ArchiveBaseDirName(filepath.Base(archivePath))
		targetBase = UniquePath(targetBase, folderName)
		if err := os.MkdirAll(targetBase, 0o755); err != nil {
			return ExtractResult{}, err
		}
		res.CreatedPaths = []string{targetBase}
	}
	res.DestDir = targetBase

	rep := &transferReporter{fn: onProgress}
	rep.state.Phase = TransferPhaseRunning
	rep.state.CurrentName = filepath.Base(archivePath)

	var err error
	switch format {
	case ArchiveFormatZip:
		err = extractZip(ctx, archivePath, targetBase, !intoSubfolder, matcher, rep, &res)
	case ArchiveFormatTar, ArchiveFormatTarGz, ArchiveFormatTarBz2, ArchiveFormatTarXz:
		err = extractTar(ctx, archivePath, format, targetBase, !intoSubfolder, matcher, rep, &res)
	case ArchiveFormatGz:
		err = extractGz(ctx, archivePath, targetBase, !intoSubfolder, matcher, rep, &res)
	default:
		err = ErrArchiveUnsupported
	}
	rep.emit(true)
	return res, err
}

func extractZip(
	ctx context.Context,
	archivePath string,
	baseDir string,
	avoidRootCollision bool,
	matcher archiveExtractMatcher,
	rep *transferReporter,
	res *ExtractResult,
) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer zr.Close()

	// 先快速扫描中央目录（零解压开销），提前发现加密包并计算精确总字节与总文件数。
	var totalBytes int64
	totalItems := 0
	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		name := decodeZipEntryName(f.Name, f.NonUTF8)
		rel, ok := cleanArchiveEntryPath(name)
		if !ok || rel == "" {
			continue
		}
		if !matcher.match(rel) {
			continue
		}
		if f.Flags&0x1 != 0 {
			return ErrArchiveEncrypted
		}
		if !f.FileInfo().IsDir() && !strings.HasSuffix(name, "/") && !strings.HasSuffix(name, `\`) {
			totalBytes += int64(f.UncompressedSize64)
			totalItems++
		}
	}
	rep.state.TotalBytes = totalBytes
	rep.state.TotalItems = totalItems
	rep.emit(true)

	buf := make([]byte, archiveExtractBufSize)
	topSeen := make(map[string]struct{}, 8)

	for _, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.Mode()&os.ModeSymlink != 0 {
			if !matcher.active {
				res.SkippedLinks++
			}
			continue
		}
		name := decodeZipEntryName(f.Name, f.NonUTF8)
		rel, ok := cleanArchiveEntryPath(name)
		if !ok {
			res.SkippedLinks++
			continue
		}
		if rel == "" {
			continue
		}
		if !matcher.match(rel) {
			continue
		}

		isDir := f.FileInfo().IsDir() || strings.HasSuffix(name, "/") || strings.HasSuffix(name, `\`)
		target, ok := safeExtractJoin(baseDir, rel)
		if !ok {
			res.SkippedLinks++
			continue
		}

		if isDir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			res.DirsCreated++
			recordTopCreated(res, topSeen, baseDir, rel, avoidRootCollision, target)
			continue
		}

		// 解压到当前目录时，若目标普通文件已存在则递增避让，绝不静默覆盖用户原有文件。
		if avoidRootCollision {
			if _, statErr := os.Lstat(target); statErr == nil {
				target = UniquePath(filepath.Dir(target), filepath.Base(target))
			}
		}

		rep.startEntry(filepath.Base(target))
		rc, err := f.Open()
		if err != nil {
			return err
		}
		writeErr := writeExtractedFile(ctx, rc, target, normalizeExtractFilePerm(f.Mode()), f.Modified, buf, func(n int64) {
			rep.addBytes(n)
		})
		_ = rc.Close()
		if writeErr != nil {
			return writeErr
		}

		res.FilesExtracted++
		rep.finishEntry()
		recordTopCreated(res, topSeen, baseDir, rel, avoidRootCollision, target)
	}
	return nil
}

type countingReader struct {
	r       io.Reader
	onRead  func(n int64)
}

func (cr *countingReader) Read(p []byte) (int, error) {
	n, err := cr.r.Read(p)
	if n > 0 && cr.onRead != nil {
		cr.onRead(int64(n))
	}
	return n, err
}

func extractTar(
	ctx context.Context,
	archivePath string,
	format ArchiveFormat,
	baseDir string,
	avoidRootCollision bool,
	matcher archiveExtractMatcher,
	rep *transferReporter,
	res *ExtractResult,
) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	// 流式格式无法预知解压后总字节，以原始压缩文件大小为进度分母，可平滑推进 0%→100%。
	if info, statErr := f.Stat(); statErr == nil && info.Size() > 0 {
		rep.state.TotalBytes = info.Size()
		rep.emit(true)
	}

	cr := &countingReader{
		r: f,
		onRead: func(n int64) {
			rep.addBytes(n)
		},
	}

	var reader io.Reader = cr
	switch format {
	case ArchiveFormatTarGz:
		gz, err := gzip.NewReader(cr)
		if err != nil {
			return err
		}
		defer gz.Close()
		reader = gz
	case ArchiveFormatTarBz2:
		reader = bzip2.NewReader(cr)
	case ArchiveFormatTarXz:
		xr, err := xz.NewReader(cr)
		if err != nil {
			return err
		}
		reader = xr
	}

	tr := tar.NewReader(reader)
	buf := make([]byte, archiveExtractBufSize)
	topSeen := make(map[string]struct{}, 8)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			rel, ok := cleanArchiveEntryPath(hdr.Name)
			if !ok {
				res.SkippedLinks++
				continue
			}
			if rel == "" {
				continue
			}
			if !matcher.match(rel) {
				continue
			}
			target, ok := safeExtractJoin(baseDir, rel)
			if !ok {
				res.SkippedLinks++
				continue
			}
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			res.DirsCreated++
			recordTopCreated(res, topSeen, baseDir, rel, avoidRootCollision, target)

		case tar.TypeReg, tar.TypeRegA:
			rel, ok := cleanArchiveEntryPath(hdr.Name)
			if !ok {
				res.SkippedLinks++
				continue
			}
			if rel == "" {
				continue
			}
			if !matcher.match(rel) {
				continue
			}
			target, ok := safeExtractJoin(baseDir, rel)
			if !ok {
				res.SkippedLinks++
				continue
			}
			if avoidRootCollision {
				if _, statErr := os.Lstat(target); statErr == nil {
					target = UniquePath(filepath.Dir(target), filepath.Base(target))
				}
			}
			rep.startEntry(filepath.Base(target))
			if err := writeExtractedFile(ctx, tr, target, normalizeExtractFilePerm(hdr.FileInfo().Mode()), hdr.ModTime, buf, nil); err != nil {
				return err
			}
			res.FilesExtracted++
			rep.finishEntry()
			recordTopCreated(res, topSeen, baseDir, rel, avoidRootCollision, target)

		default:
			// 符号链接、硬链接、设备节点等统一跳过，防止 symlink 路径逃逸。
			if !matcher.active {
				res.SkippedLinks++
			}
		}
	}
	return nil
}

func extractGz(
	ctx context.Context,
	archivePath string,
	baseDir string,
	avoidRootCollision bool,
	matcher archiveExtractMatcher,
	rep *transferReporter,
	res *ExtractResult,
) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	info, _ := f.Stat()
	if info != nil && info.Size() > 0 {
		rep.state.TotalBytes = info.Size()
		rep.state.TotalItems = 1
		rep.emit(true)
	}

	cr := &countingReader{
		r: f,
		onRead: func(n int64) {
			rep.addBytes(n)
		},
	}

	gz, err := gzip.NewReader(cr)
	if err != nil {
		return err
	}
	defer gz.Close()

	entryName := gzipEntryName(archivePath, gz.Header.Name)
	if !matcher.match(entryName) {
		return nil
	}
	target, ok := safeExtractJoin(baseDir, entryName)
	if !ok {
		return ErrInvalidName
	}
	if avoidRootCollision {
		if _, statErr := os.Lstat(target); statErr == nil {
			target = UniquePath(filepath.Dir(target), filepath.Base(target))
		}
	}

	modTime := gz.Header.ModTime
	if modTime.IsZero() && info != nil {
		modTime = info.ModTime()
	}

	rep.startEntry(filepath.Base(target))
	buf := make([]byte, archiveExtractBufSize)
	if err := writeExtractedFile(ctx, gz, target, 0o644, modTime, buf, nil); err != nil {
		return err
	}
	res.FilesExtracted++
	rep.finishEntry()
	if avoidRootCollision {
		res.CreatedPaths = append(res.CreatedPaths, target)
	}
	return nil
}

func recordTopCreated(res *ExtractResult, seen map[string]struct{}, baseDir, rel string, avoidRootCollision bool, actualTarget string) {
	if !avoidRootCollision || len(res.CreatedPaths) >= 64 {
		return
	}
	var topPath string
	if !strings.ContainsRune(rel, '/') {
		topPath = actualTarget
	} else {
		topSeg := rel[:strings.IndexByte(rel, '/')]
		topPath = filepath.Join(baseDir, topSeg)
	}
	if _, ok := seen[topPath]; ok {
		return
	}
	seen[topPath] = struct{}{}
	res.CreatedPaths = append(res.CreatedPaths, topPath)
}

// normalizeExtractFilePerm 为解压文件生成安全权限：始终保证当前用户可读可写，按原权限保留可执行位。
func normalizeExtractFilePerm(mode os.FileMode) os.FileMode {
	if mode.Perm()&0o111 != 0 {
		return 0o755
	}
	return 0o644
}

// writeExtractedFile 流式写出单个解压文件；中途出错或被取消时立即删除半成品。
func writeExtractedFile(
	ctx context.Context,
	src io.Reader,
	targetPath string,
	perm os.FileMode,
	modTime time.Time,
	buf []byte,
	onBytes func(int64),
) error {
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return err
	}
	dst, err := os.OpenFile(targetPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
	if err != nil {
		return err
	}

	cleanup := func() {
		_ = dst.Close()
		_ = os.Remove(targetPath)
	}

	for {
		if err := ctx.Err(); err != nil {
			cleanup()
			return err
		}
		n, rerr := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				cleanup()
				return werr
			}
			if onBytes != nil {
				onBytes(int64(n))
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			cleanup()
			return rerr
		}
	}

	if err := dst.Close(); err != nil {
		_ = os.Remove(targetPath)
		return err
	}
	if !modTime.IsZero() {
		_ = os.Chtimes(targetPath, modTime, modTime)
	}
	return nil
}
