package core

import (
	"context"
	"errors"
	"path/filepath"

	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// maxCachedEditorRawBytes 限制内置编辑器在内存中常驻原始字节流（Raw）的体积上限（512 KiB）。
// 小文件缓存原始字节以零 I/O 切换编码；超过阈值的大文件立即释放 Raw 以减半常驻内存，
// 仅在用户主动触发“以其他编码重新打开”时才在后台按需重读磁盘。
const maxCachedEditorRawBytes = 512 * 1024

// EditorSession 保存内置弹窗文本编辑器的纯业务会话状态（不持有任何 UI 控件或渲染句柄）。
// 关闭弹窗时立即释放 Raw 与 LoadedText，确保大文件内存可被快速回收。
type EditorSession struct {
	Open        bool
	Loading     bool
	Saving      bool
	Path        string
	DisplayName string
	Dir         string
	ReadOnly    bool

	// DiskEncoding 记录磁盘当前编码；Encoding 记录目标保存编码。
	// 当两者不同时表示用户执行了“以编码保存”，界面会点亮未保存指示并允许保存转码。
	DiskEncoding fsops.TextEncoding
	Encoding     fsops.TextEncoding
	DiskSize     int64

	// Raw 仅缓存 <= 512 KiB 小文件的原始字节流，用于“以其他编码重新打开”；
	// 超过阈值的大文件不常驻内存，切换编码时按需重读磁盘；关闭弹窗即置空。
	Raw []byte

	// ContentVersion 在首次加载完成或“以编码重新打开”完成后递增，通知 UI 层同步重建 editor.Buffer。
	ContentVersion uint64
	LoadedText     string

	// SavedSeq 在后台保存成功后递增，通知 UI 层调用 Buffer.MarkSaved() 清除脏状态。
	SavedSeq       uint64
	CloseAfterSave bool

	loadSeq  uint64
	cancelOp context.CancelFunc
}

// EncodingDirty 返回用户是否已将保存编码切换为与磁盘原始编码不同的编码。
func (e *EditorSession) EncodingDirty() bool {
	return e.Open && !e.Loading && !e.ReadOnly && e.Encoding != e.DiskEncoding
}

type editorAsyncResult struct {
	seq        uint64
	isSave     bool
	isReopen   bool
	data       *fsops.TextFileData
	reopenEnc  fsops.TextEncoding
	reopenText string
	savedRaw   []byte
	savedSize  int64
	savedEnc   fsops.TextEncoding
	err        error
}

// OpenTextEditor 在后台异步打开指定文本文件进入内置编辑器弹窗。
// 遵循 10 MiB 体积上限与二进制嗅探保护；废纸篓或只读权限文件将以只读模式打开供查阅复制。
func (s *AppState) OpenTextEditor(entry fsops.Entry, forceReadOnly bool) {
	lang := s.Lang
	if entry.IsDir || entry.Path == "" {
		return
	}
	if entry.Size > fsops.MaxEditableFileSize {
		s.pushToast(i18n.T(lang, i18n.EditorTooLarge), entry.Name, true)
		return
	}

	s.cancelEditorOp()
	s.Editor.loadSeq++
	seq := s.Editor.loadSeq

	displayName := entry.Name
	if displayName == "" {
		displayName = filepath.Base(entry.Path)
	}
	dir := filepath.Dir(entry.Path)
	if p := s.ActivePane(); p != nil && !p.IsVirtual() && p.Path != "" {
		dir = p.Path
	}

	s.Editor.Open = true
	s.Editor.Loading = true
	s.Editor.Saving = false
	s.Editor.CloseAfterSave = false
	s.Editor.Path = entry.Path
	s.Editor.DisplayName = displayName
	s.Editor.Dir = dir
	s.Editor.ReadOnly = forceReadOnly
	s.Editor.DiskSize = entry.Size
	s.Editor.Raw = nil
	s.Editor.LoadedText = ""

	ctx, cancel := context.WithCancel(context.Background())
	s.Editor.cancelOp = cancel

	targetPath := entry.Path
	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		data, err := fsops.ReadTextFile(ctx, targetPath)
		if errors.Is(err, context.Canceled) {
			return
		}
		if data != nil {
			if forceReadOnly {
				data.ReadOnly = true
			}
			if len(data.Raw) > maxCachedEditorRawBytes {
				data.Raw = nil
			}
		}
		s.enqueueEditorResult(editorAsyncResult{
			seq:  seq,
			data: data,
			err:  err,
		})
	}()
}

