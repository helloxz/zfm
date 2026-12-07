package fsops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
)

// MaxEditableFileSize 限制内置文本编辑器可打开的最大文件体积（10 MiB），兼顾性能与内存红线。
const MaxEditableFileSize int64 = 10 * 1024 * 1024

var (
	// ErrFileTooLarge 表示文件体积超过 10 MiB 上限，禁止在内置文本编辑器中打开。
	ErrFileTooLarge = errors.New("file exceeds 10 MB limit")
	// ErrBinaryFile 表示嗅探到二进制特征字节，不适合作为纯文本编辑。
	ErrBinaryFile = errors.New("file appears to be binary")
	// ErrIsDirectory 表示目标是目录而非普通文件。
	ErrIsDirectory = errors.New("target is a directory")
)

// TextEncoding 表示内置文本编辑器支持的字符编码枚举。
type TextEncoding uint8

const (
	EncodingUTF8 TextEncoding = iota
	EncodingUTF8BOM
	EncodingGB18030
	EncodingBig5
	EncodingUTF16LE
	EncodingUTF16BE
	EncodingShiftJIS
	EncodingWindows1252
	encodingCount
)

var encodingLabels = [encodingCount]string{
	EncodingUTF8:        "UTF-8",
	EncodingUTF8BOM:     "UTF-8 with BOM",
	EncodingGB18030:     "GB18030",
	EncodingBig5:        "Big5",
	EncodingUTF16LE:     "UTF-16 LE",
	EncodingUTF16BE:     "UTF-16 BE",
	EncodingShiftJIS:    "Shift-JIS",
	EncodingWindows1252: "Windows-1252",
}

var allEncodings = []TextEncoding{
	EncodingUTF8,
	EncodingUTF8BOM,
	EncodingGB18030,
	EncodingBig5,
	EncodingUTF16LE,
	EncodingUTF16BE,
	EncodingShiftJIS,
	EncodingWindows1252,
}

// AllEncodings 返回所有受支持编码的只读静态列表。
func AllEncodings() []TextEncoding {
	return allEncodings
}

// Label 返回编码的标准展示名称。
func (e TextEncoding) Label() string {
	if int(e) >= int(encodingCount) {
		return "UTF-8"
	}
	return encodingLabels[e]
}

// TextFileData 保存后台读取并解码后的文本文件快照，供 core 与 UI 层消费。
type TextFileData struct {
	Path     string
	Raw      []byte
	Text     string
	Encoding TextEncoding
	Size     int64
	ModTime  int64
	ReadOnly bool
}

// editableExts 收录常见纯文本、源码、配置、标记与脚本扩展名（不含前导点，全部小写）。
var editableExts = map[string]struct{}{
	// 纯文本与日志/数据
	"txt": {}, "text": {}, "log": {}, "csv": {}, "tsv": {}, "srt": {}, "vtt": {},
	"md": {}, "markdown": {}, "mdx": {}, "mkd": {}, "rst": {}, "adoc": {}, "org": {}, "tex": {},
	// 配置与点文件
	"json": {}, "jsonc": {}, "json5": {}, "jsonl": {}, "ndjson": {}, "webmanifest": {},
	"yaml": {}, "yml": {}, "toml": {}, "ini": {}, "cfg": {}, "conf": {}, "config": {},
	"properties": {}, "env": {}, "editorconfig": {}, "gitignore": {}, "gitattributes": {},
	"gitmodules": {}, "gitconfig": {}, "dockerignore": {}, "npmignore": {}, "npmrc": {},
	"yarnrc": {}, "babelrc": {}, "eslintrc": {}, "prettierrc": {}, "htaccess": {},
	"bashrc": {}, "zshrc": {}, "profile": {}, "bash_profile": {}, "zprofile": {}, "envrc": {},
	"plist": {}, "xcconfig": {}, "entitlements": {}, "strings": {}, "lock": {},
	// Web 与标记语言
	"html": {}, "htm": {}, "xhtml": {}, "xml": {}, "svg": {}, "xsd": {}, "xsl": {},
	"rss": {}, "atom": {}, "vue": {}, "svelte": {}, "astro": {}, "erb": {}, "rhtml": {},
	"j2": {}, "jinja": {}, "jinja2": {}, "ejs": {}, "hbs": {}, "mustache": {}, "pug": {},
	"css": {}, "scss": {}, "sass": {}, "less": {}, "pcss": {}, "styl": {},
	// 主流编程语言与脚本
	"go": {}, "mod": {}, "sum": {}, "work": {},
	"js": {}, "mjs": {}, "cjs": {}, "jsx": {}, "ts": {}, "mts": {}, "cts": {}, "tsx": {},
	"py": {}, "pyi": {}, "pyw": {}, "rs": {}, "zig": {}, "zon": {},
	"c": {}, "h": {}, "cpp": {}, "cc": {}, "cxx": {}, "hpp": {}, "hh": {}, "hxx": {}, "ino": {}, "m": {}, "mm": {},
	"java": {}, "kt": {}, "kts": {}, "scala": {}, "sc": {}, "sbt": {}, "groovy": {}, "gradle": {},
	"swift": {}, "dart": {}, "cs": {}, "csx": {}, "csproj": {}, "sln": {}, "fs": {}, "fsx": {},
	"rb": {}, "rake": {}, "gemspec": {}, "rbs": {}, "php": {}, "lua": {}, "pl": {}, "pm": {}, "r": {},
	"ex": {}, "exs": {}, "erl": {}, "hrl": {}, "clj": {}, "cljs": {}, "hs": {}, "ml": {}, "mli": {},
	"sh": {}, "bash": {}, "zsh": {}, "fish": {}, "ksh": {}, "command": {},
	"bat": {}, "cmd": {}, "ps1": {}, "psm1": {}, "psd1": {}, "vbs": {},
	"sql": {}, "graphql": {}, "gql": {}, "graphqls": {}, "proto": {},
	"dockerfile": {}, "mk": {}, "mak": {}, "cmake": {}, "nix": {}, "hcl": {}, "tf": {}, "tfvars": {},
	"diff": {}, "patch": {}, "rej": {}, "http": {}, "rest": {}, "awk": {}, "sed": {}, "vim": {},
	"pem": {}, "crt": {}, "pub": {},
}

