package icons

import "github.com/egoist/mygo/ui"

// 表格编辑浮动工具栏与行/列手柄使用的极简线性图标（16×16，统一 1.5 线宽）。
var (
	// AlignLeft 左对齐
	AlignLeft = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M2.5 4h11M2.5 8h7M2.5 12h9"/></svg>`))

	// AlignCenter 居中对齐
	AlignCenter = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M2.5 4h11M4.5 8h7M3.5 12h9"/></svg>`))

	// AlignRight 右对齐
	AlignRight = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M2.5 4h11M6.5 8h7M4.5 12h9"/></svg>`))

	// RowInsertAbove 上方插入行
	RowInsertAbove = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="8.5" width="11" height="5" rx="1.2"/><path d="M8 2v4.5M5.8 4.2h4.4"/></svg>`))

	// RowInsertBelow 下方插入行
	RowInsertBelow = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="2.5" width="11" height="5" rx="1.2"/><path d="M8 9.5V14M5.8 11.8h4.4"/></svg>`))

	// ColInsertLeft 左侧插入列
	ColInsertLeft = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="8.5" y="2.5" width="5" height="11" rx="1.2"/><path d="M2 8h4.5M4.2 5.8v4.4"/></svg>`))

	// ColInsertRight 右侧插入列
	ColInsertRight = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="2.5" width="5" height="11" rx="1.2"/><path d="M9.5 8H14M11.8 5.8v4.4"/></svg>`))

	// RowDelete 删除行（横向条 + 叉号）
	RowDelete = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="2.5" width="11" height="5" rx="1.2"/><path d="M6.3 10.3l3.4 3.4M9.7 10.3l-3.4 3.4"/></svg>`))

	// ColDelete 删除列（竖向条 + 叉号）
	ColDelete = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="2.5" width="5" height="11" rx="1.2"/><path d="M10.3 6.3l3.4 3.4M13.7 6.3l-3.4 3.4"/></svg>`))

	// GripDots 行/列选择手柄（2×3 圆点）
	GripDots = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="currentColor"><circle cx="4.5" cy="6" r="1.2"/><circle cx="8" cy="6" r="1.2"/><circle cx="11.5" cy="6" r="1.2"/><circle cx="4.5" cy="10" r="1.2"/><circle cx="8" cy="10" r="1.2"/><circle cx="11.5" cy="10" r="1.2"/></svg>`))

	// GripDotsVertical 行手柄（竖向 3×2 圆点）
	GripDotsVertical = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="currentColor"><circle cx="6" cy="4.5" r="1.2"/><circle cx="6" cy="8" r="1.2"/><circle cx="6" cy="11.5" r="1.2"/><circle cx="10" cy="4.5" r="1.2"/><circle cx="10" cy="8" r="1.2"/><circle cx="10" cy="11.5" r="1.2"/></svg>`))

	// MoreHorizontal 更多操作三点图标
	MoreHorizontal = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="currentColor"><circle cx="3.5" cy="8" r="1.25"/><circle cx="8" cy="8" r="1.25"/><circle cx="12.5" cy="8" r="1.25"/></svg>`))

	// SortAsc 按列升序排列图标
	SortAsc = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="M4.5 3v10M2.5 11l2 2 2-2M9 4.5h4.5M9 8h3.2M9 11.5h2"/></svg>`))

	// ResetSize 重置列宽与行高图标
	ResetSize = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 8h11M5 5.5 2.5 8 5 10.5M11 5.5 13.5 8 11 10.5"/></svg>`))

	// MathBlock 块级数学公式 ($$...$$) 插入图标
	MathBlock = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"><path d="M4.5 3.5h-1a1 1 0 0 0-1 1v7a1 1 0 0 0 1 1h1M11.5 3.5h1a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1h-1M6.2 6l3.6 4M9.8 6l-3.6 4"/></svg>`))
)
