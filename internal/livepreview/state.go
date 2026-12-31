package livepreview

import (
	"strings"
	"time"

	"github.com/Liubruh/mdMygo/internal/i18n"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// CodeBlockSession 保存单个围栏代码块的持久化内嵌编辑器状态，
// 使得代码块在阅读与点击编辑时始终保持完全一致的 Typedown 极简语法高亮样式。
type CodeBlockSession struct {
	State         *editor.State
	Lang          string
	LastRaw       string
	LastSyncedVer uint64
	NeedFocus     bool
	LastUsed      uint64
}

const maxCachedCodeSessions = 24

type blockAnchorKind uint8

const (
	anchorCode blockAnchorKind = iota + 1
	anchorMermaid
	anchorTable
	anchorMath
	anchorDetails
	anchorAlert
	anchorQuote
)

type blockAnchor struct {
	kind blockAnchorKind
	line int
	sig  string
}

// TableLayout 保存单个表格用户手动拖拽调整后的列宽比例、自定义行高与整体宽度。
type TableLayout struct {
	ColWeights    []float32       // 每列相对权重（兼容保留）
	ColWidths     []float32       // 每列显式像素宽度（0 表示按内容自适应计算）
	RowHeights    map[int]float32 // row=-1 表示表头行，>=0 表示数据行最小高度（DIP）
	TableWidth    float32         // 表格总宽缓存
	MeasuredRowH  map[int]float32 // 上一帧实测行高（用于多行折行时让左侧行手柄精确垂直居中）
	Scroll        *ui.ScrollState // 表格横向滚动状态
	autoRawWidths []float32       // 缓存各列单行自然内容宽度
	autoFitWidths []float32       // 缓存各列双击/Fit Width 适应内容宽度 [60, 560]
	autoSig       string          // 内容与字体测量缓存签名
	autoWidths    []float32       // 最近一次整表自适应的列宽，手动拖拽不修改这份布局
	autoAvailW    float32         // 本次自适应使用的正文宽度
}

// InsertCol 在指定列位置插入默认权重与自适应列宽，保持其余列宽不变。
func (l *TableLayout) InsertCol(pos int) {
	if l == nil {
		return
	}
	if pos < 0 {
		pos = 0
	}
	if pos >= len(l.ColWeights) {
		l.ColWeights = append(l.ColWeights, 1.0)
	} else {
		l.ColWeights = append(l.ColWeights, 1.0)
		copy(l.ColWeights[pos+1:], l.ColWeights[pos:])
		l.ColWeights[pos] = 1.0
	}
	if len(l.ColWidths) > 0 {
		if pos >= len(l.ColWidths) {
			l.ColWidths = append(l.ColWidths, 0)
		} else {
			l.ColWidths = append(l.ColWidths, 0)
			copy(l.ColWidths[pos+1:], l.ColWidths[pos:])
			l.ColWidths[pos] = 0
		}
	}
	l.autoSig = ""
}

// DeleteCol 删除指定列权重与显式列宽。
func (l *TableLayout) DeleteCol(pos int) {
	if l == nil {
		return
	}
	if pos >= 0 && pos < len(l.ColWeights) {
		l.ColWeights = append(l.ColWeights[:pos], l.ColWeights[pos+1:]...)
	}
	if pos >= 0 && pos < len(l.ColWidths) {
		l.ColWidths = append(l.ColWidths[:pos], l.ColWidths[pos+1:]...)
	}
	l.autoSig = ""
}

// MoveCol 将列布局信息从 from 移动到 to。
func (l *TableLayout) MoveCol(from, to int) {
	if l == nil || from == to {
		return
	}
	moveF32 := func(s []float32) {
		if from < 0 || from >= len(s) || to < 0 || to >= len(s) {
			return
		}
		v := s[from]
		if from < to {
			copy(s[from:to], s[from+1:to+1])
		} else {
			copy(s[to+1:from+1], s[to:from])
		}
		s[to] = v
	}
	moveF32(l.ColWeights)
	moveF32(l.ColWidths)
	l.autoSig = ""
}

// InsertRow 在指定数据行位置插入空行，并顺移下方行的自定义行高。
func (l *TableLayout) InsertRow(pos int) {
	if l == nil || len(l.RowHeights) == 0 {
		return
	}
	if pos < 0 {
		pos = 0
	}
	next := make(map[int]float32, len(l.RowHeights))
	for k, v := range l.RowHeights {
		if k >= pos {
			next[k+1] = v
		} else {
			next[k] = v
		}
	}
	l.RowHeights = next
}

// DeleteRow 删除指定数据行的自定义行高，并前移下方行的行高映射。
func (l *TableLayout) DeleteRow(pos int) {
	if l == nil || len(l.RowHeights) == 0 {
		return
	}
	next := make(map[int]float32, len(l.RowHeights))
	for k, v := range l.RowHeights {
		if k == pos {
			continue
		}
		if k > pos {
			next[k-1] = v
		} else {
			next[k] = v
		}
	}
	l.RowHeights = next
}

// MoveRow 在数据行之间移动时同步迁移自定义与实测行高。
func (l *TableLayout) MoveRow(from, to int) {
	if l == nil || from == to || from < 0 || to < 0 {
		return
	}
	remapMap := func(m map[int]float32) map[int]float32 {
		if len(m) == 0 {
			return m
		}
		next := make(map[int]float32, len(m))
		for k, v := range m {
			if k < 0 {
				next[k] = v
				continue
			}
			switch {
			case k == from:
				next[to] = v
			case from < to && k > from && k <= to:
				next[k-1] = v
			case from > to && k >= to && k < from:
				next[k+1] = v
			default:
				next[k] = v
			}
		}
		return next
	}
	l.RowHeights = remapMap(l.RowHeights)
	l.MeasuredRowH = remapMap(l.MeasuredRowH)
}

// DuplicateRow 在复制数据行时同步复制该行的自定义行高并顺移后续行高。
func (l *TableLayout) DuplicateRow(pos int) {
	if l == nil || pos < 0 || len(l.RowHeights) == 0 {
		return
	}
	next := make(map[int]float32, len(l.RowHeights)+1)
	for k, v := range l.RowHeights {
		if k <= pos {
			next[k] = v
			if k == pos {
				next[pos+1] = v
			}
		} else {
			next[k+1] = v
		}
	}
	l.RowHeights = next
}

// resetColumnWidths 恢复整表自动分配列宽，保留手动设置的行高与内容测量缓存。
func (l *TableLayout) resetColumnWidths() {
	for i := range l.ColWeights {
		l.ColWeights[i] = 1.0
	}
	clear(l.ColWidths)
	l.autoWidths = nil
	l.TableWidth = 0
	if l.Scroll != nil {
		l.Scroll.X = 0
	}
}

// Reset 将列宽、行高与总宽度全部恢复为默认自适应状态。
func (l *TableLayout) Reset() {
	if l == nil {
		return
	}
	l.resetColumnWidths()
	l.RowHeights = make(map[int]float32)
	l.autoSig = ""
}

// InteractiveState 保存所有交互式块（Notion 风格表格、Typedown 风格原地语法高亮代码块、Mermaid 图表、Notion 数学公式浮层）的持久 UI 状态，
// 使得点击表格、代码块或公式时全程保持可视化渲染形态，永不退回原始 Markdown 源码。
type InteractiveState struct {
	// Rev 在交互状态变化时递增，通知主窗口刷新块高度与装饰缓存。
	Rev uint64

	// NeedMainEditorFocus 当子块编辑器（代码块 / Mermaid / 表格 / 公式）通过方向键或 Esc 退出时，
	// 通知宿主窗口把键盘焦点归还给主文档编辑器。
	NeedMainEditorFocus bool

	// 文档顶部 YAML Frontmatter 属性区折叠状态
	FrontmatterCollapsed bool

	// Notion 风格块级数学公式编辑状态
	MathLine          int           // 当前正在编辑的公式起始行（-1 表示未打开）
	MathDraft         string        // 实时编辑中的 LaTeX 原文（上方渲染区实时同步预览）
	MathEditor        *editor.State // 可选区公式源码编辑器（支持划选部分公式直接批注）
	MathEditorSyncVer uint64
	MathNeedFocus     bool

	// Typedown 风格代码块持久化内嵌编辑器（点中文字也全程保持语法高亮样式）
	CodeSessions   map[int]*CodeBlockSession
	CodeLine       int       // 最近激活或刚回车创建的代码块起始行（-1 表示无特定聚焦）
	CodeLang       string    // 最近激活代码块的语言标签
	EditLangLine   int       // 当前正在修改语言标签的代码块起始行（-1 表示未编辑）
	EditLangDraft  string    // 语言输入草稿
	CopiedCodeLine int       // 最近点击复制的代码块起始行（用于 1.5s 绿色 ✓ 反馈）
	CopiedUntil    time.Time // 复制 ✓ 动效截止时间

	// 图片灯箱预览与八方向窗口式拖拽缩放状态
	LightboxOpen       bool
	LightboxSrc        ui.ImageSource
	LightboxTitle      string
	LightboxW          int
	LightboxH          int
	LightboxZoom       float32 // 0 = 自适应放大铺满视口；> 0 = 手动缩放倍率（0.25..4.0）
	LightboxScroll     ui.ScrollState
	LightboxPanning    bool
	LightboxPanStartX  float32
	LightboxPanStartY  float32
	LightboxPanScrollX float32
	LightboxPanScrollY float32
	DragImgLine        int
	DragImgHandleKey   string
	DragImgStartW      float32
	DragImgStartH      float32
	DragImgAccumX      float32
	DragImgAccumY      float32
	DragImgTargetW     float32
	DragImgCurW        float32
	DragImgLastAt      time.Time
	ImgAnimLine        int
	ImgAnimCurW        float32
	ImgAnimTargetW     float32
	ImgAnimLastAt      time.Time

	// Mermaid 图表展开源码编辑状态与横向平滑滚动/拖拽平移状态
	MermaidEditLines       map[int]bool
	MermaidScrolls         map[int]*ui.ScrollState
	DragMermaidLine        int
	DragMermaidStartX      float32
	DragMermaidStartScroll float32

	// HTML <details> 折叠块展开/收起状态与卡片内原地编辑状态（绝不退回原始 <details> 源码）
	DetailsOpen          map[int]bool
	DetailsCopiedLine    int
	DetailsCopiedUntil   time.Time
	DetailsLine          int
	DetailsSummaryDraft  string
	DetailsSummarySynced string
	DetailsBodyEditor    *editor.State
	DetailsBodySyncVer   uint64
	DetailsBodyDecVer    uint64
	DetailsBodyDecAnchor int
	DetailsBodyDecCaret  int
	DetailsNeedFocus     bool
	DetailsCodeBgs       []editor.TextBackground
	detailsFit           subEditorFitState
	htmlPress            htmlBlockPressState

	// GitHub Alerts ([!NOTE]/[!TIP]/[!IMPORTANT]/[!WARNING]/[!CAUTION]) 卡片原地编辑状态（永不退回原始 Markdown）
	AlertLine          int
	AlertEditor        *editor.State
	AlertEditorSyncVer uint64
	AlertDecVer        uint64
	AlertDecAnchor     int
	AlertDecHead       int
	AlertNeedFocus     bool
	AlertCodeBgs       []editor.TextBackground
	alertFit           subEditorFitState
	alertPress         htmlBlockPressState

	// 普通 Markdown 引用块 (> ...) 原地编辑状态（永不退回原始 > Markdown）
	QuoteLine          int
	QuoteEditor        *editor.State
	QuoteEditorSyncVer uint64
	QuoteDecVer        uint64
	QuoteDecAnchor     int
	QuoteDecHead       int
	QuoteNeedFocus     bool
	QuoteCodeBgs       []editor.TextBackground
	quoteFit           subEditorFitState
	quotePress         htmlBlockPressState

	// Notion 风格可视化表格原地单元格编辑状态 + 拖拽列宽/行高状态
	TableLine            int           // 当前激活表格的起始行（-1 表示未激活）
	TableRow             int           // -1 表示表头行，>=0 表示数据行索引
	TableCol             int           // 列索引
	TableSelKind         string        // 整行/整列选中类型："" / "row" / "col"
	TableSelIndex        int           // 整行/整列选中索引
	TableMenuOpen        bool          // 表格手柄或「更多」弹出菜单开关
	TableMenuKind        string        // 弹出菜单类型："" / "row" / "col" / "more"
	TableMenuIndex       int           // 弹出菜单关联的行或列索引
	CellDraft            string        // 当前正在编辑的单元格草稿文本
	CellEditor           *editor.State // 多行自适应折行单元格编辑器（彻底解决 2 行以上文字被单行输入框裁切问题）
	CellEditorSyncVer    uint64        // 单元格编辑器最近一次同步到表格 Markdown 的 Buffer 版本号
	CellDecVer           uint64
	CellDecAnchor        int
	CellDecHead          int
	CellNeedFocus        bool // 单元格刚切换或点击时请求键盘焦点
	CellCodeBgs          []editor.TextBackground
	CellEditorBounds     ui.Rect
	CellFormatBarRect    ui.Rect
	CellFormatBarActive  bool
	cellFit              subEditorFitState
	cellPress            htmlBlockPressState
	CellUsePopover       bool // 含行内 LaTeX 公式的单元格采用原地渲染 + 锚定浮层编辑
	TableCellPopoverOpen bool
	TableLayouts         map[int]*TableLayout // 各表格自定义列宽权重与行高

	// 脚注悬浮预览浮层状态（点击 [^1] 上标弹出定义预览卡片与跳转定义按钮）
	FootnotePopupOpen    bool
	FootnotePopupID      string
	FootnotePopupText    string
	FootnotePopupDefLine int
	FootnotePopupRefLine int

	// 正在进行的表格列宽/行高拖拽与跨行悬停导引状态
	DragTableLine   int
	DragKind        string // "col"、"col-end" 或 "row"
	DragIndex       int
	DragHandleKey   string // 当前正在拖拽的分割线唯一键（避免同列其他行分割线误结束拖拽）
	DragStartPos    float32
	DragAccum       float32 // 拖拽累计位移（窗口坐标增量，不受分割线自身位置变化干扰）
	DragStartA      float32
	DragStartB      float32
	DragTableW      float32
	DragStartSumW   float32
	DragLivePx      int
	HoverColDivLine int
	HoverColDivIdx  int
	HoverRowDivLine int
	HoverRowDivIdx  int
	HoverCellLine   int
	HoverCellRow    int
	HoverCellCol    int

	// 块锚点行号迁移追踪：文档上方增删行时自动迁移 TableLayouts / CodeSessions / MermaidEditLines / MathLine 等状态，
	// 并在块被删除时及时清理会话避免内存泄漏。
	CompactMode         bool
	CompactBlockHeights map[int]float32
	codeSessionClock    uint64
	trackedBuf          *editor.Buffer
	trackedVer          uint64
	trackedLines        int
	trackedAnchors      []blockAnchor

	// 滚动锚定保护：在代码块/Mermaid 内容增长或折叠主编辑器选区时，防止 mygo restoreScroll / reveal 引发视口跳动
	PinScrollFrames int
	PinScrollY      float64
	PinBlockLine    int
}

type htmlBlockPressState struct {
	active     bool
	blockLine  int
	targetLine int
	x, y       float32
	url        string
}

type subEditorFitState struct {
	readKey  int
	readH    float32
	primed   bool
	lastW    float32
	lastVer  uint64
	fixCount int
}

func (f *subEditorFitState) resetEdit() {
	if f == nil {
		return
	}
	f.primed = false
	f.lastW = 0
	f.lastVer = 0
	f.fixCount = 0
}

// NewInteractiveState 创建默认的交互状态管理器。
func NewInteractiveState() *InteractiveState {
	return &InteractiveState{
		CodeSessions:         make(map[int]*CodeBlockSession),
		MermaidEditLines:     make(map[int]bool),
		MermaidScrolls:       make(map[int]*ui.ScrollState),
		DetailsOpen:          make(map[int]bool),
		DetailsCopiedLine:    -1,
		DetailsLine:          -1,
		DetailsBodyDecAnchor: -1,
		DetailsBodyDecCaret:  -1,
		TableLayouts:         make(map[int]*TableLayout),
		CompactBlockHeights:  make(map[int]float32),
		MathLine:             -1,
		CodeLine:             -1,
		EditLangLine:         -1,
		CopiedCodeLine:       -1,
		DragImgLine:          -1,
		ImgAnimLine:          -1,
		DragMermaidLine:      -1,
		AlertLine:            -1,
		AlertDecAnchor:       -1,
		AlertDecHead:         -1,
		QuoteLine:            -1,
		QuoteDecAnchor:       -1,
		QuoteDecHead:         -1,
		TableLine:            -1,
		TableRow:             -2,
		TableCol:             -1,
		TableSelIndex:        -1,
		TableMenuIndex:       -1,
		CellDecAnchor:        -1,
		CellDecHead:          -1,
		DragTableLine:        -1,
		HoverColDivLine:      -1,
		HoverColDivIdx:       -1,
		HoverRowDivLine:      -1,
		HoverRowDivIdx:       -2,
		HoverCellLine:        -1,
		HoverCellRow:         -2,
		HoverCellCol:         -1,
		PinBlockLine:         -1,
	}
}

// Reset 在切换文档或新建文档时清空所有激活的块内编辑态。
func (s *InteractiveState) Reset() {
	if s == nil {
		return
	}
	s.CodeSessions = make(map[int]*CodeBlockSession)
	s.MermaidEditLines = make(map[int]bool)
	s.MermaidScrolls = make(map[int]*ui.ScrollState)
	s.DetailsOpen = make(map[int]bool)
	s.DetailsCopiedLine = -1
	s.DetailsCopiedUntil = time.Time{}
	s.DetailsLine = -1
	s.DetailsSummaryDraft = ""
	s.DetailsSummarySynced = ""
	s.DetailsBodyEditor = nil
	s.DetailsBodySyncVer = 0
	s.DetailsBodyDecVer = 0
	s.DetailsBodyDecAnchor = -1
	s.DetailsBodyDecCaret = -1
	s.DetailsNeedFocus = false
	s.DetailsCodeBgs = nil
	s.detailsFit = subEditorFitState{}
	s.htmlPress = htmlBlockPressState{}
	s.TableLayouts = make(map[int]*TableLayout)
	s.CompactBlockHeights = make(map[int]float32)
	s.MathLine = -1
	s.MathDraft = ""
	s.MathEditor = nil
	s.MathNeedFocus = false
	s.CodeLine = -1
	s.CodeLang = ""
	s.EditLangLine = -1
	s.EditLangDraft = ""
	s.CopiedCodeLine = -1
	s.CopiedUntil = time.Time{}
	s.LightboxOpen = false
	s.LightboxSrc = nil
	s.LightboxTitle = ""
	s.LightboxW = 0
	s.LightboxH = 0
	s.LightboxZoom = 0
	s.LightboxScroll = ui.ScrollState{}
	s.LightboxPanning = false
	s.DragImgLine = -1
	s.DragImgHandleKey = ""
	s.DragImgStartW = 0
	s.DragImgStartH = 0
	s.DragImgAccumX = 0
	s.DragImgAccumY = 0
	s.DragImgTargetW = 0
	s.DragImgCurW = 0
	s.DragImgLastAt = time.Time{}
	s.ImgAnimLine = -1
	s.ImgAnimCurW = 0
	s.ImgAnimTargetW = 0
	s.ImgAnimLastAt = time.Time{}
	s.DragMermaidLine = -1
	s.AlertLine = -1
	s.AlertEditor = nil
	s.AlertEditorSyncVer = 0
	s.AlertDecVer = 0
	s.AlertDecAnchor = -1
	s.AlertDecHead = -1
	s.AlertNeedFocus = false
	s.AlertCodeBgs = nil
	s.alertFit = subEditorFitState{}
	s.alertPress = htmlBlockPressState{}
	s.QuoteLine = -1
	s.QuoteEditor = nil
	s.QuoteEditorSyncVer = 0
	s.QuoteDecVer = 0
	s.QuoteDecAnchor = -1
	s.QuoteDecHead = -1
	s.QuoteNeedFocus = false
	s.QuoteCodeBgs = nil
	s.quoteFit = subEditorFitState{}
	s.quotePress = htmlBlockPressState{}
	s.TableLine = -1
	s.TableRow = -2
	s.TableCol = -1
	s.TableSelKind = ""
	s.TableSelIndex = -1
	s.TableMenuOpen = false
	s.TableMenuKind = ""
	s.TableMenuIndex = -1
	s.CellDraft = ""
	s.CellEditor = nil
	s.CellEditorSyncVer = 0
	s.CellDecVer = 0
	s.CellDecAnchor = -1
	s.CellDecHead = -1
	s.CellNeedFocus = false
	s.CellCodeBgs = nil
	s.CellEditorBounds = ui.Rect{}
	s.CellFormatBarRect = ui.Rect{}
	s.CellFormatBarActive = false
	s.CellUsePopover = false
	s.TableCellPopoverOpen = false
	s.cellFit = subEditorFitState{}
	s.cellPress = htmlBlockPressState{}
	s.NeedMainEditorFocus = false
	s.FootnotePopupOpen = false
	s.FootnotePopupID = ""
	s.FootnotePopupText = ""
	s.FootnotePopupDefLine = -1
	s.FootnotePopupRefLine = -1
	s.DragTableLine = -1
	s.DragKind = ""
	s.DragHandleKey = ""
	s.DragAccum = 0
	s.DragLivePx = 0
	s.HoverColDivLine = -1
	s.HoverColDivIdx = -1
	s.HoverRowDivLine = -1
	s.HoverRowDivIdx = -2
	s.HoverCellLine = -1
	s.HoverCellRow = -2
	s.HoverCellCol = -1
	s.trackedBuf = nil
	s.trackedVer = 0
	s.trackedLines = 0
	s.trackedAnchors = nil
	s.PinScrollFrames = 0
	s.PinScrollY = 0
	s.PinBlockLine = -1
	s.Rev++
}

// ReconcileBuffer 在文档行号因上方插入/删除发生变化时，将所有交互块状态（表格列宽/行高、代码块会话、
// Mermaid 展开态、数学公式/表格激活行）从旧起始行号平滑迁移到新行号，并淘汰已删除块的过期会话。
func (s *InteractiveState) ReconcileBuffer(b *editor.Buffer) {
	if s == nil || b == nil {
		return
	}
	ver := b.Version()
	if s.trackedBuf == b && s.trackedVer == ver {
		return
	}
	nextAnchors := scanBlockAnchorsMode(b, s.CompactMode)
	if s.trackedBuf != b {
		s.CompactBlockHeights = make(map[int]float32)
		s.trackedBuf = b
		s.trackedVer = ver
		s.trackedLines = b.LineCount()
		s.trackedAnchors = nextAnchors
		return
	}

	delta := b.LineCount() - s.trackedLines
	if delta != 0 && len(s.CompactBlockHeights) > 0 {
		s.CompactBlockHeights = make(map[int]float32)
	}
	oldToNew := matchBlockAnchors(s.trackedAnchors, nextAnchors, delta)

	oldHas := make(map[blockAnchorKind]map[int]bool)
	for _, a := range s.trackedAnchors {
		if oldHas[a.kind] == nil {
			oldHas[a.kind] = make(map[int]bool)
		}
		oldHas[a.kind][a.line] = true
	}
	newHas := make(map[blockAnchorKind]map[int]bool)
	for _, a := range nextAnchors {
		if newHas[a.kind] == nil {
			newHas[a.kind] = make(map[int]bool)
		}
		newHas[a.kind][a.line] = true
	}

	remapLine := func(kind blockAnchorKind, oldLine int) (int, bool) {
		if oldLine < 0 {
			return -1, false
		}
		if m := oldToNew[kind]; m != nil {
			if nl, ok := m[oldLine]; ok {
				return nl, true
			}
		}
		// 若该块是在两次 Compute 之间刚刚新创建并立即打开的（如键入 $$ / ```go 回车建块），
		// 它不在旧快照 oldHas 中但已存在于新快照 newHas 的同位置，必须原样保留而不误关！
		if !oldHas[kind][oldLine] && newHas[kind][oldLine] {
			return oldLine, true
		}
		return -1, false
	}

	// 1. 迁移表格自定义列宽与行高，清理已删表格
	if len(s.TableLayouts) > 0 {
		nextLayouts := make(map[int]*TableLayout, len(s.TableLayouts))
		for oldLn, lay := range s.TableLayouts {
			if nl, ok := remapLine(anchorTable, oldLn); ok {
				nextLayouts[nl] = lay
			}
		}
		s.TableLayouts = nextLayouts
	}

	// 2. 迁移代码块与 Mermaid 内嵌编辑器会话，释放已删代码块内存
	if len(s.CodeSessions) > 0 {
		nextSessions := make(map[int]*CodeBlockSession, len(s.CodeSessions))
		for oldLn, sess := range s.CodeSessions {
			if nl, ok := remapLine(anchorCode, oldLn); ok {
				nextSessions[nl] = sess
			} else if nl, ok := remapLine(anchorMermaid, oldLn); ok {
				nextSessions[nl] = sess
			}
		}
		s.CodeSessions = nextSessions
	}

	// 3. 迁移 Mermaid 展开源码编辑状态
	if len(s.MermaidEditLines) > 0 {
		nextMmd := make(map[int]bool, len(s.MermaidEditLines))
		for oldLn, open := range s.MermaidEditLines {
			if !open {
				continue
			}
			if nl, ok := remapLine(anchorMermaid, oldLn); ok {
				nextMmd[nl] = true
			}
		}
		s.MermaidEditLines = nextMmd
	}

	// 3.5 迁移 HTML <details> 折叠块展开/收起状态与当前编辑块行号
	if len(s.DetailsOpen) > 0 {
		nextDetails := make(map[int]bool, len(s.DetailsOpen))
		for oldLn, open := range s.DetailsOpen {
			if nl, ok := remapLine(anchorDetails, oldLn); ok {
				nextDetails[nl] = open
			}
		}
		s.DetailsOpen = nextDetails
	}
	if s.DetailsLine >= 0 {
		if nl, ok := remapLine(anchorDetails, s.DetailsLine); ok {
			s.DetailsLine = nl
		} else {
			s.CloseDetailsEditor()
		}
	}

	// 4. 迁移单值行号指针
	if s.MathLine >= 0 {
		if nl, ok := remapLine(anchorMath, s.MathLine); ok {
			s.MathLine = nl
		} else {
			s.MathLine = -1
			s.MathDraft = ""
		}
	}
	if s.TableLine >= 0 {
		if nl, ok := remapLine(anchorTable, s.TableLine); ok {
			s.TableLine = nl
		} else {
			s.CloseTableEditor()
		}
	}
	if s.DragTableLine >= 0 {
		if nl, ok := remapLine(anchorTable, s.DragTableLine); ok {
			s.DragTableLine = nl
		} else {
			s.DragTableLine = -1
		}
	}
	if s.CodeLine >= 0 {
		if nl, ok := remapLine(anchorCode, s.CodeLine); ok {
			s.CodeLine = nl
		} else if nl, ok := remapLine(anchorMermaid, s.CodeLine); ok {
			s.CodeLine = nl
		} else {
			s.CodeLine = -1
			s.CodeLang = ""
		}
	}
	if s.EditLangLine >= 0 {
		if nl, ok := remapLine(anchorCode, s.EditLangLine); ok {
			s.EditLangLine = nl
		} else {
			s.EditLangLine = -1
			s.EditLangDraft = ""
		}
	}
	if s.AlertLine >= 0 {
		if nl, ok := remapLine(anchorAlert, s.AlertLine); ok {
			s.AlertLine = nl
		} else {
			s.CloseAlertEditor()
		}
	}
	if s.QuoteLine >= 0 {
		if nl, ok := remapLine(anchorQuote, s.QuoteLine); ok {
			s.QuoteLine = nl
		} else {
			s.CloseQuoteEditor()
		}
	}
	if s.CopiedCodeLine >= 0 {
		if nl, ok := remapLine(anchorCode, s.CopiedCodeLine); ok {
			s.CopiedCodeLine = nl
		} else {
			s.CopiedCodeLine = -1
		}
	}
	if s.PinScrollFrames > 0 && s.PinBlockLine >= 0 {
		if nl, ok := remapLine(anchorCode, s.PinBlockLine); ok {
			s.PinBlockLine = nl
		} else if nl, ok := remapLine(anchorMermaid, s.PinBlockLine); ok {
			s.PinBlockLine = nl
		}
	}

	s.trackedVer = ver
	s.trackedLines = b.LineCount()
	s.trackedAnchors = nextAnchors
}

// PinScrollForBlockEdit 在内嵌代码块/Mermaid 编辑器内容变更导致外部块高度增长时锁定主编辑器滚动位置，
// 避免 mygo restoreScroll 按块后正文行偏移重算而把代码块顶出视口。
func (s *InteractiveState) PinScrollForBlockEdit(scrollY float64, blockLine int) {
	if s == nil {
		return
	}
	if s.PinScrollFrames <= 0 {
		s.PinScrollY = scrollY
	}
	s.PinBlockLine = blockLine
	s.PinScrollFrames = 4
}

// PinScrollExact 在折叠主编辑器选区时精确固定当前滚动偏移，防止 mygo revealFit 回跳到旧选区。
func (s *InteractiveState) PinScrollExact(scrollY float64) {
	if s == nil {
		return
	}
	s.PinScrollY = scrollY
	s.PinBlockLine = -1
	s.PinScrollFrames = 2
}

// CancelScrollPin 在用户主动滚轮滚动时立即取消滚动锚定保护。
func (s *InteractiveState) CancelScrollPin() {
	if s == nil {
		return
	}
	s.PinScrollFrames = 0
	s.PinBlockLine = -1
}

// CollapseEditorSelection 若编辑器存在非空文本选区，则折叠为主光标位置。
func CollapseEditorSelection(ed *editor.State) bool {
	if ed == nil {
		return false
	}
	sels := ed.Selections()
	if len(sels) == 0 || (len(sels) == 1 && sels[0].Anchor == sels[0].Head) {
		return false
	}
	head := ed.Selection().Head
	ed.Select(head, head)
	return true
}

// CollapseMainEditorSelection 折叠主文档编辑器的非空选区，并在展开子编辑器点击前保持当前滚动位置不跳动。
func CollapseMainEditorSelection(st *editor.State, uiState *InteractiveState) {
	if st == nil {
		return
	}
	prevY := st.ScrollY()
	if CollapseEditorSelection(st) && uiState != nil {
		uiState.PinScrollExact(prevY)
	}
}

// ClearCodeSelections 折叠除 exceptLine 外所有代码块内嵌编辑器的非空选区。
func (s *InteractiveState) ClearCodeSelections(exceptLine int) {
	if s == nil {
		return
	}
	for ln, sess := range s.CodeSessions {
		if ln != exceptLine && sess != nil && sess.State != nil {
			CollapseEditorSelection(sess.State)
		}
	}
}

func scanBlockAnchors(b *editor.Buffer) []blockAnchor {
	return scanBlockAnchorsMode(b, false)
}

func scanBlockAnchorsMode(b *editor.Buffer, compact bool) []blockAnchor {
	var out []blockAnchor
	n := b.LineCount()
	for i := 0; i < n; i++ {
		line := strings.TrimRight(b.Line(i), "\r")
		trimmed := strings.TrimSpace(line)
		if _, _, _, isFence := FencePrefix(trimmed); isFence {
			lang, last, closed := fencedCodeEnd(b, i)
			if closed {
				kind := anchorCode
				if strings.EqualFold(strings.TrimSpace(lang), "mermaid") {
					kind = anchorMermaid
				}
				firstBody := ""
				if i+1 < last {
					firstBody = strings.TrimSpace(strings.TrimRight(b.Line(i+1), "\r"))
				}
				out = append(out, blockAnchor{kind: kind, line: i, sig: lang + "\x00" + firstBody})
				i = last
				continue
			}
		}
		if expr, last, ok := displayMathRange(b, i); ok {
			out = append(out, blockAnchor{kind: anchorMath, line: i, sig: strings.TrimSpace(expr)})
			i = last
			continue
		}
		if strings.HasPrefix(trimmed, "|") && i+1 < n && isTableDelimiter(b.Line(i+1)) {
			last := i + 1
			for last+1 < n && strings.HasPrefix(strings.TrimSpace(b.Line(last+1)), "|") {
				last++
			}
			out = append(out, blockAnchor{kind: anchorTable, line: i, sig: trimmed})
			i = last
			continue
		}
		if last, ok := detectHTMLCommentRange(b, i); ok {
			i = last
			continue
		}
		if !compact {
			if det, last, ok := detectHTMLDetailsRange(b, i); ok {
				out = append(out, blockAnchor{kind: anchorDetails, line: i, sig: strings.TrimSpace(det.Summary)})
				i = last
				continue
			}
			if items, last, ok := blockquoteRange(b, i); ok {
				if alert, isAlert := detectGitHubAlert(items); isAlert {
					out = append(out, blockAnchor{kind: anchorAlert, line: i, sig: alert.kind + "\x00" + alert.title})
					i = last
					continue
				}
				firstTxt := ""
				if len(items) > 0 {
					firstTxt = strings.TrimSpace(items[0].text)
				}
				out = append(out, blockAnchor{kind: anchorQuote, line: i, sig: firstTxt})
				i = last
				continue
			}
			if items, last, ok := detectHTMLBlockquoteRange(b, i); ok {
				firstTxt := ""
				if len(items) > 0 {
					firstTxt = strings.TrimSpace(items[0].text)
				}
				out = append(out, blockAnchor{kind: anchorQuote, line: i, sig: firstTxt})
				i = last
				continue
			}
		}
	}
	return out
}

func matchBlockAnchors(oldList, newList []blockAnchor, lineDelta int) map[blockAnchorKind]map[int]int {
	res := make(map[blockAnchorKind]map[int]int)
	byKindOld := make(map[blockAnchorKind][]blockAnchor)
	byKindNew := make(map[blockAnchorKind][]blockAnchor)
	for _, a := range oldList {
		byKindOld[a.kind] = append(byKindOld[a.kind], a)
	}
	for _, a := range newList {
		byKindNew[a.kind] = append(byKindNew[a.kind], a)
	}

	for kind, olds := range byKindOld {
		news := byKindNew[kind]
		if len(news) == 0 {
			continue
		}
		mapped := make(map[int]int, len(olds))
		usedNew := make([]bool, len(news))
		matchedOld := make([]bool, len(olds))

		// Pass 1：行号与签名都完全一致的块优先配对
		for oi, o := range olds {
			for ni, nw := range news {
				if !usedNew[ni] && nw.line == o.line && nw.sig == o.sig {
					mapped[o.line] = nw.line
					usedNew[ni] = true
					matchedOld[oi] = true
					break
				}
			}
		}
		// Pass 2：按行号偏移 delta + 签名匹配（处理上方增删行导致整体平移的常见场景）
		if lineDelta != 0 {
			for oi, o := range olds {
				if matchedOld[oi] {
					continue
				}
				target := o.line + lineDelta
				for ni, nw := range news {
					if !usedNew[ni] && nw.line == target && nw.sig == o.sig {
						mapped[o.line] = nw.line
						usedNew[ni] = true
						matchedOld[oi] = true
						break
					}
				}
			}
		}
		// Pass 3：按签名顺序配对（处理块在文档中任意上下移动）
		for oi, o := range olds {
			if matchedOld[oi] {
				continue
			}
			for ni, nw := range news {
				if !usedNew[ni] && nw.sig == o.sig {
					mapped[o.line] = nw.line
					usedNew[ni] = true
					matchedOld[oi] = true
					break
				}
			}
		}
		// Pass 4：块自身内容刚被编辑（签名变化但位置稳定或平移 delta），按最近行号兜底匹配
		for oi, o := range olds {
			if matchedOld[oi] {
				continue
			}
			for ni, nw := range news {
				if !usedNew[ni] && (nw.line == o.line || nw.line == o.line+lineDelta) {
					mapped[o.line] = nw.line
					usedNew[ni] = true
					matchedOld[oi] = true
					break
				}
			}
		}
		res[kind] = mapped
	}
	return res
}

// MarkCodeCopied 记录代码块复制成功状态（1.5 秒内展示绿色 ✓ 反馈）。
func (s *InteractiveState) MarkCodeCopied(line int, now time.Time) {
	if s == nil {
		return
	}
	s.CopiedCodeLine = line
	s.CopiedUntil = now.Add(1500 * time.Millisecond)
}

// OpenLightbox 打开窗口内居中大图预览灯箱。
func (s *InteractiveState) OpenLightbox(src ui.ImageSource, title string, w, h int) {
	if s == nil || src == nil {
		return
	}
	s.LightboxSrc = src
	s.LightboxTitle = title
	s.LightboxW = w
	s.LightboxH = h
	s.LightboxZoom = 0
	s.LightboxScroll = ui.ScrollState{}
	s.LightboxPanning = false
	s.LightboxOpen = true
}

// CloseLightbox 关闭图片灯箱预览。
func (s *InteractiveState) CloseLightbox() {
	if s == nil {
		return
	}
	s.LightboxOpen = false
	s.LightboxSrc = nil
	s.LightboxZoom = 0
	s.LightboxScroll = ui.ScrollState{}
	s.LightboxPanning = false
}

// EnsureTableLayout 获取或初始化指定行表格的列宽与行高布局配置。
func (s *InteractiveState) EnsureTableLayout(tableLine, cols int) *TableLayout {
	if s == nil {
		return nil
	}
	if s.TableLayouts == nil {
		s.TableLayouts = make(map[int]*TableLayout)
	}
	lay, ok := s.TableLayouts[tableLine]
	if !ok || lay == nil {
		lay = &TableLayout{
			ColWeights: make([]float32, cols),
			ColWidths:  make([]float32, cols),
			RowHeights: make(map[int]float32),
			Scroll:     &ui.ScrollState{},
		}
		for i := range lay.ColWeights {
			lay.ColWeights[i] = 1.0
		}
		s.TableLayouts[tableLine] = lay
		return lay
	}
	if len(lay.ColWeights) != cols {
		next := make([]float32, cols)
		for i := 0; i < cols; i++ {
			if i < len(lay.ColWeights) && lay.ColWeights[i] > 0.15 {
				next[i] = lay.ColWeights[i]
			} else {
				next[i] = 1.0
			}
		}
		lay.ColWeights = next
	}
	if len(lay.ColWidths) != cols {
		nextW := make([]float32, cols)
		for i := 0; i < cols && i < len(lay.ColWidths); i++ {
			nextW[i] = lay.ColWidths[i]
		}
		lay.ColWidths = nextW
	}
	if lay.RowHeights == nil {
		lay.RowHeights = make(map[int]float32)
	}
	if lay.Scroll == nil {
		lay.Scroll = &ui.ScrollState{}
	}
	return lay
}

// IsMermaidEditing 返回指定行 Mermaid 图表是否展开了源码编辑区。
func (s *InteractiveState) IsMermaidEditing(line int) bool {
	if s == nil || s.MermaidEditLines == nil {
		return false
	}
	return s.MermaidEditLines[line]
}

// ToggleMermaidEdit 切换指定行 Mermaid 图表的源码编辑区展开状态。
func (s *InteractiveState) ToggleMermaidEdit(line int) {
	if s == nil {
		return
	}
	if s.MermaidEditLines == nil {
		s.MermaidEditLines = make(map[int]bool)
	}
	s.MermaidEditLines[line] = !s.MermaidEditLines[line]
	s.Rev++
}

// EnsureMermaidScroll 返回指定行 Mermaid 图表对应的持久化横向滚动状态。
func (s *InteractiveState) EnsureMermaidScroll(line int) *ui.ScrollState {
	if s == nil {
		return &ui.ScrollState{}
	}
	if s.MermaidScrolls == nil {
		s.MermaidScrolls = make(map[int]*ui.ScrollState)
	}
	st, ok := s.MermaidScrolls[line]
	if !ok || st == nil {
		st = &ui.ScrollState{}
		s.MermaidScrolls[line] = st
	}
	return st
}

// OpenAlertEditor 在 GitHub Alert 卡片内原地展开正文编辑器（永不退回原始 > [!TIP] Markdown）。
func (s *InteractiveState) OpenAlertEditor(line int, body string, targetBodyLine int) {
	if s == nil {
		return
	}
	s.MathLine = -1
	s.MathDraft = ""
	s.MathEditor = nil
	s.CodeLine = -1
	s.EditLangLine = -1
	s.CloseTableEditor()
	s.CloseDetailsEditor()
	s.CloseQuoteEditor()
	s.ClearCodeSelections(-1)
	s.AlertLine = line
	buf := editor.NewBuffer(body)
	buf.SetLanguage(editor.LanguageFor("alert.md"))
	s.AlertEditor = &editor.State{
		Buffer:         buf,
		FitContent:     true,
		SoftWrap:       true,
		LineNumbers:    editor.LineNumbersOff,
		NoIndentGuides: true,
		NoFolding:      true,
		NoActiveLine:   true,
		NoScrollbars:   true,
		Placeholder:    i18n.T("输入提示内容…", "Enter callout content…"),
	}
	caretOff := buf.Len()
	if targetBodyLine >= 0 && buf.LineCount() > 0 {
		ln := min(targetBodyLine, buf.LineCount()-1)
		col := len(strings.TrimRight(buf.Line(ln), "\r"))
		caretOff = buf.Offset(editor.Pos{Line: ln, Col: col})
	}
	s.AlertEditor.Select(caretOff, caretOff)
	s.AlertEditorSyncVer = buf.Version()
	s.AlertDecVer = 0
	s.AlertDecAnchor = -1
	s.AlertDecHead = -1
	s.AlertNeedFocus = true
	s.AlertCodeBgs = nil
	s.alertFit.resetEdit()
	s.Rev++
}

// CloseAlertEditor 退出 GitHub Alert 卡片原地编辑态（卡片仍保持精美渲染）。
func (s *InteractiveState) CloseAlertEditor() {
	if s == nil || s.AlertLine < 0 {
		return
	}
	s.AlertLine = -1
	s.AlertEditor = nil
	s.AlertEditorSyncVer = 0
	s.AlertDecVer = 0
	s.AlertDecAnchor = -1
	s.AlertDecHead = -1
	s.AlertNeedFocus = false
	s.AlertCodeBgs = nil
	s.alertFit.resetEdit()
	s.Rev++
}

// OpenQuoteEditor 在普通 Markdown 引用块内部原地展开正文编辑器（永不退回原始 > Markdown）。
func (s *InteractiveState) OpenQuoteEditor(line int, body string, targetBodyLine int) {
	if s == nil {
		return
	}
	s.MathLine = -1
	s.MathDraft = ""
	s.MathEditor = nil
	s.MathNeedFocus = false
	s.CodeLine = -1
	s.EditLangLine = -1
	s.CloseTableEditor()
	s.CloseDetailsEditor()
	s.CloseAlertEditor()
	s.ClearCodeSelections(-1)
	s.QuoteLine = line
	buf := editor.NewBuffer(body)
	buf.SetLanguage(editor.LanguageFor("quote.md"))
	s.QuoteEditor = &editor.State{
		Buffer:         buf,
		FitContent:     true,
		SoftWrap:       true,
		LineNumbers:    editor.LineNumbersOff,
		NoIndentGuides: true,
		NoFolding:      true,
		NoActiveLine:   true,
		NoScrollbars:   true,
		Placeholder:    i18n.T("输入引用内容…", "Enter quote content…"),
	}
	caretOff := buf.Len()
	if targetBodyLine >= 0 && buf.LineCount() > 0 {
		ln := min(targetBodyLine, buf.LineCount()-1)
		col := len(strings.TrimRight(buf.Line(ln), "\r"))
		caretOff = buf.Offset(editor.Pos{Line: ln, Col: col})
	}
	s.QuoteEditor.Select(caretOff, caretOff)
	s.QuoteEditorSyncVer = buf.Version()
	s.QuoteDecVer = 0
	s.QuoteDecAnchor = -1
	s.QuoteDecHead = -1
	s.QuoteNeedFocus = true
	s.QuoteCodeBgs = nil
	s.quoteFit.resetEdit()
	s.Rev++
}

// CloseQuoteEditor 退出引用块原地编辑态（仍保持竖线引用块渲染）。
func (s *InteractiveState) CloseQuoteEditor() {
	if s == nil || s.QuoteLine < 0 {
		return
	}
	s.QuoteLine = -1
	s.QuoteEditor = nil
	s.QuoteEditorSyncVer = 0
	s.QuoteDecVer = 0
	s.QuoteDecAnchor = -1
	s.QuoteDecHead = -1
	s.QuoteNeedFocus = false
	s.QuoteCodeBgs = nil
	s.quoteFit.resetEdit()
	s.Rev++
}

// OpenDetailsEditor 在 HTML <details> 折叠卡片内原地展开标题与富文本正文编辑器（绝不退回原始 <details> HTML 源码）。
func (s *InteractiveState) OpenDetailsEditor(line int, summary, body string, targetBodyLine int) {
	if s == nil {
		return
	}
	s.MathLine = -1
	s.MathDraft = ""
	s.MathEditor = nil
	s.MathNeedFocus = false
	s.CodeLine = -1
	s.EditLangLine = -1
	s.CloseTableEditor()
	s.CloseAlertEditor()
	s.CloseQuoteEditor()
	s.ClearCodeSelections(-1)
	if s.DetailsOpen == nil {
		s.DetailsOpen = make(map[int]bool)
	}
	s.DetailsOpen[line] = true
	s.DetailsLine = line
	s.DetailsSummaryDraft = summary
	s.DetailsSummarySynced = summary
	buf := editor.NewBuffer(body)
	buf.SetLanguage(editor.LanguageFor("details.md"))
	s.DetailsBodyEditor = &editor.State{
		Buffer:         buf,
		FitContent:     true,
		SoftWrap:       true,
		LineNumbers:    editor.LineNumbersOff,
		NoIndentGuides: true,
		NoFolding:      true,
		NoActiveLine:   true,
		NoScrollbars:   true,
		Placeholder:    i18n.T("输入折叠块内容…", "Enter details content…"),
	}
	caretOff := buf.Len()
	if targetBodyLine >= 0 && buf.LineCount() > 0 {
		ln := min(targetBodyLine, buf.LineCount()-1)
		col := len(strings.TrimRight(buf.Line(ln), "\r"))
		caretOff = buf.Offset(editor.Pos{Line: ln, Col: col})
	}
	s.DetailsBodyEditor.Select(caretOff, caretOff)
	s.DetailsBodySyncVer = buf.Version()
	s.DetailsBodyDecVer = 0
	s.DetailsBodyDecAnchor = -1
	s.DetailsBodyDecCaret = -1
	s.DetailsNeedFocus = true
	s.DetailsCodeBgs = nil
	s.detailsFit.resetEdit()
	s.Rev++
}

// CloseDetailsEditor 退出 HTML <details> 卡片原地编辑态（卡片仍保持折叠块渲染形态）。
func (s *InteractiveState) CloseDetailsEditor() {
	if s == nil || s.DetailsLine < 0 {
		return
	}
	s.DetailsLine = -1
	s.DetailsSummaryDraft = ""
	s.DetailsSummarySynced = ""
	s.DetailsBodyEditor = nil
	s.DetailsBodySyncVer = 0
	s.DetailsBodyDecVer = 0
	s.DetailsBodyDecAnchor = -1
	s.DetailsBodyDecCaret = -1
	s.DetailsNeedFocus = false
	s.DetailsCodeBgs = nil
	s.detailsFit.resetEdit()
	s.Rev++
}

// HasActiveEditor 判断当前是否有任意块级原地编辑器处于打开状态。
func (s *InteractiveState) HasActiveEditor() bool {
	if s == nil {
		return false
	}
	return s.MathLine >= 0 || s.CodeLine >= 0 || s.TableLine >= 0 || s.AlertLine >= 0 || s.QuoteLine >= 0 || s.DetailsLine >= 0
}

// EnsureCodeSession 获取或创建指定行代码块的内嵌语法高亮编辑器会话。
func (s *InteractiveState) EnsureCodeSession(line int, lang, rawCode string) *CodeBlockSession {
	if s == nil {
		return nil
	}
	if s.CodeSessions == nil {
		s.CodeSessions = make(map[int]*CodeBlockSession)
	}
	s.codeSessionClock++
	sess, ok := s.CodeSessions[line]
	if !ok || sess == nil || sess.State == nil || sess.State.Buffer == nil {
		buf := editor.NewBuffer(rawCode)
		if l := resolveLanguage(lang); l != nil {
			buf.SetLanguage(l)
		}
		sess = &CodeBlockSession{
			State: &editor.State{
				Buffer:         buf,
				FitContent:     true,
				SoftWrap:       true,
				LineNumbers:    editor.LineNumbersOff,
				NoIndentGuides: true,
				NoFolding:      true,
				NoActiveLine:   true,
				NoScrollbars:   true,
				Placeholder:    i18n.T("输入代码…", "Enter code…"),
			},
			Lang:          lang,
			LastRaw:       rawCode,
			LastSyncedVer: buf.Version(),
			LastUsed:      s.codeSessionClock,
		}
		s.CodeSessions[line] = sess
		s.evictIdleCodeSessions(line)
		return sess
	}
	sess.LastUsed = s.codeSessionClock
	if sess.Lang != lang {
		sess.Lang = lang
		sess.State.Buffer.SetLanguage(resolveLanguage(lang))
	}
	// 仅当内嵌编辑器本身没有尚未回写的本地修改时，才将外部源码同步进内嵌编辑器，
	// 防止多 pass 布局期间旧闭包快照把用户刚输入的代码覆盖回滚。
	if sess.State.Buffer.Version() == sess.LastSyncedVer && rawCode != sess.LastRaw && sess.State.Buffer.String() != rawCode {
		sess.State.Buffer.EditRemote(editor.Edit{Start: 0, End: sess.State.Buffer.Len(), Text: rawCode})
		sess.LastRaw = rawCode
		sess.LastSyncedVer = sess.State.Buffer.Version()
	}
	return sess
}

// evictIdleCodeSessions 当长文档滚动浏览大量代码块时，按 LRU 淘汰最久未访问的非活动会话，
// 防止数百个代码块同时常驻内存造成显著开销。
func (s *InteractiveState) evictIdleCodeSessions(keepLine int) {
	for len(s.CodeSessions) > maxCachedCodeSessions {
		oldestLine := -1
		var oldestUse uint64
		for ln, ss := range s.CodeSessions {
			if ln == keepLine || ln == s.CodeLine || ln == s.EditLangLine || (s.MermaidEditLines != nil && s.MermaidEditLines[ln]) {
				continue
			}
			u := uint64(0)
			if ss != nil {
				u = ss.LastUsed
			}
			if oldestLine < 0 || u < oldestUse {
				oldestLine = ln
				oldestUse = u
			}
		}
		if oldestLine < 0 {
			break
		}
		delete(s.CodeSessions, oldestLine)
	}
}

// OpenMathEditor 打开指定行公式块的 Notion 风格编辑浮层。
func (s *InteractiveState) OpenMathEditor(line int, rawExpr string) {
	if s == nil {
		return
	}
	s.TableLine = -1
	s.TableRow = -2
	s.TableCol = -1
	s.CellDraft = ""
	s.CodeLine = -1
	s.EditLangLine = -1
	s.MathLine = line
	s.MathDraft = rawExpr
	buf := editor.NewBuffer(rawExpr)
	s.MathEditor = &editor.State{
		Buffer:         buf,
		SoftWrap:       true,
		LineNumbers:    editor.LineNumbersOff,
		NoIndentGuides: true,
		NoFolding:      true,
		NoActiveLine:   true,
		Placeholder:    i18n.T("输入 LaTeX 数学公式，可划选子公式后点击「批注」…", "Enter LaTeX math (select sub-formula to annotate)…"),
	}
	s.MathEditor.Select(buf.Len(), buf.Len())
	s.MathEditorSyncVer = buf.Version()
	s.MathNeedFocus = true
	s.CloseAlertEditor()
	s.CloseQuoteEditor()
	s.CloseDetailsEditor()
	s.ClearCodeSelections(-1)
	s.Rev++
}

// CloseMathEditor 关闭公式编辑浮层。
func (s *InteractiveState) CloseMathEditor() {
	if s == nil || s.MathLine < 0 {
		return
	}
	s.MathLine = -1
	s.MathDraft = ""
	s.MathEditor = nil
	s.MathNeedFocus = false
	s.NeedMainEditorFocus = true
	s.Rev++
}

// OpenCodeEditor 聚焦指定行的 Typedown 风格原地语法高亮代码块（不退回 ``` Markdown）。
func (s *InteractiveState) OpenCodeEditor(line int, lang, code string) {
	if s == nil {
		return
	}
	s.MathLine = -1
	s.MathDraft = ""
	s.TableLine = -1
	s.TableRow = -2
	s.TableCol = -1
	s.CellDraft = ""
	s.CodeLine = line
	s.CodeLang = lang
	s.EditLangLine = -1
	s.CloseAlertEditor()
	s.CloseQuoteEditor()
	s.CloseDetailsEditor()
	s.ClearCodeSelections(line)
	sess := s.EnsureCodeSession(line, lang, code)
	if sess != nil {
		sess.NeedFocus = true
	}
	s.Rev++
}

// CloseCodeEditor 清除代码块的活动聚焦标记。
func (s *InteractiveState) CloseCodeEditor() {
	if s == nil {
		return
	}
	s.ClearCodeSelections(-1)
	s.CodeLine = -1
	s.CodeLang = ""
	s.EditLangLine = -1
	s.EditLangDraft = ""
	s.Rev++
}

// HasActiveSubEditor 判断当前是否有子块编辑器（代码块 / 表格单元格 / 公式 / Alert / Mermaid 源码）处于激活编辑态。
func (s *InteractiveState) HasActiveSubEditor() bool {
	if s == nil {
		return false
	}
	if s.CodeLine >= 0 || s.EditLangLine >= 0 || s.TableLine >= 0 || s.MathLine >= 0 || s.AlertLine >= 0 || s.QuoteLine >= 0 || s.DetailsLine >= 0 {
		return true
	}
	for _, open := range s.MermaidEditLines {
		if open {
			return true
		}
	}
	return false
}

// HasPendingSubEditorFocus 判断是否有子块编辑器刚刚被点击并正在等待本帧交接键盘焦点。
func (s *InteractiveState) HasPendingSubEditorFocus() bool {
	if s == nil {
		return false
	}
	if s.CellNeedFocus || s.MathNeedFocus || s.AlertNeedFocus || s.QuoteNeedFocus || s.DetailsNeedFocus {
		return true
	}
	for _, sess := range s.CodeSessions {
		if sess != nil && sess.NeedFocus {
			return true
		}
	}
	return false
}

// FocusCodeBlock 激活指定行代码块的编辑态，关闭其他子块编辑器并请求焦点移交。
func (s *InteractiveState) FocusCodeBlock(line int, lang string) {
	if s == nil {
		return
	}
	if s.MathLine >= 0 {
		s.MathLine = -1
		s.MathDraft = ""
		s.MathEditor = nil
		s.MathNeedFocus = false
	}
	if s.TableLine >= 0 {
		s.CloseTableEditor()
	}
	if s.AlertLine >= 0 {
		s.CloseAlertEditor()
	}
	if s.QuoteLine >= 0 {
		s.CloseQuoteEditor()
	}
	if s.DetailsLine >= 0 {
		s.CloseDetailsEditor()
	}
	for ln, sess := range s.CodeSessions {
		if sess != nil && ln != line {
			sess.NeedFocus = false
		}
	}
	s.ClearCodeSelections(line)
	s.CodeLine = line
	s.CodeLang = lang
	s.EditLangLine = -1
	if sess := s.CodeSessions[line]; sess != nil {
		sess.NeedFocus = true
	}
	s.Rev++
}

// RemoveCodeSession 移除被删除代码块的会话缓存。
func (s *InteractiveState) RemoveCodeSession(line int) {
	if s == nil {
		return
	}
	delete(s.CodeSessions, line)
	if s.CodeLine == line {
		s.CodeLine = -1
		s.CodeLang = ""
	}
	if s.EditLangLine == line {
		s.EditLangLine = -1
		s.EditLangDraft = ""
	}
	s.Rev++
}

// SelectTableCell 选中表格内的某个表头或数据单元格以进行原地可视化编辑。
func (s *InteractiveState) SelectTableCell(tableLine, row, col int, initialText string) {
	if s == nil {
		return
	}
	s.MathLine = -1
	s.MathDraft = ""
	s.CodeLine = -1
	s.EditLangLine = -1
	s.CloseDetailsEditor()
	s.ClearCodeSelections(-1)
	s.TableLine = tableLine
	s.TableRow = row
	s.TableCol = col
	s.CloseAlertEditor()
	s.CloseQuoteEditor()
	s.TableSelKind = ""
	s.TableSelIndex = -1
	s.TableMenuOpen = false
	s.TableMenuKind = ""
	s.TableMenuIndex = -1
	s.CellDraft = initialText
	editable := cellMarkdownToEditable(initialText)
	buf := editor.NewBuffer(editable)
	buf.SetLanguage(editor.LanguageFor("cell.md"))
	ph := i18n.T("输入内容…", "Enter text…")
	if row == -1 {
		ph = i18n.T("列名", "Column")
	}
	s.CellEditor = &editor.State{
		Buffer:         buf,
		FitContent:     true,
		SoftWrap:       true,
		LineNumbers:    editor.LineNumbersOff,
		NoIndentGuides: true,
		NoFolding:      true,
		NoActiveLine:   true,
		NoScrollbars:   true,
		Placeholder:    ph,
	}
	s.CellEditor.Select(buf.Len(), buf.Len())
	s.CellEditorSyncVer = buf.Version()
	s.CellDecVer = 0
	s.CellDecAnchor = -1
	s.CellDecHead = -1
	usePop := cellHasInlineMath(initialText)
	s.CellUsePopover = usePop
	s.TableCellPopoverOpen = usePop
	s.CellNeedFocus = true
	s.CellCodeBgs = nil
	s.CellEditorBounds = ui.Rect{}
	s.CellFormatBarRect = ui.Rect{}
	s.CellFormatBarActive = false
	s.cellFit.resetEdit()
	s.Rev++
}

// SelectTableAxis 选中整行或整列并打开对应的上下文操作菜单。
func (s *InteractiveState) SelectTableAxis(tableLine int, kind string, idx int) {
	if s == nil {
		return
	}
	s.MathLine = -1
	s.MathDraft = ""
	s.CodeLine = -1
	s.EditLangLine = -1
	s.CloseDetailsEditor()
	s.ClearCodeSelections(-1)
	s.TableLine = tableLine
	s.CloseAlertEditor()
	s.CloseQuoteEditor()
	if kind == "col" {
		s.TableRow = -1
		s.TableCol = idx
	} else {
		s.TableRow = idx
		s.TableCol = 0
	}
	s.CellDraft = ""
	s.CellEditor = nil
	s.CellEditorSyncVer = 0
	s.CellDecVer = 0
	s.CellDecAnchor = -1
	s.CellDecHead = -1
	s.CellNeedFocus = false
	s.CellCodeBgs = nil
	s.CellEditorBounds = ui.Rect{}
	s.CellFormatBarRect = ui.Rect{}
	s.CellFormatBarActive = false
	s.CellUsePopover = false
	s.TableCellPopoverOpen = false
	s.TableSelKind = kind
	s.TableSelIndex = idx
	s.TableMenuOpen = true
	s.TableMenuKind = kind
	s.TableMenuIndex = idx
	s.Rev++
}

// CloseTableEditor 退出当前表格单元格编辑态。
func (s *InteractiveState) CloseTableEditor() {
	if s == nil || s.TableLine < 0 {
		return
	}
	s.TableLine = -1
	s.TableRow = -2
	s.TableCol = -1
	s.TableSelKind = ""
	s.TableSelIndex = -1
	s.TableMenuOpen = false
	s.TableMenuKind = ""
	s.TableMenuIndex = -1
	s.CellDraft = ""
	s.CellEditor = nil
	s.CellEditorSyncVer = 0
	s.CellDecVer = 0
	s.CellDecAnchor = -1
	s.CellDecHead = -1
	s.CellNeedFocus = false
	s.CellCodeBgs = nil
	s.CellEditorBounds = ui.Rect{}
	s.CellFormatBarRect = ui.Rect{}
	s.CellFormatBarActive = false
	s.CellUsePopover = false
	s.TableCellPopoverOpen = false
	s.cellFit.resetEdit()
	s.Rev++
}

// TrimMemory releases idle embedded code-editor sessions, cached table measurement slices,
// and closed lightbox image references while preserving active sessions and user layouts.
func (s *InteractiveState) TrimMemory() {
	if s == nil {
		return
	}
	for line := range s.CodeSessions {
		if line != s.CodeLine && line != s.EditLangLine {
			delete(s.CodeSessions, line)
		}
	}
	if !s.LightboxOpen {
		s.LightboxSrc = nil
	}
	for _, tl := range s.TableLayouts {
		if tl != nil {
			tl.autoRawWidths = nil
			tl.autoFitWidths = nil
			tl.autoSig = ""
		}
	}
}
