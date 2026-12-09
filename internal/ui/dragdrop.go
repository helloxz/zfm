package zfmui

import (
	"image"
	"image/color"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// nativeFileDropOptions 是全应用共享的只读文件投放声明，避免渲染帧反复分配格式切片。
var nativeFileDropOptions = transfer.DropOptions{
	Formats:    []transfer.Format{transfer.FileList},
	Operations: transfer.Copy | transfer.Move,
}

var (
	fallbackDragPreviewOnce sync.Once
	fallbackDragPreviewImg  image.Image
)

// fileDragPayload 封装应用内拖拽传输的文件路径与来源目录/卷元数据。
// 单项拖拽使用 SinglePath 避免网格卡片/表格单元每帧分配切片，多选拖拽使用 Paths。
type fileDragPayload struct {
	SourcePaneID uint64
	SourceDir    string
	SourceVolKey string
	SinglePath   string
	Paths        []string
}

func (p fileDragPayload) paths() []string {
	if len(p.Paths) > 0 {
		return p.Paths
	}
	if p.SinglePath != "" {
		return []string{p.SinglePath}
	}
	return nil
}

func (p fileDragPayload) hasItems() bool {
	return len(p.Paths) > 0 || p.SinglePath != ""
}

// dropHint 记录当前帧鼠标悬停在有效投放目标上时的动作提示，交由底部共享状态栏展示（零布局抖动）。
type dropHint struct {
	Active   bool
	DestName string
	Move     bool
	SameVol  bool
}

// isSameVolume 判断源目录与目标目录是否位于同一磁盘卷（任一卷键尚未就绪时保守按同卷处理）。
func isSameVolume(srcVolKey, dstVolKey string) bool {
	if srcVolKey == "" || dstVolKey == "" {
		return true
	}
	return srcVolKey == dstVolKey
}

// dragShouldMove 根据源/目标是否同卷及当前按住的修饰键决定拖动行为是「移动」还是「复制」：
//   - 同卷默认移动，macOS 按住 Option（Windows 按住 Ctrl）改为复制；
//   - 跨卷默认复制，macOS 按住 Cmd（Windows 按住 Shift）改为移动。
func dragShouldMove(srcVolKey, dstVolKey string, mods ui.Modifiers) bool {
	return dragShouldMoveForOS(runtime.GOOS == "darwin", isSameVolume(srcVolKey, dstVolKey), mods)
}

func dragShouldMoveForOS(isDarwin, sameVolume bool, mods ui.Modifiers) bool {
	if isDarwin {
		if mods&ui.Alt != 0 {
			return false
		}
		if mods&ui.Cmd != 0 {
			return true
		}
		return sameVolume
	}
	if mods&ui.Ctrl != 0 {
		return false
	}
	if mods&ui.Shift != 0 {
		return true
	}
	return sameVolume
}

// dragShouldMoveForNativeOffer 结合系统原生拖拽会话提供的实时修饰键建议（Offer.Suggested）决定移动还是复制。
// 进入 macOS NSDraggingSession / Windows DoDragDrop 后，窗口收不到常规键盘事件，
// 必须优先消费 Offer.Suggested 才能实时响应拖曳中途按下/松开 Option/Cmd 或 Ctrl/Shift。
func dragShouldMoveForNativeOffer(sameVolume bool, suggested transfer.Operation, mods ui.Modifiers) bool {
	switch suggested {
	case transfer.Copy:
		return false
	case transfer.Move:
		return true
	default:
		return dragShouldMoveForOS(runtime.GOOS == "darwin", sameVolume, mods)
	}
}

// externalDropShouldMove 决定从外部应用（访达/资源管理器/桌面等）拖入 ZFM 时的默认动作：
// 悬停阶段尚未读取外部路径与卷信息，默认按「复制」确保安全，按住移动修饰键（macOS Cmd / Windows Shift）改为「移动」。
func externalDropShouldMove(suggested transfer.Operation) bool {
	return suggested == transfer.Move
}

// buildFileDragData 将待拖出的本地文件路径列表转换为 MyGo 跨应用标准 transfer.Data（macOS public.file-url / Windows CF_HDROP）。
// 自动过滤空路径、相对路径与虚拟回收站路径并去重；不读取文件内容，也不删除文件。
func buildFileDragData(paths []string) (transfer.Data, error) {
	if len(paths) == 0 {
		return transfer.Data{}, nil
	}
	valid := make([]string, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, raw := range paths {
		clean := platform.CleanPath(raw)
		if clean == "" || platform.IsVirtualTrash(clean) || !filepath.IsAbs(clean) {
			continue
		}
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		valid = append(valid, clean)
	}
	if len(valid) == 0 {
		return transfer.Data{}, nil
	}
	return transfer.FileData(valid...)
}

// fallbackDragPreviewImage 返回一次性缓存的轻量文件卡片拖拽预览图（36×36 DIP，零帧分配），
// 供详细列表视图的非文件名列（修改日期/类型/大小）起拖时使用，避免只截出一串日期或字节数。
func fallbackDragPreviewImage() image.Image {
	fallbackDragPreviewOnce.Do(func() {
		const size = 36
		img := image.NewRGBA(image.Rect(0, 0, size, size))
		bg := color.RGBA{R: 245, G: 247, B: 250, A: 232}
		border := color.RGBA{R: 156, G: 168, B: 184, A: 220}
		line := color.RGBA{R: 120, G: 132, B: 148, A: 190}
		accent := color.RGBA{R: 59, G: 130, B: 246, A: 210}

		// 居中绘制一张带折角的精简圆角文件卡片（x: 5..30, y: 3..32）
		x0, y0, x1, y1 := 5, 3, 30, 32
		fold := 7
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				// 右上角斜切折角区域留透明
				if x > x1-fold && y < y0+fold && (x-(x1-fold)) > (y-y0) {
					continue
				}
				// 四个角做 1px 柔化
				if (x == x0 && (y == y0 || y == y1)) || (x == x1 && y == y1) {
					continue
				}
				isEdge := x == x0 || x == x1 || y == y0 || y == y1 ||
					(x > x1-fold && y < y0+fold && (x-(x1-fold)) == (y-y0))
				if isEdge {
					img.SetRGBA(x, y, border)
				} else {
					img.SetRGBA(x, y, bg)
				}
			}
		}
		// 卡片内三条极简装饰线（首行带主题蓝强调）
		for x := 10; x <= 20; x++ {
			img.SetRGBA(x, 12, accent)
			img.SetRGBA(x, 13, accent)
		}
		for x := 10; x <= 25; x++ {
			img.SetRGBA(x, 18, line)
			img.SetRGBA(x, 19, line)
		}
		for x := 10; x <= 22; x++ {
			img.SetRGBA(x, 24, line)
			img.SetRGBA(x, 25, line)
		}
		fallbackDragPreviewImg = img
	})
	return fallbackDragPreviewImg
}

