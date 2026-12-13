// Package imgurl 封装 ImgURL 图床 V3 开放接口的轻量客户端与配置模型。
//
// 仅依赖 Go 标准库：
//   - 鉴权：Authorization: Bearer <token>
//   - 相册列表：GET /api/v3/album_list
//   - 图片上传：POST /api/v3/upload（流式 multipart/form-data，避免整文件读入内存）
package imgurl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// DefaultBaseURL 是 ImgURL 官方 V3 接口根地址。
	DefaultBaseURL = "https://www.imgurl.org"

	albumListPath = "/api/v3/album_list"
	uploadPath    = "/api/v3/upload"

	// progressInterval 和 progressStepBytes 联合节流进度回调，避免每读一块都唤醒 UI 线程。
	progressInterval  = 50 * time.Millisecond
	progressStepBytes = 32 << 10

	// maxRespBytes 限制接口 JSON 响应读取上限，防止异常服务端返回超大响应体耗尽内存。
	maxRespBytes = 2 << 20

	// MaxUploadSize 对齐 ImgURL 服务端单张图片最大上传体积（10 MiB）。
	MaxUploadSize int64 = 10 << 20
)

var (
	// ErrFileTooLarge 表示待上传图片超过 10 MiB 上限。
	ErrFileTooLarge = errors.New("image exceeds 10 MB upload limit")
	// ErrEmptyFile 表示待上传图片文件大小为 0 字节。
	ErrEmptyFile = errors.New("image file is empty")
)

// CopyFormat 定义上传成功后自动写入剪贴板的链接格式。
type CopyFormat string

const (
	CopyFormatURL      CopyFormat = "url"
	CopyFormatMarkdown CopyFormat = "markdown"
	CopyFormatHTML     CopyFormat = "html"
	CopyFormatBBCode   CopyFormat = "bbcode"
)

// ParseCopyFormat 将字符串归一化为合法的复制格式，未知值回退到直链 URL。
func ParseCopyFormat(s string) CopyFormat {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case string(CopyFormatMarkdown):
		return CopyFormatMarkdown
	case string(CopyFormatHTML):
		return CopyFormatHTML
	case string(CopyFormatBBCode):
		return CopyFormatBBCode
	default:
		return CopyFormatURL
	}
}

// FormatLink 按指定格式拼装最终复制到剪贴板的链接文本。
func FormatLink(format CopyFormat, rawURL, filename string) string {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return ""
	}
	alt := sanitizeAlt(filename)
	switch ParseCopyFormat(string(format)) {
	case CopyFormatMarkdown:
		return fmt.Sprintf("![%s](%s)", alt, u)
	case CopyFormatHTML:
		return fmt.Sprintf(`<img src="%s" alt="%s" />`, html.EscapeString(u), html.EscapeString(alt))
	case CopyFormatBBCode:
		return fmt.Sprintf("[img]%s[/img]", u)
	default:
		return u
	}
}

func sanitizeAlt(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "image"
	}
	// 移除 Markdown 图片 alt 中的方括号与换行，防止破坏语法结构。
	r := strings.NewReplacer("[", "", "]", "", "\r", " ", "\n", " ")
	out := strings.TrimSpace(r.Replace(name))
	if out == "" {
		return "image"
	}
	return out
}

// IsSupportedExt 判断文件名或路径的扩展名是否在 ImgURL V3 支持的图片格式白名单内。
// 支持格式对齐官方文档：JPG、JPEG、PNG、GIF、BMP、WebP、ICO。
func IsSupportedExt(nameOrPath string) bool {
	switch strings.ToLower(filepath.Ext(nameOrPath)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".bmp", ".webp", ".ico":
		return true
	default:
		return false
	}
}

// Album 表示 ImgURL 账号下的单个相册条目。
type Album struct {
	ID   int    `json:"album_id"`
	Name string `json:"name"`
}

// Config 保存 ImgURL 图床的轻量配置与上次拉取的相册缓存。
type Config struct {
	Enabled    bool       `json:"enabled"`
	Token      string     `json:"token"`
	AlbumID    int        `json:"album_id"`
	AlbumName  string     `json:"album_name,omitempty"`
	Albums     []Album    `json:"albums,omitempty"`
	Compress   bool       `json:"compress"`
	Dedup      bool       `json:"dedup"`
	CopyFormat CopyFormat `json:"copy_format"`
}

// DefaultConfig 返回默认关闭的 ImgURL 配置。
func DefaultConfig() Config {
	return Config{
		Enabled:    false,
		CopyFormat: CopyFormatURL,
	}
}

