// Package app 负责将各个纯 Go 原生模块装配成类 Typora 的无边框 GPU 渲染主窗口。
package app

import (
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/themes"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// ApplyTheme 根据当前主题配置（内置精选主题 / 跟随系统 / 导入的 VS Code 主题 JSON）
// 与独立的纸张/文字明暗模式、图标明暗模式应用完整 GPU 界面配色，并实时同步 UI 界面字体与字号。
func ApplyTheme(c *ui.Context, cfg config.Config) (*ui.Theme, themes.Spec) {
	systemDark := c.Theme().Dark
	spec := themes.Resolve(string(cfg.Theme), systemDark)
	spec = themes.ApplyPaperAndIconTone(spec, cfg.PaperTone, cfg.IconTone)
	themes.SetIconTone(cfg.IconTone, spec.Dark)

	uiFont := fonts.BuildFontStack(cfg.UIFontFamily, cfg.UIFontFallbacks, livepreview.ProseFont)
	uiSize := float32(cfg.UIFontSize)
	if uiSize < 11 {
		uiSize = 12
	}

	base := themes.BuildUITheme(spec, uiFont, uiSize)
	c.SetTheme(base)
	return base, spec
}

// EditorTheme 基于激活主题生成编辑器与代码块语法着色方案。
func EditorTheme(spec themes.Spec, t *ui.Theme) *editor.Theme {
	return themes.BuildEditorTheme(spec, t)
}
