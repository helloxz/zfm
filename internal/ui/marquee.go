package zfmui

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/theme"
)

const (
	// marqueeDragThreshold 是空白区按下左键后进入框选态的最小移动距离（DIP），
	// 小于该阈值松开视为「空白区单击（取消选中）」，避免轻微手抖误拉选框。
	marqueeDragThreshold float32 = 4

	// marqueeGridPadY / marqueeGridPadX 与 renderFileGrid 中 GridView.Padding(10, 14) 保持一致，
	// 用于内容坐标系下的精确行列相交反推。
	marqueeGridPadY float32 = 10
	marqueeGridPadX float32 = 14

	// marqueeScrollEdge 是网格框选时触发边缘自动滚动的上下敏感带高度（DIP）。
	marqueeScrollEdge float32 = 36
	// marqueeScrollMaxSpeed 是拖出视口边缘时的最大自动滚动速率（DIP/s）。
	marqueeScrollMaxSpeed float32 = 960
	// marqueeMinStepDt / marqueeMaxStepDt 将单帧自动滚动步进时间钳位在合理区间，
	// 兼顾 60/120Hz 高刷屏顺滑度与掉帧/测试步进时的稳定性。
	marqueeMinStepDt = time.Second / 120
	marqueeMaxStepDt = 50 * time.Millisecond
)

type marqueeViewKind uint8

const (
	marqueeViewNone marqueeViewKind = iota
	marqueeViewGrid
	marqueeViewList
)

type marqueeCombineMode uint8

const (
	// marqueeReplace 普通左键拉框：替换为框选命中的条目集合。
	marqueeReplace marqueeCombineMode = iota
	// marqueeToggle 按住 Cmd(macOS)/Ctrl(Windows/Linux) 拉框：基于初始快照翻转框内条目选中态（与原生 Finder/资源管理器一致）。
	marqueeToggle
	// marqueeUnion 按住 Shift 拉框：保留初始快照并追加框内条目。
	marqueeUnion
)

// marqueeState 维护单个面板的空白区左键框选状态机（网格与列表共用）。
// 所有坐标均以对应视图容器（GridView / Table）左上角为原点；
// 网格视图额外将起点 Y 存为内容坐标（已叠加按下瞬间的 gridScroll.Y），以支持滚屏跨视口连续框选。
type marqueeState struct {
	pressed       bool
	dragging      bool
	kind          marqueeViewKind
	combine       marqueeCombineMode
	startX        float32
	startContentY float32
	curX          float32
	curY          float32
	// baseSel 仅在修饰键增量/反选框选时填充按下瞬间的选中路径快照，复用 map 避免反复分配。
	baseSel      map[string]struct{}
	autoScrollAt time.Time
	lastScrollY  float32

	// 命中区间缓存：拖动指针每次微动 1px 但命中行列未变时跳过全量选区重建。
	hasLastHit bool
	lastHitVer uint64
	lastHitHas bool
	lastRowLo  int
	lastRowHi  int
	lastColLo  int
	lastColHi  int
}

func (m *marqueeState) active() bool {
	return m.pressed || m.dragging
}

func (m *marqueeState) reset() {
	m.pressed = false
	m.dragging = false
	m.kind = marqueeViewNone
	m.combine = marqueeReplace
	m.startX = 0
	m.startContentY = 0
	m.curX = 0
	m.curY = 0
	m.autoScrollAt = time.Time{}
	m.lastScrollY = 0
	m.hasLastHit = false
	if len(m.baseSel) > 64 {
		m.baseSel = nil
	} else if len(m.baseSel) > 0 {
		clear(m.baseSel)
	}
}

func marqueeCombineForMods(mods ui.Modifiers) marqueeCombineMode {
	if mods&ui.Cmd != 0 {
		return marqueeToggle
	}
	if mods&ui.Shift != 0 {
		return marqueeUnion
	}
	return marqueeReplace
}