// Normalize 清洗配置字段：去首尾空白、修正非法相册 ID 与未知复制格式。
func (c Config) Normalize() Config {
	c.Token = strings.TrimSpace(c.Token)
	c.AlbumName = strings.TrimSpace(c.AlbumName)
	if c.AlbumID < 0 {
		c.AlbumID = 0
		c.AlbumName = ""
	}
	if c.AlbumID == 0 {
		c.AlbumName = ""
	}
	c.CopyFormat = ParseCopyFormat(string(c.CopyFormat))
	if len(c.Albums) > 0 {
		clean := make([]Album, 0, len(c.Albums))
		seen := make(map[int]struct{}, len(c.Albums))
		for _, a := range c.Albums {
			if a.ID <= 0 {
				continue
			}
			if _, ok := seen[a.ID]; ok {
				continue
			}
			seen[a.ID] = struct{}{}
			clean = append(clean, Album{ID: a.ID, Name: strings.TrimSpace(a.Name)})
		}
		c.Albums = clean
		if c.AlbumID > 0 {
			for _, a := range clean {
				if a.ID == c.AlbumID && a.Name != "" {
					c.AlbumName = a.Name
					break
				}
			}
		}
	}
	return c
}

// Clone 深拷贝配置（含 Albums 切片），保证跨线程快照安全。
func (c Config) Clone() Config {
	out := c
	if len(c.Albums) > 0 {
		out.Albums = append([]Album(nil), c.Albums...)
	}
	return out
}

// IsReady 返回图床功能是否已启用且已配置非空 Token。
// 未就绪时右键菜单不展示上传入口，做到零打扰。
func (c Config) IsReady() bool {
	return c.Enabled && strings.TrimSpace(c.Token) != ""
}

// UploadOptions 封装单次上传的额外控制参数（序列化到表单字段 params）。
type UploadOptions struct {
	AlbumID  int  `json:"album_id"`
	Compress bool `json:"compress"`
	Dedup    bool `json:"dedup"`
}

// UploadProgress 描述单次图片上传的实时字节进度与阶段。
type UploadProgress struct {
	SentBytes  int64
	TotalBytes int64
	// Processing 为 true 表示本地文件字节已全部发送完毕，正在等待 ImgURL 服务端处理并返回结果。
	Processing bool
}