// ReopenEditorWithEncoding 按新编码在后台重新解码当前文件（用于修正乱码）：
// 小文件直接复用内存缓存的 Raw 字节；未常驻 Raw 的大文件按需从磁盘重新读取并解码。
func (s *AppState) ReopenEditorWithEncoding(enc fsops.TextEncoding) {
	if !s.Editor.Open || s.Editor.Loading || s.Editor.Saving {
		return
	}
	s.cancelEditorOp()
	s.Editor.loadSeq++
	seq := s.Editor.loadSeq
	s.Editor.Loading = true
	raw := s.Editor.Raw
	targetPath := s.Editor.Path

	ctx, cancel := context.WithCancel(context.Background())
	s.Editor.cancelOp = cancel

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		if ctx.Err() != nil {
			return
		}
		buf := raw
		if buf == nil && targetPath != "" {
			var err error
			buf, err = fsops.ReadRawTextBytes(ctx, targetPath)
			if errors.Is(err, context.Canceled) {
				return
			}
			if err != nil {
				s.enqueueEditorResult(editorAsyncResult{
					seq:       seq,
					isReopen:  true,
					reopenEnc: enc,
					err:       err,
				})
				return
			}
		}
		text, err := fsops.DecodeText(buf, enc)
		if ctx.Err() != nil {
			return
		}
		s.enqueueEditorResult(editorAsyncResult{
			seq:        seq,
			isReopen:   true,
			reopenEnc:  enc,
			reopenText: text,
			err:        err,
		})
	}()
}

// SetEditorSaveEncoding 切换当前文档的目标保存编码（不修改现有文本内容，保存时按新编码转码写盘）。
func (s *AppState) SetEditorSaveEncoding(enc fsops.TextEncoding) {
	if !s.Editor.Open || s.Editor.Loading || s.Editor.ReadOnly {
		return
	}
	s.Editor.Encoding = enc
}

// SaveTextEditor 将 UI 编辑器导出的文本内容按当前目标编码在后台原子落盘。
// closeAfter 为 true 时（如未保存确认框点击“保存”），落盘成功后自动关闭编辑器并释放内存。
func (s *AppState) SaveTextEditor(content string, closeAfter bool) {
	if !s.Editor.Open || s.Editor.Loading || s.Editor.Saving || s.Editor.ReadOnly {
		return
	}

	s.cancelEditorOp()
	s.Editor.loadSeq++
	seq := s.Editor.loadSeq
	s.Editor.Saving = true
	s.Editor.CloseAfterSave = closeAfter

	targetPath := s.Editor.Path
	targetEnc := s.Editor.Encoding

	ctx, cancel := context.WithCancel(context.Background())
	s.Editor.cancelOp = cancel

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		encoded, size, _, err := fsops.WriteTextFile(ctx, targetPath, content, targetEnc)
		if errors.Is(err, context.Canceled) {
			return
		}
		if len(encoded) > maxCachedEditorRawBytes {
			encoded = nil
		}
		s.enqueueEditorResult(editorAsyncResult{
			seq:       seq,
			isSave:    true,
			savedRaw:  encoded,
			savedSize: size,
			savedEnc:  targetEnc,
			err:       err,
		})
	}()
}

// ConsumeEditorLoadedText 取出最新一次异步加载/重解码的文本，并立即清空 core 侧字符串引用避免双份常驻内存。
func (s *AppState) ConsumeEditorLoadedText() (uint64, string) {
	ver := s.Editor.ContentVersion
	txt := s.Editor.LoadedText
	s.Editor.LoadedText = ""
	return ver, txt
}