// collectOrderedSelectedPaths 在真正起拖瞬间按目录展示顺序收集当前多选路径；
// 若目标项不在多选集中或仅单选，直接返回单项切片，避免渲染帧每帧扫描整目录。
func collectOrderedSelectedPaths(entries []fsops.Entry, sel *ui.Selection[string], fallbackPath string) []string {
	if sel != nil && sel.Len() > 1 && sel.Has(fallbackPath) {
		paths := make([]string, 0, sel.Len())
		for i := range entries {
			if sel.Has(entries[i].Path) {
				paths = append(paths, entries[i].Path)
			}
		}
		if len(paths) > 0 {
			return paths
		}
	}
	if fallbackPath == "" {
		return nil
	}
	return []string{fallbackPath}
}

// nativeDragDoneHandler 返回复用的原生拖拽结束回调，避免在每个可见单元格每帧分配 Done 闭包。
func (v *AppView) nativeDragDoneHandler() func(transfer.Result) {
	if v.onNativeDragDone == nil {
		v.onNativeDragDone = func(res transfer.Result) {
			// 注意：macOS AppKit 与 Windows OLE 均在 DropData 渲染帧之前同步调用 Done。
			// 因此此处只记录结束状态，延迟到下一渲染帧工作区消费完 DropData 后再统一清理。
			v.nativeDragEnded = true
			if res.Err == nil && !res.Canceled {
				v.nativeDragEndedOp = res.Operation
			} else {
				v.nativeDragEndedOp = transfer.None
			}
		}
	}
	return v.onNativeDragDone
}