// CanEditEntry 判断目录项是否适合在右键菜单中提供内置文本编辑入口：
// 1. 目录与 macOS .app 应用包一律不支持；
// 2. 常见文本/源码/配置后缀支持；
// 3. 无后缀文件（如 hosts、README、Makefile、config 等）允许进入编辑，并在读取阶段由二进制嗅探兜底；
// 4. .env.* 多段环境配置文件支持，明显系统元数据文件（如 .DS_Store）排除。
func CanEditEntry(entry Entry) bool {
	if entry.IsDir || entry.Kind == KindApp {
		return false
	}
	lowerName := entry.NameLower
	if lowerName == "" {
		lowerName = strings.ToLower(entry.Name)
	}
	if lowerName == ".ds_store" || lowerName == "thumbs.db" || lowerName == "desktop.ini" {
		return false
	}
	if entry.Ext == "" {
		return true
	}
	if _, ok := editableExts[entry.Ext]; ok {
		return true
	}
	if strings.HasPrefix(lowerName, ".env.") {
		return true
	}
	return false
}

// IsLikelyBinary 检查原始字节头部是否呈现二进制文件特征（NUL 字节或高比例控制字符）。
// 特别放行带合法 UTF-16 LE/BE BOM 的文本文件（因其 ASCII 字符天然包含 0x00 高/低字节）。
func IsLikelyBinary(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	// UTF-32 BOM 暂不作为内置编辑器支持格式，直接归为不支持
	if len(raw) >= 4 {
		if (raw[0] == 0xFF && raw[1] == 0xFE && raw[2] == 0x00 && raw[3] == 0x00) ||
			(raw[0] == 0x00 && raw[1] == 0x00 && raw[2] == 0xFE && raw[3] == 0xFF) {
			return true
		}
	}
	// UTF-16 LE / BE BOM 属于明确文本编码，不能因 NUL 字节误判为二进制
	if len(raw) >= 2 {
		if (raw[0] == 0xFF && raw[1] == 0xFE) || (raw[0] == 0xFE && raw[1] == 0xFF) {
			return false
		}
	}

	sample := raw
	if len(sample) >= 3 && sample[0] == 0xEF && sample[1] == 0xBB && sample[2] == 0xBF {
		sample = sample[3:]
	}
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	if len(sample) == 0 {
		return false
	}

	suspicious := 0
	for _, b := range sample {
		if b == 0x00 {
			return true
		}
		if (b < 0x20 && b != '\t' && b != '\n' && b != '\r' && b != '\f' && b != '\v' && b != 0x1B) || b == 0x7F {
			suspicious++
		}
	}
	// 控制字符占比超过 5% 判定为二进制
	return suspicious > 0 && suspicious*20 > len(sample)
}