// CloseTextEditor 关闭内置文本编辑器，取消所有未完成的后台读写并立即释放缓存的大对象内存。
func (s *AppState) CloseTextEditor() {
	s.cancelEditorOp()
	s.Editor.loadSeq++
	s.Editor.Open = false
	s.Editor.Loading = false
	s.Editor.Saving = false
	s.Editor.CloseAfterSave = false
	s.Editor.Path = ""
	s.Editor.DisplayName = ""
	s.Editor.Dir = ""
	s.Editor.ReadOnly = false
	s.Editor.DiskSize = 0
	s.Editor.Raw = nil
	s.Editor.LoadedText = ""
}

func (s *AppState) cancelEditorOp() {
	if s.Editor.cancelOp != nil {
		s.Editor.cancelOp()
		s.Editor.cancelOp = nil
	}
}

func (s *AppState) enqueueEditorResult(res editorAsyncResult) {
	s.asyncMu.Lock()
	s.pendingEditor = append(s.pendingEditor, res)
	wake := s.onWake
	s.asyncMu.Unlock()
	if wake != nil {
		wake()
	}
}

func (s *AppState) applyEditorResult(res editorAsyncResult) {
	if res.seq != s.Editor.loadSeq || !s.Editor.Open {
		return
	}
	lang := s.Lang

	if res.isSave {
		s.Editor.Saving = false
		if res.err != nil {
			s.Editor.CloseAfterSave = false
			s.pushToast(i18n.T(lang, i18n.EditorSaveFailed), res.err.Error(), true)
			return
		}
		s.Editor.Raw = res.savedRaw
		s.Editor.DiskSize = res.savedSize
		s.Editor.DiskEncoding = res.savedEnc
		s.Editor.Encoding = res.savedEnc
		s.Editor.SavedSeq++

		savedName := s.Editor.DisplayName
		refreshDir := s.Editor.Dir
		closeAfter := s.Editor.CloseAfterSave
		s.Editor.CloseAfterSave = false

		// 刷新浏览该目录的所有标签页，同步更新列表中的文件大小与修改日期
		if refreshDir != "" {
			clean := platform.CleanPath(refreshDir)
			for _, tb := range s.Tabs {
				for _, p := range tb.Panes {
					if p.Path == clean {
						s.triggerLoad(p)
					}
				}
			}
		}

		s.pushToast(outcomeTitle(lang, i18n.EditorSaved, formatToastName(savedName)), "", false)
		if closeAfter {
			s.CloseTextEditor()
		}
		return
	}

	if res.isReopen {
		s.Editor.Loading = false
		if res.err != nil {
			s.pushToast(i18n.T(lang, i18n.EditorOpenFailed), res.err.Error(), true)
			return
		}
		s.Editor.DiskEncoding = res.reopenEnc
		s.Editor.Encoding = res.reopenEnc
		s.Editor.LoadedText = res.reopenText
		s.Editor.ContentVersion++
		return
	}

	// 首次打开文件读取结果
	s.Editor.Loading = false
	if res.err != nil {
		name := s.Editor.DisplayName
		s.CloseTextEditor()
		switch {
		case errors.Is(res.err, fsops.ErrFileTooLarge):
			s.pushToast(i18n.T(lang, i18n.EditorTooLarge), name, true)
		case errors.Is(res.err, fsops.ErrBinaryFile):
			s.pushToast(i18n.T(lang, i18n.EditorBinaryFile), name, true)
		default:
			s.pushToast(i18n.T(lang, i18n.EditorOpenFailed), res.err.Error(), true)
		}
		return
	}

	if res.data == nil {
		s.CloseTextEditor()
		return
	}
	s.Editor.Raw = res.data.Raw
	s.Editor.LoadedText = res.data.Text
	s.Editor.DiskEncoding = res.data.Encoding
	s.Editor.Encoding = res.data.Encoding
	s.Editor.DiskSize = res.data.Size
	s.Editor.ReadOnly = res.data.ReadOnly
	s.Editor.ContentVersion++
	s.RecordRecentFile(s.Editor.Path)
}