// attachFileDragSource 为文件行单元格或网格卡片绑定拖拽源：
//   - 生产环境通过 DragDataFrom 在起拖瞬间惰性收集多选路径并生成 transfer.FileData，
//     渲染帧零全目录遍历，同时支持拖出到外部应用与本应用内跨栏/子文件夹投放；
//   - 无头单测（disableNativeDrag=true）回退到纯窗口内 Drag(payload)，便于 ui.Tester 驱动 Press/Move/Release 回归验证。
func (v *AppView) attachFileDragSource(elem ui.Element, pane *core.PaneState, pv *paneViewState, entryPath string, multiDragPaths []string, useFallbackPreview bool) {
	if v.disableNativeDrag {
		payload := fileDragPayload{
			SourcePaneID: pane.ID,
			SourceDir:    pane.Path,
			SourceVolKey: pane.VolumeKey,
		}
		if multiDragPaths != nil && pv.selection.Has(entryPath) {
			payload.Paths = multiDragPaths
		} else {
			payload.SinglePath = entryPath
		}
		elem.Drag(payload)
		return
	}
	opts := transfer.DragOptions{
		Operations: transfer.Copy | transfer.Move,
		Done:       v.nativeDragDoneHandler(),
	}
	if useFallbackPreview {
		opts.Preview = fallbackDragPreviewImage()
		opts.Hotspot = image.Pt(18, 18)
	}
	elem.DragDataFrom(func() transfer.Data {
		paths := collectOrderedSelectedPaths(pane.Visible, &pv.selection, entryPath)
		data, err := buildFileDragData(paths)
		if err != nil || len(data.Formats()) == 0 {
			return transfer.Data{}
		}
		snap := fileDragPayload{
			SourcePaneID: pane.ID,
			SourceDir:    pane.Path,
			SourceVolKey: pane.VolumeKey,
			Paths:        paths,
		}
		v.activeNativeDrag = &snap
		v.nativeDragEnded = false
		v.nativeDragEndedOp = transfer.None
		v.nativeDragDroppedInApp = false
		v.lastNativeDropSuggested = transfer.None
		return data
	}, opts)
}

// finalizeEndedNativeDrag 在本帧工作区处理完所有 DropData 后执行：
// 若原生拖拽由外部文件管理器/废纸篓以 Move 完成（而非落在本应用内），自动刷新源目录以同步视图；
// 绝不在 ZFM 侧主动删除任何源文件，防止与外部文件管理器的移动逻辑冲突。
func (v *AppView) finalizeEndedNativeDrag() {
	if !v.nativeDragEnded {
		return
	}
	if !v.nativeDragDroppedInApp && v.nativeDragEndedOp == transfer.Move && v.activeNativeDrag != nil {
		v.state.RefreshDir(v.activeNativeDrag.SourceDir)
	}
	v.activeNativeDrag = nil
	v.nativeDragEnded = false
	v.nativeDragEndedOp = transfer.None
	v.nativeDragDroppedInApp = false
	v.lastNativeDropSuggested = transfer.None
	v.activeDropHint = dropHint{}
}