// DetectEncoding 对原始文本字节执行 BOM 优先 + UTF-8 严检 + 常见中文/日文多字节启发式编码识别。
func DetectEncoding(raw []byte) TextEncoding {
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		return EncodingUTF8BOM
	}
	if len(raw) >= 2 {
		if raw[0] == 0xFF && raw[1] == 0xFE {
			return EncodingUTF16LE
		}
		if raw[0] == 0xFE && raw[1] == 0xFF {
			return EncodingUTF16BE
		}
	}
	if utf8.Valid(raw) {
		return EncodingUTF8
	}
	if isValidGB18030(raw) {
		return EncodingGB18030
	}
	if isValidBig5(raw) {
		return EncodingBig5
	}
	if isValidShiftJIS(raw) {
		return EncodingShiftJIS
	}
	return EncodingWindows1252
}

// isValidGB18030 校验字节序列是否全部符合 GBK/GB18030 合法字节边界（排除随机单字节高位乱码）。
func isValidGB18030(b []byte) bool {
	multiByte := 0
	for i := 0; i < len(b); {
		c := b[i]
		if c < 0x80 {
			i++
			continue
		}
		if c < 0x81 || c > 0xFE || i+1 >= len(b) {
			return false
		}
		c2 := b[i+1]
		if (c2 >= 0x40 && c2 <= 0x7E) || (c2 >= 0x80 && c2 <= 0xFE) {
			multiByte++
			i += 2
			continue
		}
		if c2 >= 0x30 && c2 <= 0x39 && i+3 < len(b) {
			c3, c4 := b[i+2], b[i+3]
			if c3 >= 0x81 && c3 <= 0xFE && c4 >= 0x30 && c4 <= 0x39 {
				multiByte++
				i += 4
				continue
			}
		}
		return false
	}
	return multiByte > 0
}

func isValidBig5(b []byte) bool {
	multiByte := 0
	for i := 0; i < len(b); {
		c := b[i]
		if c < 0x80 {
			i++
			continue
		}
		if c < 0xA1 || c > 0xF9 || i+1 >= len(b) {
			return false
		}
		c2 := b[i+1]
		if (c2 >= 0x40 && c2 <= 0x7E) || (c2 >= 0xA1 && c2 <= 0xFE) {
			multiByte++
			i += 2
			continue
		}
		return false
	}
	return multiByte > 0
}

func isValidShiftJIS(b []byte) bool {
	multiByte := 0
	for i := 0; i < len(b); {
		c := b[i]
		if c < 0x80 {
			i++
			continue
		}
		// 半角片假名
		if c >= 0xA1 && c <= 0xDF {
			multiByte++
			i++
			continue
		}
		if ((c >= 0x81 && c <= 0x9F) || (c >= 0xE0 && c <= 0xFC)) && i+1 < len(b) {
			c2 := b[i+1]
			if (c2 >= 0x40 && c2 <= 0x7E) || (c2 >= 0x80 && c2 <= 0xFC) {
				multiByte++
				i += 2
				continue
			}
		}
		return false
	}
	return multiByte > 0
}

// DecodeText 使用指定编码将原始字节解码为 Go UTF-8 字符串。
func DecodeText(raw []byte, enc TextEncoding) (string, error) {
	switch enc {
	case EncodingUTF8:
		return string(raw), nil
	case EncodingUTF8BOM:
		return string(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})), nil
	case EncodingUTF16LE:
		dec := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder()
		out, err := dec.Bytes(raw)
		if err != nil {
			return "", err
		}
		return string(out), nil
	case EncodingUTF16BE:
		dec := unicode.UTF16(unicode.BigEndian, unicode.UseBOM).NewDecoder()
		out, err := dec.Bytes(raw)
		if err != nil {
			return "", err
		}
		return string(out), nil
	default:
		codec := textCodec(enc)
		if codec == nil {
			return string(raw), nil
		}
		out, err := codec.NewDecoder().Bytes(raw)
		if err != nil {
			return "", err
		}
		return string(out), nil
	}
}

// EncodeText 将 UTF-8 文本编码为目标字符集字节流；若包含目标编码无法表示的字符则返回错误，避免静默乱码损坏文件。
func EncodeText(text string, enc TextEncoding) ([]byte, error) {
	switch enc {
	case EncodingUTF8:
		return []byte(text), nil
	case EncodingUTF8BOM:
		out := make([]byte, 3+len(text))
		out[0], out[1], out[2] = 0xEF, 0xBB, 0xBF
		copy(out[3:], text)
		return out, nil
	case EncodingUTF16LE:
		return unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM).NewEncoder().Bytes([]byte(text))
	case EncodingUTF16BE:
		return unicode.UTF16(unicode.BigEndian, unicode.ExpectBOM).NewEncoder().Bytes([]byte(text))
	default:
		codec := textCodec(enc)
		if codec == nil {
			return []byte(text), nil
		}
		return codec.NewEncoder().Bytes([]byte(text))
	}
}

