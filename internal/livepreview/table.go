package livepreview

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/themes"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// TableAlign 表示 GFM 表格列对齐方式。
type TableAlign uint8

const (
	AlignLeft TableAlign = iota
	AlignCenter
	AlignRight
)

// TableData 是解析后的可交互 GFM 表格结构。
type TableData struct {
	Headers []string
	Aligns  []TableAlign
	Rows    [][]string
}

// cellMarkdownToEditable 将 GFM 表格单元格中的 <br> 换行标签还原为编辑态换行符 \n。
func cellMarkdownToEditable(s string) string {
	r := strings.NewReplacer("<br/>", "\n", "<br />", "\n", "<br>", "\n", "<BR/>", "\n", "<BR />", "\n", "<BR>", "\n")
	return r.Replace(s)
}

// editableToCellMarkdown 将多行单元格编辑内容中的换行符编码为 GFM 合法的 <br> 标签，避免破坏 Markdown 表格行结构。
func editableToCellMarkdown(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.ReplaceAll(s, "\n", "<br>")
}

// splitCellVisualLines 将单元格文本按 <br> 拆分为多行以便阅读态逐行完整显示。
func splitCellVisualLines(s string) []string {
	norm := cellMarkdownToEditable(s)
	return strings.Split(norm, "\n")
}

// ParseTable 将连续的 GFM 表格行解析为结构化 TableData。
func ParseTable(lines []string) TableData {
	if len(lines) < 2 {
		return TableData{}
	}
	headers := splitTableRow(lines[0])
	delimCells := splitTableRow(lines[1])
	cols := max(len(headers), len(delimCells))
	if cols == 0 {
		return TableData{}
	}

	headers = padRow(headers, cols)
	aligns := make([]TableAlign, cols)
	for j := 0; j < cols; j++ {
		if j < len(delimCells) {
			aligns[j] = parseAlignCell(delimCells[j])
		}
	}

	rows := make([][]string, 0, max(0, len(lines)-2))
	for i := 2; i < len(lines); i++ {
		cells := padRow(splitTableRow(lines[i]), cols)
		rows = append(rows, cells)
	}
	return TableData{
		Headers: headers,
		Aligns:  aligns,
		Rows:    rows,
	}
}

// FormatTable 将 TableData 格式化为干净、标准的 GFM Markdown 表格文本。
func FormatTable(td TableData) string {
	cols := len(td.Headers)
	if cols == 0 {
		return ""
	}
	var sb strings.Builder
	writeRow := func(cells []string) {
		sb.WriteString("|")
		for j := 0; j < cols; j++ {
			val := ""
			if j < len(cells) {
				val = editableToCellMarkdown(cells[j])
				val = strings.ReplaceAll(strings.TrimSpace(val), "|", `\|`)
			}
			sb.WriteString(" ")
			sb.WriteString(val)
			sb.WriteString(" |")
		}
	}
	writeRow(td.Headers)
	sb.WriteByte('\n')

	sb.WriteString("|")
	for j := 0; j < cols; j++ {
		a := AlignLeft
		if j < len(td.Aligns) {
			a = td.Aligns[j]
		}
		switch a {
		case AlignCenter:
			sb.WriteString(" :---: |")
		case AlignRight:
			sb.WriteString(" ---: |")
		default:
			sb.WriteString(" :--- |")
		}
	}

	for _, r := range td.Rows {
		sb.WriteByte('\n')
		writeRow(r)
	}
	return sb.String()
}

// NewTableMarkdown 快速生成指定行列数的标准 GFM 表格 Markdown（含表头）。
func NewTableMarkdown(dataRows, cols int) string {
	if cols < 1 {
		cols = 3
	}
	if dataRows < 1 {
		dataRows = 2
	}
	td := TableData{
		Headers: make([]string, cols),
		Aligns:  make([]TableAlign, cols),
		Rows:    make([][]string, dataRows),
	}
	for j := 0; j < cols; j++ {
		td.Headers[j] = i18n.Tf("列 %d", "Col %d", j+1)
	}
	for i := 0; i < dataRows; i++ {
		row := make([]string, cols)
		for j := 0; j < cols; j++ {
			row[j] = i18n.T("内容", "Cell")
		}
		td.Rows[i] = row
	}
	return FormatTable(td)
}

// AddRow 在表格末尾新增一行。
func (td *TableData) AddRow() {
	td.InsertRowAfter(len(td.Rows) - 1)
}

// InsertRowBefore 在指定数据行之前插入一个新空行（idx <= 0 时插入到首行）。
func (td *TableData) InsertRowBefore(idx int) {
	if idx < 0 {
		idx = 0
	}
	td.InsertRowAfter(idx - 1)
}

// InsertRowAfter 在指定数据行之后插入一个新空行（idx < 0 时插入到首行）。
func (td *TableData) InsertRowAfter(idx int) {
	cols := len(td.Headers)
	if cols == 0 {
		return
	}
	row := make([]string, cols)
	pos := idx + 1
	if pos < 0 {
		pos = 0
	}
	if pos >= len(td.Rows) {
		td.Rows = append(td.Rows, row)
		return
	}
	td.Rows = append(td.Rows, nil)
	copy(td.Rows[pos+1:], td.Rows[pos:])
	td.Rows[pos] = row
}

// DeleteRow 删除表格最后一行。
func (td *TableData) DeleteRow() {
	td.DeleteRowAt(len(td.Rows) - 1)
}

// DeleteRowAt 删除指定索引的数据行。
func (td *TableData) DeleteRowAt(idx int) {
	if len(td.Rows) == 0 {
		return
	}
	if idx < 0 || idx >= len(td.Rows) {
		idx = len(td.Rows) - 1
	}
	td.Rows = append(td.Rows[:idx], td.Rows[idx+1:]...)
}

// AddCol 在表格右侧新增一列。
func (td *TableData) AddCol() {
	td.InsertColAfter(len(td.Headers) - 1)
}

// InsertColAt 在指定列索引位置插入新列（允许指定初始表头，空字符串供用户直接键入列名）。
func (td *TableData) InsertColAt(pos int, header string) {
	if pos < 0 {
		pos = 0
	}
	if pos > len(td.Headers) {
		pos = len(td.Headers)
	}
	td.Headers = insertStringAt(td.Headers, pos, header)
	td.Aligns = insertAlignAt(td.Aligns, pos, AlignLeft)
	for i := range td.Rows {
		td.Rows[i] = insertStringAt(td.Rows[i], pos, "")
	}
}

// InsertColBefore 在指定列左侧插入新列。
func (td *TableData) InsertColBefore(col int) {
	if col < 0 {
		col = 0
	}
	td.InsertColAt(col, "")
}

// InsertColAfter 在指定列之后插入新列。
func (td *TableData) InsertColAfter(col int) {
	pos := col + 1
	if pos < 0 || pos > len(td.Headers) {
		pos = len(td.Headers)
	}
	label := i18n.Tf("列 %d", "Col %d", len(td.Headers)+1)
	td.InsertColAt(pos, label)
}

// SortByCol 按指定列内容对数据行稳定排序。
func (td *TableData) SortByCol(col int, asc bool) {
	if col < 0 || col >= len(td.Headers) || len(td.Rows) <= 1 {
		return
	}
	sort.SliceStable(td.Rows, func(i, j int) bool {
		a, b := "", ""
		if col < len(td.Rows[i]) {
			a = strings.ToLower(strings.TrimSpace(td.Rows[i][col]))
		}
		if col < len(td.Rows[j]) {
			b = strings.ToLower(strings.TrimSpace(td.Rows[j][col]))
		}
		if asc {
			return a < b
		}
		return a > b
	})
}

// FormatTableAligned 将 TableData 格式化为按列宽对齐的标准 GFM Markdown 表格源码。
func FormatTableAligned(td TableData) string {
	cols := len(td.Headers)
	if cols == 0 {
		return ""
	}
	displayWidth := func(s string) int {
		w := 0
		for _, r := range s {
			if r >= 0x1100 && ((r <= 0x115f) || (r >= 0x2e80 && r <= 0xa4cf) || (r >= 0xac00 && r <= 0xd7a3) || (r >= 0xf900 && r <= 0xfaff) || (r >= 0xfe10 && r <= 0xfe6f) || (r >= 0xff00 && r <= 0xff60)) {
				w += 2
			} else if utf8.RuneLen(r) > 0 {
				w++
			}
		}
		return w
	}
	clean := func(s string) string {
		s = editableToCellMarkdown(s)
		return strings.ReplaceAll(strings.TrimSpace(s), "|", `\|`)
	}
	widths := make([]int, cols)
	for j := 0; j < cols; j++ {
		widths[j] = max(3, displayWidth(clean(td.Headers[j])))
	}
	for _, row := range td.Rows {
		for j := 0; j < cols && j < len(row); j++ {
			if w := displayWidth(clean(row[j])); w > widths[j] {
				widths[j] = w
			}
		}
	}
	var sb strings.Builder
	writeRow := func(cells []string) {
		sb.WriteByte('|')
		for j := 0; j < cols; j++ {
			val := ""
			if j < len(cells) {
				val = clean(cells[j])
			}
			pad := max(0, widths[j]-displayWidth(val))
			sb.WriteByte(' ')
			sb.WriteString(val)
			sb.WriteString(strings.Repeat(" ", pad))
			sb.WriteString(" |")
		}
	}
	writeRow(td.Headers)
	sb.WriteByte('\n')
	sb.WriteByte('|')
	for j := 0; j < cols; j++ {
		a := AlignLeft
		if j < len(td.Aligns) {
			a = td.Aligns[j]
		}
		w := widths[j]
		sb.WriteByte(' ')
		switch a {
		case AlignCenter:
			sb.WriteByte(':')
			sb.WriteString(strings.Repeat("-", max(1, w-2)))
			sb.WriteByte(':')
		case AlignRight:
			sb.WriteString(strings.Repeat("-", max(1, w-1)))
			sb.WriteByte(':')
		default:
			sb.WriteByte(':')
			sb.WriteString(strings.Repeat("-", max(1, w-1)))
		}
		sb.WriteString(" |")
	}
	for _, r := range td.Rows {
		sb.WriteByte('\n')
		writeRow(r)
	}
	return sb.String()
}

