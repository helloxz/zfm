package core

import (
	"context"
	"errors"
	"image"
	"path/filepath"
	"strings"
	"time"

	"zfm/internal/applog"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// imageViewerOCRTimeout 防止系统 OCR 子进程异常挂起，超时后回填失败提示。
const imageViewerOCRTimeout = 30 * time.Second

// ImageViewerBlockReason 表示当前图片因何种安全策略或错误无法内置预览。
type ImageViewerBlockReason uint8

const (
	ImageBlockNone ImageViewerBlockReason = iota
	ImageBlockTooLarge
	ImageBlockTooManyPixels
	ImageBlockUnsupported
	ImageBlockError
)

// ImageViewerSession 保存内置图片查看器的纯业务会话状态（不持有任何 UI 控件或 GPU 纹理句柄）。
// 始终仅保留当前一张待消费的降采样像素快照；切换图片或关闭弹窗时立即取消过期解码并清空引用释放内存。
type ImageViewerSession struct {
	Open        bool
	Loading     bool
	Items       []fsops.Entry
	Index       int
	Current     fsops.Entry
	Meta        fsops.ImageMeta
	BlockReason ImageViewerBlockReason
	ErrMsg      string
	ShowInfo    bool
	ShowSidebar bool

	// ImageVersion 在后台主图加载完成（或进入超限/错误提示态）后递增，通知 UI 层同步更新或清理位图。
	// LoadedImage 在被 UI 层通过 ConsumeImageViewerLoaded 消费后立即置空，避免双份像素常驻内存。
	ImageVersion uint64
	LoadedImage  *image.NRGBA

	// TrashingPath 保存正在后台移入回收站的图片路径，用于禁用重复点击；空字符串表示无在途删除。
	TrashingPath string

	// OCR 状态：顶栏按钮手动触发系统文字识别后，在底部抽屉展示提取结果。
	OCROpen    bool
	OCRLoading bool
	OCRText    string
	OCRErrMsg  string
	OCRSeq     uint64

	loadSeq   uint64
	cancelOp  context.CancelFunc
	ocrCancel context.CancelFunc
}

// imageViewerOCRResult 保存一次「查看器内系统 OCR」的后台结果，统一回主线程应用到会话。
type imageViewerOCRResult struct {
	seq  uint64
	text string
	err  error
}

// imageViewerTrashResult 保存一次「查看器内移入回收站」的后台结果，统一回主线程应用到会话快照。
type imageViewerTrashResult struct {
	path    string
	removed bool
}

// CanPrev 返回是否存在上一张可切换图片。
func (iv *ImageViewerSession) CanPrev() bool {
	return iv.Open && len(iv.Items) > 1 && iv.Index > 0
}

// CanNext 返回是否存在下一张可切换图片。
func (iv *ImageViewerSession) CanNext() bool {
	return iv.Open && len(iv.Items) > 1 && iv.Index >= 0 && iv.Index < len(iv.Items)-1
}

type imageViewerAsyncResult struct {
	seq  uint64
	data *fsops.ImageFileData
	err  error
}

// OpenImageViewer 打开内置图片查看器并收集当前目录可见列表中的所有支持图片，
// 保持与文件列表一致的排序和过滤顺序，随后在后台异步解码目标图片与元数据。
func (s *AppState) OpenImageViewer(entry fsops.Entry) {
	if entry.IsDir || entry.Path == "" {
		return
	}

	var items []fsops.Entry
	selectedIdx := -1
	if p := s.ActivePane(); p != nil && len(p.Visible) > 0 {
		items = make([]fsops.Entry, 0, min(len(p.Visible), 64))
		for _, e := range p.Visible {
			if fsops.CanPreviewImageEntry(e) {
				if e.Path == entry.Path {
					selectedIdx = len(items)
				}
				items = append(items, e)
			}
		}
	}
	if selectedIdx < 0 {
		items = []fsops.Entry{entry}
		selectedIdx = 0
	}

	s.cancelImageViewerOp()
	s.ImageViewer.Open = true
	s.ImageViewer.Items = items
	s.ImageViewer.Index = selectedIdx
	s.ImageViewer.ShowInfo = false
	s.ImageViewer.ShowSidebar = len(items) > 1
	s.loadImageViewerAt(selectedIdx)
	s.RecordRecentFile(entry.Path)
}

// ImageViewerSelect 切换图片查看器到指定索引的图片，并立即取消上一张尚未完成的解码任务。
func (s *AppState) ImageViewerSelect(index int) {
	if !s.ImageViewer.Open || index < 0 || index >= len(s.ImageViewer.Items) {
		return
	}
	if index == s.ImageViewer.Index {
		return
	}
	s.loadImageViewerAt(index)
}

// ImageViewerPrev 切换到上一张图片。
func (s *AppState) ImageViewerPrev() {
	if s.ImageViewer.CanPrev() {
		s.loadImageViewerAt(s.ImageViewer.Index - 1)
	}
}

// ImageViewerNext 切换到下一张图片。
func (s *AppState) ImageViewerNext() {
	if s.ImageViewer.CanNext() {
		s.loadImageViewerAt(s.ImageViewer.Index + 1)
	}
}

// ToggleImageViewerInfo 切换右侧图片详细信息（EXIF/分辨率/MIME）抽屉的显示状态。
func (s *AppState) ToggleImageViewerInfo() {
	if !s.ImageViewer.Open {
		return
	}
	s.ImageViewer.ShowInfo = !s.ImageViewer.ShowInfo
}

// ToggleImageViewerSidebar 切换左侧目录缩略图栏的显示状态。
func (s *AppState) ToggleImageViewerSidebar() {
	if !s.ImageViewer.Open || len(s.ImageViewer.Items) <= 1 {
		return
	}
	s.ImageViewer.ShowSidebar = !s.ImageViewer.ShowSidebar
}

// ToggleImageViewerOCR 切换图片 OCR 抽屉：未打开时手动触发一次系统识别，已打开时关闭并取消。
func (s *AppState) ToggleImageViewerOCR() {
	if !s.ImageViewer.Open {
		return
	}
	if s.ImageViewer.OCROpen {
		s.CloseImageViewerOCR()
		return
	}
	s.StartImageViewerOCR()
}

// StartImageViewerOCR 手动触发当前图片的系统 OCR 识别，并在后台异步返回结果。
// 同一时间只允许一个识别任务；重复点击会先取消上一任务，避免并发占用系统资源。
func (s *AppState) StartImageViewerOCR() {
	if !s.ImageViewer.Open {
		return
	}
	path := s.ImageViewer.Current.Path
	if path == "" {
		return
	}

	s.cancelImageViewerOCR()
	s.ImageViewer.OCRSeq++
	seq := s.ImageViewer.OCRSeq
	s.ImageViewer.OCROpen = true
	s.ImageViewer.OCRLoading = true
	s.ImageViewer.OCRText = ""
	s.ImageViewer.OCRErrMsg = ""

	ctx, cancel := context.WithTimeout(context.Background(), imageViewerOCRTimeout)
	s.ImageViewer.ocrCancel = cancel

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		defer cancel()

		text, err := platform.RecognizeText(ctx, path)
		if ctxErr := ctx.Err(); ctxErr != nil {
			// 用户切图/关闭查看器导致的取消直接丢弃；仅超时且仍停留在当前图片时回填错误
			if errors.Is(ctxErr, context.DeadlineExceeded) {
				s.enqueueOpResult(opResult{viewerOCR: &imageViewerOCRResult{seq: seq, err: ctxErr}})
			}
			return
		}
		s.enqueueOpResult(opResult{viewerOCR: &imageViewerOCRResult{seq: seq, text: text, err: err}})
	}()
}