func (m *marqueeState) begin(kind marqueeViewKind, x, contentY, curY float32, mods ui.Modifiers, sel *ui.Selection[string]) {
	m.pressed = true
	m.dragging = false
	m.kind = kind
	m.combine = marqueeCombineForMods(mods)
	m.startX = x
	m.startContentY = contentY
	m.curX = x
	m.curY = curY
	m.autoScrollAt = time.Time{}
	m.lastScrollY = contentY - curY
	m.hasLastHit = false

	if len(m.baseSel) > 0 {
		clear(m.baseSel)
	}
	if m.combine != marqueeReplace && sel != nil && sel.Len() > 0 {
		if m.baseSel == nil {
			m.baseSel = make(map[string]struct{}, sel.Len())
		}
		for path := range sel.All() {
			m.baseSel[path] = struct{}{}
		}
	}
}

// updateDragThreshold 判断当前拖动距离是否已超过死区阈值，首次越过时置 dragging=true。
func (m *marqueeState) updateDragThreshold(curContentY float32) bool {
	if m.dragging {
		return true
	}
	dx := m.curX - m.startX
	dy := curContentY - m.startContentY
	if dx*dx+dy*dy >= marqueeDragThreshold*marqueeDragThreshold {
		m.dragging = true
	}
	return m.dragging
}

// gridMarqueeGeometry 描述网格视图在内容坐标系下的规则网格排布，用于 O(命中数) 反推相交条目。
type gridMarqueeGeometry struct {
	cols     int
	originX  float32
	originY  float32
	cellW    float32
	cellH    float32
	colStep  float32
	rowStep  float32
}

// computeGridMarqueeGeometry 按与 MyGo ui.GridView 完全一致的列数与间距算法计算内容坐标系下的卡片网格几何。
func computeGridMarqueeGeometry(gridWidth, gap float32) (gridMarqueeGeometry, bool) {
	innerW := gridWidth - 2*marqueeGridPadX
	if innerW <= 0 {
		return gridMarqueeGeometry{}, false
	}
	if gap < 0 {
		gap = 0
	}
	cols := max(1, int(math.Floor(float64((innerW+gap)/(gridMinCardWidth+gap)))))
	cellW := (innerW - float32(cols-1)*gap) / float32(cols)
	if cellW <= 0 {
		return gridMarqueeGeometry{}, false
	}
	return gridMarqueeGeometry{
		cols:    cols,
		originX: marqueeGridPadX,
		originY: marqueeGridPadY + gap/2,
		cellW:   cellW,
		cellH:   gridCardHeight,
		colStep: cellW + gap,
		rowStep: gridCardHeight + gap,
	}, true
}

// gridHitRange 返回内容坐标系矩形 [minX,maxX] × [minY,maxY] 与网格卡片严格相交的行列区间。
// 当选框仅滑过卡片间空白缝隙而未触及任何卡片时，返回 ok=false。
func (g gridMarqueeGeometry) hitRange(n int, minX, maxX, minY, maxY float32) (rowLo, rowHi, colLo, colHi int, ok bool) {
	if n <= 0 || g.cols <= 0 || maxX <= minX || maxY <= minY {
		return 0, -1, 0, -1, false
	}
	totalRows := (n + g.cols - 1) / g.cols

	rowLo = int(math.Floor(float64((minY - g.originY) / g.rowStep)))
	if rowLo < 0 {
		rowLo = 0
	}
	if rowLo < totalRows && g.originY+float32(rowLo)*g.rowStep+g.cellH <= minY {
		rowLo++
	}
	rowHi = int(math.Floor(float64((maxY - g.originY) / g.rowStep)))
	if rowHi >= totalRows {
		rowHi = totalRows - 1
	}
	if rowHi >= 0 && g.originY+float32(rowHi)*g.rowStep >= maxY {
		rowHi--
	}
	if rowLo > rowHi {
		return 0, -1, 0, -1, false
	}

	colLo = int(math.Floor(float64((minX - g.originX) / g.colStep)))
	if colLo < 0 {
		colLo = 0
	}
	if colLo < g.cols && g.originX+float32(colLo)*g.colStep+g.cellW <= minX {
		colLo++
	}
	colHi = int(math.Floor(float64((maxX - g.originX) / g.colStep)))
	if colHi >= g.cols {
		colHi = g.cols - 1
	}
	if colHi >= 0 && g.originX+float32(colHi)*g.colStep >= maxX {
		colHi--
	}
	if colLo > colHi {
		return 0, -1, 0, -1, false
	}
	return rowLo, rowHi, colLo, colHi, true
}

