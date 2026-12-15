package fsops

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

const (
	// windowsEpochDiffSec 为 Windows FILETIME 纪元（1601-01-01）与 Unix 纪元（1970-01-01）的秒数差。
	windowsEpochDiffSec = 11644473600
	windowsTicksPerSec  = 10_000_000
	maxRecycleInfoBytes = 64 * 1024
)

var (
	recycleBinDirsMu sync.RWMutex
	recycleBinDirsFn func() []string
)

// SetRecycleBinDirsHandler 允许单测与无头 UI 测试注入模拟的 Windows $Recycle.Bin\<SID> 目录列表。
func SetRecycleBinDirsHandler(fn func() []string) {
	recycleBinDirsMu.Lock()
	recycleBinDirsFn = fn
	recycleBinDirsMu.Unlock()
}

// RecycleBinInfo 保存从 Windows 回收站 $I* 元数据文件解析出的原始文件信息。
type RecycleBinInfo struct {
	OriginalPath string
	OriginalName string
	OriginalSize int64
	DeletedAt    time.Time
}

// ParseRecycleBinInfo 纯 Go 解析 Windows Vista/7/8 (v1) 与 Windows 10/11 (v2) 回收站 $I* 二进制元数据。
func ParseRecycleBinInfo(data []byte) (RecycleBinInfo, bool) {
	if len(data) < 24 {
		return RecycleBinInfo{}, false
	}
	version := binary.LittleEndian.Uint64(data[0:8])
	origSize := int64(binary.LittleEndian.Uint64(data[8:16]))
	filetime := int64(binary.LittleEndian.Uint64(data[16:24]))

	var pathBytes []byte
	switch version {
	case 1:
		// Windows Vista / 7 / 8：24 字节头之后为固定 520 字节（260 UTF-16LE）原始路径
		pathBytes = data[24:]
		if len(pathBytes) > 520 {
			pathBytes = pathBytes[:520]
		}
	case 2:
		// Windows 10 / 11：24..27 为 UTF-16 码元长度（含末尾 NUL），28 起为变长路径
		if len(data) < 28 {
			return RecycleBinInfo{}, false
		}
		charCount := binary.LittleEndian.Uint32(data[24:28])
		byteLen := int(charCount) * 2
		rest := data[28:]
		if byteLen > 0 && byteLen < len(rest) {
			pathBytes = rest[:byteLen]
		} else {
			pathBytes = rest
		}
	default:
		return RecycleBinInfo{}, false
	}

	origPath := decodeUTF16LEZ(pathBytes)
	if origPath == "" {
		return RecycleBinInfo{}, false
	}

	var deletedAt time.Time
	if filetime > windowsEpochDiffSec*windowsTicksPerSec {
		unixSec := filetime/windowsTicksPerSec - windowsEpochDiffSec
		deletedAt = time.Unix(unixSec, 0)
	}

	return RecycleBinInfo{
		OriginalPath: origPath,
		OriginalName: windowsBaseName(origPath),
		OriginalSize: origSize,
		DeletedAt:    deletedAt,
	}, true
}

func decodeUTF16LEZ(raw []byte) string {
	n := len(raw) / 2
	if n == 0 {
		return ""
	}
	u16 := make([]uint16, 0, n)
	for i := 0; i < n; i++ {
		v := binary.LittleEndian.Uint16(raw[i*2 : i*2+2])
		if v == 0 {
			break
		}
		u16 = append(u16, v)
	}
	if len(u16) == 0 {
		return ""
	}
	return string(utf16.Decode(u16))
}

// windowsBaseName 跨平台提取 Windows 风格路径（反斜杠或正斜杠）的末级文件名。
func windowsBaseName(origPath string) string {
	s := strings.TrimRight(origPath, `\/`)
	if s == "" {
		return ""
	}
	if idx := strings.LastIndexAny(s, `\/`); idx >= 0 {
		return s[idx+1:]
	}
	return s
}

// recycleBinDirs 返回当前用户各卷的 $Recycle.Bin\<SID> 目录列表，
// 优先使用单测注入处理器，便于虚拟回收站读取与清空共用同一套来源。
func recycleBinDirs() []string {
	recycleBinDirsMu.RLock()
	fn := recycleBinDirsFn
	recycleBinDirsMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return recycleBinDirsPlatform()
}

