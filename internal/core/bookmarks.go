package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// 个人收藏（书签）的硬性约束：数量与条目名称长度都按侧边栏可读性设定，而不是技术限制。
const (
	// MaxBookmarks 是「个人收藏」允许的最大条数：216px 侧边栏在 30px 行高下超过 20 条必须滚动，
	// 再往上就应该用路径补全或搜索，而不是堆收藏。
	MaxBookmarks = 20
	// MaxBookmarkLabelRunes 是自定义别名允许的最大字符数，超出部分直接截断。
	MaxBookmarkLabelRunes = 60
)

// 收藏操作的可判定失败原因，供调用方决定文案与是否二次确认。
var (
	ErrBookmarkLimit       = errors.New("bookmark limit reached")
	ErrBookmarkDuplicate   = errors.New("bookmark already exists")
	ErrBookmarkQuickAccess = errors.New("path is already in quick access")
	ErrBookmarkInvalidPath = errors.New("invalid bookmark path")
)

// BookmarkColor 是收藏项可选的小圆点显示颜色（“无颜色”表示不绘制圆点，仍显示文件夹图标）。
// 该颜色只存在于本应用的 bookmarks.json 中，绝不写入文件系统的 Finder 标签扩展属性。
type BookmarkColor uint8

const (
	BookmarkColorNone BookmarkColor = iota
	BookmarkColorRed
	BookmarkColorOrange
	BookmarkColorYellow
	BookmarkColorGreen
	BookmarkColorBlue
	BookmarkColorPurple
	BookmarkColorGray
)

// bookmarkColorNames 是持久化到 JSON 的稳定标识，新增颜色只能追加，不能改动已有字符串。
var bookmarkColorNames = [...]string{
	BookmarkColorNone:   "",
	BookmarkColorRed:    "red",
	BookmarkColorOrange: "orange",
	BookmarkColorYellow: "yellow",
	BookmarkColorGreen:  "green",
	BookmarkColorBlue:   "blue",
	BookmarkColorPurple: "purple",
	BookmarkColorGray:   "gray",
}

// String 返回持久化标识（“无颜色”为空串，方便 JSON 省略）。
func (c BookmarkColor) String() string {
	if int(c) < len(bookmarkColorNames) {
		return bookmarkColorNames[c]
	}
	return ""
}

// ParseBookmarkColor 将磁盘上的字符串解析为枚举；未知值回退为“无颜色”，保证向前兼容。
func ParseBookmarkColor(raw string) BookmarkColor {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return BookmarkColorNone
	}
	for c := BookmarkColorRed; c <= BookmarkColorGray; c++ {
		if bookmarkColorNames[c] == s {
			return c
		}
	}
	return BookmarkColorNone
}

// Label 返回当前语言下的颜色名称，用于右键子菜单、tooltip 与可访问性描述。
func (c BookmarkColor) Label(lang i18n.Lang) string {
	switch c {
	case BookmarkColorRed:
		return i18n.T(lang, i18n.BookmarkColorRed)
	case BookmarkColorOrange:
		return i18n.T(lang, i18n.BookmarkColorOrange)
	case BookmarkColorYellow:
		return i18n.T(lang, i18n.BookmarkColorYellow)
	case BookmarkColorGreen:
		return i18n.T(lang, i18n.BookmarkColorGreen)
	case BookmarkColorBlue:
		return i18n.T(lang, i18n.BookmarkColorBlue)
	case BookmarkColorPurple:
		return i18n.T(lang, i18n.BookmarkColorPurple)
	case BookmarkColorGray:
		return i18n.T(lang, i18n.BookmarkColorGray)
	default:
		return i18n.T(lang, i18n.BookmarkColorNone)
	}
}

// Bookmark 是「个人收藏」中的一条用户自选目录。
// 它不复用 SidebarEntry：收藏有独立的别名、颜色、失效态与拖拽排序语义，混用会让两侧都被迫承担多余字段。
type Bookmark struct {
	ID    string
	Path  string
	Label string // 自定义别名；为空时使用目录真实名称
	Color BookmarkColor
	// Missing 是运行时探测结果（目录已不存在或所在卷未挂载），不落盘；
	// 失效项只置灰、不自动删除，避免 U 盘未插入时收藏被静默清空。
	Missing bool
}