// bindDirDropTarget 为目录落点（面板空白内容区、列表子文件夹行或网格子文件夹卡片）统一绑定三类投放通道：
//  1. 窗口内 Go 值拖拽（无头测试与窗口内模式）；
//  2. 系统原生数据拖拽（本窗口跨栏/子文件夹 + 访达/桌面/资源管理器等外部应用拖入，实时响应修饰键）；
//  3. 传统 FileDragOver/DroppedFiles 回退通道（仅在非本窗口原生拖拽时启用，兼容 ui.Tester.DropFiles 与平台降级事件）。
//
// 返回值 over 表示当前帧是否有合法拖拽悬停在该目标上，供调用方绘制高亮边框/底色。
func (v *AppView) bindDirDropTarget(c *ui.Context, elem ui.Element, pane *core.PaneState, destPaneID uint64, destDir, destName string) bool {
	if pane == nil || destDir == "" || platform.IsVirtualTrash(destDir) {
		return false
	}
	over := false

	// 1. 窗口内 Go 值拖拽（仅在 disableNativeDrag 无头测试模式启用；生产环境全程走原生 transfer.FileList，
	//    跳过可避免每帧在所有可见文件夹单元格上重复注册泛型 DragOver/Drop 分配）。
	if v.disableNativeDrag {
		if payload, ok := ui.DragOver[fileDragPayload](elem); ok && canDropIntoDir(payload, destDir) {
			over = true
			v.activeDropHint = dropHint{
				Active:   true,
				DestName: destName,
				Move:     dragShouldMove(payload.SourceVolKey, pane.VolumeKey, c.Modifiers()),
				SameVol:  isSameVolume(payload.SourceVolKey, pane.VolumeKey),
			}
		}
		if payload, ok := ui.Drop[fileDragPayload](elem); ok && canDropIntoDir(payload, destDir) {
			move := dragShouldMove(payload.SourceVolKey, pane.VolumeKey, c.Modifiers())
			v.state.DropTransfer(payload.paths(), destPaneID, destDir, move)
		}
	}

	// 2. 系统原生数据拖拽（本窗口发起的原生拖出回落 + 外部应用拖入）
	// 若是本窗口发起的拖拽且目标不合法（如同目录、自身或子孙目录），本帧不注册任何原生落点，
	// 令 macOS/Windows 立即显示禁止光标且不触发误高亮；同时避免 MyGo 在 DataDragOver 拒绝后
	// 回落到 legacy FileDragOver 导致 dropOver 长期滞留（松手后窗口蓝框与底栏提示不消失）。
	allowNative := v.activeNativeDrag == nil || canDropIntoDir(*v.activeNativeDrag, destDir)
	if allowNative {
		if offer, ok := ui.DataDragOver(elem, nativeFileDropOptions); ok && !v.nativeDragEnded {
			over = true
			v.lastNativeDropSuggested = offer.Suggested
			if v.activeNativeDrag != nil {
				sameVol := isSameVolume(v.activeNativeDrag.SourceVolKey, pane.VolumeKey)
				v.activeDropHint = dropHint{
					Active:   true,
					DestName: destName,
					Move:     dragShouldMoveForNativeOffer(sameVol, offer.Suggested, c.Modifiers()),
					SameVol:  sameVol,
				}
			} else {
				v.activeDropHint = dropHint{
					Active:   true,
					DestName: destName,
					Move:     externalDropShouldMove(offer.Suggested),
					SameVol:  false,
				}
			}
		}
		if drop, ok := ui.DropData(elem, nativeFileDropOptions); ok {
			paths, err := drop.Data.Files()
			if err == nil && len(paths) > 0 {
				var move bool
				if v.activeNativeDrag != nil {
					v.nativeDragDroppedInApp = true
					sameVol := isSameVolume(v.activeNativeDrag.SourceVolKey, pane.VolumeKey)
					if drop.Operation == transfer.Move {
						move = true
					} else {
						move = dragShouldMoveForNativeOffer(sameVol, v.lastNativeDropSuggested, c.Modifiers())
					}
				} else {
					move = drop.Operation == transfer.Move
				}
				v.lastNativeDropSuggested = transfer.None
				v.state.DropTransfer(paths, destPaneID, destDir, move)
			}
		}

		// 3. 兼容原生文件拖入回退通道与 ui.Tester.DropFiles：
		// 本窗口发起的原生拖拽全程走 transfer.FileList（DataDragOver/DropData），无需且不得注册
		// legacy FileDragOver/DroppedFiles，防止 MyGo 在跨目标移动或 DataDrop 消费后遗留 dropOver。
		if v.activeNativeDrag == nil {
			if !over && elem.FileDragOver() {
				over = true
				v.activeDropHint = dropHint{
					Active:   true,
					DestName: destName,
					Move:     false,
					SameVol:  false,
				}
			}
			if files := elem.DroppedFiles(); len(files) > 0 {
				v.state.DropTransfer(files, destPaneID, destDir, false)
			}
		}
	}

	return over
}

