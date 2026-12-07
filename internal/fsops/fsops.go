package fsops

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"zfm/internal/platform"
)

// EntryKind 表示文件条目的语义分类，用于图标着色与类型列展示。
type EntryKind uint8

const (
	KindFolder EntryKind = iota
	KindApp
	KindCode
	KindDoc
	KindImage
	KindArchive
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

// Entry 保存单个目录项的只读展示快照。
// 在后台扫描阶段一次性预计算 NameLower / SizeText / ModTimeText，避免渲染帧内重复分配与格式化。
type Entry struct {
	Name        string
	NameLower   string
	Path        string
	Ext         string
	Kind        EntryKind
	Size        int64
	ModTime     int64 // Unix 秒时间戳，比 time.Time 更紧凑且便于直接比较
	SizeText    string
	ModTimeText string
	IsDir       bool
	Hidden      bool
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
				entries = append(entries, buildEntry(dirPath, de))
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

func buildEntry(dirPath string, de os.DirEntry) Entry {
	name := de.Name()
	fullPath := filepath.Join(dirPath, name)
	isDir := de.IsDir()

	var size int64
	var modUnix int64
	var modText string

	// 对符号链接尝试跟随 Stat，以准确识别指向目录的软链；损坏软链则回退到 Lstat 信息。
	if de.Type()&os.ModeSymlink != 0 {
		if targetInfo, err := os.Stat(fullPath); err == nil {
			isDir = targetInfo.IsDir()
			if !isDir {
				size = targetInfo.Size()
			}
			mt := targetInfo.ModTime()
			modUnix = mt.Unix()
			modText = mt.Format("2006-01-02 15:04")
		}
	}

	if modText == "" {
		if info, err := de.Info(); err == nil {
			if !isDir {
				size = info.Size()
			}
			mt := info.ModTime()
			modUnix = mt.Unix()
			modText = mt.Format("2006-01-02 15:04")
		} else {
			modText = "--"
		}
	}

	ext := ""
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
		kind = classifyExt(ext)
		sizeText = FormatSize(size)
	}

	return Entry{
		Name:        name,
		NameLower:   strings.ToLower(name),
		Path:        fullPath,
		Ext:         ext,
		Kind:        kind,
		Size:        size,
		ModTime:     modUnix,
		SizeText:    sizeText,
		ModTimeText: modText,
		IsDir:       isDir,
		Hidden:      platform.IsHidden(name, fullPath),
	}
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

// FormatSize 将字节数格式化为简洁易读的文件大小文本。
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
	switch {
	case b < kb:
		return fmt.Sprintf("%d B", b)
	case b < mb:
		return fmt.Sprintf("%.1f KB", float64(b)/kb)
	case b < gb:
		return fmt.Sprintf("%.1f MB", float64(b)/mb)
	case b < tb:
		return fmt.Sprintf("%.2f GB", float64(b)/gb)
	default:
		return fmt.Sprintf("%.2f TB", float64(b)/tb)
	}
}

func classifyExt(ext string) EntryKind {
	switch ext {
	case "go", "js", "ts", "tsx", "jsx", "py", "rs", "c", "h", "cpp", "hpp",
		"java", "kt", "swift", "rb", "php", "sh", "zsh", "bash", "json", "yaml",
		"yml", "toml", "xml", "html", "css", "scss", "sql", "mod", "sum":
		return KindCode
	case "md", "txt", "pdf", "doc", "docx", "xls", "xlsx", "ppt", "pptx", "rtf", "csv", "log":
		return KindDoc
	case "png", "jpg", "jpeg", "gif", "webp", "svg", "bmp", "ico", "heic", "tiff", "avif":
		return KindImage
	case "zip", "tar", "gz", "tgz", "bz2", "xz", "7z", "rar", "dmg", "pkg", "iso":
		return KindArchive
	default:
		return KindFile
	}
}