// CloseImageViewerOCR 关闭 OCR 抽屉，并取消尚未完成的识别任务。
func (s *AppState) CloseImageViewerOCR() {
	s.resetImageViewerOCR()
}

// resetImageViewerOCR 取消并清空 OCR 会话状态（切图、关闭抽屉与关闭查看器时调用）。
func (s *AppState) resetImageViewerOCR() {
	s.cancelImageViewerOCR()
	s.ImageViewer.OCRSeq++
	s.ImageViewer.OCROpen = false
	s.ImageViewer.OCRLoading = false
	s.ImageViewer.OCRText = ""
	s.ImageViewer.OCRErrMsg = ""
}

func (s *AppState) cancelImageViewerOCR() {
	if s.ImageViewer.ocrCancel != nil {
		s.ImageViewer.ocrCancel()
		s.ImageViewer.ocrCancel = nil
	}
}

// applyImageViewerOCRResult 在主线程应用系统 OCR 的后台结果；过期或已关闭的结果直接丢弃。
func (s *AppState) applyImageViewerOCRResult(res imageViewerOCRResult) {
	if !s.ImageViewer.Open || !s.ImageViewer.OCROpen || res.seq != s.ImageViewer.OCRSeq {
		return
	}
	s.ImageViewer.OCRLoading = false
	s.ImageViewer.ocrCancel = nil
	if res.err != nil {
		s.ImageViewer.OCRErrMsg = res.err.Error()
		return
	}
	s.ImageViewer.OCRErrMsg = ""
	s.ImageViewer.OCRText = strings.TrimSpace(res.text)
}

