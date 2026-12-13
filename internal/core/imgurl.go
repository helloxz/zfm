package core

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"zfm/internal/applog"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/imgurl"
	"zfm/internal/platform"
)

// ImgURLUploadTask 描述当前正在后台执行的单张图片上传任务快照（主线程只读消费，零锁）。
type ImgURLUploadTask struct {
	ID         uint64
	FileName   string
	FilePath   string
	SentBytes  int64
	TotalBytes int64
	// Processing 为 true 表示文件字节已发送完毕，正在等待服务端压缩与返回响应。
	Processing bool
	Canceling  bool
	StartedAt  time.Time
}

// Progress 返回 [0, 1] 之间的上传比例；处于服务端处理态、取消态或未知大小时返回 -1（不确定进度条）。
func (t ImgURLUploadTask) Progress() float64 {
	if t.Processing || t.Canceling || t.TotalBytes <= 0 {
		return -1
	}
	p := float64(t.SentBytes) / float64(t.TotalBytes)
	if p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}

type imgURLEventKind uint8

const (
	imgURLEventAlbumsDone imgURLEventKind = iota
	imgURLEventUploadProgress
	imgURLEventUploadDone
)

type imgURLEvent struct {
	kind     imgURLEventKind
	seq      uint64
	albums   []imgurl.Album
	progress imgurl.UploadProgress
	result   imgurl.UploadResult
	fileName string
	filePath string
	copyFmt  imgurl.CopyFormat
	canceled bool
	err      error
}

// SetOnImgURLChange 注册图床配置保存后的持久化回调（由入口层异步写入独立的 imgurl.json）。
func (s *AppState) SetOnImgURLChange(fn func()) {
	s.asyncMu.Lock()
	s.onImgURLChange = fn
	s.asyncMu.Unlock()
}

// SetImgURLClient 覆盖默认 ImgURL HTTP 客户端（供单元测试注入本地 httptest.Server）。
func (s *AppState) SetImgURLClient(client *imgurl.Client) {
	s.imgURLClient = client
}

func (s *AppState) imgURLHTTPClient() *imgurl.Client {
	if s.imgURLClient != nil {
		return s.imgURLClient
	}
	s.imgURLClient = imgurl.NewClient()
	return s.imgURLClient
}

// SetImgURLConfig 在启动加载磁盘配置时直接应用到内存态，不触发保存回调。
func (s *AppState) SetImgURLConfig(cfg imgurl.Config) {
	s.ImgURL = cfg.Normalize().Clone()
}

// ImgURLConfigSnapshot 返回当前 ImgURL 配置的深拷贝，供后台持久化安全写盘。
func (s *AppState) ImgURLConfigSnapshot() imgurl.Config {
	return s.ImgURL.Clone()
}

// SaveImgURLConfig 更新内存中的 ImgURL 配置并通知入口层异步写入 imgurl.json。
func (s *AppState) SaveImgURLConfig(cfg imgurl.Config) {
	s.ImgURL = cfg.Normalize().Clone()
	s.ImgURLOpen = false
	s.clearImgURLAlbumStatus()
	s.notifyImgURLChange()
	s.pushToast(i18n.T(s.Lang, i18n.ToastImgURLSaved), "", false)
}

func (s *AppState) notifyImgURLChange() {
	s.asyncMu.Lock()
	fn := s.onImgURLChange
	s.asyncMu.Unlock()
	if fn != nil {
		fn()
	}
}

// OpenImgURLSettings 打开独立的 ImgURL 图床设置弹窗，并关闭其他应用级模态。
func (s *AppState) OpenImgURLSettings() {
	s.SettingsOpen = false
	s.AboutOpen = false
	s.LogsOpen = false
	s.clearImgURLAlbumStatus()
	s.ImgURLOpen = true
}

// CloseImgURLSettings 关闭 ImgURL 图床设置弹窗并取消在途的相册拉取请求。
func (s *AppState) CloseImgURLSettings() {
	s.ImgURLOpen = false
	s.cancelImgURLAlbumFetch()
	s.clearImgURLAlbumStatus()
}

func (s *AppState) clearImgURLAlbumStatus() {
	s.ImgURLAlbumsErr = ""
	s.ImgURLAlbumsOK = ""
	s.ImgURLAlbumsSeq = 0
}

func (s *AppState) cancelImgURLAlbumFetch() {
	if s.imgURLAlbumsCancel != nil {
		s.imgURLAlbumsCancel()
		s.imgURLAlbumsCancel = nil
	}
	s.ImgURLAlbumsBusy = false
}

