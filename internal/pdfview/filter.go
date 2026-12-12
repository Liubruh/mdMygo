// Package pdfview 实现 mdMygo PDF 阅读与批注编辑器的五层同坐标 GPU 画布、后台 LRU 纹理缓存、
// 三档护眼纸面滤镜、压感/速度贝塞尔手写笔、笔画橡皮擦、原地自由文本编辑器及悬浮工具胶囊。
package pdfview

import (
	"image"
	"image/color"

	"github.com/Liubruh/mdMygo/internal/pdfannot"
)

// ApplyPaperFilterInPlace 原地对光栅化后的 PDF 页面应用纸面护眼滤镜，避免额外分配整页 RGBA 位图。
func ApplyPaperFilterInPlace(img *image.RGBA, filter pdfannot.PaperFilter) *image.RGBA {
	if img == nil || filter == "" || filter == pdfannot.PaperOriginal {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	switch filter {
	case pdfannot.PaperSepia:
		for y := 0; y < h; y++ {
			off := img.PixOffset(b.Min.X, b.Min.Y+y)
			for x := 0; x < w; x++ {
				i := off + x*4
				img.Pix[i+0] = uint8((uint16(img.Pix[i+0]) * 246) / 255)
				img.Pix[i+1] = uint8((uint16(img.Pix[i+1]) * 242) / 255)
				img.Pix[i+2] = uint8((uint16(img.Pix[i+2]) * 232) / 255)
			}
		}
	case pdfannot.PaperDarkPaper:
		for y := 0; y < h; y++ {
			off := img.PixOffset(b.Min.X, b.Min.Y+y)
			for x := 0; x < w; x++ {
				i := off + x*4
				r, g, bl := int(img.Pix[i+0]), int(img.Pix[i+1]), int(img.Pix[i+2])
				lum := (r*299 + g*587 + bl*114) / 1000
				inv := 255 - lum
				img.Pix[i+0] = uint8(clampInt(30+(inv*(216-30))/255+(r-lum), 0, 255))
				img.Pix[i+1] = uint8(clampInt(32+(inv*(221-32))/255+(g-lum), 0, 255))
				img.Pix[i+2] = uint8(clampInt(36+(inv*(230-36))/255+(bl-lum), 0, 255))
			}
		}
	}
	return img
}

// ApplyPaperFilter 对光栅化后的 PDF 页面应用独立于界面主题的三档护眼纸面滤镜：
//   - PaperOriginal: 零拷贝直接返回原图；
//   - PaperSepia: 柔雅暖米白纸感色调 (#F6F2E8)；
//   - PaperDarkPaper: 连续亮度反色（纯白纸底转为 #1E2024、黑墨水转为柔和浅灰，保留原色差以维持插图色相与边缘锐度）。
func ApplyPaperFilter(src *image.RGBA, filter pdfannot.PaperFilter) *image.RGBA {
	if src == nil || filter == "" || filter == pdfannot.PaperOriginal {
		return src
	}
	b := src.Bounds()
	dst := image.NewRGBA(b)
	if dst.Stride == src.Stride {
		copy(dst.Pix, src.Pix)
	} else {
		rowBytes := b.Dx() * 4
		for y := 0; y < b.Dy(); y++ {
			copy(dst.Pix[y*dst.Stride:y*dst.Stride+rowBytes], src.Pix[src.PixOffset(b.Min.X, b.Min.Y+y):])
		}
	}
	return ApplyPaperFilterInPlace(dst, filter)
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