// DisplayLabel 返回侧边栏展示名称：优先别名，否则取目录名（磁盘根目录回退为卷名）。
func (b Bookmark) DisplayLabel() string {
	if b.Label != "" {
		return b.Label
	}
	return bookmarkPathName(b.Path)
}

// bookmarkPathName 提取目录的友好名称；根目录优先使用卷名，避免多个盘符都显示成 "\" 或 "/"。
func bookmarkPathName(path string) string {
	clean := filepath.Clean(path)
	if clean == "" || clean == "." {
		return path
	}
	if filepath.Dir(clean) == clean {
		if name, ok := platform.VolumeNameForPath(clean); ok && strings.TrimSpace(name) != "" {
			return name
		}
		if base := filepath.Base(clean); base != "" && base != string(filepath.Separator) {
			return base
		}
		return clean
	}
	return filepath.Base(clean)
}

// normalizeBookmarkPath 统一路径格式并拒绝不可收藏的目标（空、相对路径、废纸篓/虚拟回收站）。
func normalizeBookmarkPath(raw string) (string, bool) {
	clean := platform.CleanPath(raw)
	if clean == "" || !filepath.IsAbs(clean) {
		return "", false
	}
	if platform.IsVirtualPath(clean) || platform.IsTrashPath(clean) {
		return "", false
	}
	return clean, true
}

// bookmarkPathKey 返回用于去重比较的键：Windows 路径大小写不敏感，其余平台保持原样。
func bookmarkPathKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

// cleanBookmarkLabel 清洗别名：去首尾空白、去掉换行等控制字符，并按字符数截断。
func cleanBookmarkLabel(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(strings.Join(strings.Fields(s), " "))
	if utf8.RuneCountInString(s) > MaxBookmarkLabelRunes {
		runes := []rune(s)
		s = string(runes[:MaxBookmarkLabelRunes])
	}
	return s
}

// nextBookmarkID 生成单调递增的稳定 ID，供 UI 控件 Key 与拖拽负载使用（不随排序变化）。
func (s *AppState) nextBookmarkID() string {
	s.nextBookmarkSeq++
	return fmt.Sprintf("bm-%d", s.nextBookmarkSeq)
}

// SetBookmarks 用磁盘数据替换当前收藏列表（启动加载入口）：
// 规范化路径、按路径去重、丢弃非法项、补齐缺失 ID，并应用数量上限。
func (s *AppState) SetBookmarks(items []Bookmark) {
	out := make([]Bookmark, 0, min(len(items), MaxBookmarks))
	seen := make(map[string]struct{}, len(items))
	usedIDs := make(map[string]struct{}, len(items))
	maxSeq := uint64(0)

	// 先解析已有 ID 的序号上界，保证新增条目的 ID 不与磁盘数据冲突。
	for _, b := range items {
		var n uint64
		if b.ID != "" && strings.HasPrefix(b.ID, "bm-") {
			if _, err := fmt.Sscanf(b.ID[3:], "%d", &n); err == nil && n > maxSeq {
				maxSeq = n
			}
		}
	}
	s.nextBookmarkSeq = maxSeq

	for _, b := range items {
		if len(out) >= MaxBookmarks {
			break
		}
		path, ok := normalizeBookmarkPath(b.Path)
		if !ok {
			continue
		}
		key := bookmarkPathKey(path)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		bm := Bookmark{
			ID:    b.ID,
			Path:  path,
			Label: cleanBookmarkLabel(b.Label),
			Color: b.Color,
		}
		// 旧数据（含“无颜色”第三态）统一迁移为默认灰，保证侧边栏每行都有颜色标记。
		if bm.Color == BookmarkColorNone || bm.Color > BookmarkColorGray {
			bm.Color = BookmarkColorGray
		}
		if bm.ID == "" {
			bm.ID = s.nextBookmarkID()
		}
		if _, dup := usedIDs[bm.ID]; dup {
			bm.ID = s.nextBookmarkID()
		}
		usedIDs[bm.ID] = struct{}{}
		out = append(out, bm)
	}
	s.Bookmarks = out
	s.syncSidebarHighlight()
}