// FetchImgURLAlbums 使用给定 Token 在后台拉取 ImgURL 相册列表（兼作 Token 验证）。
func (s *AppState) FetchImgURLAlbums(token string) {
	token = strings.TrimSpace(token)
	if token == "" {
		s.ImgURLAlbumsBusy = false
		s.ImgURLAlbumsOK = ""
		s.ImgURLAlbumsErr = i18n.T(s.Lang, i18n.ImgURLTokenRequired)
		return
	}

	s.cancelImgURLAlbumFetch()
	s.imgURLAlbumReqSeq++
	seq := s.imgURLAlbumReqSeq
	ctx, cancel := context.WithCancel(context.Background())
	s.imgURLAlbumsCancel = cancel
	s.ImgURLAlbumsBusy = true
	s.ImgURLAlbumsErr = ""
	s.ImgURLAlbumsOK = ""
	client := s.imgURLHTTPClient()

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		albums, err := client.ListAlbums(ctx, token)
		if errors.Is(err, context.Canceled) {
			return
		}
		s.enqueueImgURLEvent(imgURLEvent{
			kind:   imgURLEventAlbumsDone,
			seq:    seq,
			albums: albums,
			err:    err,
		})
	}()
}

// CanUploadToImgURL 判断单个文件条目是否满足「上传到 ImgURL」右键菜单的展示条件：
// 图床已启用且填写了 Token、条目为真实文件、且扩展名在 ImgURL V3 支持白名单内。
func (s *AppState) CanUploadToImgURL(entry fsops.Entry) bool {
	if !s.ImgURL.IsReady() || entry.IsDir || entry.Path == "" {
		return false
	}
	return imgurl.IsSupportedExt(entry.Name)
}

// UploadToImgURL 在后台将单个图片文件上传到 ImgURL，进度同步到底部状态栏，
// 完成后自动按设定格式复制链接到剪贴板并写入本地操作日志（绝不记录 Token）。
func (s *AppState) UploadToImgURL(entry fsops.Entry) {
	if !s.CanUploadToImgURL(entry) {
		return
	}
	if s.ImgURLUpload != nil {
		s.pushToast(i18n.T(s.Lang, i18n.ToastImgURLBusy), "", false)
		return
	}
	// 快速拦截目录快照中已知超限的图片，零网络开销直接提示；底层 Upload 还会用 os.Stat 兜底校验真实文件大小。
	if entry.Size > imgurl.MaxUploadSize {
		s.pushToast(i18n.T(s.Lang, i18n.ToastImgURLTooLarge), formatToastName(entry.Name), true)
		return
	}

	cfg := s.ImgURL.Clone()
	s.nextImgURLUploadID++
	id := s.nextImgURLUploadID

	ctx, cancel := context.WithCancel(context.Background())
	s.imgURLUploadCancel = cancel
	s.ImgURLUpload = &ImgURLUploadTask{
		ID:         id,
		FileName:   entry.Name,
		FilePath:   entry.Path,
		TotalBytes: entry.Size,
		StartedAt:  time.Now(),
	}

	client := s.imgURLHTTPClient()
	opts := imgurl.UploadOptions{
		AlbumID:  cfg.AlbumID,
		Compress: cfg.Compress,
		Dedup:    cfg.Dedup,
	}

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		res, err := client.Upload(ctx, cfg.Token, entry.Path, opts, func(p imgurl.UploadProgress) {
			s.enqueueImgURLEvent(imgURLEvent{
				kind:     imgURLEventUploadProgress,
				seq:      id,
				progress: p,
			})
		})
		canceled := errors.Is(err, context.Canceled) || ctx.Err() == context.Canceled
		s.enqueueImgURLEvent(imgURLEvent{
			kind:     imgURLEventUploadDone,
			seq:      id,
			result:   res,
			fileName: entry.Name,
			filePath: entry.Path,
			copyFmt:  cfg.CopyFormat,
			canceled: canceled,
			err:      err,
		})
	}()
}

// CancelImgURLUpload 取消当前正在进行的图床上传任务。
func (s *AppState) CancelImgURLUpload() {
	if s.ImgURLUpload == nil || s.ImgURLUpload.Canceling {
		return
	}
	s.ImgURLUpload.Canceling = true
	if s.imgURLUploadCancel != nil {
		s.imgURLUploadCancel()
	}
}