// applyGridMarqueeSelection 根据当前网格选框范围实时更新 pane 选中集合与焦点行。
func applyGridMarqueeSelection(pane *core.PaneState, pv *paneViewState, gap float32) {
	if pane == nil || pv == nil || !pv.marquee.dragging || pv.marquee.kind != marqueeViewGrid {
		return
	}
	entries := pane.Visible
	if len(entries) == 0 {
		pv.selection.Clear()
		pv.markSelectionDirty()
		pane.SelectedRow = -1
		return
	}
	geom, ok := computeGridMarqueeGeometry(pv.gridRect.W, gap)
	if !ok {
		return
	}

	m := &pv.marquee
	curContentY := m.curY + pv.gridScroll.Y
	minX, maxX := min(m.startX, m.curX), max(m.startX, m.curX)
	minY, maxY := min(m.startContentY, curContentY), max(m.startContentY, curContentY)

	rowLo, rowHi, colLo, colHi, hasHits := geom.hitRange(len(entries), minX, maxX, minY, maxY)
	if m.hasLastHit &&
		m.lastHitVer == pane.Version &&
		m.lastHitHas == hasHits &&
		m.lastRowLo == rowLo &&
		m.lastRowHi == rowHi &&
		m.lastColLo == colLo &&
		m.lastColHi == colHi {
		return
	}
	m.hasLastHit = true
	m.lastHitVer = pane.Version
	m.lastHitHas = hasHits
	m.lastRowLo = rowLo
	m.lastRowHi = rowHi
	m.lastColLo = colLo
	m.lastColHi = colHi
	applyMarqueeHits(pane, pv, m, entries, func(emit func(idx int)) {
		if !hasHits {
			return
		}
		for r := rowLo; r <= rowHi; r++ {
			base := r * geom.cols
			for col := colLo; col <= colHi; col++ {
				idx := base + col
				if idx >= len(entries) {
					break
				}
				emit(idx)
			}
		}
	})
}

// listMarqueeHitRange 计算表体局部坐标下纵向区间 [minY, maxY] 命中的列表行闭区间 [rowLo, rowHi]。
func listMarqueeHitRange(n int, bodyTop, rowHeight, minY, maxY float32) (rowLo, rowHi int, ok bool) {
	if n <= 0 || rowHeight <= 0 || maxY <= minY {
		return 0, -1, false
	}
	rowLo = int(math.Floor(float64((minY - bodyTop) / rowHeight)))
	if rowLo < 0 {
		rowLo = 0
	}
	if rowLo < n && bodyTop+float32(rowLo+1)*rowHeight <= minY {
		rowLo++
	}
	rowHi = int(math.Floor(float64((maxY - bodyTop) / rowHeight)))
	if rowHi >= n {
		rowHi = n - 1
	}
	if rowHi >= 0 && bodyTop+float32(rowHi)*rowHeight >= maxY {
		rowHi--
	}
	if rowLo > rowHi {
		return 0, -1, false
	}
	return rowLo, rowHi, true
}

