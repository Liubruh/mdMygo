package livepreview

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/themes"
	"github.com/Liubruh/mdMygo/internal/uianim"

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

func cellHasInlineMath(text string) bool {
	for _, ln := range splitCellVisualLines(text) {
		if len(findInlineMathSpans(ln)) > 0 {
			return true
		}
	}
	return false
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

func parseTableSortNumber(s string) (float64, bool) {
	t := strings.TrimSpace(s)
	if t == "" || strings.ContainsRune(t, '_') {
		return 0, false
	}
	neg := false
	if strings.HasPrefix(t, "-") {
		neg = true
		t = strings.TrimSpace(t[1:])
	} else if strings.HasPrefix(t, "+") {
		t = strings.TrimSpace(t[1:])
	}
	for _, p := range []string{"$", "€", "£", "¥"} {
		t = strings.TrimPrefix(t, p)
	}
	t = strings.TrimSpace(strings.TrimSuffix(t, "%"))
	t = strings.ReplaceAll(t, ",", "")
	if t == "" || strings.HasPrefix(t, "-") || strings.HasPrefix(t, "+") {
		return 0, false
	}
	if neg {
		t = "-" + t
	}
	v, err := strconv.ParseFloat(t, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func moveSliceElem[T any](s []T, from, to int) {
	if from < 0 || from >= len(s) || to < 0 || to >= len(s) || from == to {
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

// SortByCol 按指定列内容对数据行稳定排序（数字/货币/百分比优先按数值大小比较，其余按大小写不敏感字典序）。
func (td *TableData) SortByCol(col int, asc bool) {
	if col < 0 || col >= len(td.Headers) || len(td.Rows) <= 1 {
		return
	}
	sort.SliceStable(td.Rows, func(i, j int) bool {
		rawA, rawB := "", ""
		if col < len(td.Rows[i]) {
			rawA = td.Rows[i][col]
		}
		if col < len(td.Rows[j]) {
			rawB = td.Rows[j][col]
		}
		na, okA := parseTableSortNumber(rawA)
		nb, okB := parseTableSortNumber(rawB)
		if okA && okB {
			if na != nb {
				if asc {
					return na < nb
				}
				return na > nb
			}
			return false
		}
		if okA != okB {
			return okA
		}
		a := strings.ToLower(strings.TrimSpace(rawA))
		b := strings.ToLower(strings.TrimSpace(rawB))
		if asc {
			return a < b
		}
		return a > b
	})
}

// MoveCol 将列从 from 移动到 to（同步表头、对齐方式及所有数据行）。
func (td *TableData) MoveCol(from, to int) bool {
	cols := len(td.Headers)
	if from < 0 || from >= cols || to < 0 || to >= cols || from == to {
		return false
	}
	moveSliceElem(td.Headers, from, to)
	if len(td.Aligns) == cols {
		moveSliceElem(td.Aligns, from, to)
	}
	for i := range td.Rows {
		if len(td.Rows[i]) < cols {
			td.Rows[i] = padRow(td.Rows[i], cols)
		}
		moveSliceElem(td.Rows[i], from, to)
	}
	return true
}

// MoveRow 将数据行从 from 移动到 to。
func (td *TableData) MoveRow(from, to int) bool {
	if from < 0 || from >= len(td.Rows) || to < 0 || to >= len(td.Rows) || from == to {
		return false
	}
	moveSliceElem(td.Rows, from, to)
	return true
}

// DuplicateRow 复制指定数据行并插入到其正下方。
func (td *TableData) DuplicateRow(idx int) bool {
	if idx < 0 || idx >= len(td.Rows) {
		return false
	}
	dup := append([]string(nil), td.Rows[idx]...)
	pos := idx + 1
	td.Rows = append(td.Rows, nil)
	copy(td.Rows[pos+1:], td.Rows[pos:])
	td.Rows[pos] = dup
	return true
}

// CopyColText 返回指定整列文本（包含表头与各数据行，按换行符分隔）。
func (td TableData) CopyColText(col int) string {
	if col < 0 || col >= len(td.Headers) {
		return ""
	}
	out := make([]string, 0, 1+len(td.Rows))
	out = append(out, strings.ReplaceAll(cellMarkdownToEditable(td.Headers[col]), "\n", " "))
	for _, row := range td.Rows {
		val := ""
		if col < len(row) {
			val = strings.ReplaceAll(cellMarkdownToEditable(row[col]), "\n", " ")
		}
		out = append(out, val)
	}
	return strings.Join(out, "\n")
}

// CopyRowText 返回指定数据行的 Tab 分隔文本（TSV），便于粘贴到表格或电子表格工具。
func (td TableData) CopyRowText(row int) string {
	if row < 0 || row >= len(td.Rows) {
		return ""
	}
	cols := len(td.Headers)
	out := make([]string, cols)
	for j := 0; j < cols; j++ {
		if j < len(td.Rows[row]) {
			out[j] = strings.ReplaceAll(cellMarkdownToEditable(td.Rows[row][j]), "\n", " ")
		}
	}
	return strings.Join(out, "\t")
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

func clampFloat32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func tableLayoutSignature(td TableData, fontFamily string, cellFont float32) string {
	var sb strings.Builder
	sb.WriteString(fontFamily)
	sb.WriteByte('|')
	sb.WriteString(strconv.FormatFloat(float64(cellFont), 'f', 2, 32))
	for _, h := range td.Headers {
		sb.WriteByte('\x00')
		sb.WriteString(h)
	}
	for _, r := range td.Rows {
		sb.WriteByte('\x01')
		for _, cell := range r {
			sb.WriteByte('\x00')
			sb.WriteString(cell)
		}
	}
	return sb.String()
}

func measureTableCellSingleLineW(c *ui.Context, text, fontFamily string, fontSize float32, bold bool) float32 {
	visLines := splitCellVisualLines(text)
	maxW := float32(0)
	for _, ln := range visLines {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		spans, _ := buildInlineRichSpans(ln, inlineRichOpts{
			FontFamily:            fontFamily,
			FontSize:              fontSize,
			BoldBase:              bold,
			MatchEditorInlineCode: true,
		})
		for i := range spans {
			if spans[i].Font == "" && fontFamily != "" {
				spans[i].Font = fontFamily
			}
			if spans[i].Size <= 0 {
				spans[i].Size = fontSize
			}
		}
		var w float32
		if c != nil && len(spans) > 0 {
			w, _ = c.MeasureText(0, spans...)
		}
		if w <= 0 {
			units := float32(0)
			for _, r := range ln {
				if r >= 0x1100 && ((r <= 0x115f) || (r >= 0x2e80 && r <= 0xa4cf) || (r >= 0xac00 && r <= 0xd7a3) || (r >= 0xf900 && r <= 0xfaff) || (r >= 0xfe10 && r <= 0xfe6f) || (r >= 0xff00 && r <= 0xff60)) {
					units += 2
				} else if r >= ' ' {
					units += 1
				}
			}
			w = units * fontSize * 0.58
			if bold {
				w *= 1.06
			}
		}
		if w > maxW {
			maxW = w
		}
	}
	return maxW
}

const (
	minAutoColW       float32 = 60
	minCellPadH       float32 = 8 // 与原地编辑器的左侧留白一致
	tableMeasureSlack float32 = 8
)

// 窄列尽量给常见的四字表头留出单行空间。
func tableLabelWidth(cellFont float32) float32 {
	return 4 * float32(math.Ceil(float64(cellFont)))
}

// expandTableColumns 将多余的空间按实际文字宽度分给自动列，留白不参与加权。
// widths 是当前布局的副本，不能直接传入内容测量缓存。
func expandTableColumns(widths, manual []float32, extra, inset float32) {
	if extra <= 0 {
		return
	}
	var weight float32
	for i, w := range widths {
		if i >= len(manual) || manual[i] <= 0 {
			weight += max(1, w-inset)
		}
	}
	for i, w := range widths {
		if i < len(manual) && manual[i] > 0 {
			continue
		}
		part := max(1, w-inset)
		// 最后一列接收取整后的余量，保证表格右边缘和正文对齐。
		share := extra
		if part < weight {
			share = min(extra, float32(math.Round(float64(extra*part/weight))))
		}
		widths[i] += share
		extra -= share
		weight -= part
	}
}

// fitTableColumns 先扣除用户指定的列宽，再按单行内容宽度分配剩余空间。
// 每次从原始测量值计算，避免反复缩放时列宽漂移。
func fitTableColumns(natural, manual []float32, available, cellFont, padH float32) []float32 {
	fixed := func(i int) bool { return i < len(manual) && manual[i] > 0 }
	widths := make([]float32, len(natural))
	var total float32
	auto := 0
	for i, w := range natural {
		if fixed(i) {
			widths[i] = manual[i]
			available -= manual[i]
			continue
		}
		widths[i] = w
		total += w
		auto++
	}
	if auto == 0 {
		return widths
	}
	inset := padH*2 + tableMeasureSlack
	if total <= available {
		expandTableColumns(widths, manual, available-total, inset)
		return widths
	}

	// 窄屏优先收紧留白，尽量保留四个汉字的空间。宽屏给长列预留平均宽度的 3/4。
	minTotal := float32(auto) * minAutoColW
	available = max(minTotal, available)
	avg := float32(math.Floor(float64(available) / float64(auto)))
	labelW := tableLabelWidth(cellFont)
	trim := clampFloat32(labelW+inset-avg, 0, inset-2*minCellPadH)
	base := max(minAutoColW, labelW+2*minCellPadH, float32(math.Floor(float64(avg)*0.75)))
	var baseTotal, demand float32
	for i, w := range natural {
		if fixed(i) {
			continue
		}
		widths[i] = clampFloat32(w-trim, minAutoColW, base)
		baseTotal += widths[i]
		// 限制极长的 URL 或段落对其他列的影响。
		demand += min(w, available) - widths[i]
	}
	// 空间充足时按未容纳的内容分配余量，否则各列按比例收缩到最小宽度为止。
	tight := baseTotal > available
	remaining := available - baseTotal
	if tight {
		demand = baseTotal - minTotal
		remaining = available - minTotal
	}
	if demand <= 0 {
		return widths
	}

	// 按累计位置取整，避免逐列舍入后最后一列溢出。
	var used, allocated float32
	for i, w := range natural {
		if fixed(i) {
			continue
		}
		lo, hi := widths[i], min(w, available)
		if tight {
			lo, hi = minAutoColW, widths[i]
		}
		used += hi - lo
		next := remaining
		if used < demand {
			next = min(remaining, float32(math.Round(float64(remaining*used/demand))))
		}
		widths[i] = lo + next - allocated
		allocated = next
	}
	return widths
}

func resolveTableColumnWidths(c *ui.Context, td TableData, availW float32, fontFamily string, cellFont, padH float32, lay *TableLayout, bufVer uint64, lineIdx int) (colWidths []float32, fitWidths []float32) {
	cols := len(td.Headers)
	if cols == 0 {
		return nil, nil
	}
	var sig string
	if bufVer > 0 {
		sig = fmt.Sprintf("v:%d:%d:%s:%.2f:%.1f", bufVer, lineIdx, fontFamily, cellFont, padH)
	} else {
		sig = tableLayoutSignature(td, fontFamily, cellFont)
	}
	var rawW, fitW []float32
	if lay != nil && lay.autoSig == sig && len(lay.autoRawWidths) == cols && len(lay.autoFitWidths) == cols {
		rawW = lay.autoRawWidths
		fitW = lay.autoFitWidths
	} else {
		rawW = make([]float32, cols)
		fitW = make([]float32, cols)
		extraPad := padH*2 + tableMeasureSlack
		for j := 0; j < cols; j++ {
			maxW := measureTableCellSingleLineW(c, td.Headers[j], fontFamily, cellFont, true) + extraPad
			for _, row := range td.Rows {
				if j < len(row) {
					if cw := measureTableCellSingleLineW(c, row[j], fontFamily, cellFont, false) + extraPad; cw > maxW {
						maxW = cw
					}
				}
			}
			rawW[j] = max(minAutoColW, float32(math.Ceil(float64(maxW))))
			fitW[j] = min(rawW[j], 560)
		}
		if lay != nil {
			// 编辑表格外的文字也会改变文档版本。仅当列结构或实际内容宽度变化时重排。
			if lay.autoSig == "" || !slices.Equal(lay.autoRawWidths, rawW) {
				lay.autoWidths = nil
			}
			lay.autoRawWidths = rawW
			lay.autoFitWidths = fitW
			lay.autoSig = sig
		}
	}

	if lay == nil {
		return fitTableColumns(rawW, nil, availW, cellFont, padH), fitW
	}
	if len(lay.autoWidths) != cols || lay.autoAvailW != availW {
		lay.autoWidths = fitTableColumns(rawW, lay.ColWidths, availW, cellFont, padH)
		lay.autoAvailW = availW
	}

	// 手动调宽或调窄只覆盖指定列。总宽随之改变，其他列保留上次排版的宽度。
	colWidths = slices.Clone(lay.autoWidths)
	for i, w := range lay.ColWidths {
		if i < cols && w > 0 {
			colWidths[i] = w
		}
	}
	return colWidths, fitW
}

func drawPillDots(p *ui.Painter, r ui.Rect, vertical bool, col ui.Color) {
	if col.A == 0 {
		return
	}
	const dotSize = float32(2.2)
	const pitch = float32(4.2)
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	for _, offset := range []float32{-pitch, 0, pitch} {
		dx, dy := offset, float32(0)
		if vertical {
			dx, dy = 0, offset
		}
		p.Fill(ui.Rect{
			X: cx + dx - dotSize*0.5,
			Y: cy + dy - dotSize*0.5,
			W: dotSize,
			H: dotSize,
		}, col, dotSize*0.5)
	}
}

func resolveCompactNoteTableWidths(c *ui.Context, td TableData, availW float32, fontFamily string, cellFont, cellPadH float32) (colWidths []float32, totalW float32, needsHScroll bool) {
	cols := len(td.Headers)
	if cols == 0 {
		return nil, 0, false
	}
	const (
		minColW    float32 = 52
		maxNatColW float32 = 240
	)
	natW := make([]float32, cols)
	sumNat := float32(0)
	for j := 0; j < cols; j++ {
		w := measureTableCellSingleLineW(c, td.Headers[j], fontFamily, cellFont, true)
		for _, row := range td.Rows {
			if j < len(row) {
				if rw := measureTableCellSingleLineW(c, row[j], fontFamily, cellFont, false); rw > w {
					w = rw
				}
			}
		}
		cw := clampFloat32(w+cellPadH*2+2, minColW, maxNatColW)
		natW[j] = cw
		sumNat += cw
	}
	if availW <= 0 || sumNat <= availW {
		return natW, sumNat, false
	}
	minTotal := float32(cols) * minColW
	if minTotal > availW {
		out := make([]float32, cols)
		for j := range out {
			out[j] = minColW
		}
		return out, minTotal, true
	}
	sumExcess := sumNat - minTotal
	if sumExcess <= 0 {
		return natW, sumNat, false
	}
	scale := (availW - minTotal) / sumExcess
	out := make([]float32, cols)
	for j := 0; j < cols; j++ {
		cw := minColW + (natW[j]-minColW)*scale
		out[j] = cw
		totalW += cw
	}
	return out, totalW, false
}

// SyncTableCell flushes any unsynced inline cell editor draft into the table at uiState.TableLine
// (preserving the leading '|' so block anchors stay stable) while keeping the cell editor open.
func SyncTableCell(buf *editor.Buffer, uiState *InteractiveState) bool {
	if uiState == nil || uiState.TableLine < 0 {
		return false
	}
	if buf == nil || uiState.CellEditor == nil || uiState.CellEditor.Buffer == nil ||
		uiState.CellEditor.Buffer.Version() == uiState.CellEditorSyncVer {
		return false
	}
	uiState.CellEditorSyncVer = uiState.CellEditor.Buffer.Version()
	val := editableToCellMarkdown(uiState.CellEditor.Buffer.String())
	uiState.CellDraft = val
	startLine := uiState.TableLine
	if startLine < 0 || startLine+1 >= buf.LineCount() ||
		!strings.HasPrefix(strings.TrimSpace(buf.Line(startLine)), "|") || !isTableDelimiter(buf.Line(startLine+1)) {
		return false
	}
	endLine := startLine + 1
	for endLine+1 < buf.LineCount() && strings.HasPrefix(strings.TrimSpace(buf.Line(endLine+1)), "|") {
		endLine++
	}
	liveLines := make([]string, 0, endLine-startLine+1)
	for i := startLine; i <= endLine; i++ {
		liveLines = append(liveLines, buf.Line(i))
	}
	cur := ParseTable(liveLines)
	if len(cur.Headers) == 0 {
		return false
	}
	cur.SetCell(uiState.TableRow, uiState.TableCol, val)
	formatted := FormatTable(cur)
	startOff := buf.Offset(editor.Pos{Line: startLine, Col: 0})
	endOff := buf.Offset(editor.Pos{Line: endLine, Col: len(buf.Line(endLine))})
	if len(formatted) > 0 && startOff < endOff && buf.Slice(startOff, startOff+1) == formatted[:1] {
		buf.Edit(editor.Edit{Start: startOff + 1, End: endOff, Text: formatted[1:]})
	} else {
		buf.Edit(editor.Edit{Start: startOff, End: endOff, Text: formatted})
	}
	return true
}

// CommitTableCell flushes any unsynced inline cell editor draft into the table at uiState.TableLine
// (preserving the leading '|' so block anchors stay stable) and closes the table editor.
func CommitTableCell(buf *editor.Buffer, uiState *InteractiveState) {
	if uiState == nil || uiState.TableLine < 0 {
		return
	}
	SyncTableCell(buf, uiState)
	uiState.CloseTableEditor()
}

// compactNoteTableBlock renders an adaptive compact GFM table inside CompactNote editors,
// matching renderNoteTable visuals without Notion row/column handle gutters while keeping in-place cell editing.
func compactNoteTableBlock(st *editor.State, first, last int, fontFamily string, baseSize float32, spec themes.Spec, uiState *InteractiveState, onModify func(), onOpenLink func(string)) editor.Block {
	b := st.Buffer
	lines := make([]string, 0, last-first+1)
	for i := first; i <= last; i++ {
		lines = append(lines, b.Line(i))
	}
	td := ParseTable(lines)
	cellFont := max(float32(11.5), baseSize*0.91)
	cellLHPx, cellLHMul := RoundedLineMetrics(cellFont, 1.45)
	const (
		cellPadV float32 = 5
		cellPadH float32 = 8
	)
	estHeight := float32(8+2) + float32(1+len(td.Rows))*(cellLHPx+cellPadV*2+1)
	if uiState != nil && uiState.CompactBlockHeights != nil {
		if ch := uiState.CompactBlockHeights[first]; ch > 0 {
			estHeight = ch
		}
	}

	return editor.Block{
		Line:        first,
		Height:      estHeight,
		Interactive: true,
		Label:       i18n.T("批注表格", "Note Table"),
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			cols := len(td.Headers)
			if cols == 0 {
				return
			}
			t := c.Theme()
			codeCol := spec.TokInline
			if codeCol.A == 0 {
				codeCol = t.Accent
			}
			codeBg := spec.InlineCodeBg
			if codeBg.A == 0 {
				codeBg = codeCol.Alpha(0.11)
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

			mutateTable := func(fn func(*TableData)) {
				startLine, endLine, cur, ok := locateTable()
				if !ok {
					return
				}
				fn(&cur)
				formatted := FormatTable(cur)
				buf := st.Buffer
				startOff := buf.Offset(editor.Pos{Line: startLine, Col: 0})
				endOff := buf.Offset(editor.Pos{Line: endLine, Col: len(buf.Line(endLine))})
				if len(formatted) > 0 && startOff < endOff && buf.Slice(startOff, startOff+1) == formatted[:1] {
					buf.Edit(editor.Edit{Start: startOff + 1, End: endOff, Text: formatted[1:]})
				} else {
					buf.Edit(editor.Edit{Start: startOff, End: endOff, Text: formatted})
				}
				if onModify != nil {
					onModify()
				}
			}

			flushCellEdit := func() {
				if uiState == nil || uiState.TableLine != blk.Line || uiState.CellEditor == nil || uiState.CellEditor.Buffer == nil {
					return
				}
				ver := uiState.CellEditor.Buffer.Version()
				if ver == uiState.CellEditorSyncVer {
					return
				}
				uiState.CellEditorSyncVer = ver
				val := editableToCellMarkdown(uiState.CellEditor.Buffer.String())
				uiState.CellDraft = val
				rEdit, cEdit := uiState.TableRow, uiState.TableCol
				mutateTable(func(d *TableData) { d.SetCell(rEdit, cEdit, val) })
			}

			e.Padding(4, 0).Children(func() {
				wrap := ui.Box(c.Key(fmt.Sprintf("cnt-wrap-%d", blk.Line))).FillWidth()
				if uiState != nil && uiState.TableLine == blk.Line && !uiState.CellFormatBarActive && wrap.PressedOutside() {
					flushCellEdit()
					uiState.CloseTableEditor()
				}
				availW := wrap.LayoutBounds().W - 2
				colWidths, totalW, needsHScroll := resolveCompactNoteTableWidths(c, td, availW, fontFamily, cellFont, cellPadH)
				if uiState != nil || availW <= 0 {
					blkLine := blk.Line
					capturedAvailW := availW
					capturedTotalW := totalW
					wrap.DrawOver(func(p *ui.Painter, r ui.Rect) {
						needFrame := false
						if uiState != nil && r.H > 0 {
							measured := r.H + 8
							prev := uiState.CompactBlockHeights[blkLine]
							if math.Abs(float64(measured-prev)) > 1.0 {
								if uiState.CompactBlockHeights == nil {
									uiState.CompactBlockHeights = make(map[int]float32)
								}
								uiState.CompactBlockHeights[blkLine] = measured
								uiState.Rev++
								needFrame = true
							}
						}
						if capturedAvailW <= 0 && r.W > 2 && capturedTotalW > r.W-2 {
							needFrame = true
						}
						if needFrame {
							p.AnimationFrame()
						}
					})
				}

				renderCell := func(rowIdx, colIdx int, text string, isHeader bool) {
					al := AlignLeft
					if colIdx < len(td.Aligns) {
						al = td.Aligns[colIdx]
					}
					editing := uiState != nil && uiState.TableLine == blk.Line &&
						uiState.TableSelKind == "" &&
						uiState.TableRow == rowIdx && uiState.TableCol == colIdx
					cellKey := fmt.Sprintf("cnt-tc-%d-%d-%d", blk.Line, rowIdx, colIdx)
					cellKeyID := blk.Line*100000 + (rowIdx+2)*1000 + colIdx
					cellEl := ui.Column(c.Key(cellKey)).Width(colWidths[colIdx]).Shrink(0).MinWidth(0).
						Gap(2).AlignItems(ui.Start).Justify(ui.Start)
					if editing {
						cellEl.Padding(cellPadV, max(0, cellPadH-4), cellPadV, max(0, cellPadH-8))
					} else {
						cellEl.Padding(cellPadV, cellPadH)
					}
					if colIdx > 0 {
						cellEl.BorderWidth(0, 0, 0, 1).BorderColor(t.Border.Alpha(0.45))
					}

					var cellLink string
					if editing && uiState != nil {
						if uiState.CellEditor == nil || uiState.CellEditor.Buffer == nil {
							uiState.SelectTableCell(blk.Line, rowIdx, colIdx, text)
						}
						cellEd := uiState.CellEditor
						headerW := 0
						if isHeader {
							headerW = 700
						}
						cellEd.Theme = buildSubEditorTheme(spec, t, t.Text, t.Accent, codeCol, t.Accent)
						cellEd.Font = ui.Font{Family: fontFamily, Size: cellFont, Weight: headerW}
						cellEd.LineHeight = cellLHMul
						cellEd.SoftWrap = true
						cellEd.FitContent = true
						cellEd.NoScrollbars = true
						cellEd.NoActiveLine = true
						cellEd.NoFolding = true
						cellEd.NoIndentGuides = true
						cellEd.LineNumbers = editor.LineNumbersOff

						curSubVer := cellEd.Buffer.Version()
						curSel := cellEd.Selection()
						if curSubVer != uiState.CellDecVer || curSel.Anchor != uiState.CellDecAnchor || curSel.Head != uiState.CellDecHead {
							subDec := Compute(cellEd, Options{
								FontFamily:        fontFamily,
								BaseFontSize:      cellFont,
								ThemeSpec:         spec,
								CompactBlankLines: false,
								SubEditor:         true,
								InlineOnly:        true,
								OnOpenLink:        onOpenLink,
							})
							cellEd.SetReplacements(subDec.Replacements)
							cellEd.SetBlocks(subDec.Blocks)
							cellEd.SetLineStyles(subDec.LineStyles)
							cellEd.TextBackgrounds = nil
							uiState.CellCodeBgs = subDec.TextBackgrounds
							uiState.CellDecVer = curSubVer
							uiState.CellDecAnchor = curSel.Anchor
							uiState.CellDecHead = curSel.Head
						}

						rCur, cCur := rowIdx, colIdx
						moveTo := func(nr, nc int) {
							flushCellEdit()
							_, _, curTD, ok := locateTable()
							if !ok {
								curTD = td
							}
							if nr >= len(curTD.Rows) {
								mutateTable(func(d *TableData) { d.AddRow() })
								uiState.SelectTableCell(blk.Line, len(curTD.Rows), nc, "")
								return
							}
							nextVal := ""
							if nr == -1 && nc < len(curTD.Headers) {
								nextVal = curTD.Headers[nc]
							} else if nr >= 0 && nr < len(curTD.Rows) && nc < len(curTD.Rows[nr]) {
								nextVal = curTD.Rows[nr][nc]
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
									flushCellEdit()
									uiState.CloseTableEditor()
									uiState.NeedMainEditorFocus = true
									c.AnimationFrame()
									return true
								}
								if ev.Key == ui.KeyEnter && (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0 {
									flushCellEdit()
									uiState.CloseTableEditor()
									uiState.NeedMainEditorFocus = true
									c.AnimationFrame()
									return true
								}
								if ev.Key == ui.KeyEnter && ev.Mods == 0 {
									moveTo(rCur+1, cCur)
									return true
								}
								if ev.Key == ui.KeyTab && (ev.Mods == 0 || ev.Mods == ui.Shift) {
									_, _, curTD, ok := locateTable()
									if !ok {
										curTD = td
									}
									numCols := len(curTD.Headers)
									if numCols == 0 {
										return true
									}
									nr, nc := rCur, cCur
									if ev.Mods == ui.Shift {
										nc--
										if nc < 0 {
											nc = numCols - 1
											nr--
											if nr < -1 {
												return true
											}
										}
									} else {
										nc++
										if nc >= numCols {
											nc = 0
											nr++
										}
									}
									moveTo(nr, nc)
									return true
								}
							}
							return false
						}

						cellEl.Children(func() {
							pillWrap := ui.Box(c).FillWidth()
							AttachSubEditorCodePills(pillWrap, cellEd, uiState.CellCodeBgs)
							pillWrap.Children(func() {
								edEl := editor.View(c.Key(cellKey+"-ed"), cellEd).FillWidth().FocusRingColor(ui.Transparent)
								if b := edEl.Bounds(); b.W > 0 && b.H > 0 {
									uiState.CellEditorBounds = b
								}
								guardSubEditorFitContent(edEl, cellEd, &uiState.cellFit, cellKeyID, 0)
								if uiState.CellNeedFocus {
									edEl.Focus()
									uiState.CellNeedFocus = false
								}
							})
						})
						if ver := cellEd.Buffer.Version(); ver != uiState.CellEditorSyncVer {
							uiState.CellEditorSyncVer = ver
							val := editableToCellMarkdown(cellEd.Buffer.String())
							uiState.CellDraft = val
							mutateTable(func(d *TableData) { d.SetCell(rowIdx, colIdx, val) })
						}
						return
					}

					cellEl.Cursor(ui.CursorText)
					cellEl.Children(func() {
						cOpts := inlineRichOpts{
							FontFamily:            fontFamily,
							FontSize:              cellFont,
							TextColor:             t.Text,
							CodeColor:             codeCol,
							CodeBg:                codeBg,
							AccentColor:           t.Accent,
							BoldBase:              isHeader,
							Align:                 alignToUI(al),
							LineHeight:            1.45,
							FixedLineHeight:       cellLHPx,
							MatchEditorInlineCode: true,
							BreakLongTokens:       true,
						}
						visLines := splitCellVisualLines(text)
						for li, vln := range visLines {
							if strings.TrimSpace(vln) == "" {
								ui.Box(c).Height(cellLHPx)
								continue
							}
							rowEl := ui.Row(c.Key(fmt.Sprintf("%s-l%d", cellKey, li))).FillWidth().Justify(alignToUI(al))
							rowEl.Children(func() {
								_, lnURL := renderInlineMarkdownText(c, vln, cOpts)
								if cellLink == "" && lnURL != "" {
									cellLink = lnURL
								}
							})
						}
					})
					if !editing && uiState != nil {
						recordSubEditorReadHeight(cellEl, &uiState.cellFit, cellKeyID, cellPadV*2)
						if cellEl.Clicked() {
							if cellLink != "" && onOpenLink != nil && len(parseInlineMarkdownSegs(text)) == 1 {
								onOpenLink(cellLink)
								return
							}
							flushCellEdit()
							CollapseMainEditorSelection(st, uiState)
							uiState.SelectTableCell(blk.Line, rowIdx, colIdx, text)
						}
					}
				}

				wrap.Children(func() {
					ui.ScrollHorizontal(c.Key(fmt.Sprintf("cnt-hscroll-%d", blk.Line))).FillWidth().Scrollbars(needsHScroll).Children(func() {
						ui.Column(c.Key(fmt.Sprintf("cnt-grid-%d", blk.Line))).Width(totalW).Shrink(0).
							Radius(6).Border(1, t.Border.Alpha(0.75)).Clip().Children(func() {
							ui.Row(c.Key(fmt.Sprintf("cnt-hdr-%d", blk.Line))).FillWidth().Background(t.Surface).AlignItems(ui.Stretch).Children(func() {
								for j := 0; j < cols; j++ {
									renderCell(-1, j, td.Headers[j], true)
								}
							})
							for rIdx, row := range td.Rows {
								ui.Row(c.Key(fmt.Sprintf("cnt-r-%d-%d", blk.Line, rIdx))).FillWidth().AlignItems(ui.Stretch).
									BorderWidth(1, 0, 0, 0).BorderColor(t.Border.Alpha(0.45)).Children(func() {
									for j := 0; j < cols; j++ {
										val := ""
										if j < len(row) {
											val = row[j]
										}
										renderCell(rIdx, j, val, false)
									}
								})
							}
						})
					})
				})
			})
		},
	}
}

// tableBlock 构建极简现代风可视化 Markdown 表格编辑器：
//   - 阅读态零视觉噪音：透明表头与行底色、按内容自适应列宽（小表紧致贴合、宽表平滑横向滚动 + 边缘渐隐），仅以 1.5px 表头底线与极淡连续竖线分隔；
//   - 悬停列顶/行左侧时轻柔浮现极简胶囊手柄，点击或右键呼出 macOS 风格上下文菜单，整列/整行以连续强调色圆角外框清晰标示；
//   - 每列右边框支持独立拖拽像素级调宽（其余列宽纹丝不动）、双击自动适配内容宽度；每行底边支持上下拖拽调高与双击恢复；
//   - 点击任意单元格原地展开可视化编辑器，全程保持渲染形态永不退回原始 Markdown 源码。
func tableBlock(st *editor.State, first, last int, fontFamily string, baseSize float32, spec themes.Spec, glassEffect bool, uiState *InteractiveState, onModify func(), onOpenLink func(string), findMatches []FindMatch) editor.Block {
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
	var lay *TableLayout
	if uiState != nil {
		lay = uiState.EnsureTableLayout(first, len(td.Headers))
	}
	rowEstH := func(rIdx int) float32 {
		if lay != nil {
			if lay.MeasuredRowH != nil && lay.MeasuredRowH[rIdx] > 20 {
				if lay.RowHeights != nil && lay.RowHeights[rIdx] > lay.MeasuredRowH[rIdx] {
					return lay.RowHeights[rIdx]
				}
				return lay.MeasuredRowH[rIdx]
			}
			if lay.RowHeights != nil && lay.RowHeights[rIdx] > 38 {
				return lay.RowHeights[rIdx]
			}
		}
		return 38
	}
	estHeight := float32(30) + rowEstH(-1)
	if len(td.Rows) == 0 {
		estHeight += 38
	} else {
		for rIdx := range td.Rows {
			estHeight += rowEstH(rIdx)
		}
	}

	return editor.Block{
		Line:        first,
		Height:      estHeight,
		Interactive: true,
		Label:       i18n.T("可视化表格", "Visual Table"),
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			if len(td.Headers) == 0 {
				return
			}
			t := c.Theme()

			// 若弹出菜单被外部点击或 Esc 自动关闭，同步清理整行/整列选中状态
			if uiState != nil && uiState.TableLine == blk.Line && !uiState.TableMenuOpen && uiState.TableMenuKind != "" {
				uiState.TableMenuKind = ""
				uiState.TableMenuIndex = -1
				uiState.TableSelKind = ""
				uiState.TableSelIndex = -1
				if uiState.CellEditor == nil {
					uiState.TableLine = -1
					uiState.TableRow = -2
					uiState.TableCol = -1
				}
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

			// 极简编辑排版的统一自适应色板
			line := t.Border.Alpha(0.72)
			lineStrong := t.Border
			popBg := t.Background
			hoverBg := ui.RGBA(15, 23, 42, 0.06)
			shadowCol := ui.RGBA(15, 23, 42, 0.12)
			if t.Dark {
				popBg = t.Surface
				hoverBg = ui.RGBA(255, 255, 255, 0.08)
				shadowCol = ui.RGBA(0, 0, 0, 0.45)
			}
			accentSoft := t.Accent.Alpha(0.10)
			accentBorder := t.Accent.Alpha(0.75)
			faintText := t.TextMuted.Alpha(0.68)
			menuDividerCol := line
			if glassEffect {
				menuDividerCol = liquidglass.HairlineBorder(t.Dark)
			}
			styleMenuPanel := func(key string, panel ui.Element) {
				if glassEffect {
					panel.Padding(5).Gap(1)
					liquidglass.ApplyInteractiveHoverOnly(c, key, panel, t, liquidglass.KindStrong, 12)
				} else {
					panel.Padding(4).Gap(1).Radius(9).Background(popBg).Border(1, line).Shadow(0, 8, 24, 0, shadowCol)
				}
			}

			codeCol := spec.TokInline
			if codeCol.A == 0 {
				codeCol = t.Accent
			}
			codeBg := spec.InlineCodeBg
			if codeBg.A == 0 {
				codeBg = codeCol.Alpha(0.11)
			}

			const (
				leftRailW      = float32(18)
				topHandleBandH = float32(10)
				padLeft        = float32(4)
				padRight       = float32(6)
				padBottom      = float32(4)
				cellPadV       = float32(10)
				maxCellPadH    = float32(14)
				minColW        = float32(56)
				maxColW        = float32(900)
			)

			var fitWidths []float32

			flushCellEdit := func() {
				if uiState == nil || uiState.TableLine != blk.Line || uiState.CellEditor == nil || uiState.CellEditor.Buffer == nil {
					return
				}
				ver := uiState.CellEditor.Buffer.Version()
				if ver == uiState.CellEditorSyncVer {
					return
				}
				uiState.CellEditorSyncVer = ver
				val := editableToCellMarkdown(uiState.CellEditor.Buffer.String())
				uiState.CellDraft = val
				rEdit, cEdit := uiState.TableRow, uiState.TableCol
				mutateTable(func(d *TableData) { d.SetCell(rEdit, cEdit, val) })
			}

			doInsertRowAbove := func(row int) {
				flushCellEdit()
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
				flushCellEdit()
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
			doMoveRow := func(from, to int) {
				flushCellEdit()
				if from == to || from < 0 || to < 0 || from >= len(td.Rows) || to >= len(td.Rows) {
					return
				}
				mutateTable(func(d *TableData) { d.MoveRow(from, to) })
				if liveLay != nil {
					liveLay.MoveRow(from, to)
				}
				if uiState != nil {
					uiState.CloseTableEditor()
				}
			}
			doDuplicateRow := func(row int) {
				flushCellEdit()
				if row < 0 || row >= len(td.Rows) {
					return
				}
				mutateTable(func(d *TableData) { d.DuplicateRow(row) })
				if liveLay != nil {
					liveLay.DuplicateRow(row)
				}
				if uiState != nil {
					uiState.CloseTableEditor()
				}
			}
			doCopyRow := func(row int) {
				flushCellEdit()
				_, _, cur, ok := locateTable()
				if !ok {
					cur = td
				}
				c.WriteClipboard(cur.CopyRowText(row))
				if uiState != nil {
					uiState.CloseTableEditor()
				}
			}
			doDeleteRow := func(row int) {
				flushCellEdit()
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
			doInsertColLeft := func(col int) {
				flushCellEdit()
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
				flushCellEdit()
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
			doMoveCol := func(from, to int) {
				flushCellEdit()
				if from == to || from < 0 || to < 0 || from >= len(td.Headers) || to >= len(td.Headers) {
					return
				}
				mutateTable(func(d *TableData) { d.MoveCol(from, to) })
				if liveLay != nil {
					liveLay.MoveCol(from, to)
				}
				if uiState != nil {
					uiState.CloseTableEditor()
				}
			}
			doFitColWidth := func(col int) {
				flushCellEdit()
				if liveLay != nil && col >= 0 && col < len(fitWidths) {
					if len(liveLay.ColWidths) != len(td.Headers) {
						liveLay.ColWidths = make([]float32, len(td.Headers))
					}
					liveLay.ColWidths[col] = fitWidths[col]
					liveLay.TableWidth = 0
				}
				if uiState != nil {
					uiState.CloseTableEditor()
					uiState.Rev++
				}
				c.AnimationFrame()
			}
			doCopyCol := func(col int) {
				flushCellEdit()
				_, _, cur, ok := locateTable()
				if !ok {
					cur = td
				}
				c.WriteClipboard(cur.CopyColText(col))
				if uiState != nil {
					uiState.CloseTableEditor()
				}
			}
			doDeleteCol := func(col int) {
				flushCellEdit()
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
				flushCellEdit()
				if col >= 0 && col < len(td.Headers) {
					mutateTable(func(d *TableData) { d.SetColAlign(col, a) })
				} else {
					mutateTable(func(d *TableData) { d.SetAllAlign(a) })
				}
			}
			doSortCol := func(col int, asc bool) {
				flushCellEdit()
				if col < 0 || col >= len(td.Headers) {
					return
				}
				mutateTable(func(d *TableData) { d.SortByCol(col, asc) })
				if liveLay != nil {
					clear(liveLay.RowHeights)
					clear(liveLay.MeasuredRowH)
				}
				if uiState != nil {
					uiState.CloseTableEditor()
				}
			}
			doCopyMarkdown := func() {
				flushCellEdit()
				_, _, cur, ok := locateTable()
				if !ok {
					cur = td
				}
				c.WriteClipboard(FormatTableAligned(cur))
				if uiState != nil {
					uiState.CloseTableEditor()
				}
			}

			// macOS 风格纯文字上下文菜单行渲染器（悬停即以实体 Accent 蓝底反白显示，禁用项置灰不可点）
			renderMacMenuItem := func(key, label string, disabled, danger bool) bool {
				itemRadius := float32(6)
				if glassEffect {
					itemRadius = 7
				}
				item := ui.Row(c.Key(key)).FillWidth().Padding(5, 10).Radius(itemRadius).AlignItems(ui.Center)
				if !disabled {
					item.Cursor(ui.CursorPointer)
				}
				fg := t.Text
				if disabled {
					fg = faintText.Alpha(0.45)
				} else if item.Hovered() {
					if danger {
						item.Background(t.Danger)
						fg = t.AccentText
					} else {
						item.Background(t.Accent)
						fg = t.AccentText
					}
				} else if danger {
					fg = t.Danger
				}
				item.Children(func() {
					ui.Text(c, label).FontSize(12.5).TextColor(fg)
				})
				if disabled {
					return false
				}
				return item.Clicked()
			}

			e.Padding(8, 0).Children(func() {
				if isTableActive && c.Shortcut(0, ui.KeyEscape) {
					flushCellEdit()
					wasMenuOnly := uiState.TableMenuOpen
					uiState.CloseTableEditor()
					if !wasMenuOnly {
						uiState.NeedMainEditorFocus = true
					}
					isTableActive = false
					activeRow = -2
					activeCol = -1
					selKind = ""
					selIdx = -1
				}

				tableWrap := ui.Column(c.Key(fmt.Sprintf("nt-wrap-%d", blk.Line))).FillWidth()
				tableHovered := tableWrap.Hovered()

				// 仅在未打开弹出菜单且未在拖拽时，点击表格外部自动退出编辑态
				if isTableActive && !uiState.TableMenuOpen && !uiState.TableCellPopoverOpen && !isTableDragging && !uiState.CellFormatBarActive && tableWrap.PressedOutside() {
					flushCellEdit()
					uiState.CloseTableEditor()
					isTableActive = false
					activeRow = -2
					activeCol = -1
					selKind = ""
					selIdx = -1
				}

				// 跨行共享列/行分割线与单元格悬停追踪（帧末更新，保证行/列胶囊手柄即时响应）
				nextHoverColDiv := -1
				nextHoverRowDiv := -2
				nextHoverRow := -2
				nextHoverCol := -1

				measuredRowH := func(rIdx int) float32 {
					if liveLay != nil {
						if liveLay.MeasuredRowH != nil && liveLay.MeasuredRowH[rIdx] > 20 {
							if liveLay.RowHeights != nil && liveLay.RowHeights[rIdx] > liveLay.MeasuredRowH[rIdx] {
								return liveLay.RowHeights[rIdx]
							}
							return liveLay.MeasuredRowH[rIdx]
						}
						if liveLay.RowHeights != nil && liveLay.RowHeights[rIdx] > 38 {
							return liveLay.RowHeights[rIdx]
						}
					}
					return 38
				}

				tableWrap.Children(func() {
					ui.Row(c.Key(fmt.Sprintf("nt-body-%d", blk.Line))).FillWidth().Gap(0).AlignItems(ui.Stretch).Children(func() {
						// 1. 左侧行胶囊手柄轨道（仅悬停该行、悬停手柄、行内编辑或整行选中时显现）
						ui.Column(c.Key(fmt.Sprintf("nt-lrail-%d", blk.Line))).Width(leftRailW).Shrink(0).Children(func() {
							ui.Box(c).FillWidth().Height(topHandleBandH + measuredRowH(-1))
							for rIdx := range td.Rows {
								rowNum := rIdx
								rh := measuredRowH(rowNum)
								rSelected := selKind == "row" && selIdx == rowNum
								rHovered := uiState != nil && uiState.HoverCellLine == blk.Line && uiState.HoverCellRow == rowNum
								rActive := isTableActive && selKind == "" && activeRow == rowNum

								rSlot := ui.Row(c.Key(fmt.Sprintf("trg-slot-%d-%d", blk.Line, rowNum))).
									FillWidth().Height(rh).AlignItems(ui.Center).Justify(ui.End).Padding(0, 2, 0, 0)
								slotHov := rSlot.Hovered()
								if slotHov {
									nextHoverRow = rowNum
								}

								rSlot.Children(func() {
									rowPill := ui.Button(c.Key(fmt.Sprintf("trg-%d-%d", blk.Line, rowNum)), "").
										KeepFocus().Label(i18n.Tf("选择第 %d 行", "Select Row %d", rowNum+1)).Tooltip(i18n.T("行操作菜单", "Row Options")).
										Width(10).Height(22).Padding(0).Radius(999).Cursor(ui.CursorPointer).
										AlignItems(ui.Center).Justify(ui.Center).Transition(uianim.ColorFade())
									pillHov := rowPill.Hovered()
									if pillHov {
										nextHoverRow = rowNum
									}
									showPill := rSelected || rHovered || rActive || slotHov || pillHov

									dotCol := ui.Transparent
									if rSelected {
										rowPill.Background(t.Accent).Border(1, t.Accent)
										dotCol = t.AccentText
									} else if pillHov {
										rowPill.Background(popBg).Border(1, accentBorder)
										dotCol = t.Accent
									} else if showPill {
										rowPill.Background(popBg).Border(1, line)
										dotCol = faintText
									} else {
										rowPill.Background(ui.Transparent).Border(0, ui.Transparent)
									}
									rowPill.DrawOver(func(p *ui.Painter, r ui.Rect) {
										if showPill {
											drawPillDots(p, r, true, dotCol)
										}
									})
									if rowPill.Clicked() && uiState != nil {
										if rSelected && uiState.TableMenuOpen {
											uiState.CloseTableEditor()
										} else {
											uiState.SelectTableAxis(blk.Line, "row", rowNum)
										}
									}
								})

								if uiState != nil && uiState.TableLine == blk.Line &&
									uiState.TableMenuOpen && uiState.TableMenuKind == "row" && uiState.TableMenuIndex == rowNum {
									ui.PopoverBase(c, rSlot, &uiState.TableMenuOpen, func(panel ui.Element) {
										panel.Margin(4, 0, 0, 0).MarginStart(14).MinWidth(168)
										styleMenuPanel(fmt.Sprintf("tbl-rmenu-%d-%d", blk.Line, rowNum), panel)
										panel.Children(func() {
											if renderMacMenuItem("rm-above", i18n.T("上方插入行", "Add Row Above"), false, false) {
												doInsertRowAbove(rowNum)
											}
											if renderMacMenuItem("rm-below", i18n.T("下方插入行", "Add Row Below"), false, false) {
												doInsertRowBelow(rowNum)
											}
											ui.Box(c).Height(1).Margin(3, 6).Background(menuDividerCol)
											if renderMacMenuItem("rm-up", i18n.T("向上移动", "Move Up"), rowNum <= 0, false) {
												doMoveRow(rowNum, rowNum-1)
											}
											if renderMacMenuItem("rm-down", i18n.T("向下移动", "Move Down"), rowNum >= len(td.Rows)-1, false) {
												doMoveRow(rowNum, rowNum+1)
											}
											ui.Box(c).Height(1).Margin(3, 6).Background(menuDividerCol)
											if renderMacMenuItem("rm-dup", i18n.T("复制整行到下方", "Duplicate Row"), false, false) {
												doDuplicateRow(rowNum)
											}
											if renderMacMenuItem("rm-copy", i18n.T("复制行内容", "Copy Row"), false, false) {
												doCopyRow(rowNum)
											}
											ui.Box(c).Height(1).Margin(3, 6).Background(menuDividerCol)
											if renderMacMenuItem("rm-del", i18n.T("删除行", "Delete Row"), false, true) {
												doDeleteRow(rowNum)
											}
										})
									})
								}
							}
						})

						// 2. 中间内容自适应横向滚动表格区
						scrollWrap := ui.Box(c.Key(fmt.Sprintf("nt-scrollwrap-%d", blk.Line))).Grow(1).MinWidth(0)
						wrapW := scrollWrap.LayoutBounds().W
						availW := wrapW - padLeft - padRight
						if wrapW <= 0 && liveLay != nil && liveLay.autoAvailW > 0 {
							// 表格滚回视口时先沿用原布局，避免首帧的窗口估值触发意外重排。
							availW = liveLay.autoAvailW
						} else if wrapW <= 0 {
							// 首帧尚无布局数据，先按窗口估算，绘制后即按实际正文宽度排版。
							windowW, _ := c.Size()
							availW = windowW - leftRailW - padLeft - padRight
						}

						var bufVer uint64
						if st != nil && st.Buffer != nil {
							bufVer = st.Buffer.Version()
						}
						var colWidths []float32
						colWidths, fitWidths = resolveTableColumnWidths(c, td, availW, fontFamily, cellFont, maxCellPadH, liveLay, bufVer, blk.Line)
						cols := len(colWidths)
						colLeftX := make([]float32, cols)
						colRightX := make([]float32, cols)
						gridContentW := float32(0)
						for j, cw := range colWidths {
							colLeftX[j] = gridContentW
							gridContentW += cw
							colRightX[j] = gridContentW
						}
						totalGridW := gridContentW + padLeft + padRight

						var scrollState *ui.ScrollState
						if liveLay != nil {
							scrollState = liveLay.Scroll
						}
						if scrollState == nil {
							scrollState = &ui.ScrollState{}
						}

						scrollWrap.Children(func() {
							scrollHost := ui.ScrollHorizontal(c.Key(fmt.Sprintf("nt-hscroll-%d", blk.Line))).
								FillWidth().TrackScroll(scrollState).Scrollbars(true)

							scrollHost.Children(func() {
								tableGrid := ui.Column(c.Key(fmt.Sprintf("nt-grid-%d", blk.Line))).
									Width(totalGridW).Shrink(0).Padding(topHandleBandH, padRight, padBottom, padLeft)

								var hdrRowEl ui.Element
								rowEls := make([]ui.Element, len(td.Rows))

								tableGrid.Children(func() {
									// 单元格渲染器
									cellLHPx, cellLHMul := RoundedLineMetrics(cellFont, 1.45)
									renderCell := func(rowIdx, colIdx int, text string, isHeader bool) {
										al := AlignLeft
										if colIdx < len(td.Aligns) {
											al = td.Aligns[colIdx]
										}
										editing := uiState != nil && uiState.TableLine == blk.Line &&
											uiState.TableSelKind == "" &&
											uiState.TableRow == rowIdx && uiState.TableCol == colIdx
										usePopEd := editing && uiState.CellUsePopover && uiState.TableCellPopoverOpen
										useInlineEd := editing && !usePopEd

										cellKey := fmt.Sprintf("tc-%d-%d-%d", blk.Line, rowIdx, colIdx)
										cellKeyID := blk.Line*100000 + (rowIdx+2)*1000 + colIdx
										cellBox := ui.Row(c.Key(cellKey)).Width(colWidths[colIdx]).Shrink(0).MinWidth(0).
											Border(0, ui.Transparent).Background(ui.Transparent).
											AlignItems(ui.Start).Justify(alignToUI(al)).Clip().
											Transition(uianim.ColorFade())
										// 列宽受限时先让出内边距，原地编辑态和阅读态共用同一文本起点。
										textW := min(fitWidths[colIdx]-2*maxCellPadH-tableMeasureSlack, tableLabelWidth(cellFont))
										cellPadH := clampFloat32((colWidths[colIdx]-textW)/2, minCellPadH, maxCellPadH)
										if useInlineEd {
											// editor.View 无行号槽时内置 textX=8px 与右侧 4px 留白，扣减后与阅读态严格 0px 对齐
											cellBox.Padding(cellPadV, max(0, cellPadH-4), cellPadV, max(0, cellPadH-8))
										} else {
											cellBox.Padding(cellPadV, cellPadH)
										}
										if cellBox.Hovered() {
											nextHoverRow = rowIdx
											nextHoverCol = colIdx
											if !editing && uiState != nil {
												recordSubEditorReadHeight(cellBox, &uiState.cellFit, cellKeyID, cellPadV*2)
											}
										}

										var cellEd *editor.State
										var popEdActive bool
										setupCellEd := func(inlineMode bool) {
											if uiState.CellEditor == nil || uiState.CellEditor.Buffer == nil {
												uiState.SelectTableCell(blk.Line, rowIdx, colIdx, text)
											}
											cellEd = uiState.CellEditor
											headerW := 0
											if isHeader && inlineMode {
												headerW = 700
											}
											if inlineMode {
												cellTheme := buildSubEditorTheme(spec, t, t.Text, t.Accent, codeCol, t.Accent)
												cellEd.Theme = cellTheme
												cellEd.Font = ui.Font{Family: fontFamily, Size: cellFont, Weight: headerW}
												cellEd.LineHeight = cellLHMul

												curSubVer := cellEd.Buffer.Version()
												curSel := cellEd.Selection()
												if curSubVer != uiState.CellDecVer || curSel.Anchor != uiState.CellDecAnchor || curSel.Head != uiState.CellDecHead {
													subDec := Compute(cellEd, Options{
														FontFamily:        fontFamily,
														BaseFontSize:      cellFont,
														ThemeSpec:         spec,
														CompactBlankLines: false,
														SubEditor:         true,
														InlineOnly:        true,
														OnOpenLink:        onOpenLink,
													})
													cellEd.SetReplacements(subDec.Replacements)
													cellEd.SetBlocks(subDec.Blocks)
													cellEd.SetLineStyles(subDec.LineStyles)
													cellEd.TextBackgrounds = nil
													uiState.CellCodeBgs = subDec.TextBackgrounds
													uiState.CellDecVer = curSubVer
													uiState.CellDecAnchor = curSel.Anchor
													uiState.CellDecHead = curSel.Head
												}
											} else {
												popTheme := buildSubEditorTheme(spec, t, t.Text, t.Accent, codeCol, t.Accent)
												cellEd.Theme = popTheme
												cellEd.Font = ui.Font{Family: MonoFont, Size: max(float32(12), cellFont-0.5)}
												cellEd.LineHeight = 1.5
												cellEd.SetReplacements(nil)
												cellEd.SetBlocks(nil)
												cellEd.SetLineStyles(nil)
												cellEd.TextBackgrounds = nil
												uiState.CellCodeBgs = nil
											}
											cellEd.SoftWrap = true
											cellEd.FitContent = true
											cellEd.NoScrollbars = true
											cellEd.NoActiveLine = true
											cellEd.NoFolding = true
											cellEd.NoIndentGuides = true
											cellEd.LineNumbers = editor.LineNumbersOff

											rCur, cCur := rowIdx, colIdx
											moveToNextRow := func() {
												flushCellEdit()
												_, _, curTD, ok := locateTable()
												if !ok {
													curTD = td
												}
												nextRow := rCur + 1
												if nextRow >= len(curTD.Rows) {
													mutateTable(func(d *TableData) { d.AddRow() })
													if liveLay != nil {
														liveLay.InsertRow(len(curTD.Rows))
													}
													uiState.SelectTableCell(blk.Line, len(curTD.Rows), cCur, "")
												} else {
													nextVal := ""
													if cCur < len(curTD.Rows[nextRow]) {
														nextVal = curTD.Rows[nextRow][cCur]
													}
													uiState.SelectTableCell(blk.Line, nextRow, cCur, nextVal)
												}
											}
											moveByTab := func(prev bool) {
												flushCellEdit()
												_, _, curTD, ok := locateTable()
												if !ok {
													curTD = td
												}
												numCols := len(curTD.Headers)
												if numCols == 0 {
													return
												}
												nr, nc := rCur, cCur
												if prev {
													nc--
													if nc < 0 {
														nc = numCols - 1
														nr--
														if nr < -1 {
															return
														}
													}
												} else {
													nc++
													if nc >= numCols {
														nc = 0
														nr++
														if nr >= len(curTD.Rows) {
															mutateTable(func(d *TableData) { d.AddRow() })
															if liveLay != nil {
																liveLay.InsertRow(len(curTD.Rows))
															}
															uiState.SelectTableCell(blk.Line, len(curTD.Rows), 0, "")
															return
														}
													}
												}
												nextVal := ""
												if nr == -1 && nc < len(curTD.Headers) {
													nextVal = curTD.Headers[nc]
												} else if nr >= 0 && nr < len(curTD.Rows) && nc < len(curTD.Rows[nr]) {
													nextVal = curTD.Rows[nr][nc]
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
														flushCellEdit()
														uiState.CloseTableEditor()
														uiState.NeedMainEditorFocus = true
														return true
													}
													if ev.Key == ui.KeyEnter && (ev.Mods == ui.Ctrl || ev.Mods == ui.Super) {
														doInsertRowBelow(rCur)
														return true
													}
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
										}
										if editing {
											setupCellEd(useInlineEd)
											popEdActive = usePopEd
										}

										displayText := text
										if usePopEd && cellEd != nil && cellEd.Buffer != nil {
											displayText = editableToCellMarkdown(cellEd.Buffer.String())
										}

										var linkInCell string
										cellBox.Children(func() {
											if useInlineEd && cellEd != nil {
												pillWrap := ui.Box(c).Grow(1).FillWidth()
												AttachSubEditorCodePills(pillWrap, cellEd, uiState.CellCodeBgs)
												pillWrap.Children(func() {
													edEl := editor.View(c.Key(cellKey+"-ed"), cellEd).
														Grow(1).FillWidth().FocusRingColor(ui.Transparent)
													if b := edEl.Bounds(); b.W > 0 && b.H > 0 {
														uiState.CellEditorBounds = b
													}
													fallbackCellH := float32(0)
													if liveLay != nil && liveLay.MeasuredRowH[rowIdx] > cellPadV*2 {
														fallbackCellH = liveLay.MeasuredRowH[rowIdx] - cellPadV*2
													}
													guardSubEditorFitContent(edEl, cellEd, &uiState.cellFit, cellKeyID, fallbackCellH)
													if uiState.CellNeedFocus {
														edEl.Focus()
														uiState.CellNeedFocus = false
													}
												})
												if ver := cellEd.Buffer.Version(); ver != uiState.CellEditorSyncVer {
													uiState.CellEditorSyncVer = ver
													val := editableToCellMarkdown(cellEd.Buffer.String())
													uiState.CellDraft = val
													mutateTable(func(d *TableData) { d.SetCell(rowIdx, colIdx, val) })
												}
												return
											}

											if strings.TrimSpace(displayText) == "" {
												ph := " "
												if isHeader && isTableActive {
													ph = i18n.T("列名", "Column")
												}
												ui.Text(c, ph).Font(fontFamily).FontSize(cellFont).FixedLineHeight(cellLHPx).TextColor(faintText.Alpha(0.45))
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
											cellFinds := cellFindsFor(displayText, rowIdx, colIdx)
											visLines := splitCellVisualLines(displayText)
											if len(visLines) <= 1 {
												_, linkInCell = renderInlineMarkdownText(c, displayText, inlineRichOpts{
													FontFamily:            fontFamily,
													FontSize:              cellFont,
													TextColor:             t.Text,
													CodeColor:             codeCol,
													CodeBg:                codeBg,
													AccentColor:           t.Accent,
													BoldBase:              isHeader,
													Align:                 alignToUI(al),
													LineHeight:            1.45,
													FixedLineHeight:       cellLHPx,
													MatchEditorInlineCode: true,
													BreakLongTokens:       true,
													FindMatches:           cellFinds,
													DarkTheme:             t.Dark,
												})
											} else {
												ui.Column(c).Grow(1).MinWidth(0).FillWidth().Gap(0).Children(func() {
													searchFrom := 0
													for _, ln := range visLines {
														var subFinds []FindMatch
														if len(cellFinds) > 0 && ln != "" {
															if relIdx := strings.Index(displayText[searchFrom:], ln); relIdx >= 0 {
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
															FontFamily:            fontFamily,
															FontSize:              cellFont,
															TextColor:             t.Text,
															CodeColor:             codeCol,
															CodeBg:                codeBg,
															AccentColor:           t.Accent,
															BoldBase:              isHeader,
															Align:                 alignToUI(al),
															LineHeight:            1.45,
															FixedLineHeight:       cellLHPx,
															MatchEditorInlineCode: true,
															BreakLongTokens:       true,
															FindMatches:           subFinds,
															DarkTheme:             t.Dark,
														})
														if linkInCell == "" && l != "" {
															linkInCell = l
														}
													}
												})
											}
										})
										if popEdActive && cellEd != nil {
											popOpen := uiState.TableCellPopoverOpen
											ui.Overlay(c, func() {
												panel := ui.Box(c).Role(ui.RolePopup).AttachTo(cellBox, ui.AnchorBottomStart, ui.AnchorTopStart).OnClick(func() {})
												panel.Margin(4, 0, 0, 0).MinWidth(clampFloat32(colWidths[colIdx], 240, 440)).MaxWidth(480).
													Transition(uianim.MicroPop())
												styleMenuPanel(fmt.Sprintf("tbl-cellpop-%d-%d-%d", blk.Line, rowIdx, colIdx), panel)
												panel.Children(func() {
													ui.Column(c).FillWidth().Padding(4, 6).Gap(5).Children(func() {
														inBox := ui.Box(c).FillWidth().Padding(5, 4).Radius(6).
															Background(t.Background).Border(1, t.Border.Alpha(0.75))
														inBox.Children(func() {
															edEl := editor.View(c.Key(cellKey+"-ed"), cellEd).
																FillWidth().FocusRingColor(ui.Transparent)
															if b := edEl.Bounds(); b.W > 0 && b.H > 0 {
																uiState.CellEditorBounds = b
															}
															if uiState.CellNeedFocus {
																edEl.Focus()
																uiState.CellNeedFocus = false
															}
														})
														if ver := cellEd.Buffer.Version(); ver != uiState.CellEditorSyncVer {
															uiState.CellEditorSyncVer = ver
															val := editableToCellMarkdown(cellEd.Buffer.String())
															uiState.CellDraft = val
															mutateTable(func(d *TableData) { d.SetCell(rowIdx, colIdx, val) })
														}
														ui.Text(c, i18n.T("实时预览 · Tab 下一格 · Esc 完成", "Live preview · Tab next · Esc done")).
															FontSize(10.5).TextColor(faintText).KeepFocus()
													})
												})
												if panel.OverlayShortcut(0, ui.KeyEscape) || (!uiState.CellFormatBarActive && panel.PressedOutside()) {
													popOpen = false
												}
											})
											if !popOpen && uiState.TableLine == blk.Line && uiState.TableRow == rowIdx && uiState.TableCol == colIdx {
												flushCellEdit()
												uiState.CloseTableEditor()
											}
										}
										if !editing && uiState != nil {
											rIdx, cIdx, hdr, cellText, cellLink := rowIdx, colIdx, isHeader, text, linkInCell
											cellKeyTag := (rIdx+2)*10000 + cIdx
											cellBox.Selectable()
											cellBox.HandleInput(func(ev ui.InputEvent) bool {
												if ev.Kind == ui.InputPointerDown && ev.Button == 1 {
													return true
												}
												if ev.Kind == ui.InputPointerUp && ev.Button == 1 && !ev.Canceled {
													flushCellEdit()
													CollapseMainEditorSelection(st, uiState)
													if hdr {
														uiState.SelectTableAxis(blk.Line, "col", cIdx)
													} else {
														uiState.SelectTableAxis(blk.Line, "row", rIdx)
													}
													return true
												}
												return false
											})
											cellBox.ObserveInput(func(ev ui.InputEvent) {
												switch ev.Kind {
												case ui.InputPointerDown:
													if ev.Button == 0 && ev.Mods == 0 && ev.Clicks == 1 {
														uiState.cellPress = htmlBlockPressState{
															active:     true,
															blockLine:  blk.Line,
															targetLine: cellKeyTag,
															url:        cellLink,
															x:          ev.X,
															y:          ev.Y,
														}
													} else {
														uiState.cellPress.active = false
													}
												case ui.InputPointerUp:
													if !uiState.cellPress.active || uiState.cellPress.blockLine != blk.Line || uiState.cellPress.targetLine != cellKeyTag {
														return
													}
													p := uiState.cellPress
													uiState.cellPress.active = false
													if ev.Canceled || ev.Button != 0 || ev.Mods != 0 {
														return
													}
													dx, dy := ev.X-p.x, ev.Y-p.y
													if dx*dx+dy*dy <= 16 {
														if p.url != "" && onOpenLink != nil && len(parseInlineMarkdownSegs(cellText)) == 1 {
															onOpenLink(p.url)
															return
														}
														flushCellEdit()
														CollapseMainEditorSelection(st, uiState)
														uiState.SelectTableCell(blk.Line, rIdx, cIdx, cellText)
													}
												}
											})
										}
									}

									// 表头行（透明底色，仅靠加粗字体与底线区隔）
									hdrRowEl = ui.Row(c.Key(fmt.Sprintf("tr-%d-hdr", blk.Line))).FillWidth().AlignItems(ui.Stretch)
									if liveLay != nil && liveLay.RowHeights[-1] > 0 {
										hdrRowEl.MinHeight(liveLay.RowHeights[-1])
									}
									hdrRowEl.Children(func() {
										for j, h := range td.Headers {
											renderCell(-1, j, h, true)
										}
									})
									if liveLay != nil {
										if liveLay.MeasuredRowH == nil {
											liveLay.MeasuredRowH = make(map[int]float32)
										}
										if mh := hdrRowEl.LayoutBounds().H; mh > 20 {
											if math.Abs(float64(mh-liveLay.MeasuredRowH[-1])) > 0.5 {
												c.AnimationFrame()
											}
											liveLay.MeasuredRowH[-1] = mh
										}
									}

									// 数据行（透明无斑马纹，行间零间距以保证竖线与选框完全连续）
									if len(td.Rows) == 0 {
										emptyRow := ui.Row(c.Key(fmt.Sprintf("tr-%d-empty", blk.Line))).FillWidth().
											Padding(10, 14).Justify(ui.Center).Cursor(ui.CursorPointer)
										emptyRow.Children(func() {
											ui.Text(c, i18n.T("点击此处添加第一行", "Click to add a row")).FontSize(12).TextColor(faintText)
										})
										if emptyRow.Clicked() {
											doInsertRowBelow(-1)
										}
									} else {
										for rIdx, row := range td.Rows {
											rowEl := ui.Row(c.Key(fmt.Sprintf("tr-%d-%d", blk.Line, rIdx))).FillWidth().AlignItems(ui.Stretch)
											if liveLay != nil && liveLay.RowHeights[rIdx] > 0 {
												rowEl.MinHeight(liveLay.RowHeights[rIdx])
											}
											rowEl.Children(func() {
												for j := 0; j < cols; j++ {
													cellText := ""
													if j < len(row) {
														cellText = row[j]
													}
													renderCell(rIdx, j, cellText, false)
												}
											})
											rowEls[rIdx] = rowEl
											if liveLay != nil {
												if liveLay.MeasuredRowH == nil {
													liveLay.MeasuredRowH = make(map[int]float32)
												}
												if mh := rowEl.LayoutBounds().H; mh > 20 {
													if math.Abs(float64(mh-liveLay.MeasuredRowH[rIdx])) > 0.5 {
														c.AnimationFrame()
													}
													liveLay.MeasuredRowH[rIdx] = mh
												}
											}
										}
									}

									// 计算各行底线 Y 坐标用于放置零占位的绝对定位行高/列宽拖拽热区
									curHdrH := hdrRowEl.LayoutBounds().H
									if curHdrH <= 20 {
										curHdrH = measuredRowH(-1)
									} else if liveLay != nil && liveLay.RowHeights[-1] > curHdrH {
										curHdrH = liveLay.RowHeights[-1]
									}
									cumY := topHandleBandH + curHdrH
									rowBottomY := make([]float32, len(td.Rows)+1)
									rowBottomY[0] = cumY
									for rIdx := range td.Rows {
										rh := float32(0)
										if rowEls[rIdx] != (ui.Element{}) {
											rh = rowEls[rIdx].LayoutBounds().H
										}
										if rh <= 20 {
											rh = measuredRowH(rIdx)
										} else if liveLay != nil && liveLay.RowHeights[rIdx] > rh {
											rh = liveLay.RowHeights[rIdx]
										}
										cumY += rh
										rowBottomY[rIdx+1] = cumY
									}
									estGridContentH := max(float32(38), cumY-topHandleBandH)

									// 行高拖拽底边热区（位于各行底线居中 6px，不产生行间距断层）
									bindRowResizeHit := func(rowIdx int, yPos float32, refH float32) {
										rdivKey := fmt.Sprintf("trd-%d-%d", blk.Line, rowIdx)
										rdiv := ui.Box(c.Key(rdivKey)).KeepFocus().Absolute().
											Left(padLeft).Top(yPos - 3).Width(gridContentW).Height(6).
											ZIndex(2).Cursor(ui.CursorResizeRow)

										if uiState != nil && liveLay != nil {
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
													uiState.DragTableLine = blk.Line
													uiState.DragKind = "row"
													uiState.DragIndex = rowIdx
													uiState.DragHandleKey = rdivKey
													uiState.DragAccum = 0
													// 自动换行后的实际行高可能高于之前设置的最小行高。
													uiState.DragStartA = refH
													uiState.DragLivePx = int(math.Round(float64(refH)))
													isTableDragging = true
												}
												if dy != 0 {
													uiState.DragAccum += dy
													nextH := clampFloat32(uiState.DragStartA+uiState.DragAccum, 32, max(360, uiState.DragStartA))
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
									}
									bindRowResizeHit(-1, rowBottomY[0], curHdrH)
									for rIdx := range td.Rows {
										rh := rowBottomY[rIdx+1] - rowBottomY[rIdx]
										bindRowResizeHit(rIdx, rowBottomY[rIdx+1], rh)
									}

									// 列宽独立拖拽热区（每列右边框 10px 命中带，双击恢复该列内容自适应宽度）
									for j := 0; j < cols; j++ {
										colIdx := j
										divKey := fmt.Sprintf("tcd-%d-%d", blk.Line, colIdx)
										div := ui.Box(c.Key(divKey)).KeepFocus().Absolute().
											Left(padLeft + colRightX[colIdx] - 5).Top(topHandleBandH).
											Width(10).Height(estGridContentH).ZIndex(3).Cursor(ui.CursorResizeColumn)

										if uiState != nil && liveLay != nil {
											dx, _, held := div.Dragged()
											if div.DoubleClicked() {
												doFitColWidth(colIdx)
												uiState.DragTableLine = -1
												uiState.DragKind = ""
												uiState.DragHandleKey = ""
												uiState.DragAccum = 0
												uiState.DragLivePx = 0
											} else if held {
												if uiState.DragHandleKey != divKey {
													uiState.DragTableLine = blk.Line
													uiState.DragKind = "col"
													uiState.DragIndex = colIdx
													uiState.DragHandleKey = divKey
													uiState.DragAccum = 0
													uiState.DragStartA = colWidths[colIdx]
													uiState.DragLivePx = int(math.Round(float64(colWidths[colIdx])))
													isTableDragging = true
												}
												if dx != 0 {
													uiState.DragAccum += dx
													nextW := clampFloat32(uiState.DragStartA+uiState.DragAccum, minColW, max(maxColW, uiState.DragStartA))
													if len(liveLay.ColWidths) != cols {
														liveLay.ColWidths = make([]float32, cols)
													}
													liveLay.ColWidths[colIdx] = nextW
													uiState.DragLivePx = int(math.Round(float64(nextW)))
													c.AnimationFrame()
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
									}

									// 顶部列胶囊手柄（居中骑跨在每列表头上边，仅悬停该列表头、编辑该列表头或选中该列时显现）
									for j := 0; j < cols; j++ {
										colIdx := j
										cSelected := selKind == "col" && selIdx == colIdx
										cHovered := uiState != nil && uiState.HoverCellLine == blk.Line && uiState.HoverCellRow == -1 && uiState.HoverCellCol == colIdx
										cActive := isTableActive && selKind == "" && activeRow == -1 && activeCol == colIdx

										pillWrap := ui.Row(c.Key(fmt.Sprintf("tcg-slot-%d-%d", blk.Line, colIdx))).Absolute().
											Left(padLeft + colLeftX[colIdx] + colWidths[colIdx]*0.5 - 13).
											Top(topHandleBandH - 7).Width(26).Height(14).ZIndex(4).
											AlignItems(ui.Center).Justify(ui.Center)
										wrapHov := pillWrap.Hovered()
										if wrapHov {
											nextHoverRow = -1
											nextHoverCol = colIdx
										}

										pillWrap.Children(func() {
											colPill := ui.Button(c.Key(fmt.Sprintf("tcg-%d-%d", blk.Line, colIdx)), "").
												KeepFocus().Label(i18n.Tf("选择第 %d 列", "Select Column %d", colIdx+1)).Tooltip(i18n.T("列操作菜单", "Column Options")).
												Width(22).Height(10).Padding(0).Radius(999).Cursor(ui.CursorPointer).
												AlignItems(ui.Center).Justify(ui.Center).Transition(uianim.ColorFade())
											pillHov := colPill.Hovered()
											if pillHov {
												nextHoverRow = -1
												nextHoverCol = colIdx
											}
											showPill := cSelected || cHovered || cActive || wrapHov || pillHov

											dotCol := ui.Transparent
											if cSelected {
												colPill.Background(t.Accent).Border(1, t.Accent)
												dotCol = t.AccentText
											} else if pillHov {
												colPill.Background(popBg).Border(1, accentBorder)
												dotCol = t.Accent
											} else if showPill {
												colPill.Background(popBg).Border(1, line)
												dotCol = faintText
											} else {
												colPill.Background(ui.Transparent).Border(0, ui.Transparent)
											}
											colPill.DrawOver(func(p *ui.Painter, r ui.Rect) {
												if showPill {
													drawPillDots(p, r, false, dotCol)
												}
											})

											if colPill.Clicked() && uiState != nil {
												if cSelected && uiState.TableMenuOpen {
													uiState.CloseTableEditor()
												} else {
													uiState.SelectTableAxis(blk.Line, "col", colIdx)
												}
											}

											if uiState != nil && uiState.TableLine == blk.Line &&
												uiState.TableMenuOpen && uiState.TableMenuKind == "col" && uiState.TableMenuIndex == colIdx {
												cNum := colIdx
												ui.PopoverBase(c, colPill, &uiState.TableMenuOpen, func(panel ui.Element) {
													panel.Margin(6, 0, 0, 0).MinWidth(186)
													styleMenuPanel(fmt.Sprintf("tbl-cmenu-%d-%d", blk.Line, cNum), panel)
													panel.Children(func() {
														if renderMacMenuItem("cm-sort-asc", i18n.T("升序排列", "Sort Ascending"), false, false) {
															doSortCol(cNum, true)
														}
														if renderMacMenuItem("cm-sort-desc", i18n.T("降序排列", "Sort Descending"), false, false) {
															doSortCol(cNum, false)
														}
														ui.Box(c).Height(1).Margin(3, 6).Background(menuDividerCol)
														if renderMacMenuItem("cm-left", i18n.T("左侧插入列", "Add Column Before"), false, false) {
															doInsertColLeft(cNum)
														}
														if renderMacMenuItem("cm-right", i18n.T("右侧插入列", "Add Column After"), false, false) {
															doInsertColRight(cNum)
														}
														ui.Box(c).Height(1).Margin(3, 6).Background(menuDividerCol)
														if renderMacMenuItem("cm-mv-l", i18n.T("向左移动", "Move Left"), cNum <= 0, false) {
															doMoveCol(cNum, cNum-1)
														}
														if renderMacMenuItem("cm-mv-r", i18n.T("向右移动", "Move Right"), cNum >= len(td.Headers)-1, false) {
															doMoveCol(cNum, cNum+1)
														}
														ui.Box(c).Height(1).Margin(3, 6).Background(menuDividerCol)
														curColAl := AlignLeft
														if cNum < len(td.Aligns) {
															curColAl = td.Aligns[cNum]
														}
														alRow := ui.Row(c).FillWidth().Gap(3)
														if glassEffect {
															alRow.Margin(2, 4).Padding(2).Radius(7).
																Background(liquidglass.FillSubtle(t.Dark)).
																Border(1, liquidglass.HairlineBorder(t.Dark))
														} else {
															alRow.Padding(2, 4)
														}
														alRow.Children(func() {
															alBtn := func(k string, ic *ui.SVG, a TableAlign, tip string) {
																b := ui.Button(c.Key(k), "").KeepFocus().Label(tip).Tooltip(tip).
																	Grow(1).Height(24).Padding(0).Radius(5).Border(0, ui.Transparent).
																	AlignItems(ui.Center).Justify(ui.Center).Cursor(ui.CursorPointer)
																if glassEffect {
																	if curColAl == a {
																		liquidglass.ApplyActivePill(b, t.Dark, 5).TextColor(t.Accent)
																	} else if b.Hovered() {
																		b.Background(liquidglass.FillSubtle(t.Dark)).TextColor(t.Text)
																	} else {
																		b.Background(ui.Transparent).TextColor(t.TextMuted)
																	}
																} else {
																	if curColAl == a {
																		b.Background(accentSoft).TextColor(t.Accent)
																	} else if b.Hovered() {
																		b.Background(hoverBg).TextColor(t.Text)
																	} else {
																		b.Background(hoverBg.Alpha(0.55)).TextColor(t.TextMuted)
																	}
																}
																b.Children(func() { ui.Icon(c, ic).FontSize(13.5) })
																if b.Clicked() {
																	doApplyAlign(cNum, a)
																}
															}
															alBtn("cm-al-l", icons.AlignLeft, AlignLeft, i18n.T("左对齐", "Left"))
															alBtn("cm-al-c", icons.AlignCenter, AlignCenter, i18n.T("居中对齐", "Center"))
															alBtn("cm-al-r", icons.AlignRight, AlignRight, i18n.T("右对齐", "Right"))
														})
														ui.Box(c).Height(1).Margin(3, 6).Background(menuDividerCol)
														if renderMacMenuItem("cm-fit", i18n.T("自适应列宽", "Fit Width to Content"), false, false) {
															doFitColWidth(cNum)
														}
														if renderMacMenuItem("cm-auto-widths", i18n.T("恢复整表自适应", "Restore Automatic Widths"), false, false) {
															liveLay.resetColumnWidths()
															uiState.CloseTableEditor()
															c.AnimationFrame()
														}
														if renderMacMenuItem("cm-copy-col", i18n.T("复制整列", "Copy Column"), false, false) {
															doCopyCol(cNum)
														}
														if renderMacMenuItem("cm-copy-md", i18n.T("复制为 Markdown", "Copy Table as Markdown"), false, false) {
															doCopyMarkdown()
														}
														ui.Box(c).Height(1).Margin(3, 6).Background(menuDividerCol)
														if renderMacMenuItem("cm-del-col", i18n.T("删除列", "Delete Column"), len(td.Headers) <= 1, true) {
															doDeleteCol(cNum)
														}
														if renderMacMenuItem("cm-del-tbl", i18n.T("删除表格", "Delete Table"), false, true) {
															deleteWholeTable()
														}
													})
												})
											}
										})
									}
								})

								// 在 tableGrid 顶层一次绘制所有连续分割线、拖拽高亮导引线与整行/整列选中外框（零断层、零滞后）
								tableGrid.DrawOver(func(p *ui.Painter, r ui.Rect) {
									if r.W <= 0 || r.H <= 0 {
										return
									}
									tableLeft := r.X + padLeft
									tableTop := r.Y + topHandleBandH
									tableBottom := r.Y + r.H - padBottom
									if tableBottom <= tableTop {
										return
									}

									hdrH := float32(0)
									if hdrRowEl != (ui.Element{}) {
										hdrH = hdrRowEl.LayoutBounds().H
									}
									if hdrH <= 20 {
										hdrH = measuredRowH(-1)
									} else if liveLay != nil && liveLay.RowHeights[-1] > hdrH {
										hdrH = liveLay.RowHeights[-1]
									}
									hdrBottom := min(tableBottom, tableTop+hdrH)

									rowYs := make([]float32, len(rowEls)+1)
									rowYs[0] = hdrBottom
									yCur := hdrBottom
									for i := range rowEls {
										var rh float32
										if i == len(rowEls)-1 {
											yCur = tableBottom
											rowYs[i+1] = yCur
											continue
										}
										if rowEls[i] != (ui.Element{}) {
											rh = rowEls[i].LayoutBounds().H
										}
										if rh <= 20 {
											rh = measuredRowH(i)
										} else if liveLay != nil && liveLay.RowHeights[i] > rh {
											rh = liveLay.RowHeights[i]
										}
										yCur = min(tableBottom, yCur+rh)
										rowYs[i+1] = yCur
									}

									// 1. 连续垂直列分隔线（仅内部列间展示极淡 1px 细线；悬停或拖拽某列边框时整列亮起 2px 强调导引线）
									showActiveCols := isTableActive || tableHovered || isTableDragging
									for j := 0; j < cols; j++ {
										x := tableLeft + colRightX[j]
										isDragCol := isTableDragging && uiState.DragKind == "col" && uiState.DragIndex == j
										isHovCol := uiState != nil && uiState.HoverColDivLine == blk.Line && uiState.HoverColDivIdx == j
										if isDragCol || isHovCol {
											p.Fill(ui.Rect{X: x - 1, Y: tableTop, W: 2, H: tableBottom - tableTop}, t.Accent.Alpha(0.90), 0)
										} else if j < cols-1 {
											colAlpha := float32(0.32)
											if showActiveCols {
												colAlpha = 0.55
											}
											p.Fill(ui.Rect{X: x - 0.5, Y: tableTop, W: 1, H: tableBottom - tableTop}, t.Border.Alpha(colAlpha), 0)
										}
									}

									// 2. 表头底线（1.5px 清晰线）与各数据行水平分隔线
									isRowDragOrHov := func(rowIdx int) bool {
										if isTableDragging && uiState.DragKind == "row" && uiState.DragIndex == rowIdx {
											return true
										}
										return uiState != nil && uiState.HoverRowDivLine == blk.Line && uiState.HoverRowDivIdx == rowIdx
									}
									if isRowDragOrHov(-1) {
										p.Fill(ui.Rect{X: tableLeft, Y: hdrBottom - 1, W: gridContentW, H: 2}, t.Accent.Alpha(0.90), 0)
									} else {
										p.Fill(ui.Rect{X: tableLeft, Y: hdrBottom - 0.75, W: gridContentW, H: 1.5}, lineStrong, 0)
									}
									for i := range rowEls {
										yb := rowYs[i+1]
										if isRowDragOrHov(i) {
											p.Fill(ui.Rect{X: tableLeft, Y: yb - 1, W: gridContentW, H: 2}, t.Accent.Alpha(0.90), 0)
										} else {
											p.Fill(ui.Rect{X: tableLeft, Y: yb - 0.5, W: gridContentW, H: 1}, line.Alpha(0.70), 0)
										}
									}

									// 3. 整列或整行选中时的连续圆角强调框
									if selKind == "col" && selIdx >= 0 && selIdx < cols {
										selRect := ui.Rect{
											X: tableLeft + colLeftX[selIdx] + 0.75,
											Y: tableTop + 0.75,
											W: max(0, colWidths[selIdx]-1.5),
											H: max(0, tableBottom-tableTop-1.5),
										}
										p.Fill(selRect, accentSoft, 5)
										p.Stroke(selRect, t.Accent, 5, 1.5)
									} else if selKind == "row" && selIdx >= 0 && selIdx < len(rowEls) {
										rt := rowYs[selIdx]
										rb := rowYs[selIdx+1]
										selRect := ui.Rect{
											X: tableLeft + 0.75,
											Y: rt + 0.75,
											W: max(0, gridContentW-1.5),
											H: max(0, rb-rt-1.5),
										}
										p.Fill(selRect, accentSoft, 5)
										p.Stroke(selRect, t.Accent, 5, 1.5)
									}
								})
							})

							// 横向溢出时左右边缘平滑渐隐提示
							scrollWrap.DrawOver(func(p *ui.Painter, r ui.Rect) {
								// LayoutBounds 返回上一帧尺寸。分屏、侧栏或窗口改变后主动重排一次。
								if r.W > 0 && r.W != wrapW {
									p.AnimationFrame()
								}
								if scrollState == nil || scrollState.MaxX <= 2 || r.W <= 32 {
									return
								}
								fadeW := float32(28)
								y := r.Y + topHandleBandH
								h := max(0, r.H-topHandleBandH)
								if h <= 0 {
									return
								}
								if scrollState.X < scrollState.MaxX-1 {
									p.FillGradient(ui.Rect{X: r.X + r.W - fadeW, Y: y, W: fadeW, H: h}, ui.LinearGradient{
										From:  t.Background.Alpha(0),
										To:    t.Background.Alpha(0.95),
										Angle: 90,
									}, 0)
									p.Fill(ui.Rect{X: r.X + r.W - 1, Y: y, W: 1, H: h}, t.Border.Alpha(0.45), 0)
								}
								if scrollState.X > 1 {
									p.FillGradient(ui.Rect{X: r.X, Y: y, W: fadeW, H: h}, ui.LinearGradient{
										From:  t.Background.Alpha(0.95),
										To:    t.Background.Alpha(0),
										Angle: 90,
									}, 0)
									p.Fill(ui.Rect{X: r.X, Y: y, W: 1, H: h}, t.Border.Alpha(0.45), 0)
								}
							})

							// 拖拽调整列宽/行高时的轻量像素读数浮标（绝不推挤表格布局）
							if isTableDragging && uiState.DragLivePx > 0 {
								dimLbl := i18n.Tf("列宽 %dpx", "Width %dpx", uiState.DragLivePx)
								if uiState.DragKind == "row" {
									dimLbl = i18n.Tf("行高 %dpx", "Height %dpx", uiState.DragLivePx)
								}
								badge := ui.Row(c.Key(fmt.Sprintf("nt-drag-badge-%d", blk.Line))).Absolute().Right(8).Top(12).
									Padding(3, 9).ZIndex(5).PassThrough()
								if glassEffect {
									liquidglass.Apply(badge, t, liquidglass.KindCapsule, 999)
								} else {
									badge.Radius(6).Background(popBg).Border(1, t.Accent.Alpha(0.55))
								}
								badge.Children(func() {
									ui.Text(c, dimLbl).FontSize(11).Bold().TextColor(t.Accent)
								})
							}
						})
					})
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