// DeleteCol 删除表格最右侧一列（至少保留 1 列）。
func (td *TableData) DeleteCol() {
	td.DeleteColAt(len(td.Headers) - 1)
}

// DeleteColAt 删除指定索引的列（至少保留 1 列）。
func (td *TableData) DeleteColAt(col int) {
	if len(td.Headers) <= 1 {
		return
	}
	if col < 0 || col >= len(td.Headers) {
		col = len(td.Headers) - 1
	}
	td.Headers = append(td.Headers[:col], td.Headers[col+1:]...)
	if col < len(td.Aligns) {
		td.Aligns = append(td.Aligns[:col], td.Aligns[col+1:]...)
	}
	for i := range td.Rows {
		if col < len(td.Rows[i]) {
			td.Rows[i] = append(td.Rows[i][:col], td.Rows[i][col+1:]...)
		}
	}
}

// SetCell 更新表头（row == -1）或数据行（row >= 0）的指定单元格内容。
func (td *TableData) SetCell(row, col int, val string) {
	if col < 0 || col >= len(td.Headers) {
		return
	}
	if row == -1 {
		td.Headers[col] = val
		return
	}
	if row >= 0 && row < len(td.Rows) && col < len(td.Rows[row]) {
		td.Rows[row][col] = val
	}
}

// SetColAlign 设置指定列的对齐方式。
func (td *TableData) SetColAlign(col int, a TableAlign) {
	if col < 0 || col >= len(td.Aligns) {
		return
	}
	td.Aligns[col] = a
}

// CycleColAlign 循环切换指定列的对齐方式：左 -> 居中 -> 右 -> 左。
func (td *TableData) CycleColAlign(col int) {
	if col < 0 || col >= len(td.Aligns) {
		return
	}
	td.Aligns[col] = (td.Aligns[col] + 1) % 3
}

// SetAllAlign 将所有列统一设置为指定对齐方式。
func (td *TableData) SetAllAlign(a TableAlign) {
	for i := range td.Aligns {
		td.Aligns[i] = a
	}
}

func insertStringAt(s []string, idx int, v string) []string {
	if idx >= len(s) {
		return append(s, v)
	}
	s = append(s, "")
	copy(s[idx+1:], s[idx:])
	s[idx] = v
	return s
}

func insertAlignAt(s []TableAlign, idx int, v TableAlign) []TableAlign {
	if idx >= len(s) {
		return append(s, v)
	}
	s = append(s, AlignLeft)
	copy(s[idx+1:], s[idx:])
	s[idx] = v
	return s
}