// applyListMarqueeSelection 根据当前列表底部空白区拉出的选框范围实时更新选中行集合。
func applyListMarqueeSelection(pane *core.PaneState, pv *paneViewState) {
	if pane == nil || pv == nil || !pv.marquee.dragging || pv.marquee.kind != marqueeViewList {
		return
	}
	entries := pane.Visible
	if len(entries) == 0 {
		pv.selection.Clear()
		pv.markSelectionDirty()
		pane.SelectedRow = -1
		return
	}
	m := &pv.marquee
	bodyTop := pv.listBodyTop()
	minY, maxY := min(m.startContentY, m.curY), max(m.startContentY, m.curY)
	// 表头区域不参与选区判定，将上界钳位到表体首行顶部
	if minY < bodyTop {
		minY = bodyTop
	}
	rowLo, rowHi, hasHits := listMarqueeHitRange(len(entries), bodyTop, listRowHeight, minY, maxY)
	if m.hasLastHit &&
		m.lastHitVer == pane.Version &&
		m.lastHitHas == hasHits &&
		m.lastRowLo == rowLo &&
		m.lastRowHi == rowHi {
		return
	}
	m.hasLastHit = true
	m.lastHitVer = pane.Version
	m.lastHitHas = hasHits
	m.lastRowLo = rowLo
	m.lastRowHi = rowHi
	m.lastColLo = 0
	m.lastColHi = 0
	applyMarqueeHits(pane, pv, m, entries, func(emit func(idx int)) {
		if !hasHits {
			return
		}
		for idx := rowLo; idx <= rowHi; idx++ {
			emit(idx)
		}
	})
}

// applyMarqueeHits 统一按替换 / Cmd 反选 / Shift 并集语义将命中条目写入 pv.selection 与 pane.SelectedRow。
func applyMarqueeHits(pane *core.PaneState, pv *paneViewState, m *marqueeState, entries []fsops.Entry, visitHits func(emit func(idx int))) {
	pv.selection.Clear()
	pv.markSelectionDirty()
	lastIdx := -1

	switch m.combine {
	case marqueeReplace:
		visitHits(func(idx int) {
			pv.selection.Add(entries[idx].Path)
			lastIdx = idx
		})
	case marqueeUnion:
		for path := range m.baseSel {
			pv.selection.Add(path)
		}
		visitHits(func(idx int) {
			pv.selection.Add(entries[idx].Path)
			lastIdx = idx
		})
	case marqueeToggle:
		for path := range m.baseSel {
			pv.selection.Add(path)
		}
		visitHits(func(idx int) {
			path := entries[idx].Path
			if pv.selection.Has(path) {
				pv.selection.Remove(path)
			} else {
				pv.selection.Add(path)
				lastIdx = idx
			}
		})
	}

	if lastIdx >= 0 {
		pane.SelectedRow = lastIdx
	} else if pv.selection.Len() == 0 {
		pane.SelectedRow = -1
	} else if pane.SelectedRow < 0 || pane.SelectedRow >= len(entries) || !pv.selection.Has(entries[pane.SelectedRow].Path) {
		// 反选移除了原焦点行但仍有其他选中项时，将焦点行落到首个仍在选中集中的条目
		pane.SelectedRow = -1
		for i, e := range entries {
			if pv.selection.Has(e.Path) {
				pane.SelectedRow = i
				break
			}
		}
	}
}

// marqueeAutoScrollSpeed 计算指针接近或越过视口上下边缘时的自动滚动速度（DIP/s）。
func marqueeAutoScrollSpeed(curY, viewH float32) float32 {
	if viewH <= 0 {
		return 0
	}
	edge := min(marqueeScrollEdge, viewH/2)
	if edge <= 0 {
		return 0
	}
	var ratio float32
	switch {
	case curY < edge:
		ratio = -min((edge-curY)/(edge*2), 1)
	case curY > viewH-edge:
		ratio = min((curY-(viewH-edge))/(edge*2), 1)
	default:
		return 0
	}
	return ratio * marqueeScrollMaxSpeed
}