// bindEntryPointerInteractions 在列表单元格与网格卡片启用拖拽后接管左键点选、Cmd/Shift 多选、
// 双击打开与右键预选中，保持「拖动不触发点击」的原生语义并归还视图键盘焦点。
func (v *AppView) bindEntryPointerInteractions(c *ui.Context, elem ui.Element, pane *core.PaneState, pv *paneViewState, slotIdx, idx int, entry fsops.Entry, isSplit, isActive, isList bool) {
	entries := pane.Visible
	if elem.Clicked() {
		v.activatePane(slotIdx)
		mods := elem.ClickModifiers()
		switch {
		case mods&ui.Cmd != 0:
			if pv.selection.Has(entry.Path) {
				pv.selection.Remove(entry.Path)
			} else {
				pv.selection.Add(entry.Path)
			}
			pane.SelectedRow = idx
		case mods&ui.Shift != 0 && pane.SelectedRow >= 0 && pane.SelectedRow < len(entries):
			lo, hi := pane.SelectedRow, idx
			if lo > hi {
				lo, hi = hi, lo
			}
			pv.selection.Clear()
			for k := lo; k <= hi; k++ {
				pv.selection.Add(entries[k].Path)
			}
			pane.SelectedRow = idx
		default:
			pv.selection.Clear()
			pv.selection.Add(entry.Path)
			pane.SelectedRow = idx
		}
		pv.markSelectionDirty()
		if isList {
			pv.table.FocusWith(ui.FocusOptions{PreventScroll: true}, c)
		} else {
			pv.grid.FocusWith(ui.FocusOptions{PreventScroll: true}, c)
		}
	}
	if elem.DoubleClicked() {
		_ = v.state.OpenEntryInPane(slotIdx, entry)
	}
	elem.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputPointerDown && ev.Button == 1 {
			if isSplit && !isActive {
				v.activatePane(slotIdx)
			}
			if !pv.selection.Has(entry.Path) {
				pv.selection.Clear()
				pv.selection.Add(entry.Path)
				pv.markSelectionDirty()
				pane.SelectedRow = idx
				v.focusWorkspace = true
			}
		}
		return false
	})
}

// canDropIntoDir 校验拖拽负载是否允许投放到目标目录：
// 拒绝虚拟回收站、同目录原地投放以及把文件夹拖入自身或其子目录。
func canDropIntoDir(payload fileDragPayload, destDir string) bool {
	if !payload.hasItems() || destDir == "" || platform.IsVirtualTrash(destDir) {
		return false
	}
	cleanDest := platform.CleanPath(destDir)
	if cleanDest == "" || cleanDest == payload.SourceDir {
		return false
	}
	if len(payload.Paths) > 0 {
		for _, src := range payload.Paths {
			if !canDropPathInto(src, cleanDest) {
				return false
			}
		}
		return true
	}
	return canDropPathInto(payload.SinglePath, cleanDest)
}

func canDropPathInto(src, cleanDest string) bool {
	cleanSrc := platform.CleanPath(src)
	if cleanSrc == "" {
		return false
	}
	if filepath.Dir(cleanSrc) == cleanDest {
		return false
	}
	return !isDropSameOrUnder(cleanDest, cleanSrc)
}

func isDropSameOrUnder(target, base string) bool {
	if target == base {
		return true
	}
	sep := string(filepath.Separator)
	if !strings.HasSuffix(base, sep) {
		base += sep
	}
	return strings.HasPrefix(target, base)
}

// dragModifierHint 返回与当前默认动作相反的修饰键快捷提示，帮助用户即时发现复制/移动切换方式。
func dragModifierHint(lang i18n.Lang, move bool) string {
	if runtime.GOOS == "darwin" {
		if move {
			return i18n.T(lang, i18n.DragHintCopyMac)
		}
		return i18n.T(lang, i18n.DragHintMoveMac)
	}
	if move {
		return i18n.T(lang, i18n.DragHintCopyWin)
	}
	return i18n.T(lang, i18n.DragHintMoveWin)
}
