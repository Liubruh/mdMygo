package safeguard

import (
	"github.com/Liubruh/mdMygo/internal/i18n"

	"github.com/egoist/mygo/ui"
)

// RenderUI 在模块故障隔离边界内渲染原生 GPU UI 子模块。
//
// 当 fn 内部发生 panic 时：
//  1. 捕获 panic 并记录模块健康状态与调用栈；
//  2. 仅在该子模块位置渲染紧凑降级提示条（含「重试恢复」按钮）；
//  3. 主编辑画布与文档保存流程保持完全正常运行。
func (g *Guard) RenderUI(c *ui.Context, module string, fn func()) {
	if fn == nil {
		return
	}
	err := g.Run(module, fn)
	if err == nil {
		return
	}
	t := c.Theme()
	ui.Row(c.Key("safeguard-"+module)).Padding(6, 10).Gap(8).AlignItems(ui.Center).
		Background(t.Danger.Alpha(0.10)).Border(1, t.Danger.Alpha(0.28)).Radius(6).Children(func() {
		ui.Text(c, i18n.Tf("模块 [%s] 异常已隔离：%v", "Module [%s] isolated after error: %v", module, err)).
			FontSize(11.5).TextColor(t.Danger).Grow(1)
		if ui.Button(c.Key("retry-"+module), i18n.T("重试", "Retry")).Padding(2, 8).Clicked() {
			g.Reset(module)
		}
	})
}
