// Package pdfview 实现 mdMygo PDF 阅读与批注编辑器的五层同坐标 GPU 画布、后台 LRU 纹理缓存、
// 三档护眼纸面滤镜、压感/速度贝塞尔手写笔、笔画橡皮擦、原地自由文本编辑器及悬浮工具胶囊。
package pdfview

import (
	"image"
	"image/color"

	"github.com/Liubruh/mdMygo/internal/pdfannot"
)

// ApplyPaperFilter 对光栅化后的 PDF 页面应用独立于界面主题的三档护眼纸面滤镜：
//   - PaperOriginal: 零拷贝直接返回原图；
//   - PaperSepia: 柔雅暖米白纸感色调 (#F6F2E8)；
//   - PaperDarkPaper: 智能反色（纯白纸底转为 #1E2024、黑墨水转为柔和浅灰，尽量保留彩色插图色相）。
func ApplyPaperFilter(src *image.RGBA, filter pdfannot.PaperFilter) *image.RGBA {
	if src == nil || filter == "" || filter == pdfannot.PaperOriginal {
		return src
	}
	b := src.Bounds()
	dst := image.NewRGBA(b)
	w, h := b.Dx(), b.Dy()

	switch filter {
	case pdfannot.PaperSepia:
		// 暖纸乘算滤镜：(R*246/255, G*242/255, B*232/255)
		for y := 0; y < h; y++ {
			rowOff := y * src.Stride
			dstOff := y * dst.Stride
			for x := 0; x < w; x++ {
				i := rowOff + x*4
				j := dstOff + x*4
				dst.Pix[j+0] = uint8((uint16(src.Pix[i+0]) * 246) / 255)
				dst.Pix[j+1] = uint8((uint16(src.Pix[i+1]) * 242) / 255)
				dst.Pix[j+2] = uint8((uint16(src.Pix[i+2]) * 232) / 255)
				dst.Pix[j+3] = src.Pix[i+3]
			}
		}
	case pdfannot.PaperDarkPaper:
		// 智能暗夜护眼反色：仅反转亮度并映射到 [#1E2024 .. #D8DDE6]
		for y := 0; y < h; y++ {
			rowOff := y * src.Stride
			dstOff := y * dst.Stride
			for x := 0; x < w; x++ {
				i := rowOff + x*4
				j := dstOff + x*4
				r, g, bl := int(src.Pix[i+0]), int(src.Pix[i+1]), int(src.Pix[i+2])
				maxC := max(r, max(g, bl))
				minC := min(r, min(g, bl))
				chroma := maxC - minC
				if chroma < 24 {
					// 灰阶/黑白文字与背景：反转映射到护眼炭灰底 + 柔白墨水
					lum := (r*299 + g*587 + bl*114) / 1000
					inv := 255 - lum
					nr := 30 + (inv*(216-30))/255
					ng := 32 + (inv*(221-32))/255
					nb := 36 + (inv*(230-36))/255
					dst.Pix[j+0] = uint8(nr)
					dst.Pix[j+1] = uint8(ng)
					dst.Pix[j+2] = uint8(nb)
				} else {
					// 彩色插图/公式颜色保持可辨识色相并适度降眩光
					dst.Pix[j+0] = uint8(clampInt(30+(r*205)/255, 0, 255))
					dst.Pix[j+1] = uint8(clampInt(32+(g*205)/255, 0, 255))
					dst.Pix[j+2] = uint8(clampInt(36+(bl*205)/255, 0, 255))
				}
				dst.Pix[j+3] = src.Pix[i+3]
			}
		}
	default:
		copy(dst.Pix, src.Pix)
	}
	return dst
}

// PaperColors 返回指定纸面滤镜下的默认背景色与正文墨水色（供空白笔记页绘制使用）。
func PaperColors(filter pdfannot.PaperFilter) (bg, ink, line color.RGBA) {
	switch filter {
	case pdfannot.PaperSepia:
		return color.RGBA{246, 242, 232, 255}, color.RGBA{44, 36, 27, 255}, color.RGBA{223, 215, 198, 255}
	case pdfannot.PaperDarkPaper:
		return color.RGBA{30, 32, 36, 255}, color.RGBA{216, 221, 230, 255}, color.RGBA{49, 53, 62, 255}
	default:
		return color.RGBA{255, 255, 255, 255}, color.RGBA{30, 35, 43, 255}, color.RGBA{226, 230, 238, 255}
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
