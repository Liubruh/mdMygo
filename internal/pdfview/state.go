package pdfview

import (
	"fmt"
	"math"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Liubruh/mdMygo/internal/colorpicker"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/notepopover"
	"github.com/Liubruh/mdMygo/internal/pdfannot"
	"github.com/Liubruh/mdMygo/internal/pdfengine"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// Tool 标识 PDF 画布当前的交互工具模式。
type Tool int

const (
	ToolSelect Tool = iota // V: 划选文本与选中对象
	ToolPan                // H: 抓手平移画布
	ToolMarkup             // M: 划选直接标记
	ToolPen                // P: 手写笔（钢笔/荧光刷/激光笔）
	ToolEraser             // E: 笔画与图形橡皮擦
	ToolArea               // A: 框选公式或图表区域批注
	ToolText               // T: 原地自由文本
	ToolShape              // S: 矢量图形（箭头/矩形/椭圆）
	ToolPin                // N: 便签图钉
)

// LayoutMode 标识 PDF 页面排列模式。
type LayoutMode string

const (
	LayoutSingle LayoutMode = "single"
	LayoutSpread LayoutMode = "spread"
)

// LaserStroke 描述激光笔的临时渐隐轨迹（不落盘、不入 Undo 栈）。
type LaserStroke struct {
	PageUID   string
	Points    []pdfannot.InkPoint
	UpdatedAt time.Time
}

// PendingSelection 保存鼠标划选文本后待悬浮条操作的选区信息（基于页内归一化锚点坐标，随滚动自动跟随）。
type PendingSelection struct {
	PageUID     string
	PageIdx     int
	Quote       string
	Rects       []pdfannot.NormRect
	AnchorNormX float32
	AnchorNormY float32
}

// RenderConfig 传入单帧渲染 PDF 窗格所需的外观与上下文参数。
type RenderConfig struct {
	UIFontSize      float32
	ShowAnnotations bool
	ClickShowNote   bool
	GlassEffect     bool
	PaperFilter     pdfannot.PaperFilter
	OnCyclePaper    func()
}

// TabState 维护单个 PDF 标签页的全部阅读、缓存、批注、手写与交互状态。
type TabState struct {
	Path       string
	Doc        pdfengine.Document
	DocErr     string
	Annot      pdfannot.DocumentState
	History    *pdfannot.History
	Cache      *PageCache
	ThumbCache *PageCache

	Scroll      ui.ScrollState
	Zoom        float32
	lastZoomAt  time.Time
	zoomTimerMu sync.Mutex
	zoomTimer   *time.Timer
	Layout      LayoutMode
	PaperFilter pdfannot.PaperFilter

	Tool        Tool
	PenPreset   string
	InkColor    string
	InkWidth    float32
	InkOpacity  float32
	MarkupStyle string
	MarkupColor string
	ShapeKind   string
	TextColor   string
	TextSize    float32

	ActivePageIdx int
	TBOffset      ui.Point
	TBScale       float32
	ActiveAnnID   string
	FlashAnnID    string
	FlashUntil    time.Time

	Bookmarks       []pdfengine.Bookmark
	SearchQuery     string
	SearchHits      []pdfengine.SearchHit
	SearchResultRev uint64

	// 文本/框选/手写/图形拖拽临时状态
	PendingSel            *PendingSelection
	EditPopAnn            string
	EditPopPageUID        string
	EditPopNormX          float32
	EditPopNormY          float32
	EditPop               notepopover.State
	PopNoteEditingID      string
	PopNoteEditor         *editor.State
	PopNoteNeedFocus      bool
	PopNotePrefix         string
	PopNoteSuffix         string
	SelColorPicker        colorpicker.State
	EditPopColorPicker    colorpicker.State
	SubToolbarColorPicker colorpicker.State
	subToolbarColorTarget string
	Laser                 []LaserStroke
	hoverSel              *PendingSelection
	selDragPage           int
	selStartIdx           int
	selStartX             float32
	selStartY             float32
	selActive             bool

	inkDraftPage   int
	inkDraft       *pdfannot.Annotation
	lastInkPtTime  time.Time
	lastInkPt      pdfannot.InkPoint
	eraserSnapshot bool
	eraserDirty    bool

	areaDraftPage int
	areaDraftBox  *pdfannot.NormRect
	areaStartX    float32
	areaStartY    float32

	panDragging bool
	panStartX   float32
	panStartY   float32
	panScrollX  float32
	panScrollY  float32

	// 原地 FreeText 编辑状态（绝不因焦点切换而重建）
	EditingFreeTextID  string
	FreeTextEditor     *editor.State
	freeTextNeedFocus  bool
	freeTextPreEditSt  pdfannot.DocumentState
	freeTextPreEditHas bool

	// 文本索引缓存：pageUID -> []pdfengine.TextChar（有界 LRU）
	textMu         sync.Mutex
	textCache      map[string][]pdfengine.TextChar
	textCacheOrder []string
	textLoading    map[string]bool
	searchMu       sync.RWMutex
	searchGen      atomic.Uint64

	// 页面视口位置追踪（用于 JumpToPage 平滑滚动与悬浮条精确跟手）
	PendingJumpPage   int
	pendingJumpOffset float32
	pendingRestore    bool
	pageTops          []float32
	pageHeights       []float32
	pageRects         map[string]ui.Rect
	lastViewportW     float32
	lastViewportH     float32
	lastScrollTopY    float32
	lastScale         float32

	mu     sync.Mutex
	closed bool

	// 与宿主 WindowController 解耦的回调
	OnRequestUI               func()
	OnSaveSidecar             func(pdfPath string, st pdfannot.DocumentState)
	OnQuoteToMD               func(pdfPath string, pageNum int, quote, note string)
	OnCopyText                func(text string)
	OnNotify                  func(title, desc, kind string)
	OnStartEditID             func(annID string)
	OnRenderPopoverBody       func(c *ui.Context, target pdfannot.Annotation, fs float32, line, hoverBg, faintText ui.Color)
	OnBeforeCommitPopoverNote func()
	OnPaperChange             func(filter pdfannot.PaperFilter)
	OnToolbarScaleChange      func(scale float32)
	OnMarkupColorChange       func(color string)
}

// NewTabState 为已打开（或待展示错误）的 PDF 文档构造独立标签页状态。
func NewTabState(path string, doc pdfengine.Document, st pdfannot.DocumentState, zoom float32, layout LayoutMode, filter pdfannot.PaperFilter, onRequestUI func()) *TabState {
	if zoom < 0.5 || zoom > 3.0 {
		zoom = 1.0
	}
	if layout != LayoutSpread {
		layout = LayoutSingle
	}
	filter = pdfannot.NormalizePaperFilter(string(filter))

	ts := &TabState{
		Path:            path,
		Doc:             doc,
		Annot:           st,
		History:         pdfannot.NewHistory(),
		Zoom:            zoom,
		Layout:          layout,
		PaperFilter:     filter,
		Tool:            ToolSelect,
		TBScale:         1.0,
		PenPreset:       pdfannot.PenFountain,
		InkColor:        "#E5484D",
		InkWidth:        3.0,
		InkOpacity:      0.92,
		MarkupStyle:     pdfannot.StyleHighlight,
		MarkupColor:     pdfannot.ColorYellow,
		ShapeKind:       pdfannot.ShapeArrow,
		TextColor:       "#1F2329",
		TextSize:        14,
		selDragPage:     -1,
		inkDraftPage:    -1,
		areaDraftPage:   -1,
		PendingJumpPage: -1,
		textCache:       make(map[string][]pdfengine.TextChar),
		textLoading:     make(map[string]bool),
		pageRects:       make(map[string]ui.Rect),
		OnRequestUI:     onRequestUI,
	}
	ts.Cache = NewPageCache(64<<20, onRequestUI)
	ts.ThumbCache = NewPageCache(8<<20, onRequestUI)
	ts.ensurePageEditsInitialized()
	return ts
}

// AttachDocument 在后台线程完成 PDF 引擎加载后，于 UI 线程安全挂载文档句柄与目录大纲；
// 若标签页在加载完成前已被关闭，则立即释放传入的 doc 句柄以防泄漏。
func (ts *TabState) AttachDocument(doc pdfengine.Document, bms []pdfengine.Bookmark, openErr error) {
	if ts == nil {
		if doc != nil {
			_ = doc.Close()
		}
		return
	}
	ts.mu.Lock()
	closed := ts.closed
	if !closed {
		ts.Doc = doc
	}
	ts.mu.Unlock()
	if closed {
		if doc != nil {
			_ = doc.Close()
		}
		return
	}
	if openErr != nil {
		ts.DocErr = openErr.Error()
	} else {
		ts.DocErr = ""
	}
	ts.ensurePageEditsInitialized()
	ts.Bookmarks = bms
	if ts.OnRequestUI != nil {
		ts.OnRequestUI()
	}
}

// AttachLoadedSidecar 在异步打开 PDF 后合并磁盘伴生批注，避免在 UI 线程同步读盘。
func (ts *TabState) AttachLoadedSidecar(st pdfannot.DocumentState, err error) {
	if ts == nil || err != nil || ts.isClosed() {
		return
	}
	if len(ts.Annot.Items) == 0 && !ts.History.CanUndo() {
		if len(st.PageEdits) == 0 && len(ts.Annot.PageEdits) > 0 {
			st.PageEdits = ts.Annot.PageEdits
		}
		ts.Annot = st
		ts.ensurePageEditsInitialized()
		if ts.OnRequestUI != nil {
			ts.OnRequestUI()
		}
	}
}

func (ts *TabState) isClosed() bool {
	if ts == nil {
		return true
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.closed
}

// ensurePageEditsInitialized 确保逻辑页列表至少覆盖原文档的全部页面并过滤越界旧索引。
func (ts *TabState) ensurePageEditsInitialized() {
	if ts == nil || ts.Doc == nil {
		return
	}
	n := ts.Doc.PageCount()
	if n <= 0 {
		return
	}
	if len(ts.Annot.PageEdits) == 0 {
		ts.Annot.PageEdits = make([]pdfannot.PageEditOp, n)
		for i := 0; i < n; i++ {
			ts.Annot.PageEdits[i] = pdfannot.PageEditOp{
				PageUID:    fmt.Sprintf("pg-%d", i),
				SourcePage: i,
				Rotation:   0,
			}
		}
		return
	}
	filtered := make([]pdfannot.PageEditOp, 0, len(ts.Annot.PageEdits))
	seen := make(map[int]bool, len(ts.Annot.PageEdits))
	for _, op := range ts.Annot.PageEdits {
		if op.SourcePage >= n {
			continue
		}
		filtered = append(filtered, op)
		if op.SourcePage >= 0 {
			seen[op.SourcePage] = true
		}
	}
	ts.Annot.PageEdits = filtered
	for i := 0; i < n; i++ {
		if !seen[i] {
			ts.Annot.PageEdits = append(ts.Annot.PageEdits, pdfannot.PageEditOp{
				PageUID:    fmt.Sprintf("pg-%d", i),
				SourcePage: i,
				Rotation:   0,
			})
		}
	}
}

// PageCount 返回当前逻辑总页数（包含用户插入的笔记页）。
func (ts *TabState) PageCount() int {
	if ts == nil {
		return 0
	}
	if len(ts.Annot.PageEdits) > 0 {
		return len(ts.Annot.PageEdits)
	}
	if ts.Doc != nil {
		return ts.Doc.PageCount()
	}
	return 0
}

// PageUIDAt 返回指定 0-based 逻辑页的唯一标识。
func (ts *TabState) PageUIDAt(idx int) string {
	if ts == nil || idx < 0 || idx >= len(ts.Annot.PageEdits) {
		return fmt.Sprintf("pg-%d", max(0, idx))
	}
	return ts.Annot.PageEdits[idx].PageUID
}

// PageIndexOfUID 查找 PageUID 当前所在的 0-based 逻辑页码。
func (ts *TabState) PageIndexOfUID(uid string) int {
	for i, op := range ts.Annot.PageEdits {
		if op.PageUID == uid {
			return i
		}
	}
	return 0
}

// LogicalIndexOfSourcePage 将原始 0-based PDF 页码映射为当前含笔记插页在内的 0-based 逻辑页码。
func (ts *TabState) LogicalIndexOfSourcePage(sourcePage int) int {
	if ts == nil {
		return 0
	}
	for i, op := range ts.Annot.PageEdits {
		if op.SourcePage == sourcePage {
			return i
		}
	}
	if sourcePage >= 0 && sourcePage < len(ts.Annot.PageEdits) {
		return sourcePage
	}
	return 0
}

func (ts *TabState) topPadding() float32 {
	if ts == nil {
		return 58
	}
	switch ts.Tool {
	case ToolPen, ToolMarkup, ToolArea, ToolPin, ToolShape, ToolText, ToolEraser:
		return 96
	default:
		return 58
	}
}

// PageSizeAt 返回指定逻辑页在当前旋转角度下的点尺寸 (widthPt, heightPt)。
func (ts *TabState) PageSizeAt(idx int) (float32, float32) {
	wPt, hPt := float32(595), float32(842)
	rot := 0
	if idx >= 0 && idx < len(ts.Annot.PageEdits) {
		op := ts.Annot.PageEdits[idx]
		rot = op.Rotation
		if op.SourcePage >= 0 && ts.Doc != nil {
			if w, h, err := ts.Doc.PageSize(op.SourcePage); err == nil && w > 10 && h > 10 {
				wPt, hPt = w, h
			}
		}
	} else if ts.Doc != nil {
		if w, h, err := ts.Doc.PageSize(idx); err == nil && w > 10 && h > 10 {
			wPt, hPt = w, h
		}
	}
	if pdfannot.NormalizeRotation(rot)%180 != 0 {
		return hPt, wPt
	}
	return wPt, hPt
}

func (ts *TabState) commitChange() {
	if ts.OnSaveSidecar != nil {
		ts.OnSaveSidecar(ts.Path, pdfannot.CloneState(ts.Annot))
	}
	if ts.OnRequestUI != nil {
		ts.OnRequestUI()
	}
}

const maxCachedTextPages = 48

func (ts *TabState) putTextCacheLocked(uid string, chars []pdfengine.TextChar) {
	if ts.textCache == nil {
		ts.textCache = make(map[string][]pdfengine.TextChar)
	}
	if _, exists := ts.textCache[uid]; !exists {
		ts.textCacheOrder = append(ts.textCacheOrder, uid)
	}
	ts.textCache[uid] = chars
	for len(ts.textCacheOrder) > maxCachedTextPages {
		evict := ts.textCacheOrder[0]
		ts.textCacheOrder = ts.textCacheOrder[1:]
		delete(ts.textCache, evict)
	}
}

// GetCachedPageText 非阻塞读取已缓存的页面文本坐标；若未命中则立即触发后台异步提取。
func (ts *TabState) GetCachedPageText(pageIdx int) ([]pdfengine.TextChar, bool) {
	if ts == nil || ts.Doc == nil || pageIdx < 0 || pageIdx >= len(ts.Annot.PageEdits) {
		return nil, false
	}
	op := ts.Annot.PageEdits[pageIdx]
	if op.SourcePage < 0 {
		return nil, false
	}
	ts.textMu.Lock()
	chars, ok := ts.textCache[op.PageUID]
	ts.textMu.Unlock()
	if ok {
		return chars, true
	}
	ts.PreloadPageTextAsync(pageIdx)
	return nil, false
}

// ExtractPageText 懒加载并缓存指定逻辑页的字符包围盒（供非 UI 路径或测试使用）。
func (ts *TabState) ExtractPageText(pageIdx int) []pdfengine.TextChar {
	if ts == nil || ts.Doc == nil || pageIdx < 0 || pageIdx >= len(ts.Annot.PageEdits) {
		return nil
	}
	op := ts.Annot.PageEdits[pageIdx]
	if op.SourcePage < 0 {
		return nil
	}
	ts.textMu.Lock()
	if chars, ok := ts.textCache[op.PageUID]; ok {
		ts.textMu.Unlock()
		return chars
	}
	ts.textMu.Unlock()

	chars, err := ts.Doc.ExtractText(op.SourcePage)
	if err != nil {
		return nil
	}
	ts.textMu.Lock()
	ts.putTextCacheLocked(op.PageUID, chars)
	delete(ts.textLoading, op.PageUID)
	ts.textMu.Unlock()
	return chars
}

// PreloadPageTextAsync 异步预提取当前可视页文本坐标（不阻塞主 UI 线程）。
func (ts *TabState) PreloadPageTextAsync(pageIdx int) {
	if ts == nil || pageIdx < 0 || pageIdx >= len(ts.Annot.PageEdits) {
		return
	}
	ts.mu.Lock()
	doc := ts.Doc
	closed := ts.closed
	ts.mu.Unlock()
	if closed || doc == nil {
		return
	}
	op := ts.Annot.PageEdits[pageIdx]
	if op.SourcePage < 0 {
		return
	}
	ts.textMu.Lock()
	if ts.textCache == nil {
		ts.textCache = make(map[string][]pdfengine.TextChar)
	}
	if ts.textLoading == nil {
		ts.textLoading = make(map[string]bool)
	}
	if _, ok := ts.textCache[op.PageUID]; ok || ts.textLoading[op.PageUID] {
		ts.textMu.Unlock()
		return
	}
	ts.textLoading[op.PageUID] = true
	uid := op.PageUID
	srcPage := op.SourcePage
	ts.textMu.Unlock()

	go func() {
		defer func() { _ = recover() }()
		if ts.isClosed() {
			return
		}
		chars, err := doc.ExtractText(srcPage)
		ts.textMu.Lock()
		delete(ts.textLoading, uid)
		if err == nil && !ts.isClosed() {
			ts.putTextCacheLocked(uid, chars)
		}
		ts.textMu.Unlock()
		if err == nil && !ts.isClosed() && ts.OnRequestUI != nil {
			ts.OnRequestUI()
		}
	}()
}

// AddHighlight 新增文本标记（高亮/下划线/波浪线/删除线）。
func (ts *TabState) AddHighlight(pageUID, color, style, quote string, rects []pdfannot.NormRect) *pdfannot.Annotation {
	if ts == nil || len(rects) == 0 {
		return nil
	}
	ts.History.Push(ts.Annot)
	now := time.Now()
	ann := pdfannot.Annotation{
		ID:        pdfannot.NewID("hl"),
		PageUID:   pageUID,
		Type:      pdfannot.AnnHighlight,
		Style:     pdfannot.NormalizeStyle(style),
		Color:     pdfannot.NormalizeColor(color),
		Rects:     append([]pdfannot.NormRect(nil), rects...),
		Quote:     strings.TrimSpace(quote),
		CreatedAt: now,
		UpdatedAt: now,
	}
	ts.Annot.Items = append(ts.Annot.Items, ann)
	ts.ActiveAnnID = ann.ID
	ts.commitChange()
	return &ts.Annot.Items[len(ts.Annot.Items)-1]
}

// AddArea 新增公式/图表区域框选批注。
func (ts *TabState) AddArea(pageUID, color, quote string, box pdfannot.NormRect) *pdfannot.Annotation {
	if ts == nil || box.W <= 0.005 || box.H <= 0.005 {
		return nil
	}
	ts.History.Push(ts.Annot)
	now := time.Now()
	b := box
	ann := pdfannot.Annotation{
		ID:        pdfannot.NewID("area"),
		PageUID:   pageUID,
		Type:      pdfannot.AnnArea,
		Color:     pdfannot.NormalizeColor(color),
		Box:       &b,
		Quote:     strings.TrimSpace(quote),
		CreatedAt: now,
		UpdatedAt: now,
	}
	ts.Annot.Items = append(ts.Annot.Items, ann)
	ts.ActiveAnnID = ann.ID
	ts.commitChange()
	return &ts.Annot.Items[len(ts.Annot.Items)-1]
}

// AddPin 新增便签图钉批注。
func (ts *TabState) AddPin(pageUID, color, quote string, x, y float32) *pdfannot.Annotation {
	if ts == nil {
		return nil
	}
	ts.History.Push(ts.Annot)
	now := time.Now()
	pos := [2]float32{x, y}
	ann := pdfannot.Annotation{
		ID:        pdfannot.NewID("pin"),
		PageUID:   pageUID,
		Type:      pdfannot.AnnPin,
		Color:     pdfannot.NormalizeColor(color),
		Pos:       &pos,
		Quote:     strings.TrimSpace(quote),
		CreatedAt: now,
		UpdatedAt: now,
	}
	ts.Annot.Items = append(ts.Annot.Items, ann)
	ts.ActiveAnnID = ann.ID
	ts.commitChange()
	return &ts.Annot.Items[len(ts.Annot.Items)-1]
}

// AddInk 新增矢量手写笔迹。
func (ts *TabState) AddInk(pageUID, preset, inkHex string, width, opacity float32, pts []pdfannot.InkPoint) *pdfannot.Annotation {
	if ts == nil || len(pts) < 2 {
		return nil
	}
	ts.History.Push(ts.Annot)
	now := time.Now()
	ann := pdfannot.Annotation{
		ID:        pdfannot.NewID("ink"),
		PageUID:   pageUID,
		Type:      pdfannot.AnnInk,
		Color:     mapInkHexToColorName(inkHex),
		PenPreset: preset,
		InkColor:  inkHex,
		Width:     width,
		Opacity:   opacity,
		Points:    append([]pdfannot.InkPoint(nil), pts...),
		CreatedAt: now,
		UpdatedAt: now,
	}
	ts.Annot.Items = append(ts.Annot.Items, ann)
	ts.commitChange()
	return &ts.Annot.Items[len(ts.Annot.Items)-1]
}

// AddShape 新增矢量图形（箭头/矩形/椭圆）。
func (ts *TabState) AddShape(pageUID, kind, inkHex string, width float32, pts [4]float32) *pdfannot.Annotation {
	if ts == nil {
		return nil
	}
	ts.History.Push(ts.Annot)
	now := time.Now()
	sp := pts
	ann := pdfannot.Annotation{
		ID:        pdfannot.NewID("shp"),
		PageUID:   pageUID,
		Type:      pdfannot.AnnShape,
		Color:     mapInkHexToColorName(inkHex),
		ShapeKind: kind,
		InkColor:  inkHex,
		Width:     width,
		ShapePts:  &sp,
		CreatedAt: now,
		UpdatedAt: now,
	}
	ts.Annot.Items = append(ts.Annot.Items, ann)
	ts.commitChange()
	return &ts.Annot.Items[len(ts.Annot.Items)-1]
}

// BeginFreeText 在页面指定位置创建一个空的自由文本框并立即进入原地编辑态。
func (ts *TabState) BeginFreeText(pageUID string, x, y float32) *pdfannot.Annotation {
	if ts == nil {
		return nil
	}
	ts.CommitFreeText()
	ts.freeTextPreEditSt = pdfannot.CloneState(ts.Annot)
	ts.freeTextPreEditHas = true
	now := time.Now()
	pos := [2]float32{x, y}
	ann := pdfannot.Annotation{
		ID:        pdfannot.NewID("ft"),
		PageUID:   pageUID,
		Type:      pdfannot.AnnFreeText,
		Color:     mapInkHexToColorName(ts.TextColor),
		Pos:       &pos,
		InkColor:  ts.TextColor,
		FontSize:  ts.TextSize,
		Text:      "",
		Quote:     "自由文本框",
		CreatedAt: now,
		UpdatedAt: now,
	}
	ts.Annot.Items = append(ts.Annot.Items, ann)
	ts.EditingFreeTextID = ann.ID
	ts.ActiveAnnID = ann.ID
	buf := editor.NewBuffer("")
	ts.FreeTextEditor = &editor.State{
		Buffer:          buf,
		SoftWrap:        true,
		FitContent:      true,
		NoScrollbars:    true,
		LineNumbers:     editor.LineNumbersOff,
		NoIndentGuides:  true,
		NoFolding:       true,
		NoActiveLine:    true,
		NoScrollPastEnd: true,
		LineHeight:      1.4,
		Placeholder:     i18n.T("在此输入文字…", "Type text…"),
	}
	ts.freeTextNeedFocus = true
	ts.Tool = ToolSelect
	if ts.OnRequestUI != nil {
		ts.OnRequestUI()
	}
	return &ts.Annot.Items[len(ts.Annot.Items)-1]
}

// CommitFreeText 提交正在编辑的原地自由文本；若正文为空则自动移除该空文本框。
func (ts *TabState) CommitFreeText() {
	if ts == nil || ts.EditingFreeTextID == "" {
		return
	}
	id := ts.EditingFreeTextID
	txt := ""
	if ts.FreeTextEditor != nil && ts.FreeTextEditor.Buffer != nil {
		txt = ts.FreeTextEditor.Buffer.String()
	}
	ts.EditingFreeTextID = ""
	ts.FreeTextEditor = nil
	ts.freeTextNeedFocus = false
	hasPre := ts.freeTextPreEditHas
	preSt := ts.freeTextPreEditSt
	ts.freeTextPreEditHas = false
	ts.freeTextPreEditSt = pdfannot.DocumentState{}

	trimmed := strings.TrimSpace(txt)
	for i := range ts.Annot.Items {
		if ts.Annot.Items[i].ID == id {
			prevText := ts.Annot.Items[i].Text
			if trimmed == "" {
				ts.Annot.Items = append(ts.Annot.Items[:i], ts.Annot.Items[i+1:]...)
				if prevText != "" {
					if hasPre {
						ts.History.Push(preSt)
					}
					ts.commitChange()
				}
				return
			}
			if txt != prevText {
				if hasPre {
					ts.History.Push(preSt)
				}
				ts.Annot.Items[i].Text = txt
				firstLine := strings.SplitN(trimmed, "\n", 2)[0]
				if len([]rune(firstLine)) > 40 {
					firstLine = string([]rune(firstLine)[:40]) + "…"
				}
				ts.Annot.Items[i].Quote = firstLine
				ts.Annot.Items[i].UpdatedAt = time.Now()
				ts.commitChange()
			}
			return
		}
	}
}

// StartFreeTextEdit 进入已有自由文本框的原地编辑态。
func (ts *TabState) StartFreeTextEdit(id string) {
	if ts == nil || id == "" {
		return
	}
	ts.CommitFreeText()
	for _, it := range ts.Annot.Items {
		if it.ID == id && it.Type == pdfannot.AnnFreeText {
			ts.freeTextPreEditSt = pdfannot.CloneState(ts.Annot)
			ts.freeTextPreEditHas = true
			ts.EditingFreeTextID = it.ID
			ts.ActiveAnnID = it.ID
			buf := editor.NewBuffer(it.Text)
			ts.FreeTextEditor = &editor.State{
				Buffer:          buf,
				SoftWrap:        true,
				FitContent:      true,
				NoScrollbars:    true,
				LineNumbers:     editor.LineNumbersOff,
				NoIndentGuides:  true,
				NoFolding:       true,
				NoActiveLine:    true,
				NoScrollPastEnd: true,
				LineHeight:      1.4,
				Placeholder:     i18n.T("在此输入文字…", "Type text…"),
			}
			ts.freeTextNeedFocus = true
			if ts.OnRequestUI != nil {
				ts.OnRequestUI()
			}
			return
		}
	}
}

// OpenEditPopover 在点击已有高亮/框选/便签时打开批注内容与样式浮层。
func (ts *TabState) OpenEditPopover(annID, pageUID string, normX, normY float32) {
	if ts == nil || annID == "" {
		return
	}
	if ts.PopNoteEditingID != "" && ts.PopNoteEditingID != annID {
		ts.CommitPopoverNoteEdit()
	}
	if ts.EditPopAnn != annID {
		ts.EditPopColorPicker.Reset()
	}
	ts.PendingSel = nil
	ts.ActiveAnnID = annID
	ts.EditPopAnn = annID
	ts.EditPopPageUID = pageUID
	ts.EditPopNormX = normX
	ts.EditPopNormY = normY
	ts.EditPop.MarkOpened()
	if ts.OnRequestUI != nil {
		ts.OnRequestUI()
	}
}

// StartPopoverNoteEdit 在页内批注浮层中原地进入评论正文的编辑状态。
func (ts *TabState) StartPopoverNoteEdit(annID string) {
	if ts == nil || annID == "" {
		return
	}
	if ts.PopNoteEditingID != "" && ts.PopNoteEditingID != annID {
		ts.CommitPopoverNoteEdit()
	}
	for _, it := range ts.Annot.Items {
		if it.ID == annID {
			buf := editor.NewBuffer(it.Body)
			ts.PopNotePrefix = ""
			ts.PopNoteSuffix = ""
			ts.PopNoteEditingID = annID
			ts.PopNoteEditor = &editor.State{
				Buffer:          buf,
				SoftWrap:        true,
				FitContent:      true,
				NoScrollbars:    true,
				LineNumbers:     editor.LineNumbersOff,
				NoIndentGuides:  true,
				NoFolding:       true,
				NoActiveLine:    true,
				NoScrollPastEnd: true,
				LineHeight:      1.5,
				Placeholder:     i18n.T("输入批注内容… (Ctrl+Enter 保存)", "Write a note… (Ctrl+Enter to save)"),
			}
			ts.PopNoteEditor.Select(buf.Len(), buf.Len())
			ts.PopNoteNeedFocus = true
			if ts.OnRequestUI != nil {
				ts.OnRequestUI()
			}
			return
		}
	}
}

// SyncPopoverNoteDraft 实时将浮层批注编辑草稿同步到内存并触发异步落盘（不退出编辑态）。
func (ts *TabState) SyncPopoverNoteDraft() {
	if ts == nil || ts.PopNoteEditingID == "" || ts.PopNoteEditor == nil || ts.PopNoteEditor.Buffer == nil {
		return
	}
	draft := ts.PopNoteEditor.Buffer.String()
	body := notepopover.AssembleBody(ts.PopNotePrefix, draft, ts.PopNoteSuffix)
	ts.SyncAnnotationBodyLive(ts.PopNoteEditingID, body)
}

// CommitPopoverNoteEdit 保存并退出页内批注浮层的评论编辑状态。
func (ts *TabState) CommitPopoverNoteEdit() {
	if ts == nil || ts.PopNoteEditingID == "" {
		return
	}
	if ts.OnBeforeCommitPopoverNote != nil {
		ts.OnBeforeCommitPopoverNote()
	}
	id := ts.PopNoteEditingID
	body := ""
	if ts.PopNoteEditor != nil && ts.PopNoteEditor.Buffer != nil {
		body = notepopover.AssembleBody(ts.PopNotePrefix, ts.PopNoteEditor.Buffer.String(), ts.PopNoteSuffix)
	}
	ts.PopNotePrefix = ""
	ts.PopNoteSuffix = ""
	ts.PopNoteEditingID = ""
	ts.PopNoteEditor = nil
	ts.PopNoteNeedFocus = false
	ts.UpdateAnnotationBody(id, body)
}

// CloseEditPopover 提交浮层内未保存评论并收起浮层。
func (ts *TabState) CloseEditPopover() {
	if ts == nil {
		return
	}
	ts.CommitPopoverNoteEdit()
	ts.EditPopAnn = ""
	ts.EditPopColorPicker.Reset()
	ts.EditPop.Reset()
}

// IsEditingText 返回当前 PDF 画布或页内浮层是否正处于文本输入焦点中（用于屏蔽单键工具热键）。
func (ts *TabState) IsEditingText() bool {
	if ts == nil {
		return false
	}
	return ts.EditingFreeTextID != "" || ts.PopNoteEditingID != ""
}

// EraseAt 在指定页面归一化坐标处擦除命中的全部手写笔迹或矢量图形边框，
// 拖拽过程仅更新内存状态并在松手 CommitEraser 时统一落盘（避免拖拽中高频写盘卡顿）。
func (ts *TabState) EraseAt(pageUID string, nx, ny float32) bool {
	if ts == nil {
		return false
	}
	const tol = float32(0.018)
	erasedAny := false
	for i := len(ts.Annot.Items) - 1; i >= 0; i-- {
		it := ts.Annot.Items[i]
		if it.PageUID != pageUID {
			continue
		}
		hit := false
		switch it.Type {
		case pdfannot.AnnInk:
			for k := 0; k < len(it.Points); k++ {
				dx := it.Points[k].X - nx
				dy := it.Points[k].Y - ny
				if float32(math.Hypot(float64(dx), float64(dy))) <= tol {
					hit = true
					break
				}
				if k > 0 && distPointToSeg(nx, ny, it.Points[k-1].X, it.Points[k-1].Y, it.Points[k].X, it.Points[k].Y) <= tol {
					hit = true
					break
				}
			}
		case pdfannot.AnnShape:
			if it.ShapePts != nil {
				hit = hitTestShapeOutline(it.ShapeKind, *it.ShapePts, nx, ny, tol)
			}
		}
		if hit {
			if !ts.eraserSnapshot {
				ts.History.Push(ts.Annot)
				ts.eraserSnapshot = true
			}
			ts.Annot.Items = append(ts.Annot.Items[:i], ts.Annot.Items[i+1:]...)
			ts.eraserDirty = true
			erasedAny = true
		}
	}
	if erasedAny && ts.OnRequestUI != nil {
		ts.OnRequestUI()
	}
	return erasedAny
}

// CommitEraser 在橡皮擦松手时统一下发异步写盘。
func (ts *TabState) CommitEraser() {
	if ts == nil {
		return
	}
	dirty := ts.eraserDirty
	ts.eraserSnapshot = false
	ts.eraserDirty = false
	if dirty {
		ts.commitChange()
	}
}

func hitTestShapeOutline(kind string, pts [4]float32, nx, ny, tol float32) bool {
	x1, y1, x2, y2 := pts[0], pts[1], pts[2], pts[3]
	switch kind {
	case pdfannot.ShapeRect:
		minX, maxX := min(x1, x2), max(x1, x2)
		minY, maxY := min(y1, y2), max(y1, y2)
		return distPointToSeg(nx, ny, minX, minY, maxX, minY) <= tol ||
			distPointToSeg(nx, ny, maxX, minY, maxX, maxY) <= tol ||
			distPointToSeg(nx, ny, maxX, maxY, minX, maxY) <= tol ||
			distPointToSeg(nx, ny, minX, maxY, minX, minY) <= tol
	case pdfannot.ShapeEllipse:
		cx, cy := (x1+x2)*0.5, (y1+y2)*0.5
		rx, ry := absF(x2-x1)*0.5, absF(y2-y1)*0.5
		if rx < 0.002 || ry < 0.002 {
			return distPointToSeg(nx, ny, x1, y1, x2, y2) <= tol
		}
		normR := math.Hypot(float64((nx-cx)/rx), float64((ny-cy)/ry))
		relTol := float64(tol / min(rx, ry))
		return math.Abs(normR-1.0) <= max(0.08, relTol)
	default: // arrow
		return distPointToSeg(nx, ny, x1, y1, x2, y2) <= tol
	}
}

// ClearPageInk 清除指定逻辑页上的全部手写笔迹与矢量图形。
func (ts *TabState) ClearPageInk(pageUID string) {
	if ts == nil {
		return
	}
	hasTarget := false
	for _, it := range ts.Annot.Items {
		if it.PageUID == pageUID && (it.Type == pdfannot.AnnInk || it.Type == pdfannot.AnnShape) {
			hasTarget = true
			break
		}
	}
	if !hasTarget {
		return
	}
	ts.History.Push(ts.Annot)
	filtered := make([]pdfannot.Annotation, 0, len(ts.Annot.Items))
	for _, it := range ts.Annot.Items {
		if it.PageUID == pageUID && (it.Type == pdfannot.AnnInk || it.Type == pdfannot.AnnShape) {
			continue
		}
		filtered = append(filtered, it)
	}
	ts.Annot.Items = filtered
	ts.commitChange()
}

// DeleteAnnotation 删除指定 ID 的批注或自由文本。
func (ts *TabState) DeleteAnnotation(id string) {
	if ts == nil || id == "" {
		return
	}
	wasFreeText := ts.EditingFreeTextID == id
	if wasFreeText {
		ts.EditingFreeTextID = ""
		ts.FreeTextEditor = nil
	}
	hasPre := ts.freeTextPreEditHas && wasFreeText
	preSt := ts.freeTextPreEditSt
	if wasFreeText {
		ts.freeTextPreEditHas = false
		ts.freeTextPreEditSt = pdfannot.DocumentState{}
	}
	if ts.PopNoteEditingID == id {
		ts.PopNotePrefix = ""
		ts.PopNoteSuffix = ""
		ts.PopNoteEditingID = ""
		ts.PopNoteEditor = nil
		ts.PopNoteNeedFocus = false
	}
	for i := range ts.Annot.Items {
		if ts.Annot.Items[i].ID == id {
			// 若是刚创建且从未输入过文字的空自由文本，删除时不推入空历史快照
			if wasFreeText && strings.TrimSpace(ts.Annot.Items[i].Text) == "" {
				ts.Annot.Items = append(ts.Annot.Items[:i], ts.Annot.Items[i+1:]...)
			} else {
				if hasPre {
					ts.History.Push(preSt)
				} else {
					ts.History.Push(ts.Annot)
				}
				ts.Annot.Items = append(ts.Annot.Items[:i], ts.Annot.Items[i+1:]...)
			}
			if ts.ActiveAnnID == id {
				ts.ActiveAnnID = ""
			}
			if ts.EditPopAnn == id {
				ts.EditPopAnn = ""
				ts.EditPopColorPicker.Reset()
				ts.EditPop.Reset()
			}
			ts.commitChange()
			return
		}
	}
}

// SetAnnotationColor 更改指定批注的 5 色高亮色名。
func (ts *TabState) SetAnnotationColor(id, colorName string) {
	for i := range ts.Annot.Items {
		if ts.Annot.Items[i].ID == id {
			ts.History.Push(ts.Annot)
			ts.Annot.Items[i].Color = pdfannot.NormalizeColor(colorName)
			ts.Annot.Items[i].UpdatedAt = time.Now()
			ts.commitChange()
			return
		}
	}
}

// SetAnnotationStyle 更改文本标记样式（高亮/下划线/波浪线/删除线）。
func (ts *TabState) SetAnnotationStyle(id, style string) {
	for i := range ts.Annot.Items {
		if ts.Annot.Items[i].ID == id && ts.Annot.Items[i].Type == pdfannot.AnnHighlight {
			ts.History.Push(ts.Annot)
			ts.Annot.Items[i].Style = pdfannot.NormalizeStyle(style)
			ts.Annot.Items[i].UpdatedAt = time.Now()
			ts.commitChange()
			return
		}
	}
}

// SyncAnnotationBodyLive 实时同步批注正文并触发防抖落盘（不压入逐字撤销历史）。
func (ts *TabState) SyncAnnotationBodyLive(id, body string) {
	for i := range ts.Annot.Items {
		if ts.Annot.Items[i].ID == id {
			trimmed := strings.TrimSpace(body)
			if ts.Annot.Items[i].Body != trimmed {
				ts.Annot.Items[i].Body = trimmed
				ts.Annot.Items[i].UpdatedAt = time.Now()
				ts.commitChange()
			}
			return
		}
	}
}

// UpdateAnnotationBody 更新批注评论正文并记入撤销栈。
func (ts *TabState) UpdateAnnotationBody(id, body string) {
	for i := range ts.Annot.Items {
		if ts.Annot.Items[i].ID == id {
			trimmed := strings.TrimSpace(body)
			if ts.Annot.Items[i].Body != trimmed {
				ts.History.Push(ts.Annot)
				ts.Annot.Items[i].Body = trimmed
				ts.Annot.Items[i].UpdatedAt = time.Now()
				ts.commitChange()
			}
			return
		}
	}
}

// RotatePage 顺时针旋转指定逻辑页 90°。
func (ts *TabState) RotatePage(pageIdx int) {
	if ts == nil || pageIdx < 0 || pageIdx >= len(ts.Annot.PageEdits) {
		return
	}
	ts.History.Push(ts.Annot)
	ts.Annot.PageEdits[pageIdx].Rotation = pdfannot.NormalizeRotation(ts.Annot.PageEdits[pageIdx].Rotation + 90)
	ts.commitChange()
}

// InsertNotePageAfter 在指定页之后插入一张空白横线手写笔记页。
func (ts *TabState) InsertNotePageAfter(pageIdx int) int {
	if ts == nil {
		return -1
	}
	if pageIdx < 0 {
		pageIdx = len(ts.Annot.PageEdits) - 1
	}
	ts.History.Push(ts.Annot)
	newPage := pdfannot.PageEditOp{
		PageUID:    pdfannot.NewID("note"),
		SourcePage: -1,
		PaperBg:    "lined",
		Rotation:   0,
	}
	insAt := min(len(ts.Annot.PageEdits), pageIdx+1)
	out := make([]pdfannot.PageEditOp, 0, len(ts.Annot.PageEdits)+1)
	out = append(out, ts.Annot.PageEdits[:insAt]...)
	out = append(out, newPage)
	out = append(out, ts.Annot.PageEdits[insAt:]...)
	ts.Annot.PageEdits = out
	ts.ActivePageIdx = insAt
	ts.commitChange()
	return insAt
}

// DeleteNotePage 删除已插入的笔记页（不允许删除原始 PDF 页或最后一页）。
func (ts *TabState) DeleteNotePage(pageIdx int) bool {
	if ts == nil || pageIdx < 0 || pageIdx >= len(ts.Annot.PageEdits) || len(ts.Annot.PageEdits) <= 1 {
		return false
	}
	op := ts.Annot.PageEdits[pageIdx]
	if op.SourcePage >= 0 {
		return false
	}
	ts.History.Push(ts.Annot)
	ts.Annot.PageEdits = append(ts.Annot.PageEdits[:pageIdx], ts.Annot.PageEdits[pageIdx+1:]...)
	filtered := ts.Annot.Items[:0]
	for _, it := range ts.Annot.Items {
		if it.PageUID != op.PageUID {
			filtered = append(filtered, it)
		}
	}
	ts.Annot.Items = filtered
	if ts.ActivePageIdx >= len(ts.Annot.PageEdits) {
		ts.ActivePageIdx = max(0, len(ts.Annot.PageEdits)-1)
	}
	ts.commitChange()
	return true
}

// Undo 撤销上一步批注/手写/页面编辑操作。
func (ts *TabState) Undo() bool {
	if ts == nil || ts.History == nil {
		return false
	}
	prev, ok := ts.History.Undo(ts.Annot)
	if !ok {
		return false
	}
	ts.EditingFreeTextID = ""
	ts.FreeTextEditor = nil
	ts.freeTextNeedFocus = false
	ts.PopNotePrefix = ""
	ts.PopNoteSuffix = ""
	ts.PopNoteEditingID = ""
	ts.PopNoteEditor = nil
	ts.PopNoteNeedFocus = false
	ts.Annot = prev
	ts.EditPopAnn = ""
	ts.EditPopColorPicker.Reset()
	ts.EditPop.Reset()
	ts.commitChange()
	return true
}

// Redo 重做最近撤销的操作。
func (ts *TabState) Redo() bool {
	if ts == nil || ts.History == nil {
		return false
	}
	next, ok := ts.History.Redo(ts.Annot)
	if !ok {
		return false
	}
	ts.EditingFreeTextID = ""
	ts.FreeTextEditor = nil
	ts.freeTextNeedFocus = false
	ts.PopNotePrefix = ""
	ts.PopNoteSuffix = ""
	ts.PopNoteEditingID = ""
	ts.PopNoteEditor = nil
	ts.PopNoteNeedFocus = false
	ts.Annot = next
	ts.EditPopAnn = ""
	ts.EditPopColorPicker.Reset()
	ts.EditPop.Reset()
	ts.commitChange()
	return true
}

// JumpToPage 平滑滚动到指定的 0-based 逻辑页；若文档尚在后台加载中则暂存目标页待首帧布局完成后跳转。
func (ts *TabState) JumpToPage(pageIdx int) {
	ts.jumpToPageAt(pageIdx, 0, false)
}

// RestorePosition 精确恢复到指定 0-based 页内纵向比例位置（0..1），与缩放倍率无关。
func (ts *TabState) RestorePosition(pageIdx int, offset float64) {
	ts.jumpToPageAt(pageIdx, clampF(float32(offset), 0, 1), true)
}

// SnapshotPosition 在首帧布局或异步加载完成前保留待恢复的位置。
func (ts *TabState) SnapshotPosition() (page int, offset float64, ok bool) {
	if ts != nil && ts.PendingJumpPage >= 0 {
		return ts.PendingJumpPage, float64(ts.pendingJumpOffset), true
	}
	page, offset, _, ok = ts.ReadPosition()
	return
}

// ReadPosition 返回当前视口顶部对应的 0-based 页码、页内纵向比例与整体阅读百分比。
func (ts *TabState) ReadPosition() (page int, offset float64, pct int, ok bool) {
	if ts == nil || len(ts.pageTops) == 0 || len(ts.pageTops) != len(ts.pageHeights) || ts.lastViewportH <= 0 {
		return 0, 0, 0, false
	}
	refY := ts.Scroll.Y + ts.topPadding() - 8
	for i, top := range ts.pageTops {
		if top <= refY+0.5 {
			page = i
			if i > 0 && ts.pageTops[i-1] == top {
				page = i - 1
			}
		}
	}
	if h := ts.pageHeights[page]; h > 0 {
		offset = float64(clampF((refY-ts.pageTops[page])/h, 0, 1))
	}
	pct = int(math.Round((float64(page) + offset) / float64(len(ts.pageTops)) * 100))
	if ts.Scroll.MaxY > 0 && ts.Scroll.Y >= ts.Scroll.MaxY-4 {
		pct = 100
	}
	return page, offset, min(pct, 100), true
}

func (ts *TabState) jumpToPageAt(pageIdx int, offset float32, restore bool) {
	if ts == nil {
		return
	}
	ts.pendingRestore = restore
	if pageIdx < 0 {
		pageIdx = 0
	}
	if ts.PageCount() == 0 {
		ts.PendingJumpPage = pageIdx
		ts.pendingJumpOffset = offset
		return
	}
	if pageIdx >= ts.PageCount() {
		pageIdx = ts.PageCount() - 1
	}
	ts.ActivePageIdx = pageIdx
	if pageIdx < len(ts.pageTops) && ts.lastViewportH > 0 {
		ts.applyPageJump(pageIdx, offset)
	} else {
		ts.PendingJumpPage = pageIdx
		ts.pendingJumpOffset = offset
	}
	if ts.OnRequestUI != nil {
		ts.OnRequestUI()
	}
}

func (ts *TabState) applyPageJump(pageIdx int, offset float32) {
	ts.PendingJumpPage = -1
	ts.pendingJumpOffset = 0
	ts.ActivePageIdx = pageIdx
	target := ts.pageScrollTarget(pageIdx, offset)
	if ts.pendingRestore {
		// 续读直接定位，同时清空进行中的平滑滚动状态，避免下一帧 glide 覆盖 Scroll.Y。
		ts.pendingRestore = false
		if pageIdx == 0 && offset == 0 {
			target = 0
		}
		ts.Scroll = ui.ScrollState{
			Handle: ts.Scroll.Handle,
			X:      ts.Scroll.X,
			Y:      target,
			MaxX:   ts.Scroll.MaxX,
			MaxY:   ts.Scroll.MaxY,
		}
	} else {
		ts.Scroll.ScrollTo(ts.Scroll.X, target, ui.Smooth)
	}
}

func (ts *TabState) pageScrollTarget(pageIdx int, offset float32) float32 {
	y := ts.pageTops[pageIdx] - ts.topPadding() + 8
	if offset > 0 && pageIdx < len(ts.pageHeights) {
		y += offset * ts.pageHeights[pageIdx]
	}
	return max(0, y)
}

// FlashAnnotation 跳至目标批注并触发 900ms 一次性定位闪烁环（绝不常驻蓝框）。
func (ts *TabState) FlashAnnotation(annID string) {
	if ts == nil || annID == "" {
		return
	}
	ts.ActiveAnnID = annID
	ts.FlashAnnID = annID
	ts.FlashUntil = time.Now().Add(920 * time.Millisecond)
	for _, it := range ts.Annot.Items {
		if it.ID == annID {
			ts.JumpToPage(ts.PageIndexOfUID(it.PageUID))
			break
		}
	}
	if ts.OnRequestUI != nil {
		ts.OnRequestUI()
	}
}

// CurrentSearchHits 线程安全地读取当前 PDF 全文检索命中结果列表。
func (ts *TabState) CurrentSearchHits() []pdfengine.SearchHit {
	hits, _, _ := ts.CurrentSearchState()
	return hits
}

// CurrentSearchState 线程安全地读取当前 PDF 全文检索命中列表、结果版本号与查询串。
func (ts *TabState) CurrentSearchState() ([]pdfengine.SearchHit, uint64, string) {
	if ts == nil {
		return nil, 0, ""
	}
	ts.searchMu.RLock()
	defer ts.searchMu.RUnlock()
	var out []pdfengine.SearchHit
	if len(ts.SearchHits) > 0 {
		out = make([]pdfengine.SearchHit, len(ts.SearchHits))
		copy(out, ts.SearchHits)
	}
	return out, ts.SearchResultRev, ts.SearchQuery
}

// RunSearch 在 PDF 全文执行检索并更新高亮命中结果（GUI 模式下在后台协程防阻塞执行）。
func (ts *TabState) RunSearch(query string) {
	if ts == nil {
		return
	}
	q := strings.TrimSpace(query)
	gen := ts.searchGen.Add(1)
	if q == "" || ts.Doc == nil {
		ts.searchMu.Lock()
		ts.SearchQuery = query
		ts.SearchHits = nil
		ts.SearchResultRev++
		ts.searchMu.Unlock()
		return
	}
	if ts.OnRequestUI == nil {
		hits, _ := pdfengine.SearchDocument(ts.Doc, q, 80)
		ts.searchMu.Lock()
		ts.SearchQuery = query
		ts.SearchHits = hits
		ts.SearchResultRev++
		ts.searchMu.Unlock()
		return
	}
	ts.searchMu.Lock()
	ts.SearchQuery = query
	ts.SearchHits = nil
	ts.SearchResultRev++
	ts.searchMu.Unlock()
	ts.mu.Lock()
	doc := ts.Doc
	closed := ts.closed
	ts.mu.Unlock()
	if closed || doc == nil {
		return
	}
	go func(targetGen uint64, qStr string, targetDoc pdfengine.Document) {
		defer func() { _ = recover() }()
		// 轻量防抖，避免快速连续输入时反复扫描全部页面
		time.Sleep(110 * time.Millisecond)
		if ts.searchGen.Load() != targetGen || ts.isClosed() {
			return
		}
		hits, _ := pdfengine.SearchDocumentCtx(targetDoc, qStr, 80, func() bool {
			return ts.searchGen.Load() != targetGen || ts.isClosed()
		})
		if ts.searchGen.Load() != targetGen || ts.isClosed() {
			return
		}
		ts.searchMu.Lock()
		ts.SearchHits = hits
		ts.SearchResultRev++
		ts.searchMu.Unlock()
		if ts.OnRequestUI != nil {
			ts.OnRequestUI()
		}
	}(gen, q, doc)
}

// ExportAnnotatedPDF 将当前批注、手写与页面修改深拷贝后写回标准 ISO 32000 PDF 文件。
func (ts *TabState) ExportAnnotatedPDF(dstPath string) error {
	if ts == nil {
		return fmt.Errorf("pdf document not open")
	}
	return ts.ExportSnapshotAnnotatedPDF(dstPath, pdfannot.CloneState(ts.Annot))
}

// ExportSnapshotAnnotatedPDF 使用已冻结的状态快照将批注与页面编辑写回标准 ISO 32000 PDF（后台协程安全）。
func (ts *TabState) ExportSnapshotAnnotatedPDF(dstPath string, snap pdfannot.DocumentState) error {
	if ts == nil {
		return fmt.Errorf("pdf document not open")
	}
	ts.mu.Lock()
	doc := ts.Doc
	closed := ts.closed
	ts.mu.Unlock()
	if closed || doc == nil {
		return fmt.Errorf("pdf document not open")
	}
	if dstPath == "" {
		ext := filepath.Ext(ts.Path)
		dstPath = strings.TrimSuffix(ts.Path, ext) + "-annotated" + ext
	}
	return doc.SaveWithAnnotations(dstPath, snap.PageEdits, snap.Items)
}

// resetDragState 清理全部临时拖拽状态（切换工具或按 Esc 时调用）。
func (ts *TabState) resetDragState() {
	if ts == nil {
		return
	}
	ts.hoverSel = nil
	ts.selActive = false
	ts.selDragPage = -1
	ts.inkDraft = nil
	ts.inkDraftPage = -1
	ts.areaDraftBox = nil
	ts.areaDraftPage = -1
	ts.panDragging = false
	ts.eraserSnapshot = false
	ts.eraserDirty = false
}

// TrimMemory 清空后台隐藏标签页的主页面纹理缓存，保留缩略图、批注与文档句柄。
func (ts *TabState) TrimMemory() {
	if ts == nil || ts.isClosed() {
		return
	}
	if ts.Cache != nil {
		ts.Cache.InvalidateAll()
	}
}

// Close 释放引擎句柄与缓存纹理。
func (ts *TabState) Close() {
	if ts == nil {
		return
	}
	ts.zoomTimerMu.Lock()
	if ts.zoomTimer != nil {
		ts.zoomTimer.Stop()
		ts.zoomTimer = nil
	}
	ts.zoomTimerMu.Unlock()
	ts.mu.Lock()
	ts.closed = true
	doc := ts.Doc
	ts.Doc = nil
	ts.mu.Unlock()
	ts.textMu.Lock()
	ts.textCache = nil
	ts.textCacheOrder = nil
	ts.textLoading = nil
	ts.textMu.Unlock()
	if ts.Cache != nil {
		ts.Cache.Close()
	}
	if ts.ThumbCache != nil {
		ts.ThumbCache.Close()
	}
	if doc != nil {
		_ = doc.Close()
	}
	debug.FreeOSMemory()
}

func mapInkHexToColorName(hex string) string {
	trimmed := strings.ToUpper(strings.TrimSpace(hex))
	switch trimmed {
	case "#E5484D", "#DF6B93":
		return pdfannot.ColorPink
	case "#3B82F6", "#5B8DEF":
		return pdfannot.ColorBlue
	case "#2F9E63", "#4EAD75":
		return pdfannot.ColorGreen
	case "#9B7BEA":
		return pdfannot.ColorPurple
	case "#E5A93C":
		return pdfannot.ColorYellow
	default:
		if norm := pdfannot.NormalizeColor(trimmed); strings.HasPrefix(norm, "#") {
			return norm
		}
		return pdfannot.ColorYellow
	}
}

func distPointToSeg(px, py, x1, y1, x2, y2 float32) float32 {
	dx, dy := x2-x1, y2-y1
	l2 := dx*dx + dy*dy
	if l2 <= 1e-9 {
		return float32(math.Hypot(float64(px-x1), float64(py-y1)))
	}
	t := ((px-x1)*dx + (py-y1)*dy) / l2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	projX := x1 + t*dx
	projY := y1 + t*dy
	return float32(math.Hypot(float64(px-projX), float64(py-projY)))
}