func splitTableRow(line string) []string {
	trimmed := strings.TrimSpace(strings.TrimRight(line, "\r"))
	trimmed = strings.TrimPrefix(trimmed, "|")
	trimmed = strings.TrimSuffix(trimmed, "|")
	parts := strings.Split(trimmed, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

// locateTableCellSpan 计算表格源码行中第 colIdx 个单元格去除首尾空白后的精确字节区间 [startCol, endCol]。
func locateTableCellSpan(rawLine string, colIdx int) (int, int, bool) {
	if colIdx < 0 {
		return 0, 0, false
	}
	lo := 0
	hi := len(rawLine)
	for lo < hi && (rawLine[lo] == ' ' || rawLine[lo] == '\t') {
		lo++
	}
	for hi > lo && (rawLine[hi-1] == ' ' || rawLine[hi-1] == '\t' || rawLine[hi-1] == '\r') {
		hi--
	}
	if lo < hi && rawLine[lo] == '|' {
		lo++
	}
	if hi > lo && rawLine[hi-1] == '|' {
		hi--
	}
	curCol := 0
	segStart := lo
	for i := lo; i <= hi; i++ {
		if i == hi || rawLine[i] == '|' {
			if curCol == colIdx {
				cs, ce := segStart, i
				for cs < ce && (rawLine[cs] == ' ' || rawLine[cs] == '\t') {
					cs++
				}
				for ce > cs && (rawLine[ce-1] == ' ' || rawLine[ce-1] == '\t') {
					ce--
				}
				return cs, ce, true
			}
			curCol++
			segStart = i + 1
		}
	}
	return 0, 0, false
}

func padRow(cells []string, cols int) []string {
	out := make([]string, cols)
	for j := 0; j < cols && j < len(cells); j++ {
		out[j] = cells[j]
	}
	return out
}

func parseAlignCell(cell string) TableAlign {
	s := strings.TrimSpace(cell)
	left := strings.HasPrefix(s, ":")
	right := strings.HasSuffix(s, ":")
	switch {
	case left && right:
		return AlignCenter
	case right:
		return AlignRight
	default:
		return AlignLeft
	}
}

func alignToUI(a TableAlign) ui.Align {
	switch a {
	case AlignCenter:
		return ui.Center
	case AlignRight:
		return ui.End
	default:
		return ui.Start
	}
}


// tableBlock 构建极简现代风可视化 Markdown 表格编辑器：
//   - 阅读态极轻：仅保留横向细线与柔和表头底色，去除厚重外框、常驻竖线与灰色加号条；
//   - 编辑态浮现图标化浮动工具栏（对齐 / 插入 / 删除 / 更多 / 维度计数），危险操作仅悬停变红；
//   - 支持悬停呼出行/列选择手柄与上下文弹出菜单（整行/整列高亮、对齐、插入、排序、重置尺寸、删除）；
//   - 全列边框（含最右侧外边）与全行底边均支持鼠标拖拽自由拉伸列宽与行高，拖拽时跨全表显示强调导引线与实时像素读数，双击恢复默认尺寸；
//   - 边缘 "+" 仅在悬停/聚焦时以细线 + 圆形加号轻柔浮现，新增行/列后自动聚焦新首格/新表头，即点即写；
//   - 单元格完整渲染行内 Markdown 与 <br> 多行折行编辑，支持 Tab / Enter / Shift+Enter / Ctrl+Enter / Esc 流畅导航。
func tableBlock(st *editor.State, first, last int, fontFamily string, baseSize float32, spec themes.Spec, uiState *InteractiveState, onModify func(), onOpenLink func(string), findMatches []FindMatch) editor.Block {
	b := st.Buffer
	lines := make([]string, 0, last-first+1)
	for i := first; i <= last; i++ {
		lines = append(lines, b.Line(i))
	}
	td := ParseTable(lines)

	cellFont := baseSize * 0.91
	if cellFont < 12.5 {
		cellFont = 12.5
	}
	isActive := uiState != nil && uiState.TableLine == first
	var lay *TableLayout
	if uiState != nil {
		lay = uiState.EnsureTableLayout(first, len(td.Headers))
	}
	estHeight := float32(48) // 上下边距 + 列手柄条 + 底部 "+" 区域
	headerH := float32(38)
	if lay != nil && lay.RowHeights[-1] > headerH {
		headerH = lay.RowHeights[-1]
	}
	estHeight += headerH + 7
	if len(td.Rows) == 0 {
		estHeight += 36
	} else {
		for rIdx := range td.Rows {
			rh := float32(38)
			if lay != nil && lay.RowHeights[rIdx] > rh {
				rh = lay.RowHeights[rIdx]
			}
			estHeight += rh + 7
		}
	}
	if isActive {
		estHeight += 60 // 浮动图标工具栏 + 底部快捷键提示条
	}

	return editor.Block{
		Line:        first,
		Height:      estHeight,
		Interactive: true,
		Label:       i18n.T("可视化表格", "Visual Table"),
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			t := c.Theme()

			// 若弹出菜单被外部点击或 Esc 自动关闭，同步清理整行/整列选中状态
			if uiState != nil && uiState.TableLine == blk.Line && !uiState.TableMenuOpen && uiState.TableMenuKind != "" {
				uiState.TableMenuKind = ""
				uiState.TableMenuIndex = -1
				uiState.TableSelKind = ""
				uiState.TableSelIndex = -1
			}

			locateTable := func() (startLine, endLine int, cur TableData, ok bool) {
				buf := st.Buffer
				startLine = blk.Line
				if startLine < 0 || startLine+1 >= buf.LineCount() {
					return 0, 0, TableData{}, false
				}
				if !strings.HasPrefix(strings.TrimSpace(buf.Line(startLine)), "|") || !isTableDelimiter(buf.Line(startLine+1)) {
					return 0, 0, TableData{}, false
				}
				endLine = startLine + 1
				for endLine+1 < buf.LineCount() && strings.HasPrefix(strings.TrimSpace(buf.Line(endLine+1)), "|") {
					endLine++
				}
				liveLines := make([]string, 0, endLine-startLine+1)
				for i := startLine; i <= endLine; i++ {
					liveLines = append(liveLines, buf.Line(i))
				}
				cur = ParseTable(liveLines)
				if len(cur.Headers) == 0 {
					return 0, 0, TableData{}, false
				}
				return startLine, endLine, cur, true
			}

			writeTableText := func(startLine, endLine int, formatted string) {
				buf := st.Buffer
				startOff := buf.Offset(editor.Pos{Line: startLine, Col: 0})
				endOff := buf.Offset(editor.Pos{Line: endLine, Col: len(buf.Line(endLine))})
				// 保留 startLine 行首首个字节（通常是 '|'），避免 mygo editor.moveBlocks(biasRight)
				// 把块锚点推至结束行导致 setBlocks 更换 block.id、卸载单元格编辑器并丢失焦点。
				if len(formatted) > 0 && startOff < endOff && buf.Slice(startOff, startOff+1) == formatted[:1] {
					buf.Edit(editor.Edit{Start: startOff + 1, End: endOff, Text: formatted[1:]})
				} else {
					buf.Edit(editor.Edit{Start: startOff, End: endOff, Text: formatted})
				}
				if onModify != nil {
					onModify()
				}
			}

			mutateTable := func(fn func(*TableData)) {
				startLine, endLine, cur, ok := locateTable()
				if !ok {
					return
				}
				fn(&cur)
				writeTableText(startLine, endLine, FormatTable(cur))
			}

			formatAlignedTable := func() {
				startLine, endLine, cur, ok := locateTable()
				if !ok {
					return
				}
				writeTableText(startLine, endLine, FormatTableAligned(cur))
			}

			deleteWholeTable := func() {
				startLine, endLine, _, ok := locateTable()
				if !ok {
					return
				}
				buf := st.Buffer
				startOff, endOff := linesByteRange(buf, startLine, endLine)
				buf.Edit(editor.Edit{Start: startOff, End: endOff, Text: ""})
				if uiState != nil {
					uiState.CloseTableEditor()
				}
				if onModify != nil {
					onModify()
				}
			}

			isTableActive := uiState != nil && uiState.TableLine == blk.Line
			isTableDragging := uiState != nil && uiState.DragTableLine == blk.Line
			activeRow := -2
			activeCol := -1
			selKind := ""
			selIdx := -1
			if isTableActive {
				activeRow = uiState.TableRow
				activeCol = uiState.TableCol
				selKind = uiState.TableSelKind
				selIdx = uiState.TableSelIndex
			}

			var liveLay *TableLayout
			if uiState != nil {
				liveLay = uiState.EnsureTableLayout(blk.Line, len(td.Headers))
			}

			// 统一极简设计色板（自动适配当前主题的亮/暗纸面与表头/斑马纹配色）
			line := t.Border.Alpha(0.78)
			lineStrong := t.Border
			headerBg := spec.TableHeaderBg
			if headerBg.A == 0 {
				headerBg = t.Surface
			}
			stripeBg := spec.TableStripeBg
			popBg := t.Background
			hoverBg := ui.RGBA(15, 23, 42, 0.05)
			shadowCol := ui.RGBA(15, 23, 42, 0.08)
			if t.Dark {
				popBg = t.Surface
				hoverBg = ui.RGBA(255, 255, 255, 0.06)
				shadowCol = ui.RGBA(0, 0, 0, 0.42)
			}
			accentSoft := t.Accent.Alpha(0.11)
			accentCross := t.Accent.Alpha(0.038)
			accentCrossHdr := t.Accent.Alpha(0.075)
			accentBorder := t.Accent.Alpha(0.68)
			dangerSoft := t.Danger.Alpha(0.11)
			faintText := t.TextMuted.Alpha(0.68)

			codeCol := spec.TokInline
			if codeCol.A == 0 {
				codeCol = t.Accent
			}
			codeBg := spec.InlineCodeBg
			if codeBg.A == 0 {
				codeBg = codeCol.Alpha(0.11)
			}

			isCopied := uiState != nil && uiState.TableCopiedLine == blk.Line && c.Now().Before(uiState.TableCopiedUntil)
			if isCopied {
				c.AnimationFrame()
			}

			// 操作封装：同步 TableData 与 TableLayout 尺寸映射
			doInsertRowAbove := func(row int) {
				target := max(0, row)
				mutateTable(func(d *TableData) { d.InsertRowBefore(target) })
				if liveLay != nil {
					liveLay.InsertRow(target)
				}
				if uiState != nil {
					uiState.SelectTableCell(blk.Line, target, max(0, activeCol), "")
				}
			}
			doInsertRowBelow := func(row int) {
				target := row
				if target < -1 {
					target = len(td.Rows) - 1
				}
				newPos := max(0, target+1)
				mutateTable(func(d *TableData) { d.InsertRowAfter(target) })
				if liveLay != nil {
					liveLay.InsertRow(newPos)
				}
				if uiState != nil {
					uiState.SelectTableCell(blk.Line, newPos, max(0, activeCol), "")
				}
			}
			doInsertColLeft := func(col int) {
				pos := max(0, col)
				mutateTable(func(d *TableData) { d.InsertColAt(pos, "") })
				if liveLay != nil {
					liveLay.InsertCol(pos)
				}
				if uiState != nil {
					uiState.SelectTableCell(blk.Line, -1, pos, "")
				}
			}
			doInsertColRight := func(col int) {
				pos := col + 1
				if col < 0 || pos > len(td.Headers) {
					pos = len(td.Headers)
				}
				mutateTable(func(d *TableData) { d.InsertColAt(pos, "") })
				if liveLay != nil {
					liveLay.InsertCol(pos)
				}
				if uiState != nil {
					uiState.SelectTableCell(blk.Line, -1, pos, "")
				}
			}
			doDeleteRow := func(row int) {
				if len(td.Rows) == 0 {
					return
				}
				target := row
				if target < 0 || target >= len(td.Rows) {
					target = len(td.Rows) - 1
				}
				mutateTable(func(d *TableData) { d.DeleteRowAt(target) })
				if liveLay != nil {
					liveLay.DeleteRow(target)
				}
				if uiState != nil {
					uiState.CloseTableEditor()
				}
			}
			doDeleteCol := func(col int) {
				if len(td.Headers) <= 1 {
					return
				}
				target := col
				if target < 0 || target >= len(td.Headers) {
					target = len(td.Headers) - 1
				}
				mutateTable(func(d *TableData) { d.DeleteColAt(target) })
				if liveLay != nil {
					liveLay.DeleteCol(target)
				}
				if uiState != nil {
					uiState.CloseTableEditor()
				}
			}
			doApplyAlign := func(col int, a TableAlign) {
				if col >= 0 && col < len(td.Headers) {
					mutateTable(func(d *TableData) { d.SetColAlign(col, a) })
				} else {
					mutateTable(func(d *TableData) { d.SetAllAlign(a) })
				}
			}
			doSortCol := func(col int) {
				if col < 0 || col >= len(td.Headers) {
					return
				}
				mutateTable(func(d *TableData) { d.SortByCol(col, true) })
				if uiState != nil {
					uiState.TableMenuOpen = false
					uiState.TableSelKind = ""
					uiState.TableSelIndex = -1
				}
			}
			doCopyMarkdown := func() {
				_, _, cur, ok := locateTable()
				if !ok {
					cur = td
				}
				c.WriteClipboard(FormatTableAligned(cur))
				if uiState != nil {
					uiState.TableCopiedLine = blk.Line
					uiState.TableCopiedUntil = c.Now().Add(1400 * time.Millisecond)
					uiState.TableMenuOpen = false
					c.AnimationFrame()
				}
			}

			// 弹出菜单通用项渲染器
			renderMenuItem := func(key, label string, ic *ui.SVG, danger bool) bool {
				item := ui.Row(c.Key(key)).FillWidth().Padding(5, 8).Gap(8).AlignItems(ui.Center).Radius(5).Cursor(ui.CursorPointer)
				fg := t.Text
				icCol := t.TextMuted
				if danger {
					fg = t.Danger
					icCol = t.Danger
				}
				if item.Hovered() {
					if danger {
						item.Background(dangerSoft)
					} else {
						item.Background(hoverBg)
					}
				}
				item.Children(func() {
					if ic != nil {
						ui.Icon(c, ic).FontSize(13.5).TextColor(icCol)
					}
					ui.Text(c, label).FontSize(12.5).TextColor(fg)
				})
				return item.Clicked()
			}

			const leftRailW = float32(18)

			e.Padding(8, 0).Children(func() {
				if isTableActive && c.Shortcut(0, ui.KeyEscape) {
					if uiState.TableMenuOpen {
						uiState.TableMenuOpen = false
						uiState.TableMenuKind = ""
						uiState.TableSelKind = ""
						uiState.TableSelIndex = -1
					} else {
						uiState.CloseTableEditor()
						uiState.NeedMainEditorFocus = true
					}
					return
				}

				tableWrap := ui.Column(c.Key(fmt.Sprintf("nt-wrap-%d", blk.Line))).FillWidth().Gap(4)
				tableHovered := tableWrap.Hovered()

				// 仅在未打开弹出菜单且未在拖拽时，点击表格外部自动退出编辑态
				if isTableActive && !uiState.TableMenuOpen && !isTableDragging && tableWrap.PressedOutside() {
					uiState.CloseTableEditor()
					isTableActive = false
					activeRow = -2
					activeCol = -1
					selKind = ""
					selIdx = -1
				}

				// 跨行共享列/行分割线悬停追踪（帧末根据本帧命中更新，保证整列/整行同步高亮）
				nextHoverColDiv := -1
				nextHoverRowDiv := -2
				nextHoverRow := -2
				nextHoverCol := -1

				tableWrap.Children(func() {
					// 1. 浮动图标工具栏（仅在编辑态呈现；非编辑态拖拽时以绝对定位浮标展示像素读数，避免推挤表格导致拖拽瞬间跳位）
					if isTableActive {
						ui.Row(c.Key(fmt.Sprintf("nt-bar-row-%d", blk.Line))).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Box(c).Width(leftRailW).Shrink(0)
							if isTableActive {
								ui.Row(c.Key(fmt.Sprintf("nt-bar-%d", blk.Line))).Padding(3, 4).Gap(1).AlignItems(ui.Center).Radius(8).
									Background(popBg).Border(1, line).Shadow(0, 4, 16, 0, shadowCol).Children(func() {
									iconBtn := func(key, tip string, ic *ui.SVG, active, danger bool) ui.Element {
										btn := ui.Button(c.Key(key), "").KeepFocus().Label(tip).Tooltip(tip).
											Width(26).Height(26).Padding(0).Radius(5).Border(0, ui.Transparent).
											AlignItems(ui.Center).Justify(ui.Center).Cursor(ui.CursorPointer)
										fg := t.TextMuted.Alpha(0.88)
										bg := ui.Transparent
										if active {
											bg = accentSoft
											fg = t.Accent
										} else if btn.Hovered() {
											if danger {
												bg = dangerSoft
												fg = t.Danger
											} else {
												bg = hoverBg
												fg = t.Text
											}
										}
										btn.Background(bg).TextColor(fg)
										btn.Children(func() {
											ui.Icon(c, ic).FontSize(14.5)
										})
										return btn
									}
									tbSep := func() {
										ui.Box(c).Width(1).Height(15).Margin(0, 3).Background(line)
									}

									curAl := AlignLeft
									alCol := activeCol
									if selKind == "col" && selIdx >= 0 {
										alCol = selIdx
									}
									if alCol >= 0 && alCol < len(td.Aligns) {
										curAl = td.Aligns[alCol]
									}
									if iconBtn("tb-al-l", i18n.T("左对齐", "Align Left"), icons.AlignLeft, curAl == AlignLeft, false).Clicked() {
										doApplyAlign(alCol, AlignLeft)
									}
									if iconBtn("tb-al-c", i18n.T("居中对齐", "Align Center"), icons.AlignCenter, curAl == AlignCenter, false).Clicked() {
										doApplyAlign(alCol, AlignCenter)
									}
									if iconBtn("tb-al-r", i18n.T("右对齐", "Align Right"), icons.AlignRight, curAl == AlignRight, false).Clicked() {
										doApplyAlign(alCol, AlignRight)
									}
									tbSep()

									if iconBtn("tb-row-above", i18n.T("上方插入行", "Insert Row Above"), icons.RowInsertAbove, false, false).Clicked() {
										target := max(0, activeRow)
										if selKind == "row" && selIdx >= 0 {
											target = selIdx
										}
										doInsertRowAbove(target)
									}
									if iconBtn("tb-row-below", i18n.T("下方插入行 (Ctrl+Enter)", "Insert Row Below (Ctrl+Enter)"), icons.RowInsertBelow, false, false).Clicked() {
										target := activeRow
										if selKind == "row" && selIdx >= 0 {
											target = selIdx
										}
										doInsertRowBelow(target)
									}
									if iconBtn("tb-col-left", i18n.T("左侧插入列", "Insert Column Left"), icons.ColInsertLeft, false, false).Clicked() {
										target := max(0, activeCol)
										if selKind == "col" && selIdx >= 0 {
											target = selIdx
										}
										doInsertColLeft(target)
									}
									if iconBtn("tb-col-right", i18n.T("右侧插入列", "Insert Column Right"), icons.ColInsertRight, false, false).Clicked() {
										target := activeCol
										if selKind == "col" && selIdx >= 0 {
											target = selIdx
										}
										doInsertColRight(target)
									}
									tbSep()

									if len(td.Rows) > 0 {
										if iconBtn("tb-del-row", i18n.T("删除行", "Delete Row"), icons.RowDelete, false, true).Clicked() {
											target := activeRow
											if selKind == "row" && selIdx >= 0 {
												target = selIdx
											}
											doDeleteRow(target)
											return
										}
									}
									if len(td.Headers) > 1 {
										if iconBtn("tb-del-col", i18n.T("删除列", "Delete Column"), icons.ColDelete, false, true).Clicked() {
											target := activeCol
											if selKind == "col" && selIdx >= 0 {
												target = selIdx
											}
											doDeleteCol(target)
											return
										}
									}
									tbSep()

									moreOpen := uiState.TableMenuOpen && uiState.TableMenuKind == "more"
									moreBtn := iconBtn("tb-more", i18n.T("更多操作", "More Actions"), icons.MoreHorizontal, moreOpen, false)
									if moreBtn.Clicked() {
										if moreOpen {
											uiState.TableMenuOpen = false
											uiState.TableMenuKind = ""
										} else {
											uiState.TableSelKind = ""
											uiState.TableSelIndex = -1
											uiState.TableMenuOpen = true
											uiState.TableMenuKind = "more"
											uiState.TableMenuIndex = -1
										}
									}
									if uiState.TableMenuOpen && uiState.TableMenuKind == "more" {
										ui.PopoverBase(c, moreBtn, &uiState.TableMenuOpen, func(panel ui.Element) {
											panel.MinWidth(168).Padding(4).Gap(1).Radius(9).
												Background(popBg).Border(1, line).Shadow(0, 8, 24, 0, shadowCol).Children(func() {
												sortCol := max(0, activeCol)
												if renderMenuItem("tm-sort", i18n.T("按当前列升序", "Sort Column Ascending"), icons.SortAsc, false) {
													doSortCol(sortCol)
												}
												if renderMenuItem("tm-fmt", i18n.T("格式化源码对齐", "Format Markdown Table"), icons.Table, false) {
													formatAlignedTable()
													uiState.TableMenuOpen = false
												}
												copyIc := icons.Copy
												copyLbl := i18n.T("复制为 Markdown", "Copy as Markdown")
												if isCopied {
													copyIc = icons.Check
													copyLbl = i18n.T("已复制 Markdown", "Copied Markdown")
												}
												if renderMenuItem("tm-copy", copyLbl, copyIc, false) {
													doCopyMarkdown()
												}
												if renderMenuItem("tm-reset-sz", i18n.T("重置列宽与行高", "Reset Column Widths & Row Heights"), icons.ResetSize, false) {
													if liveLay != nil {
														liveLay.Reset()
														uiState.Rev++
													}
													uiState.TableMenuOpen = false
												}
												ui.Box(c).FillWidth().Height(1).Margin(3, 4).Background(line)
												if renderMenuItem("tm-del-tbl", i18n.T("删除表格", "Delete Table"), icons.Trash, true) {
													uiState.TableMenuOpen = false
													deleteWholeTable()
												}
											})
										})
									}

									ui.Text(c, fmt.Sprintf("%d × %d", len(td.Rows)+1, len(td.Headers))).
										FontSize(11).TextColor(faintText).Padding(0, 6, 0, 4)
								})
							}

							// 拖拽列宽 / 行高时的实时像素读数胶囊
							if isTableDragging && uiState.DragLivePx > 0 {
								dimLbl := i18n.Tf("列宽 %dpx", "Width %dpx", uiState.DragLivePx)
								if uiState.DragKind == "row" {
									dimLbl = i18n.Tf("行高 %dpx", "Height %dpx", uiState.DragLivePx)
								}
								ui.Row(c).Padding(3, 8).Radius(6).Background(accentSoft).Border(1, t.Accent.Alpha(0.35)).Children(func() {
									ui.Text(c, dimLbl).FontSize(11).TextColor(t.Accent)
								})
							}
						})
					}

					// 2. 表格主体区域（左侧 18px 行手柄区 + 横向滚动极简表格 + 右侧悬停圆形 "+" 加列区）
					// 必须固定 Key，防止工具栏或悬浮读数浮标显隐时引起子元素索引漂移而中断拖拽按压态
					ui.Row(c.Key(fmt.Sprintf("nt-body-%d", blk.Line))).FillWidth().Gap(0).AlignItems(ui.Stretch).Children(func() {
						// 左侧行手柄轨道（与表头行及数据行精确垂直居中对齐）
						ui.Column(c.Key(fmt.Sprintf("nt-lrail-%d", blk.Line))).Width(leftRailW).Shrink(0).Children(func() {
							// 顶部列手柄条 + 顶横线 + 表头实测高度占位
							actualHdrH := headerH
							if liveLay != nil && liveLay.MeasuredRowH != nil && liveLay.MeasuredRowH[-1] > 20 {
								actualHdrH = liveLay.MeasuredRowH[-1]
							}
							ui.Box(c).FillWidth().Height(14 + 1 + actualHdrH + 7)

							// 每个数据行的左侧 6 点拖拽选择手柄
							for rIdx := range td.Rows {
								rh := float32(38)
								if liveLay != nil && liveLay.MeasuredRowH != nil && liveLay.MeasuredRowH[rIdx] > 20 {
									rh = liveLay.MeasuredRowH[rIdx]
								} else if liveLay != nil && liveLay.RowHeights[rIdx] > rh {
									rh = liveLay.RowHeights[rIdx]
								}
								rSelected := selKind == "row" && selIdx == rIdx
								rHovered := uiState != nil && uiState.HoverCellLine == blk.Line && uiState.HoverCellRow == rIdx
								rActive := isTableActive && selKind == "" && activeRow == rIdx
								rGripSlot := ui.Row(c.Key(fmt.Sprintf("trg-slot-%d-%d", blk.Line, rIdx))).
									FillWidth().Height(rh + 7).AlignItems(ui.Center).Justify(ui.Start)
								rGripSlot.Children(func() {
									gripBtn := ui.Button(c.Key(fmt.Sprintf("trg-%d-%d", blk.Line, rIdx)), "").
										KeepFocus().Label(i18n.Tf("选择第 %d 行", "Select Row %d", rIdx+1)).Tooltip(i18n.T("选择整行", "Select Row")).
										Width(13).Height(22).Padding(0).Radius(4).Cursor(ui.CursorPointer).
										AlignItems(ui.Center).Justify(ui.Center)
									showGrip := rSelected || rHovered || rActive || gripBtn.Hovered()
									if rSelected {
										gripBtn.Background(t.Accent).Border(1, t.Accent).TextColor(t.AccentText)
									} else if gripBtn.Hovered() {
										gripBtn.Background(popBg).Border(1, accentBorder).TextColor(t.Accent)
									} else if showGrip {
										gripBtn.Background(popBg).Border(1, line).TextColor(faintText)
									} else {
										gripBtn.Background(ui.Transparent).Border(0, ui.Transparent).TextColor(ui.Transparent)
									}
									gripBtn.Children(func() {
										if showGrip {
											ui.Icon(c, icons.GripDotsVertical).FontSize(11)
										}
									})
									if gripBtn.Clicked() && uiState != nil {
										if rSelected && uiState.TableMenuOpen {
											uiState.TableMenuOpen = false
											uiState.TableSelKind = ""
											uiState.TableSelIndex = -1
										} else {
											uiState.SelectTableAxis(blk.Line, "row", rIdx)
										}
									}
									if uiState != nil && uiState.TableLine == blk.Line &&
										uiState.TableMenuOpen && uiState.TableMenuKind == "row" && uiState.TableMenuIndex == rIdx {
										rowNum := rIdx
										ui.PopoverBase(c, gripBtn, &uiState.TableMenuOpen, func(panel ui.Element) {
											panel.AttachTo(gripBtn, ui.AnchorEnd, ui.AnchorStart).MarginStart(6).
												MinWidth(156).Padding(4).Gap(1).Radius(9).
												Background(popBg).Border(1, line).Shadow(0, 8, 24, 0, shadowCol).Children(func() {
												if renderMenuItem("rm-above", i18n.T("上方插入行", "Insert Row Above"), icons.RowInsertAbove, false) {
													doInsertRowAbove(rowNum)
												}
												if renderMenuItem("rm-below", i18n.T("下方插入行", "Insert Row Below"), icons.RowInsertBelow, false) {
													doInsertRowBelow(rowNum)
												}
												if liveLay != nil && liveLay.RowHeights[rowNum] > 0 {
													if renderMenuItem("rm-reset-h", i18n.T("重置行高", "Reset Row Height"), icons.ResetSize, false) {
														delete(liveLay.RowHeights, rowNum)
														uiState.TableMenuOpen = false
														uiState.TableSelKind = ""
														uiState.Rev++
													}
												}
												ui.Box(c).FillWidth().Height(1).Margin(3, 4).Background(line)
												if renderMenuItem("rm-del", i18n.T("删除行", "Delete Row"), icons.Trash, true) {
													doDeleteRow(rowNum)
												}
											})
										})
									}
								})
							}
						})

						// 中间表格区（支持超宽自动横向滚动）
						scrollHost := ui.ScrollHorizontal(c.Key(fmt.Sprintf("nt-hscroll-%d", blk.Line))).
							Grow(1).MinWidth(0).Scrollbars(true)
						availW := scrollHost.LayoutBounds().W
						if availW < 200 {
							availW = 660
						}
						minTableW := float32(len(td.Headers)) * 108
						targetTableW := max(availW, minTableW)
						if liveLay != nil && liveLay.TableWidth >= 180 {
							targetTableW = max(liveLay.TableWidth, float32(len(td.Headers))*64)
						}
						gridW := targetTableW

						colWeightAt := func(j int) float32 {
							if liveLay != nil && j >= 0 && j < len(liveLay.ColWeights) && liveLay.ColWeights[j] > 0.12 {
								return liveLay.ColWeights[j]
							}
							return 1.0
						}
						totalColWeight := func() float32 {
							sum := float32(0)
							for j := range td.Headers {
								sum += colWeightAt(j)
							}
							if sum <= 0 {
								return float32(max(1, len(td.Headers)))
							}
							return sum
						}

						showSubtleCols := isTableActive || tableHovered || isTableDragging

						scrollHost.Children(func() {
							tableBody := ui.Column(c.Key(fmt.Sprintf("nt-grid-%d", blk.Line))).Width(targetTableW).Shrink(0)
							tableBody.Children(func() {
								// 列手柄条（每列上方居中，仅悬停或选中时清晰显现）
								ui.Row(c.Key(fmt.Sprintf("nt-cgrip-bar-%d", blk.Line))).FillWidth().Height(14).AlignItems(ui.Center).Children(func() {
									for j := range td.Headers {
										colIdx := j
										cSelected := selKind == "col" && selIdx == colIdx
										cHovered := uiState != nil && uiState.HoverCellLine == blk.Line && uiState.HoverCellCol == colIdx
										cActive := isTableActive && selKind == "" && activeCol == colIdx
										slot := ui.Row(c.Key(fmt.Sprintf("tcg-slot-%d-%d", blk.Line, colIdx))).
											Grow(colWeightAt(colIdx)).Width(0).MinWidth(0).FillHeight().
											AlignItems(ui.Center).Justify(ui.Center)
										slot.Children(func() {
											gripBtn := ui.Button(c.Key(fmt.Sprintf("tcg-%d-%d", blk.Line, colIdx)), "").
												KeepFocus().Label(i18n.Tf("选择第 %d 列", "Select Column %d", colIdx+1)).Tooltip(i18n.T("选择整列", "Select Column")).
												Width(22).Height(13).Padding(0).Radius(4).Cursor(ui.CursorPointer).
												AlignItems(ui.Center).Justify(ui.Center)
											showGrip := cSelected || cHovered || cActive || gripBtn.Hovered()
											if cSelected {
												gripBtn.Background(t.Accent).Border(1, t.Accent).TextColor(t.AccentText)
											} else if gripBtn.Hovered() {
												gripBtn.Background(popBg).Border(1, accentBorder).TextColor(t.Accent)
											} else if showGrip {
												gripBtn.Background(popBg).Border(1, line).TextColor(faintText)
											} else {
												gripBtn.Background(ui.Transparent).Border(0, ui.Transparent).TextColor(ui.Transparent)
											}
											gripBtn.Children(func() {
												if showGrip {
													ui.Icon(c, icons.GripDots).FontSize(11)
												}
											})
											if gripBtn.Clicked() && uiState != nil {
												if cSelected && uiState.TableMenuOpen {
													uiState.TableMenuOpen = false
													uiState.TableSelKind = ""
													uiState.TableSelIndex = -1
												} else {
													uiState.SelectTableAxis(blk.Line, "col", colIdx)
												}
											}
											if uiState != nil && uiState.TableLine == blk.Line &&
												uiState.TableMenuOpen && uiState.TableMenuKind == "col" && uiState.TableMenuIndex == colIdx {
												cNum := colIdx
												ui.PopoverBase(c, gripBtn, &uiState.TableMenuOpen, func(panel ui.Element) {
													panel.MinWidth(168).Padding(4).Gap(1).Radius(9).
														Background(popBg).Border(1, line).Shadow(0, 8, 24, 0, shadowCol).Children(func() {
														ui.Text(c, i18n.T("对齐方式", "Alignment")).FontSize(10.5).TextColor(faintText).Padding(3, 8, 2, 8)
														curColAl := AlignLeft
														if cNum < len(td.Aligns) {
															curColAl = td.Aligns[cNum]
														}
														ui.Row(c).FillWidth().Gap(3).Padding(2, 4).Children(func() {
															alBtn := func(k string, ic *ui.SVG, a TableAlign, tip string) {
																b := ui.Button(c.Key(k), "").KeepFocus().Label(tip).Tooltip(tip).
																	Grow(1).Height(25).Padding(0).Radius(5).Border(0, ui.Transparent).
																	AlignItems(ui.Center).Justify(ui.Center).Cursor(ui.CursorPointer)
																if curColAl == a {
																	b.Background(accentSoft).TextColor(t.Accent)
																} else if b.Hovered() {
																	b.Background(hoverBg).TextColor(t.Text)
																} else {
																	b.Background(hoverBg.Alpha(0.6)).TextColor(t.TextMuted)
																}
																b.Children(func() { ui.Icon(c, ic).FontSize(14) })
																if b.Clicked() {
																	doApplyAlign(cNum, a)
																}
															}
															alBtn("cm-al-l", icons.AlignLeft, AlignLeft, i18n.T("左对齐", "Left"))
															alBtn("cm-al-c", icons.AlignCenter, AlignCenter, i18n.T("居中", "Center"))
															alBtn("cm-al-r", icons.AlignRight, AlignRight, i18n.T("右对齐", "Right"))
														})
														ui.Box(c).FillWidth().Height(1).Margin(3, 4).Background(line)
														if renderMenuItem("cm-left", i18n.T("左侧插入列", "Insert Column Left"), icons.ColInsertLeft, false) {
															doInsertColLeft(cNum)
														}
														if renderMenuItem("cm-right", i18n.T("右侧插入列", "Insert Column Right"), icons.ColInsertRight, false) {
															doInsertColRight(cNum)
														}
														if renderMenuItem("cm-sort", i18n.T("按此列升序", "Sort Column Ascending"), icons.SortAsc, false) {
															doSortCol(cNum)
														}
														if renderMenuItem("cm-reset-w", i18n.T("重置列宽", "Reset Column Width"), icons.ResetSize, false) {
															if liveLay != nil {
																for k := range liveLay.ColWeights {
																	liveLay.ColWeights[k] = 1.0
																}
																liveLay.TableWidth = 0
																uiState.Rev++
															}
															uiState.TableMenuOpen = false
															uiState.TableSelKind = ""
														}
														if len(td.Headers) > 1 {
															ui.Box(c).FillWidth().Height(1).Margin(3, 4).Background(line)
															if renderMenuItem("cm-del", i18n.T("删除列", "Delete Column"), icons.Trash, true) {
																doDeleteCol(cNum)
															}
														}
													})
												})
											}
										})
										// 对应列分隔线占位，保证列手柄居中对齐每列
										ui.Box(c).Width(8).Shrink(0)
									}
								})

								// 顶边横线（极简水平线条美学：仅保留横线，无厚重外框）
								ui.Box(c).FillWidth().Height(1).Background(lineStrong)

								// 列宽拖拽分隔线（基于 Dragged() 窗口坐标增量驱动，彻底消除分割线自身位移导致的坐标回弹问题）
								renderColDivider := func(rowKey string, colIdx int, isOuterRight bool, rowBg ui.Color) {
									divKey := fmt.Sprintf("tcd-%d-%s-%d", blk.Line, rowKey, colIdx)
									div := ui.Box(c.Key(divKey)).KeepFocus().
										Width(8).FillHeight().Shrink(0).Cursor(ui.CursorResizeColumn)
									if rowBg.A > 0 {
										div.Background(rowBg)
									}

									if uiState != nil && liveLay != nil {
										dx, _, held := div.Dragged()
										if div.DoubleClicked() {
											for i := range liveLay.ColWeights {
												liveLay.ColWeights[i] = 1.0
											}
											liveLay.TableWidth = 0
											uiState.DragTableLine = -1
											uiState.DragKind = ""
											uiState.DragHandleKey = ""
											uiState.DragAccum = 0
											uiState.DragLivePx = 0
											uiState.Rev++
										} else if held {
											if uiState.DragHandleKey != divKey {
												uiState.DragTableLine = blk.Line
												uiState.DragIndex = colIdx
												uiState.DragHandleKey = divKey
												uiState.DragAccum = 0
												uiState.DragTableW = gridW
												uiState.DragStartSumW = totalColWeight()
												if isOuterRight {
													uiState.DragKind = "col-end"
													uiState.DragStartA = liveLay.ColWeights[colIdx]
												} else {
													uiState.DragKind = "col"
													uiState.DragStartA = liveLay.ColWeights[colIdx]
													if colIdx+1 < len(liveLay.ColWeights) {
														uiState.DragStartB = liveLay.ColWeights[colIdx+1]
													}
												}
												uiState.DragLivePx = int(math.Round(float64(gridW * liveLay.ColWeights[colIdx] / max(float32(0.5), uiState.DragStartSumW))))
												isTableDragging = true
											}
											if dx != 0 {
												uiState.DragAccum += dx
												if !isOuterRight && uiState.DragKind == "col" && colIdx+1 < len(liveLay.ColWeights) {
													sumW := max(float32(0.5), uiState.DragStartSumW)
													tblW := max(float32(160), uiState.DragTableW)
													deltaWeight := uiState.DragAccum / tblW * sumW
													minW := max(float32(0.22), 64.0/tblW*sumW)
													pairSum := uiState.DragStartA + uiState.DragStartB
													if minW*2 > pairSum {
														minW = pairSum * 0.25
													}
													nextA := uiState.DragStartA + deltaWeight
													if nextA < minW {
														nextA = minW
													}
													if pairSum-nextA < minW {
														nextA = pairSum - minW
													}
													liveLay.ColWeights[colIdx] = nextA
													liveLay.ColWeights[colIdx+1] = pairSum - nextA
													uiState.DragLivePx = int(math.Round(float64(tblW * nextA / sumW)))
													c.AnimationFrame()
												} else if isOuterRight && uiState.DragKind == "col-end" && colIdx < len(liveLay.ColWeights) {
													W0 := max(float32(180), uiState.DragTableW)
													S0 := max(float32(0.5), uiState.DragStartSumW)
													oldLastPx := W0 * (uiState.DragStartA / S0)
													othersPx := W0 - oldLastPx
													nextLastPx := oldLastPx + uiState.DragAccum
													if nextLastPx < 64 {
														nextLastPx = 64
													}
													maxTotal := max(availW*2.4, float32(len(td.Headers))*340)
													W1 := othersPx + nextLastPx
													if W1 > maxTotal {
														W1 = maxTotal
														nextLastPx = W1 - othersPx
													}
													// 精确保持前几列像素宽度不变，仅拉伸/收缩最后一列
													nextLastWeight := uiState.DragStartA + S0*(W1-W0)/W0
													if nextLastWeight < 0.15 {
														nextLastWeight = 0.15
													}
													liveLay.ColWeights[colIdx] = nextLastWeight
													liveLay.TableWidth = W1
													uiState.DragLivePx = int(math.Round(float64(nextLastPx)))
													c.AnimationFrame()
												}
											}
										} else if uiState.DragHandleKey == divKey {
											uiState.DragTableLine = -1
											uiState.DragKind = ""
											uiState.DragHandleKey = ""
											uiState.DragAccum = 0
											uiState.DragLivePx = 0
											uiState.Rev++
										}
									}

									if div.Hovered() {
										nextHoverColDiv = colIdx
									}
									isDraggingThis := uiState != nil && uiState.DragTableLine == blk.Line &&
										((!isOuterRight && uiState.DragKind == "col" && uiState.DragIndex == colIdx) ||
											(isOuterRight && uiState.DragKind == "col-end" && uiState.DragIndex == colIdx))
									isHoveredAcross := uiState != nil && uiState.HoverColDivLine == blk.Line && uiState.HoverColDivIdx == colIdx

									lineCol := ui.Transparent
									lineW := float32(1)
									if isDraggingThis || isHoveredAcross || div.Hovered() {
										lineCol = t.Accent.Alpha(0.85)
										lineW = 2
									} else if !isOuterRight && showSubtleCols {
										lineCol = line.Alpha(0.85)
									}
									div.Draw(func(p *ui.Painter, r ui.Rect) {
										if lineCol.A == 0 {
											return
										}
										cx := r.X + (r.W-lineW)*0.5
										if isOuterRight {
											cx = r.X + r.W - lineW
										}
										p.Fill(ui.Rect{X: cx, Y: r.Y, W: lineW, H: r.H}, lineCol, 0)
									})
								}

								// 行高拖拽底边（表头及所有数据行（含末行）均支持上下拖拽拉伸与双击重置，基于 Dragged() 增量避免回弹）
								renderRowDivider := func(rowIdx int, rowEl ui.Element, strong bool) {
									rdivKey := fmt.Sprintf("trd-%d-%d", blk.Line, rowIdx)
									rdiv := ui.Box(c.Key(rdivKey)).KeepFocus().
										FillWidth().Height(7).Cursor(ui.CursorResizeRow)

									if uiState != nil && liveLay != nil {
										curH := rowEl.LayoutBounds().H
										if curH < 32 {
											curH = 38
										}
										_, dy, held := rdiv.Dragged()
										if rdiv.DoubleClicked() {
											delete(liveLay.RowHeights, rowIdx)
											uiState.DragTableLine = -1
											uiState.DragKind = ""
											uiState.DragHandleKey = ""
											uiState.DragAccum = 0
											uiState.DragLivePx = 0
											uiState.Rev++
										} else if held {
											if uiState.DragHandleKey != rdivKey {
												initH := liveLay.RowHeights[rowIdx]
												if initH < 32 {
													initH = curH
												}
												uiState.DragTableLine = blk.Line
												uiState.DragKind = "row"
												uiState.DragIndex = rowIdx
												uiState.DragHandleKey = rdivKey
												uiState.DragAccum = 0
												uiState.DragStartA = initH
												uiState.DragLivePx = int(math.Round(float64(initH)))
												isTableDragging = true
											}
											if dy != 0 {
												uiState.DragAccum += dy
												nextH := uiState.DragStartA + uiState.DragAccum
												if nextH < 32 {
													nextH = 32
												} else if nextH > 360 {
													nextH = 360
												}
												liveLay.RowHeights[rowIdx] = nextH
												uiState.DragLivePx = int(math.Round(float64(nextH)))
												c.AnimationFrame()
											}
										} else if uiState.DragHandleKey == rdivKey {
											uiState.DragTableLine = -1
											uiState.DragKind = ""
											uiState.DragHandleKey = ""
											uiState.DragAccum = 0
											uiState.DragLivePx = 0
											uiState.Rev++
										}
									}

									if rdiv.Hovered() {
										nextHoverRowDiv = rowIdx
									}
									isDraggingThis := uiState != nil && uiState.DragTableLine == blk.Line &&
										uiState.DragKind == "row" && uiState.DragIndex == rowIdx
									isHoveredThis := rdiv.Hovered() || (uiState != nil && uiState.HoverRowDivLine == blk.Line && uiState.HoverRowDivIdx == rowIdx)
									lineCol := line
									if strong {
										lineCol = lineStrong
									}
									lineH := float32(1)
									if isDraggingThis || isHoveredThis {
										lineCol = t.Accent.Alpha(0.85)
										lineH = 2
									}
									rdiv.Draw(func(p *ui.Painter, r ui.Rect) {
										cy := r.Y + (r.H-lineH)*0.5
										p.Fill(ui.Rect{X: r.X, Y: cy, W: r.W, H: lineH}, lineCol, 0)
									})
								}

								// 单元格渲染器
								renderCell := func(rowIdx, colIdx int, text string, isHeader bool) {
									al := AlignLeft
									if colIdx < len(td.Aligns) {
										al = td.Aligns[colIdx]
									}
									editing := uiState != nil && uiState.TableLine == blk.Line &&
										uiState.TableSelKind == "" &&
										uiState.TableRow == rowIdx && uiState.TableCol == colIdx
									isAxisSelected := isTableActive &&
										((selKind == "row" && rowIdx == selIdx) || (selKind == "col" && colIdx == selIdx))
									isCross := isTableActive && selKind == "" && !editing &&
										(rowIdx == activeRow || colIdx == activeCol)

									cellKey := fmt.Sprintf("tc-%d-%d-%d", blk.Line, rowIdx, colIdx)
									padV, padH := float32(9), float32(12)
									if editing {
										padV, padH = 7, 8
									}
									cellBox := ui.Row(c.Key(cellKey)).Grow(colWeightAt(colIdx)).Width(0).MinWidth(0).Padding(padV, padH).
										AlignItems(ui.Center).Justify(alignToUI(al)).Clip()
									if cellBox.Hovered() {
										nextHoverRow = rowIdx
										nextHoverCol = colIdx
									}
									if editing {
										cellBox.Background(t.Background).Border(1.5, accentBorder).Radius(2)
									} else if isAxisSelected {
										cellBox.Background(accentSoft)
									} else if isCross {
										if isHeader {
											cellBox.Background(accentCrossHdr)
										} else {
											cellBox.Background(accentCross)
										}
									}

									var linkInCell string
									cellBox.Children(func() {
										if editing {
											if uiState.CellEditor == nil || uiState.CellEditor.Buffer == nil {
												uiState.SelectTableCell(blk.Line, rowIdx, colIdx, text)
											}
											cellEd := uiState.CellEditor
											cellTheme := *editor.DefaultTheme(t)
											cellTheme.Background = TransparentEditorColor
											cellTheme.ActiveLine = TransparentEditorColor
											cellEd.Font = ui.Font{Family: fontFamily, Size: cellFont}
											cellEd.LineHeight = 1.45
											cellEd.Theme = &cellTheme
											cellEd.SoftWrap = true
											cellEd.FitContent = true
											cellEd.NoScrollbars = true
											cellEd.NoActiveLine = true
											cellEd.NoFolding = true
											cellEd.NoIndentGuides = true
											cellEd.LineNumbers = editor.LineNumbersOff

											rCur, cCur := rowIdx, colIdx
											moveToNextRow := func() {
												nextRow := rCur + 1
												if nextRow >= len(td.Rows) {
													mutateTable(func(d *TableData) { d.AddRow() })
													if liveLay != nil {
														liveLay.InsertRow(len(td.Rows))
													}
													uiState.SelectTableCell(blk.Line, len(td.Rows), cCur, "")
												} else {
													nextVal := ""
													if cCur < len(td.Rows[nextRow]) {
														nextVal = td.Rows[nextRow][cCur]
													}
													uiState.SelectTableCell(blk.Line, nextRow, cCur, nextVal)
												}
											}
											moveByTab := func(prev bool) {
												cols := len(td.Headers)
												if cols == 0 {
													return
												}
												nr, nc := rCur, cCur
												if prev {
													nc--
													if nc < 0 {
														nc = cols - 1
														nr--
														if nr < -1 {
															return
														}
													}
												} else {
													nc++
													if nc >= cols {
														nc = 0
														nr++
														if nr >= len(td.Rows) {
															mutateTable(func(d *TableData) { d.AddRow() })
															if liveLay != nil {
																liveLay.InsertRow(len(td.Rows))
															}
															uiState.SelectTableCell(blk.Line, len(td.Rows), 0, "")
															return
														}
													}
												}
												nextVal := ""
												if nr == -1 && nc < len(td.Headers) {
													nextVal = td.Headers[nc]
												} else if nr >= 0 && nr < len(td.Rows) && nc < len(td.Rows[nr]) {
													nextVal = td.Rows[nr][nc]
												}
												uiState.SelectTableCell(blk.Line, nr, nc, nextVal)
											}

											cellEd.OnInput = func(ev ui.InputEvent) bool {
												if ev.Kind == ui.InputPointerDown {
													CollapseMainEditorSelection(st, uiState)
													uiState.CellNeedFocus = true
													return false
												}
												if ev.Kind == ui.InputKeyDown {
													if ev.Key == ui.KeyEscape {
														uiState.CloseTableEditor()
														uiState.NeedMainEditorFocus = true
														return true
													}
													// Ctrl+Enter / Cmd+Enter 在当前行下方插入新行并聚焦
													if ev.Key == ui.KeyEnter && (ev.Mods == ui.Ctrl || ev.Mods == ui.Super) {
														doInsertRowBelow(rCur)
														return true
													}
													// Enter 提交并移至下一行同列；Shift+Enter 在单元格内换行（同步为 <br>）
													if ev.Key == ui.KeyEnter && ev.Mods == 0 {
														moveToNextRow()
														return true
													}
													if ev.Key == ui.KeyTab && (ev.Mods == 0 || ev.Mods == ui.Shift) {
														moveByTab(ev.Mods == ui.Shift)
														return true
													}
												}
												return false
											}

											edEl := editor.View(c.Key(cellKey+"-ed"), cellEd).
												Grow(1).FillWidth().FocusRingColor(ui.Transparent)
											if uiState.CellNeedFocus {
												edEl.Focus()
												uiState.CellNeedFocus = false
											}
											if ver := cellEd.Buffer.Version(); ver != uiState.CellEditorSyncVer {
												uiState.CellEditorSyncVer = ver
												val := editableToCellMarkdown(cellEd.Buffer.String())
												uiState.CellDraft = val
												mutateTable(func(d *TableData) { d.SetCell(rCur, cCur, val) })
											}
											return
										}

										// 空单元格也保持最小点击高度，方便直接点击空表头或空数据格
										if strings.TrimSpace(text) == "" {
											ph := " "
											if isHeader && isTableActive {
												ph = i18n.T("列名", "Column")
											}
											ui.Text(c, ph).Font(fontFamily).FontSize(cellFont).TextColor(faintText.Alpha(0.45))
											return
										}

										cellFindsFor := func(cellText string, rowIdx, colIdx int) []FindMatch {
											if len(findMatches) == 0 || st == nil || st.Buffer == nil {
												return nil
											}
											bufLine := blk.Line
											if rowIdx >= 0 {
												bufLine = blk.Line + 2 + rowIdx
											}
											if bufLine < 0 || bufLine >= st.Buffer.LineCount() {
												return nil
											}
											rawLine := strings.TrimRight(st.Buffer.Line(bufLine), "\r")
											lineBase := st.Buffer.Offset(editor.Pos{Line: bufLine, Col: 0})
											cellStartCol, cellEndCol, ok := locateTableCellSpan(rawLine, colIdx)
											if !ok {
												return nil
											}
											absLo := lineBase + cellStartCol
											absHi := lineBase + cellEndCol
											var out []FindMatch
											for _, m := range findMatches {
												if m.End <= absLo || m.Start >= absHi {
													continue
												}
												s := max(m.Start, absLo) - absLo
												e := min(m.End, absHi) - absLo
												if e > s && e <= len(cellText) {
													out = append(out, FindMatch{Start: s, End: e, Active: m.Active})
												}
											}
											return out
										}
										cellFinds := cellFindsFor(text, rowIdx, colIdx)
										visLines := splitCellVisualLines(text)
										if len(visLines) <= 1 {
											_, linkInCell = renderInlineMarkdownText(c, text, inlineRichOpts{
												FontFamily:      fontFamily,
												FontSize:        cellFont,
												TextColor:       t.Text,
												CodeColor:       codeCol,
												CodeBg:          codeBg,
												AccentColor:     t.Accent,
												BoldBase:        isHeader,
												Align:           alignToUI(al),
												LineHeight:      1.45,
												BreakLongTokens: true,
												FindMatches:     cellFinds,
												DarkTheme:       t.Dark,
											})
										} else {
											ui.Column(c).Grow(1).MinWidth(0).FillWidth().Gap(2).Children(func() {
												searchFrom := 0
												for _, ln := range visLines {
													var subFinds []FindMatch
													if len(cellFinds) > 0 && ln != "" {
														if relIdx := strings.Index(text[searchFrom:], ln); relIdx >= 0 {
															lo := searchFrom + relIdx
															hi := lo + len(ln)
															searchFrom = hi
															for _, cf := range cellFinds {
																if cf.End <= lo || cf.Start >= hi {
																	continue
																}
																s := max(cf.Start, lo) - lo
																e := min(cf.End, hi) - lo
																if e > s {
																	subFinds = append(subFinds, FindMatch{Start: s, End: e, Active: cf.Active})
																}
															}
														}
													}
													_, l := renderInlineMarkdownText(c, ln, inlineRichOpts{
														FontFamily:      fontFamily,
														FontSize:        cellFont,
														TextColor:       t.Text,
														CodeColor:       codeCol,
														CodeBg:          codeBg,
														AccentColor:     t.Accent,
														BoldBase:        isHeader,
														Align:           alignToUI(al),
														LineHeight:      1.45,
														BreakLongTokens: true,
														FindMatches:     subFinds,
														DarkTheme:       t.Dark,
													})
													if linkInCell == "" && l != "" {
														linkInCell = l
													}
												}
											})
										}
									})
									if !editing && cellBox.Clicked() {
										if linkInCell != "" && onOpenLink != nil && len(parseInlineMarkdownSegs(text)) == 1 {
											onOpenLink(linkInCell)
											return
										}
										if uiState != nil {
											CollapseMainEditorSelection(st, uiState)
											uiState.SelectTableCell(blk.Line, rowIdx, colIdx, text)
										}
									}
								}

								// 表头行 + 可拖拽行高底边
								hdrRow := ui.Row(c.Key(fmt.Sprintf("tr-%d-hdr", blk.Line))).FillWidth().Background(headerBg).AlignItems(ui.Stretch)
								if liveLay != nil && liveLay.RowHeights[-1] > 0 {
									hdrRow.MinHeight(liveLay.RowHeights[-1])
								}
								hdrRowBg := ui.Transparent
								if isTableActive && selKind == "" && activeRow == -1 {
									hdrRowBg = accentCrossHdr
								}
								hdrRow.Children(func() {
									for j, h := range td.Headers {
										renderCell(-1, j, h, true)
										renderColDivider("h", j, j == len(td.Headers)-1, hdrRowBg)
									}
								})
								if liveLay != nil {
									if liveLay.MeasuredRowH == nil {
										liveLay.MeasuredRowH = make(map[int]float32)
									}
									if mh := hdrRow.LayoutBounds().H; mh > 20 {
										liveLay.MeasuredRowH[-1] = mh
									}
								}
								renderRowDivider(-1, hdrRow, true)

								// 数据行 + 每行可拖拽行高底边
								if len(td.Rows) == 0 {
									ui.Row(c).FillWidth().Padding(10, 12).Justify(ui.Center).Children(func() {
										ui.Text(c, i18n.T("点击下方「+」添加一行", "Click \"+\" below to add a row")).FontSize(12).TextColor(faintText)
									})
								} else {
									for rIdx, row := range td.Rows {
										r := ui.Row(c.Key(fmt.Sprintf("tr-%d-%d", blk.Line, rIdx))).FillWidth().AlignItems(ui.Stretch)
										if rIdx%2 == 1 && stripeBg.A > 0 {
											r.Background(stripeBg)
										}
										if liveLay != nil && liveLay.RowHeights[rIdx] > 0 {
											r.MinHeight(liveLay.RowHeights[rIdx])
										}
										rowDivBg := ui.Transparent
										if isTableActive && selKind == "row" && selIdx == rIdx {
											rowDivBg = accentSoft
										} else if isTableActive && selKind == "" && activeRow == rIdx {
											rowDivBg = accentCross
										}
										r.Children(func() {
											for j, cellText := range row {
												renderCell(rIdx, j, cellText, false)
												renderColDivider(fmt.Sprintf("r%d", rIdx), j, j == len(td.Headers)-1, rowDivBg)
											}
										})
										if liveLay != nil {
											if liveLay.MeasuredRowH == nil {
												liveLay.MeasuredRowH = make(map[int]float32)
											}
											if mh := r.LayoutBounds().H; mh > 20 {
												liveLay.MeasuredRowH[rIdx] = mh
											}
										}
										renderRowDivider(rIdx, r, rIdx == len(td.Rows)-1)
									}
								}
							})
						})

						// 右侧极简悬停 "+" 加列热区（非聚焦且未悬停时隐藏，悬停浮现细线 + 圆形加号）
						addColZone := ui.Row(c.Key(fmt.Sprintf("nt-edge-col-%d", blk.Line))).
							Width(22).Shrink(0).Padding(14, 0, 0, 0).AlignItems(ui.Center).Justify(ui.Center).
							Cursor(ui.CursorPointer).Label(i18n.T("新增一列", "Add Column")).Tooltip(i18n.T("新增一列", "Add Column"))
						colZoneHover := addColZone.Hovered()
						showEdgePlus := tableHovered || isTableActive || colZoneHover
						addColZone.Draw(func(p *ui.Painter, r ui.Rect) {
							if !colZoneHover {
								return
							}
							lineX := r.X + r.W*0.5 - 1
							p.Fill(ui.Rect{X: lineX, Y: r.Y + 14, W: 2, H: max(0, r.H-14)}, t.Accent.Alpha(0.35), 1)
						})
						addColZone.Children(func() {
							if !showEdgePlus {
								return
							}
							circle := ui.Row(c).Width(18).Height(18).Radius(999).AlignItems(ui.Center).Justify(ui.Center)
							if colZoneHover {
								circle.Background(t.Accent).Border(1, t.Accent)
							} else {
								circle.Background(popBg).Border(1, lineStrong)
							}
							circle.Children(func() {
								icCol := t.TextMuted
								if colZoneHover {
									icCol = t.AccentText
								}
								ui.Icon(c, icons.Plus).FontSize(10).TextColor(icCol)
							})
						})
						if addColZone.Clicked() {
							doInsertColRight(len(td.Headers) - 1)
						}
					})

					// 3. 底部极简悬停 "+" 加行热区（与表格本体左右对齐）
					ui.Row(c.Key(fmt.Sprintf("nt-edge-row-wrap-%d", blk.Line))).FillWidth().Padding(0, 22, 0, leftRailW).Children(func() {
						addRowZone := ui.Row(c.Key(fmt.Sprintf("nt-edge-row-%d", blk.Line))).
							FillWidth().Height(22).AlignItems(ui.Center).Justify(ui.Center).
							Cursor(ui.CursorPointer).Label(i18n.T("新增一行", "Add Row")).Tooltip(i18n.T("新增一行", "Add Row"))
						rowZoneHover := addRowZone.Hovered()
						showEdgePlus := tableHovered || isTableActive || rowZoneHover
						addRowZone.Draw(func(p *ui.Painter, r ui.Rect) {
							if !rowZoneHover {
								return
							}
							lineY := r.Y + r.H*0.5 - 1
							p.Fill(ui.Rect{X: r.X, Y: lineY, W: r.W, H: 2}, t.Accent.Alpha(0.35), 1)
						})
						addRowZone.Children(func() {
							if !showEdgePlus {
								return
							}
							circle := ui.Row(c).Width(18).Height(18).Radius(999).AlignItems(ui.Center).Justify(ui.Center)
							if rowZoneHover {
								circle.Background(t.Accent).Border(1, t.Accent)
							} else {
								circle.Background(popBg).Border(1, lineStrong)
							}
							circle.Children(func() {
								icCol := t.TextMuted
								if rowZoneHover {
									icCol = t.AccentText
								}
								ui.Icon(c, icons.Plus).FontSize(10).TextColor(icCol)
							})
						})
						if addRowZone.Clicked() {
							doInsertRowBelow(len(td.Rows) - 1)
						}
					})

					// 4. 编辑态底部轻量快捷键提示
					if isTableActive {
						ui.Row(c.Key(fmt.Sprintf("nt-hint-%d", blk.Line))).FillWidth().Padding(2, 0, 0, leftRailW).Gap(12).AlignItems(ui.Center).Children(func() {
							hintChip := func(kbd, desc string) {
								ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
									ui.Row(c).Padding(1, 5).Radius(4).Border(1, lineStrong).Children(func() {
										ui.Text(c, kbd).FontSize(10).TextColor(t.TextMuted)
									})
									ui.Text(c, desc).FontSize(10.5).TextColor(faintText)
								})
							}
							hintChip("Tab", i18n.T("下一格", "Next cell"))
							hintChip("Enter", i18n.T("下一行", "Next row"))
							hintChip("Ctrl+Enter", i18n.T("下方插入行", "Insert row"))
							hintChip("Esc", i18n.T("退出", "Exit"))
							ui.Text(c, i18n.T("拖拽边框调列宽/行高 · 双击重置", "Drag borders to resize · Double-click to reset")).FontSize(10.5).TextColor(faintText.Alpha(0.8))
						})
					}

					// 非编辑态拖拽列宽 / 行高时的悬浮像素读数浮标（置于表格主体之后，避免影响子元素索引且浮于顶层）
					if !isTableActive && isTableDragging && uiState.DragLivePx > 0 {
						dimLbl := i18n.Tf("列宽 %dpx", "Width %dpx", uiState.DragLivePx)
						if uiState.DragKind == "row" {
							dimLbl = i18n.Tf("行高 %dpx", "Height %dpx", uiState.DragLivePx)
						}
						ui.Row(c.Key(fmt.Sprintf("nt-drag-badge-%d", blk.Line))).Absolute().Left(leftRailW).Top(-2).
							Padding(2, 8).Radius(6).Background(popBg).Border(1, t.Accent.Alpha(0.55)).PassThrough().Children(func() {
							ui.Text(c, dimLbl).FontSize(11).Bold().TextColor(t.Accent)
						})
					}
				})

				// 更新跨行悬停导引状态
				if uiState != nil {
					if nextHoverColDiv >= 0 {
						uiState.HoverColDivLine = blk.Line
						uiState.HoverColDivIdx = nextHoverColDiv
					} else if uiState.HoverColDivLine == blk.Line {
						uiState.HoverColDivLine = -1
						uiState.HoverColDivIdx = -1
					}
					if nextHoverRowDiv >= -1 {
						uiState.HoverRowDivLine = blk.Line
						uiState.HoverRowDivIdx = nextHoverRowDiv
					} else if uiState.HoverRowDivLine == blk.Line {
						uiState.HoverRowDivLine = -1
						uiState.HoverRowDivIdx = -2
					}
					if nextHoverRow >= -1 || nextHoverCol >= 0 {
						uiState.HoverCellLine = blk.Line
						uiState.HoverCellRow = nextHoverRow
						uiState.HoverCellCol = nextHoverCol
					} else if uiState.HoverCellLine == blk.Line && !tableHovered {
						uiState.HoverCellLine = -1
						uiState.HoverCellRow = -2
						uiState.HoverCellCol = -1
					}
				}
			})
		},
	}
}