// BookmarkSnapshot 返回收藏列表的浅拷贝，供入口层在后台落盘时安全使用。
func (s *AppState) BookmarkSnapshot() []Bookmark {
	if len(s.Bookmarks) == 0 {
		return nil
	}
	out := make([]Bookmark, len(s.Bookmarks))
	copy(out, s.Bookmarks)
	return out
}

// BookmarkIndexByID 返回收藏在切片中的下标，不存在时为 -1。
func (s *AppState) BookmarkIndexByID(id string) int {
	for i := range s.Bookmarks {
		if s.Bookmarks[i].ID == id {
			return i
		}
	}
	return -1
}

// BookmarkByPath 按规范化路径查找收藏项。
func (s *AppState) BookmarkByPath(path string) (Bookmark, bool) {
	clean, ok := normalizeBookmarkPath(path)
	if !ok {
		return Bookmark{}, false
	}
	key := bookmarkPathKey(clean)
	for _, b := range s.Bookmarks {
		if bookmarkPathKey(b.Path) == key {
			return b, true
		}
	}
	return Bookmark{}, false
}

// IsBookmarked 判断给定目录是否已在个人收藏中。
func (s *AppState) IsBookmarked(path string) bool {
	_, ok := s.BookmarkByPath(path)
	return ok
}

// IsQuickAccessPath 判断目录是否已由系统自动列在「快速访问」中：
// 这类路径不再重复收藏，避免侧边栏出现两条完全相同的入口。
// 在设置中被隐藏的系统入口仍保留快速访问路径身份，防止「隐藏 → 收藏 → 重新显示」产生重复条目。
func (s *AppState) IsQuickAccessPath(path string) bool {
	clean, ok := normalizeBookmarkPath(path)
	if !ok {
		return false
	}
	key := bookmarkPathKey(clean)
	for _, e := range s.quickAccessCatalog {
		if bookmarkPathKey(platform.CleanPath(e.Path)) == key {
			return true
		}
	}
	// 兼容测试或调用方直接替换 QuickAccess 列表的场景。
	for _, e := range s.QuickAccess {
		if bookmarkPathKey(platform.CleanPath(e.Path)) == key {
			return true
		}
	}
	return false
}

// AddBookmark 收藏一个目录；失败原因直接以 Toast 呈现，返回值表示是否真的新增。
// 本方法只做内存状态变更与提示，不读写磁盘、不落盘，I/O 由入口层异步完成。
func (s *AppState) AddBookmark(path string) (Bookmark, bool) {
	b, err := s.addBookmark(path)
	if err != nil {
		s.reportBookmarkError(err, path)
		return Bookmark{}, false
	}
	s.pushToast(i18n.T(s.Lang, i18n.BookmarkAdded), b.DisplayLabel(), false)
	return b, true
}

// addBookmark 是 AddBookmark 的纯状态实现，便于单测直接断言错误类型。
func (s *AppState) addBookmark(path string) (Bookmark, error) {
	clean, ok := normalizeBookmarkPath(path)
	if !ok {
		return Bookmark{}, ErrBookmarkInvalidPath
	}
	if s.IsQuickAccessPath(clean) {
		return Bookmark{}, ErrBookmarkQuickAccess
	}
	if s.IsBookmarked(clean) {
		return Bookmark{}, ErrBookmarkDuplicate
	}
	if len(s.Bookmarks) >= MaxBookmarks {
		return Bookmark{}, ErrBookmarkLimit
	}
	// 默认灰色：所有收藏一开始就带统一的颜色标记，避免“有的有圆点、有的没有”的第三态。
	bm := Bookmark{ID: s.nextBookmarkID(), Path: clean, Color: BookmarkColorGray}
	s.Bookmarks = append(s.Bookmarks, bm)
	// 若当前目录正是新收藏的目录，立即把侧边栏高亮同步到这条收藏。
	s.syncSidebarHighlight()
	s.notifyBookmarksChange()
	return bm, nil
}