// CopyImageViewerOCRText 将当前 OCR 结果写入系统剪贴板，成功时给出轻量提示。
func (s *AppState) CopyImageViewerOCRText() {
	text := strings.TrimSpace(s.ImageViewer.OCRText)
	if text == "" {
		return
	}
	lang := s.Lang
	if err := platform.WriteClipboardText(text); err != nil {
		s.pushToast(i18n.T(lang, i18n.ToastOpFailed), err.Error(), true)
		return
	}
	s.pushToast(i18n.T(lang, i18n.ToastTextCopied), "", false)
}

// TrashCurrentImageViewerImage 将查看器当前图片移入系统回收站：
// 后台执行移动，成功后从会话图片快照中移除该项并自动切换到相邻图片；列表清空时关闭查看器。
// 位于废纸篓/回收站时不做任何处理（UI 层已隐藏删除入口）。
func (s *AppState) TrashCurrentImageViewerImage() {
	if !s.ImageViewer.Open {
		return
	}
	path := s.ImageViewer.Current.Path
	// 已有在途删除或没有目标路径时直接忽略，避免并发重复移动同一文件
	if path == "" || s.ImageViewer.TrashingPath != "" {
		return
	}
	if p := s.ActivePane(); p != nil && p.IsTrash() {
		return
	}

	s.ImageViewer.TrashingPath = path
	dir := filepath.Dir(path)
	lang := s.Lang

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		defer applog.Recover("viewer-trash")
		if err := platform.MoveToTrash(path); err != nil {
			logOpSummary(applog.KindTrash, 1, 0, dir, "", []string{path}, err)
			s.enqueueOpResult(opResult{
				refreshDirs: []string{dir},
				viewerTrash: &imageViewerTrashResult{path: path},
				toast:       &ToastNotice{Title: i18n.T(lang, i18n.ToastOpFailed), Desc: err.Error(), IsError: true},
			})
			return
		}
		logOpSummary(applog.KindTrash, 1, 1, dir, "", []string{path}, nil)
		s.enqueueOpResult(opResult{
			refreshDirs:  []string{dir},
			viewerTrash:  &imageViewerTrashResult{path: path, removed: true},
			removeRecent: []string{path},
			toast:        &ToastNotice{Title: outcomeTitle(lang, i18n.ToastMovedTrash, formatCountDesc(lang, []string{path}))},
		})
	}()
}

// applyImageViewerTrashResult 在主线程应用查看器内删除的后台结果：
// 清除在途标记后，把已删除图片从会话快照中移除；若删除的是当前图片则自动切到相邻一张，列表为空则关闭查看器。
func (s *AppState) applyImageViewerTrashResult(res imageViewerTrashResult) {
	if s.ImageViewer.TrashingPath == res.path {
		s.ImageViewer.TrashingPath = ""
	}
	if !res.removed || !s.ImageViewer.Open {
		return
	}

	idx := -1
	for i := range s.ImageViewer.Items {
		if s.ImageViewer.Items[i].Path == res.path {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}

	// 删除期间用户可能已切换到其他图片：先记录当前展示项，删除后优先保持其可见
	currentPath := s.ImageViewer.Current.Path
	items := s.ImageViewer.Items
	copy(items[idx:], items[idx+1:])
	items[len(items)-1] = fsops.Entry{}
	items = items[:len(items)-1]
	s.ImageViewer.Items = items

	if len(items) == 0 {
		s.CloseImageViewer()
		return
	}
	if len(items) <= 1 {
		s.ImageViewer.ShowSidebar = false
	}

	if currentPath != res.path {
		for i := range items {
			if items[i].Path == currentPath {
				s.ImageViewer.Index = i
				return
			}
		}
	}
	// 删除的正是当前图片（或当前图片已失效）：切到原位置的下一张，末尾则回退上一张
	s.loadImageViewerAt(min(idx, len(items)-1))
}

// OpenImageViewerDefault 使用系统默认图片查看器打开当前查看的图片。
func (s *AppState) OpenImageViewerDefault() {
	if !s.ImageViewer.Open || s.ImageViewer.Current.Path == "" {
		return
	}
	target := s.ImageViewer.Current.Path
	lang := s.Lang
	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		if err := platform.OpenDefault(target); err != nil {
			s.pushToast(i18n.T(lang, i18n.ToastOpFailed), err.Error(), true)
		}
	}()
}

// ConsumeImageViewerLoaded 取出最新一次加载完成的主图像素快照，并立即置空 core 侧引用释放内存。
func (s *AppState) ConsumeImageViewerLoaded() (uint64, *image.NRGBA) {
	ver := s.ImageViewer.ImageVersion
	img := s.ImageViewer.LoadedImage
	s.ImageViewer.LoadedImage = nil
	return ver, img
}

