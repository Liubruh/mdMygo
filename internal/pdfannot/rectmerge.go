package pdfannot

import (
	"math"
	"sort"
)

// RawCharRect 表示从 PDFium 字符级接口或选区提取的原始未合并包围盒。
type RawCharRect struct {
	X        float32
	Y        float32
	W        float32
	H        float32
	IsSubSup bool // 是否为下标/上标字符，用于防止主行高亮或下划线出现断层阶梯
}

type rectItem struct {
	x, y, r, b, h, cy float32
	isSubSup          bool
}

type lineGroup struct {
	items        []rectItem
	y, b, h, cy  float32
}

func isValidRectF(v float32) bool {
	return !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0)
}

// MergeLineRects 将分散的字符级/片段级矩形按视觉行归并、对齐基线并横向合并相邻片段：
//   - 解决学术论文中下标（如 d_model）、上标（如 QK^T）与斜体字距造成的锯齿和断层；
//   - 输出每行连续且高度统一的归一化矩形列表，使高亮与下划线始终保持平齐。
func MergeLineRects(raw []RawCharRect) []NormRect {
	if len(raw) == 0 {
		return nil
	}
	valid := make([]rectItem, 0, len(raw))
	for _, r := range raw {
		if !isValidRectF(r.X) || !isValidRectF(r.Y) || !isValidRectF(r.W) || !isValidRectF(r.H) {
			continue
		}
		if r.W <= 0.0005 || r.H <= 0.0005 {
			continue
		}
		valid = append(valid, rectItem{
			x:        r.X,
			y:        r.Y,
			r:        r.X + r.W,
			b:        r.Y + r.H,
			h:        r.H,
			cy:       r.Y + r.H*0.5,
			isSubSup: r.IsSubSup,
		})
	}
	if len(valid) == 0 {
		return nil
	}

	sort.Slice(valid, func(i, j int) bool {
		if valid[i].y != valid[j].y {
			return valid[i].y < valid[j].y
		}
		return valid[i].x < valid[j].x
	})

	var lines []lineGroup
	for _, it := range valid {
		matched := -1
		for idx := range lines {
			ln := &lines[idx]
			overlap := min(ln.b, it.b) - max(ln.y, it.y)
			centerDist := ln.cy - it.cy
			if centerDist < 0 {
				centerDist = -centerDist
			}
			minH := min(ln.h, it.h)
			maxH := max(ln.h, it.h)
			if overlap >= minH*0.25 || (it.isSubSup && centerDist <= maxH*0.9) || centerDist <= maxH*0.55 {
				matched = idx
				break
			}
		}
		if matched < 0 {
			lines = append(lines, lineGroup{
				items: []rectItem{it},
				y:     it.y,
				b:     it.b,
				h:     it.h,
				cy:    it.cy,
			})
		} else {
			ln := &lines[matched]
			ln.items = append(ln.items, it)
			if !it.isSubSup {
				ln.y = min(ln.y, it.y)
				ln.b = max(ln.b, it.b)
				ln.h = ln.b - ln.y
				ln.cy = (ln.y + ln.b) * 0.5
			}
		}
	}

	out := make([]NormRect, 0, len(lines))
	for _, ln := range lines {
		sort.Slice(ln.items, func(i, j int) bool {
			return ln.items[i].x < ln.items[j].x
		})

		uniY := ln.items[0].y
		uniB := ln.items[0].b
		for _, it := range ln.items {
			uniY = min(uniY, it.y)
			uniB = max(uniB, it.b)
		}
		uniH := uniB - uniY

		curX := ln.items[0].x
		curR := ln.items[0].r
		for i := 1; i < len(ln.items); i++ {
			it := ln.items[i]
			if it.x-curR <= 0.018 {
				curR = max(curR, it.r)
			} else {
				out = append(out, NormRect{X: curX, Y: uniY, W: curR - curX, H: uniH})
				curX = it.x
				curR = it.r
			}
		}
		out = append(out, NormRect{X: curX, Y: uniY, W: curR - curX, H: uniH})
	}
	return out
}