func (s *AppState) enqueueImgURLEvent(ev imgURLEvent) {
	s.asyncMu.Lock()
	s.pendingImgURL = append(s.pendingImgURL, ev)
	wake := s.onWake
	s.asyncMu.Unlock()
	if wake != nil {
		wake()
	}
}

// applyImgURLEvents 在主 UI 线程应用后台相册拉取与图片上传事件。
func (s *AppState) applyImgURLEvents(events []imgURLEvent) {
	for _, ev := range events {
		switch ev.kind {
		case imgURLEventAlbumsDone:
			if ev.seq != s.imgURLAlbumReqSeq {
				continue
			}
			s.ImgURLAlbumsBusy = false
			s.imgURLAlbumsCancel = nil
			if ev.err != nil {
				s.ImgURLAlbumsOK = ""
				s.ImgURLAlbumsErr = ev.err.Error()
				continue
			}
			s.ImgURLAlbumsErr = ""
			s.ImgURLFetchedAlbums = append([]imgurl.Album(nil), ev.albums...)
			s.ImgURLAlbumsSeq++
			if len(ev.albums) == 0 {
				s.ImgURLAlbumsOK = i18n.T(s.Lang, i18n.ImgURLAlbumsEmpty)
			} else {
				s.ImgURLAlbumsOK = fmt.Sprintf(i18n.T(s.Lang, i18n.ImgURLAlbumsFetched), len(ev.albums))
			}

		case imgURLEventUploadProgress:
			if s.ImgURLUpload == nil || s.ImgURLUpload.ID != ev.seq {
				continue
			}
			s.ImgURLUpload.SentBytes = ev.progress.SentBytes
			if ev.progress.TotalBytes > 0 {
				s.ImgURLUpload.TotalBytes = ev.progress.TotalBytes
			}
			s.ImgURLUpload.Processing = ev.progress.Processing

		case imgURLEventUploadDone:
			if s.ImgURLUpload == nil || s.ImgURLUpload.ID != ev.seq {
				continue
			}
			s.ImgURLUpload = nil
			s.imgURLUploadCancel = nil

			dir := filepath.Dir(ev.filePath)
			names := []string{ev.fileName}

			if ev.canceled {
				applog.Op(applog.KindUpload, 1, 0, dir, "ImgURL", names, context.Canceled)
				s.pushToast(i18n.T(s.Lang, i18n.ToastImgURLUploadCanceled), formatToastName(ev.fileName), false)
				continue
			}
			if ev.err != nil {
				applog.Op(applog.KindUpload, 1, 0, dir, "ImgURL", names, ev.err)
				switch {
				case errors.Is(ev.err, imgurl.ErrFileTooLarge):
					s.pushToast(i18n.T(s.Lang, i18n.ToastImgURLTooLarge), formatToastName(ev.fileName), true)
				case errors.Is(ev.err, imgurl.ErrEmptyFile):
					s.pushToast(i18n.T(s.Lang, i18n.ToastImgURLEmptyFile), formatToastName(ev.fileName), true)
				default:
					s.pushToast(i18n.T(s.Lang, i18n.ToastImgURLUploadFailed), ev.err.Error(), true)
				}
				continue
			}

			formatted := imgurl.FormatLink(ev.copyFmt, ev.result.URL, ev.fileName)
			// 记录成功上传的文件名与返回直链，方便用户剪贴板被覆盖后在「操作日志」中找回（绝不记录 Token）。
			applog.Op(applog.KindUpload, 1, 1, dir, ev.result.URL, names, nil)
			if err := platform.WriteClipboardText(formatted); err != nil {
				s.pushToast(i18n.T(s.Lang, i18n.ToastImgURLCopyFailed), ev.result.URL, true)
				continue
			}
			fmtLabel := copyFormatLabel(s.Lang, ev.copyFmt)
			title := fmt.Sprintf(i18n.T(s.Lang, i18n.ToastImgURLUploaded), formatToastName(ev.fileName), fmtLabel)
			s.pushToast(title, ev.result.URL, false)
		}
	}
}

func copyFormatLabel(lang i18n.Lang, f imgurl.CopyFormat) string {
	switch imgurl.ParseCopyFormat(string(f)) {
	case imgurl.CopyFormatMarkdown:
		return i18n.T(lang, i18n.ImgURLFormatMarkdown)
	case imgurl.CopyFormatHTML:
		return i18n.T(lang, i18n.ImgURLFormatHTML)
	case imgurl.CopyFormatBBCode:
		return i18n.T(lang, i18n.ImgURLFormatBBCode)
	default:
		return i18n.T(lang, i18n.ImgURLFormatURL)
	}
}