// UploadResult 封装 ImgURL V3 上传成功后的核心返回字段。
type UploadResult struct {
	ImgID        string `json:"imgid"`
	Path         string `json:"path"`
	URL          string `json:"url"`
	ThumbnailURL string `json:"thumbnail_url"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Filename     string `json:"filename"`
	Size         int64  `json:"size"`
}

// Client 负责与 ImgURL V3 API 通信。BaseURL 允许测试注入本地 httptest.Server。
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
}

// NewClient 创建默认客户端，遵循系统代理环境变量并设置合理的建连与响应头超时。
func NewClient() *Client {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConns:          4,
	}
	return &Client{
		BaseURL: DefaultBaseURL,
		HTTPClient: &http.Client{
			Transport: transport,
		},
	}
}

func (c *Client) baseURL() string {
	base := strings.TrimSpace(c.BaseURL)
	if base == "" {
		return DefaultBaseURL
	}
	return strings.TrimRight(base, "/")
}

func (c *Client) httpClient() *http.Client {
	if c != nil && c.HTTPClient != nil {
		return c.HTTPClient
	}
	return NewClient().HTTPClient
}

// apiEnvelope 对应 ImgURL V3 的统一响应外层结构。
type apiEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

// ListAlbums 使用指定 Token 拉取当前账号的相册列表，同时起到校验 Token 有效性的作用。
func (c *Client) ListAlbums(ctx context.Context, token string) ([]Album, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("API Token is empty")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, c.baseURL()+albumListPath, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ZFM")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxRespBytes))
	if err != nil {
		return nil, err
	}

	var env apiEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("invalid response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || env.Code != 200 {
		msg := strings.TrimSpace(env.Msg)
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d (code %d)", resp.StatusCode, env.Code)
		}
		return nil, errors.New(msg)
	}

	var payload struct {
		Items []Album `json:"items"`
	}
	if len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return nil, fmt.Errorf("invalid album list: %w", err)
		}
	}

	out := make([]Album, 0, len(payload.Items))
	seen := make(map[int]struct{}, len(payload.Items))
	for _, it := range payload.Items {
		if it.ID <= 0 {
			continue
		}
		if _, dup := seen[it.ID]; dup {
			continue
		}
		seen[it.ID] = struct{}{}
		out = append(out, Album{ID: it.ID, Name: strings.TrimSpace(it.Name)})
	}
	return out, nil
}

// Upload 将本地单个图片文件流式上传到 ImgURL V3，实时汇报发送字节进度并支持 ctx 取消。
//
// 实现上预构建 multipart 前缀（params 字段 + file 头部）与后缀边界，通过 io.MultiReader
// 直接拼接磁盘文件流，既无需整文件缓存在内存，又能提供精确 Content-Length 供服务端/代理校验。
func (c *Client) Upload(ctx context.Context, token, filePath string, opts UploadOptions, onProgress func(UploadProgress)) (UploadResult, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return UploadResult{}, errors.New("API Token is empty")
	}
	if !IsSupportedExt(filePath) {
		return UploadResult{}, errors.New("unsupported image format")
	}

	info, err := os.Stat(filePath)
	if err != nil {
		return UploadResult{}, err
	}
	if info.IsDir() {
		return UploadResult{}, errors.New("cannot upload a directory")
	}
	fileSize := info.Size()
	if fileSize <= 0 {
		return UploadResult{}, ErrEmptyFile
	}
	if fileSize > MaxUploadSize {
		return UploadResult{}, ErrFileTooLarge
	}

	f, err := os.Open(filePath)
	if err != nil {
		return UploadResult{}, err
	}
	defer f.Close()

	paramsJSON, err := json.Marshal(opts)
	if err != nil {
		return UploadResult{}, err
	}

	// 预先构造 multipart 前缀与后缀：file 内容直接从文件句柄顺序读取，零整文件内存拷贝。
	var prefixBuf bytes.Buffer
	mw := multipart.NewWriter(&prefixBuf)
	boundary := mw.Boundary()
	contentType := mw.FormDataContentType()

	if err := mw.WriteField("params", string(paramsJSON)); err != nil {
		return UploadResult{}, err
	}
	fileHeader := make(textproto.MIMEHeader)
	fileHeader.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, escapeQuotes(filepath.Base(filePath))))
	fileHeader.Set("Content-Type", mimeTypeForExt(filepath.Ext(filePath)))
	if _, err := mw.CreatePart(fileHeader); err != nil {
		return UploadResult{}, err
	}
	suffix := "\r\n--" + boundary + "--\r\n"

	prefixBytes := prefixBuf.Bytes()
	suffixBytes := []byte(suffix)
	totalBodyLen := int64(len(prefixBytes)) + fileSize + int64(len(suffixBytes))

	if onProgress != nil {
		onProgress(UploadProgress{SentBytes: 0, TotalBytes: fileSize})
	}

	pr := &progressReader{
		r:        io.LimitReader(f, fileSize),
		total:    fileSize,
		onUpdate: onProgress,
	}
	body := io.MultiReader(bytes.NewReader(prefixBytes), pr, bytes.NewReader(suffixBytes))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+uploadPath, body)
	if err != nil {
		return UploadResult{}, err
	}
	req.ContentLength = totalBodyLen
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ZFM")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return UploadResult{}, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxRespBytes))
	if err != nil {
		return UploadResult{}, err
	}

	var env apiEnvelope
	if err := json.Unmarshal(respBody, &env); err != nil {
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return UploadResult{}, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return UploadResult{}, fmt.Errorf("invalid response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || env.Code != 200 {
		msg := strings.TrimSpace(env.Msg)
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d (code %d)", resp.StatusCode, env.Code)
		}
		return UploadResult{}, errors.New(msg)
	}

	var result UploadResult
	if len(env.Data) == 0 || string(env.Data) == "null" {
		return UploadResult{}, errors.New("empty upload response")
	}
	if err := json.Unmarshal(env.Data, &result); err != nil {
		return UploadResult{}, fmt.Errorf("invalid upload result: %w", err)
	}
	if strings.TrimSpace(result.URL) == "" {
		return UploadResult{}, errors.New("missing url in upload response")
	}
	return result, nil
}

type progressReader struct {
	r         io.Reader
	total     int64
	sent      int64
	lastSent  int64
	lastEmit  time.Time
	finished  bool
	onUpdate  func(UploadProgress)
}

func (p *progressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	if n > 0 {
		p.sent += int64(n)
		if p.onUpdate != nil {
			now := time.Now()
			if p.sent >= p.total || p.sent-p.lastSent >= progressStepBytes || now.Sub(p.lastEmit) >= progressInterval {
				p.lastSent = p.sent
				p.lastEmit = now
				processing := p.total > 0 && p.sent >= p.total
				if processing {
					p.finished = true
				}
				p.onUpdate(UploadProgress{
					SentBytes:  p.sent,
					TotalBytes: p.total,
					Processing: processing,
				})
			}
		}
	}
	if errors.Is(err, io.EOF) && !p.finished && p.onUpdate != nil {
		p.finished = true
		p.onUpdate(UploadProgress{
			SentBytes:  p.sent,
			TotalBytes: p.total,
			Processing: true,
		})
	}
	return n, err
}

func escapeQuotes(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", "", "\n", "").Replace(s)
}

func mimeTypeForExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".bmp":
		return "image/bmp"
	case ".webp":
		return "image/webp"
	case ".ico":
		return "image/x-icon"
	default:
		return "application/octet-stream"
	}
}