// ReadVirtualTrash 聚合读取当前用户所有磁盘的 Windows 回收站目录，返回还原原始文件名后的只读快照。
func ReadVirtualTrash(ctx context.Context) ([]Entry, error) {
	return ReadRecycleBinDirs(ctx, recycleBinDirs())
}

// ReadRecycleBinDirs 扫描一组 $Recycle.Bin\<SID> 目录，配对解析 $R* 数据项与 $I* 元数据。
// 每个 $R* 条目的 Path 保持其真实磁盘路径以便打开或永久删除，Name 则还原为删除前的原始文件名。
func ReadRecycleBinDirs(ctx context.Context, dirs []string) ([]Entry, error) {
	var entries []Entry
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if dir == "" {
			continue
		}
		dirEntries, err := readSingleRecycleBinDir(ctx, dir)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return nil, err
			}
			// 并非所有盘符都已创建当前用户回收站目录，忽略不存在或无权访问的单个卷
			continue
		}
		entries = append(entries, dirEntries...)
	}
	return entries, nil
}

func readSingleRecycleBinDir(ctx context.Context, dir string) ([]Entry, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	const batchSize = 512
	var out []Entry

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		batch, readErr := f.ReadDir(batchSize)
		for _, de := range batch {
			name := de.Name()
			if len(name) < 2 || name[0] != '$' || (name[1] != 'R' && name[1] != 'r') {
				// 跳过 $I* 元数据文件与 desktop.ini，仅收集真实回收内容 $R*
				continue
			}
			out = append(out, buildRecycleEntry(dir, de))
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return out, readErr
		}
	}
	return out, nil
}

func buildRecycleEntry(dir string, de os.DirEntry) Entry {
	rawName := de.Name()
	fullPath := filepath.Join(dir, rawName)
	isDir := de.IsDir()

	// 尝试读取同目录下的 $I<suffix> 元数据文件以还原原始文件名、原始大小和删除时间
	infoPath := filepath.Join(dir, "$I"+rawName[2:])
	var meta RecycleBinInfo
	var hasMeta bool
	if data, err := readLimitedFile(infoPath, maxRecycleInfoBytes); err == nil {
		meta, hasMeta = ParseRecycleBinInfo(data)
	}

	displayName := rawName
	if hasMeta && meta.OriginalName != "" {
		displayName = meta.OriginalName
	}

	var size int64
	var modUnix int64
	var modText string

	if info, err := de.Info(); err == nil {
		if !isDir {
			size = info.Size()
		}
		mt := info.ModTime()
		modUnix = mt.Unix()
		modText = formatModTime(mt)
	}

	if hasMeta {
		if !isDir && meta.OriginalSize >= 0 {
			size = meta.OriginalSize
		}
		if !meta.DeletedAt.IsZero() {
			modUnix = meta.DeletedAt.Unix()
			modText = formatModTime(meta.DeletedAt.Local())
		}
	}
	if modText == "" {
		modText = "--"
	}

	nameLower := strings.ToLower(displayName)
	ext := ""
	badge := ""
	sizeText := "--"
	kind := KindFolder
	if !isDir {
		if rawExt := filepath.Ext(displayName); len(rawExt) > 1 {
			ext = strings.ToLower(rawExt[1:])
		}
		kind = classifyFile(nameLower, ext)
		badge = buildExtBadge(nameLower, ext)
		sizeText = FormatSize(size)
	}

	return Entry{
		Name:        displayName,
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
		// 回收站内条目始终展示（不因系统 $R* 文件自带隐藏属性而被过滤）
		Hidden: false,
	}
}

func readLimitedFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

// companionRecycleInfoPath 若目标路径位于 $Recycle.Bin 下的 $R* 数据文件，则返回对应的 $I* 元数据文件路径。
func companionRecycleInfoPath(target string) string {
	clean := filepath.Clean(target)
	dir := filepath.Dir(clean)
	base := filepath.Base(clean)
	if len(base) < 2 || base[0] != '$' || (base[1] != 'R' && base[1] != 'r') {
		return ""
	}
	if !strings.Contains(strings.ToLower(dir), "$recycle.bin") {
		return ""
	}
	return filepath.Join(dir, "$I"+base[2:])
}