// CloseImageViewer 关闭内置图片查看器，取消后台解码任务并彻底释放图片列表、元数据与像素引用。
func (s *AppState) CloseImageViewer() {
	s.cancelImageViewerOp()
	s.resetImageViewerOCR()
	s.ImageViewer.loadSeq++
	s.ImageViewer.Open = false
	s.ImageViewer.Loading = false
	s.ImageViewer.Items = nil
	s.ImageViewer.Index = -1
	s.ImageViewer.Current = fsops.Entry{}
	s.ImageViewer.Meta = fsops.ImageMeta{}
	s.ImageViewer.BlockReason = ImageBlockNone
	s.ImageViewer.ErrMsg = ""
	s.ImageViewer.ShowInfo = false
	s.ImageViewer.ShowSidebar = false
	s.ImageViewer.LoadedImage = nil
	s.ImageViewer.TrashingPath = ""
	s.ImageViewer.ImageVersion++
}

func (s *AppState) loadImageViewerAt(index int) {
	if index < 0 || index >= len(s.ImageViewer.Items) {
		return
	}
	s.cancelImageViewerOp()
	// 切图即关闭并清空 OCR 抽屉，用户需要重新点击识别，避免展示上一张图片的文字
	s.resetImageViewerOCR()
	s.ImageViewer.loadSeq++
	seq := s.ImageViewer.loadSeq

	entry := s.ImageViewer.Items[index]
	s.ImageViewer.Index = index
	s.ImageViewer.Current = entry
	s.ImageViewer.Loading = true
	s.ImageViewer.BlockReason = ImageBlockNone
	s.ImageViewer.ErrMsg = ""
	s.ImageViewer.LoadedImage = nil
	// 预填已知轻量文件信息，切换瞬间标题栏与信息面板即有基础展示，待后台头解析完成后补全像素与 EXIF
	name := entry.Name
	if name == "" {
		name = filepath.Base(entry.Path)
	}
	s.ImageViewer.Meta = fsops.ImageMeta{
		Path:         entry.Path,
		Name:         name,
		FileSize:     entry.Size,
		FileSizeText: entry.SizeText,
		ModTimeText:  entry.ModTimeText,
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.ImageViewer.cancelOp = cancel

	targetPath := entry.Path
	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		data, err := fsops.LoadPreviewImage(ctx, targetPath)
		if errors.Is(err, context.Canceled) {
			return
		}
		s.enqueueImageViewerResult(imageViewerAsyncResult{
			seq:  seq,
			data: data,
			err:  err,
		})
	}()
}

func (s *AppState) cancelImageViewerOp() {
	if s.ImageViewer.cancelOp != nil {
		s.ImageViewer.cancelOp()
		s.ImageViewer.cancelOp = nil
	}
}

func (s *AppState) enqueueImageViewerResult(res imageViewerAsyncResult) {
	s.asyncMu.Lock()
	s.pendingImageViewer = append(s.pendingImageViewer, res)
	wake := s.onWake
	s.asyncMu.Unlock()
	if wake != nil {
		wake()
	}
}

func (s *AppState) applyImageViewerResult(res imageViewerAsyncResult) {
	if res.seq != s.ImageViewer.loadSeq || !s.ImageViewer.Open {
		return
	}
	s.ImageViewer.Loading = false

	if res.data != nil {
		// 保留路径与展示名，用后台嗅探出的真实 MIME、分辨率与 EXIF 覆盖
		meta := res.data.Meta
		if s.ImageViewer.Current.Name != "" {
			meta.Name = s.ImageViewer.Current.Name
		}
		s.ImageViewer.Meta = meta
	}

	if res.err != nil {
		s.ImageViewer.LoadedImage = nil
		switch {
		case errors.Is(res.err, fsops.ErrImageTooLarge):
			s.ImageViewer.BlockReason = ImageBlockTooLarge
		case errors.Is(res.err, fsops.ErrImageTooManyPixels):
			s.ImageViewer.BlockReason = ImageBlockTooManyPixels
		case errors.Is(res.err, fsops.ErrImageUnsupported):
			s.ImageViewer.BlockReason = ImageBlockUnsupported
		default:
			s.ImageViewer.BlockReason = ImageBlockError
			s.ImageViewer.ErrMsg = res.err.Error()
		}
		s.ImageViewer.ImageVersion++
		return
	}

	if res.data == nil || res.data.Image == nil {
		s.ImageViewer.BlockReason = ImageBlockError
		s.ImageViewer.LoadedImage = nil
		s.ImageViewer.ImageVersion++
		return
	}

	s.ImageViewer.BlockReason = ImageBlockNone
	s.ImageViewer.ErrMsg = ""
	s.ImageViewer.LoadedImage = res.data.Image
	s.ImageViewer.ImageVersion++
}
