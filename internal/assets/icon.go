// Package assets 嵌入软件图标等内置静态资源。
package assets

import (
	"bytes"
	_ "embed"
	"image/png"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed sprout_icon_512.png
var AppIconPNG []byte

var (
	appIconOnce sync.Once
	appIconSrc  ui.ImageSource
)

// AppIconSource 返回供 GPU UI 绘制的软件图标图像源（懒加载解码并全局缓存）。
func AppIconSource() ui.ImageSource {
	appIconOnce.Do(func() {
		if bmp, err := ui.DecodeBitmapScaled(AppIconPNG, 128); err == nil && bmp != nil {
			appIconSrc = bmp
			return
		}
		if img, err := png.Decode(bytes.NewReader(AppIconPNG)); err == nil {
			appIconSrc = ui.NewBitmap(img)
		}
	})
	return appIconSrc
}