func textCodec(enc TextEncoding) encoding.Encoding {
	switch enc {
	case EncodingGB18030:
		return simplifiedchinese.GB18030
	case EncodingBig5:
		return traditionalchinese.Big5
	case EncodingShiftJIS:
		return japanese.ShiftJIS
	case EncodingWindows1252:
		return charmap.Windows1252
	default:
		return nil
	}
}

// ReadRawTextBytes 在后台按 10 MiB 硬上限与 ctx 取消检测分块读取文件原始字节（不做编码解码），
// 供内置编辑器对未常驻内存的大文件执行“以其他编码重新打开”时按需重读磁盘。
func ReadRawTextBytes(ctx context.Context, path string) ([]byte, error) {
	raw, _, err := readRawTextBytesWithInfo(ctx, path)
	return raw, err
}

func readRawTextBytesWithInfo(ctx context.Context, path string) ([]byte, os.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if info.IsDir() {
		return nil, nil, ErrIsDirectory
	}
	if info.Size() > MaxEditableFileSize {
		return nil, nil, ErrFileTooLarge
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()

	// 分块读取并监听 ctx 取消，同时通过 LimitReader(Max+1) 防止读取期间文件暴涨超出 10 MiB
	initialCap := int(info.Size())
	if initialCap < 0 || initialCap > int(MaxEditableFileSize) {
		initialCap = 4096
	}
	buf := bytes.NewBuffer(make([]byte, 0, initialCap))
	lr := io.LimitReader(f, MaxEditableFileSize+1)
	chunk := make([]byte, 64*1024)
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		n, readErr := lr.Read(chunk)
		if n > 0 {
			buf.Write(chunk[:n])
			if int64(buf.Len()) > MaxEditableFileSize {
				return nil, nil, ErrFileTooLarge
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return nil, nil, readErr
		}
	}
	return buf.Bytes(), info, nil
}

// ReadTextFile 在后台线程读取并解码单个文本文件：
// 严格执行 10 MiB 双重体积上限、上下文取消检测、二进制嗅探、编码自动探测与写权限探测。
func ReadTextFile(ctx context.Context, path string) (*TextFileData, error) {
	raw, info, err := readRawTextBytesWithInfo(ctx, path)
	if err != nil {
		return nil, err
	}
	if IsLikelyBinary(raw) {
		return nil, ErrBinaryFile
	}

	enc := DetectEncoding(raw)
	text, err := DecodeText(raw, enc)
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", enc.Label(), err)
	}

	return &TextFileData{
		Path:     path,
		Raw:      raw,
		Text:     text,
		Encoding: enc,
		Size:     int64(len(raw)),
		ModTime:  info.ModTime().Unix(),
		ReadOnly: !isFileWritable(path, info),
	}, nil
}

// isFileWritable 探测目标文件是否可写（不修改内容也不触发截断），跨 macOS/Windows 精准感知权限与只读位。
func isFileWritable(path string, info os.FileInfo) bool {
	if info != nil && info.Mode().Perm()&0o222 == 0 {
		return false
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// WriteTextFile 将编辑后的文本按指定编码异步原子落盘，保留原文件权限并正确跟随软链目标。
// 返回编码后的字节快照（供后续“以其他编码重新打开”保持一致）、最新文件大小与修改时间。
func WriteTextFile(ctx context.Context, path, content string, enc TextEncoding) ([]byte, int64, int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, 0, err
	}
	encoded, err := EncodeText(content, enc)
	if err != nil {
		return nil, 0, 0, err
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, 0, err
	}

	// 若路径为软链，写回真实目标文件而非用新文件替换软链本身
	target := path
	if resolved, err := filepath.EvalSymlinks(path); err == nil && resolved != "" {
		target = resolved
	}

	mode := os.FileMode(0o644)
	if info, err := os.Stat(target); err == nil {
		mode = info.Mode().Perm()
	}

	if err := atomicWriteFile(target, encoded, mode); err != nil {
		return nil, 0, 0, err
	}

	var modUnix int64
	size := int64(len(encoded))
	if info, err := os.Stat(target); err == nil {
		size = info.Size()
		modUnix = info.ModTime().Unix()
	}
	return encoded, size, modUnix, nil
}

func atomicWriteFile(target string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".zfm-edit-*")
	if err != nil {
		// 若文件本身可写但所在目录不允许创建临时文件，则回退为直接原地写入
		return os.WriteFile(target, data, mode)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		// Windows 等环境 Chmod 可能有限制，忽略非致命错误
		_ = err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		// 跨设备或特殊文件系统 Rename 失败时回退直接写回
		if writeErr := os.WriteFile(target, data, mode); writeErr != nil {
			return err
		}
		return nil
	}
	cleanup = false
	return nil
}