// RemoveBookmark 按 ID 移除收藏并返回是否发生变更。
func (s *AppState) RemoveBookmark(id string) bool {
	i := s.BookmarkIndexByID(id)
	if i < 0 {
		return false
	}
	copy(s.Bookmarks[i:], s.Bookmarks[i+1:])
	s.Bookmarks[len(s.Bookmarks)-1] = Bookmark{}
	s.Bookmarks = s.Bookmarks[:len(s.Bookmarks)-1]
	s.syncSidebarHighlight()
	s.notifyBookmarksChange()
	return true
}

// RemoveBookmarkWithToast 供 UI 右键菜单使用：移除成功后附带轻量提示，让侧边栏行消失有明确反馈。
func (s *AppState) RemoveBookmarkWithToast(id string) bool {
	i := s.BookmarkIndexByID(id)
	if i < 0 {
		return false
	}
	label := s.Bookmarks[i].DisplayLabel()
	if !s.RemoveBookmark(id) {
		return false
	}
	// 单行结果提示：长名称按中间省略，保持与复制/删除等操作一致的一行节奏。
	s.pushToast(outcomeTitle(s.Lang, i18n.BookmarkRemoved, formatToastName(label)), "", false)
	return true
}

// RenameBookmark 设置收藏别名；空白值表示恢复显示真实目录名，超长内容自动截断。
func (s *AppState) RenameBookmark(id, label string) bool {
	i := s.BookmarkIndexByID(id)
	if i < 0 {
		return false
	}
	clean := cleanBookmarkLabel(label)
	// 与真实目录名一致时存空，后续目录改名时展示名自动跟随，避免留下过期别名。
	if clean == bookmarkPathName(s.Bookmarks[i].Path) {
		clean = ""
	}
	if s.Bookmarks[i].Label == clean {
		return false
	}
	s.Bookmarks[i].Label = clean
	s.notifyBookmarksChange()
	return true
}

// SetBookmarkColor 设置收藏项圆点颜色；「无颜色」已从界面移除，传入时统一归为默认灰，
// 保证侧边栏不会出现没有颜色标记的第三态。
func (s *AppState) SetBookmarkColor(id string, color BookmarkColor) bool {
	i := s.BookmarkIndexByID(id)
	if i < 0 || color > BookmarkColorGray {
		return false
	}
	if color == BookmarkColorNone {
		color = BookmarkColorGray
	}
	if s.Bookmarks[i].Color == color {
		return false
	}
	s.Bookmarks[i].Color = color
	s.notifyBookmarksChange()
	return true
}

// MoveBookmark 把 from 处的收藏移动到 to（拖拽排序落点：目标项占据的位置）。
// 采用「先摘除再插入」语义，返回值表示顺序是否真的改变。
func (s *AppState) MoveBookmark(from, to int) bool {
	n := len(s.Bookmarks)
	if from < 0 || from >= n || to < 0 || to >= n || from == to {
		return false
	}
	bm := s.Bookmarks[from]
	if from < to {
		copy(s.Bookmarks[from:], s.Bookmarks[from+1:to+1])
	} else {
		copy(s.Bookmarks[to+1:], s.Bookmarks[to:from])
	}
	s.Bookmarks[to] = bm
	s.notifyBookmarksChange()
	return true
}

// SelectBookmark 打开收藏目录（左键单击）：失效项只提示、不改动当前目录，
// 同时补发一次后台可用性复查，目录恢复后圆点/文字会自动回到可用状态。
func (s *AppState) SelectBookmark(bm Bookmark) {
	if bm.Missing {
		s.pushToast(i18n.T(s.Lang, i18n.BookmarkMissing), bm.Path, true)
		s.RefreshBookmarkAvailabilityAsync()
		return
	}
	s.SidebarSelected = bm.ID
	s.NavigateCurrent(bm.Path)
}