// stepGridMarqueeAutoScroll 在网格框选拖拽贴近或越过视口上下边缘时平滑自动滚动并实时扩展选区。
func stepGridMarqueeAutoScroll(c *ui.Context, pane *core.PaneState, pv *paneViewState, gap float32) {
	if pane == nil || pv == nil || !pv.marquee.dragging || pv.marquee.kind != marqueeViewGrid {
		return
	}
	viewH := pv.gridRect.H
	speed := marqueeAutoScrollSpeed(pv.marquee.curY, viewH)
	if speed == 0 || pv.gridScroll.MaxY <= 0 ||
		(speed < 0 && pv.gridScroll.Y <= 0) ||
		(speed > 0 && pv.gridScroll.Y >= pv.gridScroll.MaxY) {
		pv.marquee.autoScrollAt = time.Time{}
		// 拖动中途若用户通过滚轮/触控板滚动了网格，实时同步跨屏选区。
		if pv.gridScroll.Y != pv.marquee.lastScrollY {
			pv.marquee.lastScrollY = pv.gridScroll.Y
			applyGridMarqueeSelection(pane, pv, gap)
		}
		return
	}

	now := c.Now()
	dt := marqueeMinStepDt
	if !pv.marquee.autoScrollAt.IsZero() {
		elapsed := now.Sub(pv.marquee.autoScrollAt)
		if elapsed > 0 {
			dt = min(max(elapsed, marqueeMinStepDt), marqueeMaxStepDt)
		}
	}
	pv.marquee.autoScrollAt = now

	nextY := pv.gridScroll.Y + speed*float32(dt.Seconds())
	if nextY < 0 {
		nextY = 0
	} else if nextY > pv.gridScroll.MaxY {
		nextY = pv.gridScroll.MaxY
	}
	if nextY != pv.gridScroll.Y {
		pv.gridScroll.Y = nextY
		pv.marquee.lastScrollY = nextY
		applyGridMarqueeSelection(pane, pv, gap)
		c.AnimationFrame()
	} else if pv.gridScroll.Y != pv.marquee.lastScrollY {
		pv.marquee.lastScrollY = pv.gridScroll.Y
		applyGridMarqueeSelection(pane, pv, gap)
	}
}

// hitGridCardRect 判断窗口坐标 (wx, wy) 是否落在当前帧任意可见网格卡片（含外层 2px 选中边框）内。
func hitGridCardRect(hits []gridCardHit, wx, wy float32) (gridCardHit, bool) {
	const cellBorderPad float32 = 2
	for _, hit := range hits {
		r := hit.rect
		if wx >= r.X-cellBorderPad && wx < r.X+r.W+cellBorderPad &&
			wy >= r.Y-cellBorderPad && wy < r.Y+r.H+cellBorderPad {
			return hit, true
		}
	}
	return gridCardHit{}, false
}

// paintMarqueeOverlay 在工作区覆盖层绘制半透明框选矩形（零布局节点、零帧对象分配）。
func paintMarqueeOverlay(p *ui.Painter, pal *theme.Palette, pv *paneViewState) {
	if pv == nil || !pv.marquee.dragging {
		return
	}
	m := &pv.marquee

	var clipRect ui.Rect
	var sx, sy, ex, ey float32
	switch m.kind {
	case marqueeViewGrid:
		r := pv.gridRect
		if r.W <= 0 || r.H <= 0 {
			return
		}
		clipRect = r
		sx = r.X + m.startX
		sy = r.Y + (m.startContentY - pv.gridScroll.Y)
		ex = r.X + m.curX
		ey = r.Y + m.curY
	case marqueeViewList:
		r := pv.listRect
		if r.W <= 0 || r.H <= 0 {
			return
		}
		bodyTop := pv.listBodyTop()
		if bodyTop < 0 {
			bodyTop = 0
		}
		clipRect = ui.Rect{
			X: r.X,
			Y: r.Y + bodyTop,
			W: r.W,
			H: max(r.H-bodyTop, 0),
		}
		if clipRect.H <= 0 {
			return
		}
		sx = r.X + m.startX
		sy = r.Y + m.startContentY
		ex = r.X + m.curX
		ey = r.Y + m.curY
	default:
		return
	}

	x0, x1 := min(sx, ex), max(sx, ex)
	y0, y1 := min(sy, ey), max(sy, ey)
	if x1-x0 < 1 && y1-y0 < 1 {
		return
	}
	box := ui.Rect{
		X: x0,
		Y: y0,
		W: max(x1-x0, 1),
		H: max(y1-y0, 1),
	}

	fillAlpha := float32(0.14)
	if pal.Dark {
		fillAlpha = 0.18
	}
	fillColor := pal.Accent.Alpha(fillAlpha)
	borderColor := pal.Accent.Alpha(0.65)

	p.Clip(clipRect, 0, func() {
		p.Fill(box, fillColor, 2)
		p.Stroke(box, borderColor, 2, 1)
	})
}