// OpenBookmarkInNewTab 在新标签页打开收藏目录（中键 / Cmd(Ctrl)+左键）。
func (s *AppState) OpenBookmarkInNewTab(bm Bookmark) {
	if bm.Missing {
		s.pushToast(i18n.T(s.Lang, i18n.BookmarkMissing), bm.Path, true)
		s.RefreshBookmarkAvailabilityAsync()
		return
	}
	s.NewTab(bm.Path)
}

// ToggleCurrentDirBookmark 收藏/取消收藏当前目录（Cmd/Ctrl+D 与空白区右键）。
func (s *AppState) ToggleCurrentDirBookmark() {
	p := s.ActivePane()
	if p == nil {
		return
	}
	if p.IsTrash() || p.IsVirtual() {
		s.pushToast(i18n.T(s.Lang, i18n.BookmarkInvalidPath), p.Path, true)
		return
	}
	if bm, ok := s.BookmarkByPath(p.Path); ok {
		s.RemoveBookmark(bm.ID)
		s.pushToast(outcomeTitle(s.Lang, i18n.BookmarkRemoved, formatToastName(bm.DisplayLabel())), "", false)
		return
	}
	s.AddBookmark(p.Path)
}

// ToggleBookmark 供右键菜单复用：已收藏则移除，未收藏则新增。
func (s *AppState) ToggleBookmark(path string) {
	if bm, ok := s.BookmarkByPath(path); ok {
		s.RemoveBookmark(bm.ID)
		s.pushToast(outcomeTitle(s.Lang, i18n.BookmarkRemoved, formatToastName(bm.DisplayLabel())), "", false)
		return
	}
	s.AddBookmark(path)
}

// SetBookmarksCollapsed 记忆「个人收藏」分组的折叠状态，并触发全局偏好异步落盘。
func (s *AppState) SetBookmarksCollapsed(collapsed bool) {
	if s.BookmarksCollapsed == collapsed {
		return
	}
	s.BookmarksCollapsed = collapsed
	s.notifyPrefsChange()
}

// reportBookmarkError 把收藏失败原因翻译成一句用户能懂的话，避免把内部错误直接抛给界面。
func (s *AppState) reportBookmarkError(err error, path string) {
	lang := s.Lang
	switch {
	case errors.Is(err, ErrBookmarkLimit):
		s.pushToast(
			i18n.T(lang, i18n.BookmarkLimitReached),
			fmt.Sprintf(i18n.T(lang, i18n.BookmarkLimitDesc), MaxBookmarks),
			true,
		)
	case errors.Is(err, ErrBookmarkDuplicate):
		s.pushToast(i18n.T(lang, i18n.BookmarkDuplicate), "", false)
	case errors.Is(err, ErrBookmarkQuickAccess):
		s.pushToast(i18n.T(lang, i18n.BookmarkInQuickAccess), "", false)
	default:
		s.pushToast(i18n.T(lang, i18n.BookmarkInvalidPath), path, true)
	}
}

func (s *AppState) notifyBookmarksChange() {
	if s.onBookmarksChange != nil {
		s.onBookmarksChange()
	}
}

// RefreshBookmarkAvailabilityAsync 在后台探测收藏目录是否仍存在（≤MaxBookmarks 次 stat），
// 结果经统一异步队列回到主线程，只标记 Missing，不删除任何收藏。
func (s *AppState) RefreshBookmarkAvailabilityAsync() {
	if len(s.Bookmarks) == 0 {
		return
	}
	s.asyncMu.Lock()
	if s.bookmarksChecking {
		s.asyncMu.Unlock()
		return
	}
	s.bookmarksChecking = true
	snapshot := make(map[string]string, len(s.Bookmarks))
	for _, b := range s.Bookmarks {
		snapshot[b.ID] = b.Path
	}
	s.asyncMu.Unlock()

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		available := make(map[string]bool, len(snapshot))
		for id, path := range snapshot {
			fi, err := os.Stat(path)
			available[id] = err == nil && fi.IsDir()
		}
		s.asyncMu.Lock()
		s.bookmarksChecking = false
		s.pendingOps = append(s.pendingOps, opResult{bookmarkAvailability: available})
		wake := s.onWake
		s.asyncMu.Unlock()
		if wake != nil {
			wake()
		}
	}()
}
