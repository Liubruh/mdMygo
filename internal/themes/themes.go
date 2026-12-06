// Package themes 管理内置精选主题、VS Code 配色主题（.json / JSONC）导入与扫描，
// 以及 VS Code 风格文件图标主题（内置彩色矢量图标 + 外部 icon-theme.json 导入）。
package themes

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Liubruh/mdMygo/internal/i18n"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// Spec 描述一套完整的界面与语法高亮配色主题（内置或从 VS Code JSON 导入）。
type Spec struct {
	ID      string // 唯一标识，如 "light", "warm", "dark", "nord", "catppuccin", "tokyo", "dracula", "vscode:xxx"
	Name    string // 显示名称
	Desc    string // 简短风格说明
	Dark    bool   // 是否深色主题
	Source  string // "builtin" 或导入的本地 JSON 路径

	// 核心界面色彩
	CanvasBg       ui.Color // 外层工作区画布底色（衬托圆弧悬浮侧边栏与编辑区卡片）
	Background     ui.Color
	Surface        ui.Color
	SurfaceHover   ui.Color
	SurfacePressed ui.Color
	Border         ui.Color
	Text           ui.Color
	TextMuted      ui.Color
	Accent         ui.Color
	AccentHover    ui.Color
	AccentText     ui.Color

	// 代码卡片与语法色彩
	CodeBg       ui.Color
	CodeHeaderBg ui.Color
	CodeBorder   ui.Color
	TokKeyword   ui.Color
	TokString    ui.Color
	TokNumber    ui.Color
	TokComment   ui.Color
	TokFunction  ui.Color
	TokType      ui.Color
	TokInline    ui.Color
	TokOperator  ui.Color
	TokProperty  ui.Color
	TokTag       ui.Color

	// Typora 语义级排版与组件色彩（零值自动回退到基础 UI 色板）
	HeadingColor  ui.Color
	HeadingBorder ui.Color
	QuoteBorder   ui.Color
	QuoteBg       ui.Color
	QuoteText     ui.Color
	InlineCodeBg  ui.Color
	TableHeaderBg ui.Color
	TableStripeBg ui.Color
	Selection     ui.Color
}

var (
	customMu        sync.RWMutex
	customThemes    = map[string]Spec{}
	allCustomLoaded bool
)

const themeIndexFilename = ".theme-index.json"

// BuiltinSpecs 返回全部内置经典 Typora 主题与精选开发者主题（保持旧有 ID 向后兼容）。
func BuiltinSpecs() []Spec {
	return []Spec{
		{
			ID: "light", Name: i18n.T("Typora GitHub（经典白）", "Typora GitHub"), Desc: i18n.T("Typora 默认经典主题：纯净白纸、清爽灰边与 GitHub 蓝", "Classic Typora default: crisp white paper, clean borders, GitHub blue"), Dark: false, Source: "builtin",
			CanvasBg: ui.Hex("#F6F8FA"), Background: ui.Hex("#FFFFFF"), Surface: ui.Hex("#F4F5F7"), SurfaceHover: ui.Hex("#EAECEF"), SurfacePressed: ui.Hex("#DFE3E8"),
			Border: ui.Hex("#E3E7EE"), Text: ui.Hex("#24292F"), TextMuted: ui.Hex("#596275"),
			Accent: ui.Hex("#4183C4"), AccentHover: ui.Hex("#2F6DA8"), AccentText: ui.Hex("#FFFFFF"),
			HeadingColor: ui.Hex("#333333"), HeadingBorder: ui.Hex("#EEEEEE"),
			QuoteBorder: ui.Hex("#DFE2E5"), QuoteText: ui.Hex("#777777"),
			InlineCodeBg: ui.Hex("#F3F4F4"), TableHeaderBg: ui.Hex("#F8F8F8"), TableStripeBg: ui.Hex("#FAFBFD"),
			Selection: ui.RGBA(181, 213, 255, 0.48),
			CodeBg: ui.Hex("#F8F8F8"), CodeHeaderBg: ui.Hex("#F2F4F6"), CodeBorder: ui.Hex("#E7EAED"),
			TokKeyword: ui.Hex("#CF222E"), TokOperator: ui.Hex("#CF222E"), TokString: ui.Hex("#0A3069"), TokNumber: ui.Hex("#0550AE"),
			TokComment: ui.Hex("#6E7781"), TokFunction: ui.Hex("#8250DF"), TokType: ui.Hex("#953800"), TokProperty: ui.Hex("#0550AE"), TokTag: ui.Hex("#116329"), TokInline: ui.Hex("#C7254E"),
		},
		{
			ID: "dark", Name: i18n.T("Typora Night（经典暗夜）", "Typora Night"), Desc: i18n.T("Typora 官方经典护眼暗色：柔和石板灰与低眩光对比度", "Classic Typora Night: soft slate charcoal with low-glare contrast"), Dark: true, Source: "builtin",
			CanvasBg: ui.Hex("#262A2D"), Background: ui.Hex("#363B40"), Surface: ui.Hex("#2E3235"), SurfaceHover: ui.Hex("#3D4349"), SurfacePressed: ui.Hex("#464D54"),
			Border: ui.Hex("#464C52"), Text: ui.Hex("#C8D0D9"), TextMuted: ui.Hex("#A3ADB8"),
			Accent: ui.Hex("#6CA4F8"), AccentHover: ui.Hex("#8BB8FA"), AccentText: ui.Hex("#161A1E"),
			HeadingColor: ui.Hex("#DEE4EA"), HeadingBorder: ui.Hex("#4A5158"),
			QuoteBorder: ui.Hex("#5B636B"), QuoteBg: ui.Hex("#31363B"), QuoteText: ui.Hex("#9BA4AE"),
			InlineCodeBg: ui.Hex("#2A2E33"), TableHeaderBg: ui.Hex("#2E3338"), TableStripeBg: ui.Hex("#32373C"),
			Selection: ui.RGBA(74, 106, 148, 0.45),
			CodeBg: ui.Hex("#2B3035"), CodeHeaderBg: ui.Hex("#262B30"), CodeBorder: ui.Hex("#42484F"),
			TokKeyword: ui.Hex("#C792EA"), TokOperator: ui.Hex("#89DDFF"), TokString: ui.Hex("#A3BE8C"), TokNumber: ui.Hex("#F78C6C"),
			TokComment: ui.Hex("#7A8490"), TokFunction: ui.Hex("#82AAFF"), TokType: ui.Hex("#FFCB6B"), TokProperty: ui.Hex("#89DDFF"), TokTag: ui.Hex("#F07178"), TokInline: ui.Hex("#E5A07B"),
		},
		{
			ID: "newsprint", Name: i18n.T("Typora Newsprint（报刊纸）", "Typora Newsprint"), Desc: i18n.T("Typora 官方经典暖米白新闻纸质感与深墨水排版", "Classic Typora Newsprint: warm off-white paper and deep editorial ink"), Dark: false, Source: "builtin",
			CanvasBg: ui.Hex("#E4E1D8"), Background: ui.Hex("#F3F2EE"), Surface: ui.Hex("#ECEAE3"), SurfaceHover: ui.Hex("#E3E0D6"), SurfacePressed: ui.Hex("#D9D5C9"),
			Border: ui.Hex("#D8D4C9"), Text: ui.Hex("#1F0909"), TextMuted: ui.Hex("#5C584F"),
			Accent: ui.Hex("#8C3A32"), AccentHover: ui.Hex("#702D26"), AccentText: ui.Hex("#FFFFFF"),
			HeadingColor: ui.Hex("#1F0909"), HeadingBorder: ui.Hex("#D4CFC2"),
			QuoteBorder: ui.Hex("#BEB9AC"), QuoteBg: ui.Hex("#ECEAE2"), QuoteText: ui.Hex("#59554E"),
			InlineCodeBg: ui.Hex("#E6E3DA"), TableHeaderBg: ui.Hex("#E9E6DE"), TableStripeBg: ui.Hex("#EEEDE7"),
			Selection: ui.RGBA(217, 195, 176, 0.50),
			CodeBg: ui.Hex("#EAE7DF"), CodeHeaderBg: ui.Hex("#E2DFD6"), CodeBorder: ui.Hex("#D6D2C6"),
			TokKeyword: ui.Hex("#8C3A32"), TokOperator: ui.Hex("#7A4B3A"), TokString: ui.Hex("#3D6B4F"), TokNumber: ui.Hex("#8A5A2B"),
			TokComment: ui.Hex("#8A8478"), TokFunction: ui.Hex("#5B4B8A"), TokType: ui.Hex("#2B5B7A"), TokProperty: ui.Hex("#4A5D75"), TokTag: ui.Hex("#3D6B4F"), TokInline: ui.Hex("#8C3A32"),
		},
		{
			ID: "vue", Name: i18n.T("Typora Vue（翠绿文档）", "Typora Vue"), Desc: i18n.T("Typora 社区最受欢迎主题：Vue 官方文档清新薄荷绿与极简排版", "Iconic Typora Vue theme: mint-green accents and clean documentation style"), Dark: false, Source: "builtin",
			CanvasBg: ui.Hex("#EEF3F1"), Background: ui.Hex("#FFFFFF"), Surface: ui.Hex("#F4F7F5"), SurfaceHover: ui.Hex("#EBF2EE"), SurfacePressed: ui.Hex("#E0EAE4"),
			Border: ui.Hex("#E0E8E4"), Text: ui.Hex("#34495E"), TextMuted: ui.Hex("#596769"),
			Accent: ui.Hex("#42B983"), AccentHover: ui.Hex("#359E6E"), AccentText: ui.Hex("#FFFFFF"),
			HeadingColor: ui.Hex("#2C3E50"), HeadingBorder: ui.Hex("#E5EFEA"),
			QuoteBorder: ui.Hex("#42B983"), QuoteBg: ui.Hex("#F3FAF7"), QuoteText: ui.Hex("#5A6B78"),
			InlineCodeBg: ui.Hex("#F8F8F8"), TableHeaderBg: ui.Hex("#F5FAF8"), TableStripeBg: ui.Hex("#FAFDFB"),
			Selection: ui.RGBA(66, 185, 131, 0.22),
			CodeBg: ui.Hex("#F8F8F8"), CodeHeaderBg: ui.Hex("#F1F5F3"), CodeBorder: ui.Hex("#E5ECE8"),
			TokKeyword: ui.Hex("#2973B7"), TokOperator: ui.Hex("#2973B7"), TokString: ui.Hex("#42B983"), TokNumber: ui.Hex("#AE81FF"),
			TokComment: ui.Hex("#99A3A4"), TokFunction: ui.Hex("#E96900"), TokType: ui.Hex("#2973B7"), TokProperty: ui.Hex("#34495E"), TokTag: ui.Hex("#2973B7"), TokInline: ui.Hex("#E96900"),
		},
		{
			ID: "lapis", Name: i18n.T("Typora Lapis（青金石蓝）", "Typora Lapis"), Desc: i18n.T("Typora 经典优雅蓝调主题：克制青金石蓝标题与通透阅读体验", "Classic Typora Lapis: refined sapphire-blue headings and crisp readability"), Dark: false, Source: "builtin",
			CanvasBg: ui.Hex("#EDF2F8"), Background: ui.Hex("#FFFFFF"), Surface: ui.Hex("#F3F6FA"), SurfaceHover: ui.Hex("#E8EEF6"), SurfacePressed: ui.Hex("#DCE5F2"),
			Border: ui.Hex("#DCE4F0"), Text: ui.Hex("#373E47"), TextMuted: ui.Hex("#586578"),
			Accent: ui.Hex("#4870AC"), AccentHover: ui.Hex("#3A5C91"), AccentText: ui.Hex("#FFFFFF"),
			HeadingColor: ui.Hex("#4870AC"), HeadingBorder: ui.Hex("#D5E0F0"),
			QuoteBorder: ui.Hex("#4870AC"), QuoteBg: ui.Hex("#F4F7FC"), QuoteText: ui.Hex("#5A6577"),
			InlineCodeBg: ui.Hex("#EEF3FA"), TableHeaderBg: ui.Hex("#F2F6FC"), TableStripeBg: ui.Hex("#F9FBFE"),
			Selection: ui.RGBA(72, 112, 172, 0.22),
			CodeBg: ui.Hex("#F6F8FB"), CodeHeaderBg: ui.Hex("#EDF2F8"), CodeBorder: ui.Hex("#E1E7F0"),
			TokKeyword: ui.Hex("#9B3078"), TokOperator: ui.Hex("#4870AC"), TokString: ui.Hex("#2B7A5B"), TokNumber: ui.Hex("#B45309"),
			TokComment: ui.Hex("#8B95A5"), TokFunction: ui.Hex("#3B66A8"), TokType: ui.Hex("#2B7A78"), TokProperty: ui.Hex("#4870AC"), TokTag: ui.Hex("#2B7A5B"), TokInline: ui.Hex("#4870AC"),
		},
		{
			ID: "lapis-dark", Name: "Typora Lapis Dark", Desc: i18n.T("Lapis 深海蓝夜版：深邃藏青纸面与冰蓝语法高亮", "Typora Lapis Dark: deep navy canvas with crisp winter-blue accents"), Dark: true, Source: "builtin",
			CanvasBg: ui.Hex("#10151E"), Background: ui.Hex("#19202B"), Surface: ui.Hex("#141A24"), SurfaceHover: ui.Hex("#212B3B"), SurfacePressed: ui.Hex("#293548"),
			Border: ui.Hex("#2A3547"), Text: ui.Hex("#D5DFEE"), TextMuted: ui.Hex("#91A2BC"),
			Accent: ui.Hex("#6CA0E8"), AccentHover: ui.Hex("#88B4F2"), AccentText: ui.Hex("#0F141C"),
			HeadingColor: ui.Hex("#8BB8F6"), HeadingBorder: ui.Hex("#2D3B50"),
			QuoteBorder: ui.Hex("#4870AC"), QuoteBg: ui.Hex("#1F2837"), QuoteText: ui.Hex("#A6B6CE"),
			InlineCodeBg: ui.Hex("#202B3D"), TableHeaderBg: ui.Hex("#1E2736"), TableStripeBg: ui.Hex("#1C2432"),
			Selection: ui.RGBA(72, 112, 172, 0.36),
			CodeBg: ui.Hex("#141A23"), CodeHeaderBg: ui.Hex("#1A222E"), CodeBorder: ui.Hex("#273245"),
			TokKeyword: ui.Hex("#C792EA"), TokOperator: ui.Hex("#7FDBCA"), TokString: ui.Hex("#ADDB67"), TokNumber: ui.Hex("#F78C6C"),
			TokComment: ui.Hex("#637777"), TokFunction: ui.Hex("#82AAFF"), TokType: ui.Hex("#FFCB8B"), TokProperty: ui.Hex("#7FDBCA"), TokTag: ui.Hex("#7FDBCA"), TokInline: ui.Hex("#7CB3F8"),
		},
		{
			ID: "pixyll", Name: i18n.T("Typora Pixyll（极简博客）", "Typora Pixyll"), Desc: i18n.T("Typora 官方内置主题：Jekyll 杂志风极简留白与钴蓝链接", "Classic Typora Pixyll: minimalist editorial whitespace and clean blue links"), Dark: false, Source: "builtin",
			CanvasBg: ui.Hex("#EFF1F5"), Background: ui.Hex("#FFFFFF"), Surface: ui.Hex("#F4F6F9"), SurfaceHover: ui.Hex("#EAECEF"), SurfacePressed: ui.Hex("#E0E4EC"),
			Border: ui.Hex("#E2E6EC"), Text: ui.Hex("#2B303A"), TextMuted: ui.Hex("#5B616E"),
			Accent: ui.Hex("#0076DF"), AccentHover: ui.Hex("#005EB3"), AccentText: ui.Hex("#FFFFFF"),
			HeadingColor: ui.Hex("#222222"), HeadingBorder: ui.Hex("#E8EBF0"),
			QuoteBorder: ui.Hex("#7A7A7A"), QuoteBg: ui.Hex("#F9FAFC"), QuoteText: ui.Hex("#666666"),
			InlineCodeBg: ui.Hex("#F1F5FB"), TableHeaderBg: ui.Hex("#F7F8FA"), TableStripeBg: ui.Hex("#FAFBFC"),
			Selection: ui.RGBA(0, 118, 223, 0.20),
			CodeBg: ui.Hex("#F7F8FA"), CodeHeaderBg: ui.Hex("#EFF1F5"), CodeBorder: ui.Hex("#E6E8EE"),
			TokKeyword: ui.Hex("#C92C2C"), TokOperator: ui.Hex("#0076DF"), TokString: ui.Hex("#2E7D32"), TokNumber: ui.Hex("#0076DF"),
			TokComment: ui.Hex("#8E96A0"), TokFunction: ui.Hex("#6F42C1"), TokType: ui.Hex("#953800"), TokProperty: ui.Hex("#0550AE"), TokTag: ui.Hex("#2E7D32"), TokInline: ui.Hex("#0076DF"),
		},
		{
			ID: "gothic", Name: i18n.T("Typora Gothic（冷峻灰）", "Typora Gothic"), Desc: i18n.T("Typora 官方内置主题：硬朗单色系结构感与冷灰卡片", "Classic Typora Gothic: structured monochrome-leaning contrast and cool gray"), Dark: false, Source: "builtin",
			CanvasBg: ui.Hex("#EAEAEA"), Background: ui.Hex("#FCFCFC"), Surface: ui.Hex("#F2F3F5"), SurfaceHover: ui.Hex("#E8E9EC"), SurfacePressed: ui.Hex("#DDDDE2"),
			Border: ui.Hex("#DFE1E5"), Text: ui.Hex("#2E2E2E"), TextMuted: ui.Hex("#5C5C5C"),
			Accent: ui.Hex("#3A7CA5"), AccentHover: ui.Hex("#2C6284"), AccentText: ui.Hex("#FFFFFF"),
			HeadingColor: ui.Hex("#1A1A1A"), HeadingBorder: ui.Hex("#DDDDDD"),
			QuoteBorder: ui.Hex("#C0C0C0"), QuoteBg: ui.Hex("#F4F4F4"), QuoteText: ui.Hex("#5F5F5F"),
			InlineCodeBg: ui.Hex("#EDEDED"), TableHeaderBg: ui.Hex("#F2F2F2"), TableStripeBg: ui.Hex("#F8F8F8"),
			Selection: ui.RGBA(58, 124, 165, 0.22),
			CodeBg: ui.Hex("#F3F3F3"), CodeHeaderBg: ui.Hex("#EAEAEA"), CodeBorder: ui.Hex("#E2E2E2"),
			TokKeyword: ui.Hex("#9B2226"), TokOperator: ui.Hex("#555555"), TokString: ui.Hex("#2B6E4F"), TokNumber: ui.Hex("#3A7CA5"),
			TokComment: ui.Hex("#888888"), TokFunction: ui.Hex("#5E4B8B"), TokType: ui.Hex("#7F4F24"), TokProperty: ui.Hex("#3A7CA5"), TokTag: ui.Hex("#2B6E4F"), TokInline: ui.Hex("#3A7CA5"),
		},
		{
			ID: "whitey", Name: i18n.T("Typora Whitey（素白极简）", "Typora Whitey"), Desc: i18n.T("Typora 官方经典素净纯白：零冗余装饰、纯粹文字留白", "Classic Typora Whitey: ultra-clean white canvas with quiet typography"), Dark: false, Source: "builtin",
			CanvasBg: ui.Hex("#F5F5F5"), Background: ui.Hex("#FFFFFF"), Surface: ui.Hex("#F6F6F6"), SurfaceHover: ui.Hex("#ECECEC"), SurfacePressed: ui.Hex("#E2E2E2"),
			Border: ui.Hex("#E8E8E8"), Text: ui.Hex("#2D2D2D"), TextMuted: ui.Hex("#5E5E5E"),
			Accent: ui.Hex("#4A6FA5"), AccentHover: ui.Hex("#3A5988"), AccentText: ui.Hex("#FFFFFF"),
			HeadingColor: ui.Hex("#222222"), HeadingBorder: ui.Hex("#EFEFEF"),
			QuoteBorder: ui.Hex("#DCDCDC"), QuoteBg: ui.Hex("#FAFAFA"), QuoteText: ui.Hex("#6E6E6E"),
			InlineCodeBg: ui.Hex("#F4F4F4"), TableHeaderBg: ui.Hex("#FAFAFA"), TableStripeBg: ui.Hex("#FDFDFD"),
			Selection: ui.RGBA(74, 111, 165, 0.18),
			CodeBg: ui.Hex("#F9F9F9"), CodeHeaderBg: ui.Hex("#F3F3F3"), CodeBorder: ui.Hex("#ECECEC"),
			TokKeyword: ui.Hex("#B5332E"), TokOperator: ui.Hex("#555555"), TokString: ui.Hex("#2D7A4D"), TokNumber: ui.Hex("#4A6FA5"),
			TokComment: ui.Hex("#999999"), TokFunction: ui.Hex("#68509B"), TokType: ui.Hex("#8C5422"), TokProperty: ui.Hex("#4A6FA5"), TokTag: ui.Hex("#2D7A4D"), TokInline: ui.Hex("#C7254E"),
		},
		{
			ID: "drake", Name: "Typora Drake Dark", Desc: i18n.T("Typora 热门扁平暗黑主题：深灰画布配珊瑚红醒目点缀", "Popular Typora Drake Dark: flat charcoal canvas with vibrant coral accents"), Dark: true, Source: "builtin",
			CanvasBg: ui.Hex("#17191F"), Background: ui.Hex("#23262E"), Surface: ui.Hex("#1D2027"), SurfaceHover: ui.Hex("#2B2F3A"), SurfacePressed: ui.Hex("#343946"),
			Border: ui.Hex("#333844"), Text: ui.Hex("#D4D8E0"), TextMuted: ui.Hex("#969FB0"),
			Accent: ui.Hex("#E95F59"), AccentHover: ui.Hex("#F27A74"), AccentText: ui.Hex("#FFFFFF"),
			HeadingColor: ui.Hex("#ECEFF4"), HeadingBorder: ui.Hex("#373D4B"),
			QuoteBorder: ui.Hex("#E95F59"), QuoteBg: ui.Hex("#2A2E38"), QuoteText: ui.Hex("#A6AEBE"),
			InlineCodeBg: ui.Hex("#2D2A32"), TableHeaderBg: ui.Hex("#292D36"), TableStripeBg: ui.Hex("#262A33"),
			Selection: ui.RGBA(233, 95, 89, 0.28),
			CodeBg: ui.Hex("#1B1E25"), CodeHeaderBg: ui.Hex("#222630"), CodeBorder: ui.Hex("#313643"),
			TokKeyword: ui.Hex("#E95F59"), TokOperator: ui.Hex("#F08A5D"), TokString: ui.Hex("#89CA78"), TokNumber: ui.Hex("#D19A66"),
			TokComment: ui.Hex("#6D7586"), TokFunction: ui.Hex("#61AFEF"), TokType: ui.Hex("#E5C07B"), TokProperty: ui.Hex("#56B6C2"), TokTag: ui.Hex("#E95F59"), TokInline: ui.Hex("#F08A5D"),
		},
		{
			ID: "warm", Name: i18n.T("暖纸护眼 (Sepia)", "Warm Sepia"), Desc: i18n.T("柔和米白书页与深棕墨水，适合长文阅读", "Warm cream paper with deep brown ink for long reading"), Dark: false, Source: "builtin",
			CanvasBg: ui.Hex("#EAE1D1"), Background: ui.Hex("#FAF6EE"), Surface: ui.Hex("#F2ECE0"), SurfaceHover: ui.Hex("#E8E0D0"), SurfacePressed: ui.Hex("#DDD3C0"),
			Border: ui.Hex("#DFD5C3"), Text: ui.Hex("#2E261E"), TextMuted: ui.Hex("#665848"),
			Accent: ui.Hex("#B45309"), AccentHover: ui.Hex("#92400E"), AccentText: ui.Hex("#FFFFFF"),
			HeadingColor: ui.Hex("#32271D"), HeadingBorder: ui.Hex("#DFD5C3"),
			QuoteBorder: ui.Hex("#C4A47C"), QuoteBg: ui.Hex("#F3ECE0"), QuoteText: ui.Hex("#6B5B4B"),
			InlineCodeBg: ui.Hex("#EFE6D6"), TableHeaderBg: ui.Hex("#F2EADD"), TableStripeBg: ui.Hex("#F7F2E8"),
			Selection: ui.RGBA(180, 83, 9, 0.20),
			CodeBg: ui.Hex("#F4EEE3"), CodeHeaderBg: ui.Hex("#EAE1D1"), CodeBorder: ui.Hex("#E2D7C5"),
			TokKeyword: ui.Hex("#B91C1C"), TokOperator: ui.Hex("#9A3412"), TokString: ui.Hex("#15803D"), TokNumber: ui.Hex("#B45309"),
			TokComment: ui.Hex("#9A8B78"), TokFunction: ui.Hex("#7C3AED"), TokType: ui.Hex("#0369A1"), TokProperty: ui.Hex("#0369A1"), TokTag: ui.Hex("#15803D"), TokInline: ui.Hex("#B45309"),
		},
		{
			ID: "nord", Name: i18n.T("Nord 极光", "Nord"), Desc: i18n.T("北欧冰蓝冷色调与柔和对比度", "Arctic blue-gray palette with calm contrast"), Dark: true, Source: "builtin",
			CanvasBg: ui.Hex("#20242C"), Background: ui.Hex("#2E3440"), Surface: ui.Hex("#282D37"), SurfaceHover: ui.Hex("#3B4252"), SurfacePressed: ui.Hex("#434C5E"),
			Border: ui.Hex("#3E4656"), Text: ui.Hex("#ECEFF4"), TextMuted: ui.Hex("#9EA9BC"),
			Accent: ui.Hex("#88C0D0"), AccentHover: ui.Hex("#8FBCBB"), AccentText: ui.Hex("#1E222A"),
			HeadingColor: ui.Hex("#ECEFF4"), HeadingBorder: ui.Hex("#3E4656"),
			QuoteBorder: ui.Hex("#81A1C1"), QuoteBg: ui.Hex("#292F3A"), QuoteText: ui.Hex("#B8C2D1"),
			InlineCodeBg: ui.Hex("#3B4252"), TableHeaderBg: ui.Hex("#353C4A"), TableStripeBg: ui.Hex("#323846"),
			Selection: ui.RGBA(136, 192, 208, 0.28),
			CodeBg: ui.Hex("#292E39"), CodeHeaderBg: ui.Hex("#323846"), CodeBorder: ui.Hex("#3F4758"),
			TokKeyword: ui.Hex("#81A1C1"), TokOperator: ui.Hex("#81A1C1"), TokString: ui.Hex("#A3BE8C"), TokNumber: ui.Hex("#B48EAD"),
			TokComment: ui.Hex("#616E88"), TokFunction: ui.Hex("#88C0D0"), TokType: ui.Hex("#EBCB8B"), TokProperty: ui.Hex("#8FBCBB"), TokTag: ui.Hex("#81A1C1"), TokInline: ui.Hex("#88C0D0"),
		},
		{
			ID: "catppuccin", Name: "Catppuccin Mocha", Desc: i18n.T("广受欢迎的柔和薰衣草暗色主题", "Soothing pastel lavender dark theme"), Dark: true, Source: "builtin",
			CanvasBg: ui.Hex("#11111B"), Background: ui.Hex("#1E1E2E"), Surface: ui.Hex("#181825"), SurfaceHover: ui.Hex("#2A2B3D"), SurfacePressed: ui.Hex("#313244"),
			Border: ui.Hex("#313244"), Text: ui.Hex("#CDD6F4"), TextMuted: ui.Hex("#9399B2"),
			Accent: ui.Hex("#CBA6F7"), AccentHover: ui.Hex("#DDB6F2"), AccentText: ui.Hex("#11111B"),
			HeadingColor: ui.Hex("#E0E6FA"), HeadingBorder: ui.Hex("#313244"),
			QuoteBorder: ui.Hex("#CBA6F7"), QuoteBg: ui.Hex("#242538"), QuoteText: ui.Hex("#A6ADC8"),
			InlineCodeBg: ui.Hex("#2A2B3D"), TableHeaderBg: ui.Hex("#242536"), TableStripeBg: ui.Hex("#212233"),
			Selection: ui.RGBA(203, 166, 247, 0.26),
			CodeBg: ui.Hex("#191A26"), CodeHeaderBg: ui.Hex("#242536"), CodeBorder: ui.Hex("#323447"),
			TokKeyword: ui.Hex("#CBA6F7"), TokOperator: ui.Hex("#89DCEB"), TokString: ui.Hex("#A6E3A1"), TokNumber: ui.Hex("#FAB387"),
			TokComment: ui.Hex("#6C7086"), TokFunction: ui.Hex("#89B4FA"), TokType: ui.Hex("#F9E2AF"), TokProperty: ui.Hex("#94E2D5"), TokTag: ui.Hex("#F38BA8"), TokInline: ui.Hex("#F38BA8"),
		},
		{
			ID: "tokyo", Name: "Tokyo Night", Desc: i18n.T("东京夜色深靛蓝与电光蓝语法", "Deep indigo night palette with crisp electric blue accents"), Dark: true, Source: "builtin",
			CanvasBg: ui.Hex("#12131B"), Background: ui.Hex("#1A1B26"), Surface: ui.Hex("#161720"), SurfaceHover: ui.Hex("#24283B"), SurfacePressed: ui.Hex("#2F3549"),
			Border: ui.Hex("#292E42"), Text: ui.Hex("#C0CAF5"), TextMuted: ui.Hex("#8E98BF"),
			Accent: ui.Hex("#7AA2F7"), AccentHover: ui.Hex("#89DDFF"), AccentText: ui.Hex("#15161E"),
			HeadingColor: ui.Hex("#D5DEFC"), HeadingBorder: ui.Hex("#292E42"),
			QuoteBorder: ui.Hex("#7AA2F7"), QuoteBg: ui.Hex("#1F2335"), QuoteText: ui.Hex("#9AA5CE"),
			InlineCodeBg: ui.Hex("#24283B"), TableHeaderBg: ui.Hex("#1F2335"), TableStripeBg: ui.Hex("#1D2030"),
			Selection: ui.RGBA(122, 162, 247, 0.28),
			CodeBg: ui.Hex("#1F2335"), CodeHeaderBg: ui.Hex("#24283B"), CodeBorder: ui.Hex("#31374F"),
			TokKeyword: ui.Hex("#BB9AF7"), TokOperator: ui.Hex("#89DDFF"), TokString: ui.Hex("#9ECE6A"), TokNumber: ui.Hex("#FF9E64"),
			TokComment: ui.Hex("#565F89"), TokFunction: ui.Hex("#7AA2F7"), TokType: ui.Hex("#2AC3DE"), TokProperty: ui.Hex("#73DACA"), TokTag: ui.Hex("#F7768E"), TokInline: ui.Hex("#F7768E"),
		},
		{
			ID: "dracula", Name: i18n.T("Dracula 暮光紫", "Dracula"), Desc: i18n.T("高辨识度紫粉青经典开发者配色", "Vibrant purple, pink, and cyan developer classic"), Dark: true, Source: "builtin",
			CanvasBg: ui.Hex("#1B1C25"), Background: ui.Hex("#282A36"), Surface: ui.Hex("#22232D"), SurfaceHover: ui.Hex("#343746"), SurfacePressed: ui.Hex("#44475A"),
			Border: ui.Hex("#3B3E50"), Text: ui.Hex("#F8F8F2"), TextMuted: ui.Hex("#A3AACC"),
			Accent: ui.Hex("#BD93F9"), AccentHover: ui.Hex("#FF79C6"), AccentText: ui.Hex("#1E1F29"),
			HeadingColor: ui.Hex("#F8F8F2"), HeadingBorder: ui.Hex("#44475A"),
			QuoteBorder: ui.Hex("#BD93F9"), QuoteBg: ui.Hex("#2E3140"), QuoteText: ui.Hex("#C5C8DA"),
			InlineCodeBg: ui.Hex("#343746"), TableHeaderBg: ui.Hex("#303342"), TableStripeBg: ui.Hex("#2C2E3C"),
			Selection: ui.RGBA(68, 71, 90, 0.72),
			CodeBg: ui.Hex("#232530"), CodeHeaderBg: ui.Hex("#2C2E3D"), CodeBorder: ui.Hex("#3F4257"),
			TokKeyword: ui.Hex("#FF79C6"), TokOperator: ui.Hex("#FF79C6"), TokString: ui.Hex("#F1FA8C"), TokNumber: ui.Hex("#BD93F9"),
			TokComment: ui.Hex("#6272A4"), TokFunction: ui.Hex("#50FA7B"), TokType: ui.Hex("#8BE9FD"), TokProperty: ui.Hex("#8BE9FD"), TokTag: ui.Hex("#FF79C6"), TokInline: ui.Hex("#FF79C6"),
		},
	}
}

func builtinSpecByID(id string) Spec {
	specs := BuiltinSpecs()
	for _, b := range specs {
		if b.ID == id {
			return b
		}
	}
	return specs[0]
}

// DefaultThemesDir 返回持久化存放导入的 VS Code 主题的目录。
func DefaultThemesDir() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return "themes"
	}
	return filepath.Join(dir, "mdmygo", "themes")
}

// isBuiltinThemeID 判断是否为内置主题或跟随系统。
func isBuiltinThemeID(id string) bool {
	if id == "" || id == "system" {
		return true
	}
	for _, b := range BuiltinSpecs() {
		if b.ID == id {
			return true
		}
	}
	return false
}

// LoadCustomThemeByID 启动时按 ID 仅加载当前生效的那一个自定义主题 JSON，避免全量扫描主题目录。
// 若 themeID 为内置主题或 "system"，直接零 I/O 返回。
func LoadCustomThemeByID(themeID, dir string) (Spec, bool) {
	id := strings.TrimSpace(themeID)
	if isBuiltinThemeID(id) {
		return Spec{}, false
	}
	customMu.RLock()
	if s, ok := customThemes[id]; ok {
		customMu.RUnlock()
		return s, true
	}
	customMu.RUnlock()

	if strings.HasSuffix(strings.ToLower(id), ".json") {
		if s, err := ParseVSCodeThemeFile(id); err == nil {
			RegisterCustomTheme(s)
			return s, true
		}
		return Spec{}, false
	}

	if dir == "" {
		dir = DefaultThemesDir()
	}

	// 1. 优先命中轻量索引文件 .theme-index.json（O(1) 仅读目标单文件）
	if idx := readThemeIndex(dir); len(idx) > 0 {
		if fileName, ok := idx[id]; ok && fileName != "" {
			if s, err := ParseVSCodeThemeFile(filepath.Join(dir, fileName)); err == nil && s.ID == id {
				RegisterCustomTheme(s)
				return s, true
			}
		}
	}

	// 2. 尝试直接按 slug.json 命中
	slug := strings.TrimPrefix(id, "vscode:")
	if slug != "" {
		cand := filepath.Join(dir, slug+".json")
		if s, err := ParseVSCodeThemeFile(cand); err == nil && s.ID == id {
			RegisterCustomTheme(s)
			updateThemeIndexEntry(dir, s.ID, filepath.Base(cand))
			return s, true
		}
	}

	// 3. 兜底：逐个扫描直到命中目标 ID 即立即停止（并更新索引供下次 O(1) 命中）
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Spec{}, false
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") || !strings.EqualFold(filepath.Ext(name), ".json") {
			continue
		}
		path := filepath.Join(dir, name)
		spec, perr := ParseVSCodeThemeFile(path)
		if perr != nil {
			continue
		}
		RegisterCustomTheme(spec)
		if spec.ID == id {
			updateThemeIndexEntry(dir, spec.ID, name)
			return spec, true
		}
	}
	return Spec{}, false
}

var customThemesLoading atomic.Bool

// EnsureAllCustomThemesLoadedAsync 在后台异步懒加载其余全部已保存自定义主题，避免阻塞主 UI 渲染线程。
func EnsureAllCustomThemesLoadedAsync(onDone func()) {
	customMu.RLock()
	loaded := allCustomLoaded
	customMu.RUnlock()
	if loaded {
		return
	}
	if !customThemesLoading.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer customThemesLoading.Store(false)
		EnsureAllCustomThemesLoaded("")
		if onDone != nil {
			onDone()
		}
	}()
}

// EnsureAllCustomThemesLoaded 在打开主题选择器时懒加载其余全部已保存的自定义主题（仅扫描一次）。
func EnsureAllCustomThemesLoaded(dir string) {
	isDefault := dir == ""
	if isDefault {
		customMu.RLock()
		loaded := allCustomLoaded
		customMu.RUnlock()
		if loaded {
			return
		}
	}
	LoadSavedCustomThemes(dir)
}

// LoadSavedCustomThemes 从用户配置目录预加载此前导入的所有 VS Code 主题。
func LoadSavedCustomThemes(dir string) {
	isDefault := dir == "" || dir == DefaultThemesDir()
	if dir == "" {
		dir = DefaultThemesDir()
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if isDefault {
			customMu.Lock()
			allCustomLoaded = true
			customMu.Unlock()
		}
		return
	}
	idx := map[string]string{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") || !strings.EqualFold(filepath.Ext(name), ".json") {
			continue
		}
		path := filepath.Join(dir, name)
		if spec, err := ParseVSCodeThemeFile(path); err == nil {
			RegisterCustomTheme(spec)
			idx[spec.ID] = name
		}
	}
	if len(idx) > 0 {
		writeThemeIndex(dir, idx)
	}
	if isDefault {
		customMu.Lock()
		allCustomLoaded = true
		customMu.Unlock()
	}
}

func readThemeIndex(dir string) map[string]string {
	data, err := os.ReadFile(filepath.Join(dir, themeIndexFilename))
	if err != nil {
		return nil
	}
	var idx map[string]string
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil
	}
	return idx
}

func writeThemeIndex(dir string, idx map[string]string) {
	data, err := json.Marshal(idx)
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, themeIndexFilename), data, 0o644)
}

func updateThemeIndexEntry(dir, id, fileName string) {
	if dir == "" || id == "" || fileName == "" {
		return
	}
	idx := readThemeIndex(dir)
	if idx == nil {
		idx = make(map[string]string, 4)
	}
	if idx[id] == fileName {
		return
	}
	idx[id] = fileName
	writeThemeIndex(dir, idx)
}

// RegisterCustomTheme 将解析好的外部主题注册到全局主题表。
func RegisterCustomTheme(spec Spec) {
	if spec.ID == "" {
		return
	}
	customMu.Lock()
	customThemes[spec.ID] = spec
	customMu.Unlock()
}

// AllSpecs 返回内置主题与全部已导入 VS Code 主题列表。
func AllSpecs() []Spec {
	out := BuiltinSpecs()
	customMu.RLock()
	var custom []Spec
	for _, s := range customThemes {
		custom = append(custom, s)
	}
	customMu.RUnlock()
	sort.Slice(custom, func(i, j int) bool {
		return strings.ToLower(custom[i].Name) < strings.ToLower(custom[j].Name)
	})
	return append(out, custom...)
}

// Resolve 根据主题 ID（支持 "system"、内置 ID 或导入的 "vscode:xxx"）解析实际生效的 Spec。
func Resolve(themeID string, systemDark bool) Spec {
	id := strings.TrimSpace(themeID)
	if id == "" || id == "system" {
		if systemDark {
			id = "dark"
		} else {
			id = "light"
		}
	}
	for _, b := range BuiltinSpecs() {
		if b.ID == id {
			return b
		}
	}
	customMu.RLock()
	if s, ok := customThemes[id]; ok {
		customMu.RUnlock()
		return s
	}
	customMu.RUnlock()
	// 兜底：若用户直接把文件路径当主题 ID
	if strings.HasSuffix(strings.ToLower(id), ".json") {
		if s, err := ParseVSCodeThemeFile(id); err == nil {
			RegisterCustomTheme(s)
			return s
		}
	}
	if systemDark {
		return builtinSpecByID("dark")
	}
	return builtinSpecByID("light")
}

// ApplyPaperAndIconTone 在保留所选配色主题品牌强调色（Accent）的同时，独立切换纸张与文字的亮色 / 暖纸 / 暗色模式。
// 当 paperTone 为 "auto" 或空字符串时，原样返回 spec，100% 保持现有主题行为。
func ApplyPaperAndIconTone(spec Spec, paperTone, _ string) Spec {
	mode := strings.ToLower(strings.TrimSpace(paperTone))
	if mode == "" || mode == "auto" {
		return spec
	}
	origDark := spec.Dark
	out := spec
	accent := out.Accent
	if accent.A == 0 {
		accent = ui.Hex("#4183C4")
		out.Accent = accent
		out.AccentHover = ui.Hex("#2F6DA8")
	}
	quoteBorder := accent.Alpha(0.75)

	switch mode {
	case "light":
		out.Dark = false
		out.CanvasBg = ui.Hex("#F2F4F8")
		out.Background = ui.Hex("#FFFFFF")
		out.Surface = ui.Hex("#F7F8FA")
		out.SurfaceHover = ui.Hex("#EEF1F5")
		out.SurfacePressed = ui.Hex("#E4E8EE")
		out.Border = ui.Hex("#E2E6EC")
		out.Text = ui.Hex("#24292F")
		out.TextMuted = ui.Hex("#656D76")
		out.HeadingColor = ui.Hex("#1F2328")
		out.HeadingBorder = ui.Hex("#EAECEF")
		out.QuoteBorder = quoteBorder
		out.QuoteBg = ui.Hex("#F8FAFC")
		out.QuoteText = ui.Hex("#57606A")
		out.InlineCodeBg = ui.Hex("#F3F4F6")
		out.TableHeaderBg = ui.Hex("#F6F8FA")
		out.TableStripeBg = ui.Hex("#FAFBFD")
		out.CodeBg = ui.Hex("#F6F8FA")
		out.CodeHeaderBg = ui.Hex("#EEF1F5")
		out.CodeBorder = ui.Hex("#E2E6EC")
		out.Selection = accent.Alpha(0.20)
		if origDark {
			ref := builtinSpecByID("light")
			out.TokKeyword = ref.TokKeyword
			out.TokString = ref.TokString
			out.TokNumber = ref.TokNumber
			out.TokComment = ref.TokComment
			out.TokFunction = ref.TokFunction
			out.TokType = ref.TokType
			out.TokInline = ref.TokInline
			out.TokOperator = ref.TokOperator
			out.TokProperty = ref.TokProperty
			out.TokTag = ref.TokTag
		}
		if (int(accent.R)+int(accent.G)+int(accent.B))/3 < 150 {
			out.AccentText = ui.Hex("#FFFFFF")
		} else {
			out.AccentText = ui.Hex("#161A1E")
		}

	case "sepia":
		ref := builtinSpecByID("warm")
		out.Dark = false
		out.CanvasBg = ref.CanvasBg
		out.Background = ref.Background
		out.Surface = ref.Surface
		out.SurfaceHover = ref.SurfaceHover
		out.SurfacePressed = ref.SurfacePressed
		out.Border = ref.Border
		out.Text = ref.Text
		out.TextMuted = ref.TextMuted
		out.HeadingColor = ref.HeadingColor
		out.HeadingBorder = ref.HeadingBorder
		out.QuoteBorder = quoteBorder
		out.QuoteBg = ref.QuoteBg
		out.QuoteText = ref.QuoteText
		out.InlineCodeBg = ref.InlineCodeBg
		out.TableHeaderBg = ref.TableHeaderBg
		out.TableStripeBg = ref.TableStripeBg
		out.CodeBg = ref.CodeBg
		out.CodeHeaderBg = ref.CodeHeaderBg
		out.CodeBorder = ref.CodeBorder
		out.Selection = accent.Alpha(0.20)
		if origDark {
			out.TokKeyword = ref.TokKeyword
			out.TokString = ref.TokString
			out.TokNumber = ref.TokNumber
			out.TokComment = ref.TokComment
			out.TokFunction = ref.TokFunction
			out.TokType = ref.TokType
			out.TokInline = ref.TokInline
			out.TokOperator = ref.TokOperator
			out.TokProperty = ref.TokProperty
			out.TokTag = ref.TokTag
		}
		if (int(accent.R)+int(accent.G)+int(accent.B))/3 < 150 {
			out.AccentText = ui.Hex("#FFFFFF")
		} else {
			out.AccentText = ui.Hex("#1E1A16")
		}

	case "dark":
		out.Dark = true
		out.CanvasBg = ui.Hex("#14171C")
		out.Background = ui.Hex("#1E2128")
		out.Surface = ui.Hex("#181B21")
		out.SurfaceHover = ui.Hex("#252933")
		out.SurfacePressed = ui.Hex("#2E3340")
		out.Border = ui.Hex("#313746")
		out.Text = ui.Hex("#D8DEE9")
		out.TextMuted = ui.Hex("#8A94A6")
		out.HeadingColor = ui.Hex("#ECEFF4")
		out.HeadingBorder = ui.Hex("#323847")
		out.QuoteBorder = quoteBorder
		out.QuoteBg = ui.Hex("#242832")
		out.QuoteText = ui.Hex("#A6B0C2")
		out.InlineCodeBg = ui.Hex("#282D38")
		out.TableHeaderBg = ui.Hex("#242934")
		out.TableStripeBg = ui.Hex("#21252F")
		out.CodeBg = ui.Hex("#191C22")
		out.CodeHeaderBg = ui.Hex("#222630")
		out.CodeBorder = ui.Hex("#313746")
		out.Selection = accent.Alpha(0.28)
		if !origDark {
			ref := builtinSpecByID("dark")
			out.TokKeyword = ref.TokKeyword
			out.TokString = ref.TokString
			out.TokNumber = ref.TokNumber
			out.TokComment = ref.TokComment
			out.TokFunction = ref.TokFunction
			out.TokType = ref.TokType
			out.TokInline = ref.TokInline
			out.TokOperator = ref.TokOperator
			out.TokProperty = ref.TokProperty
			out.TokTag = ref.TokTag
		}
		if (int(accent.R)+int(accent.G)+int(accent.B))/3 >= 150 {
			out.AccentText = ui.Hex("#161A1E")
		} else {
			out.AccentText = ui.Hex("#FFFFFF")
		}
	}
	return out
}

// WindowBackgroundCSSWithTone 返回结合纸张明暗模式后的原生窗口背景 CSS 色值。
func WindowBackgroundCSSWithTone(themeID, paperTone string) string {
	mode := strings.ToLower(strings.TrimSpace(paperTone))
	if mode == "" || mode == "auto" {
		return WindowBackgroundCSS(themeID)
	}
	spec := ApplyPaperAndIconTone(Resolve(themeID, mode == "dark"), mode, "auto")
	return colorToHex(specCanvasColor(spec))
}

// WindowBackgroundCSS 返回供 mygo.WindowOptions.BackgroundColor / Window.SetBackgroundColor 使用的 CSS 颜色字符串。
// 启动创建 Win32 原生窗口时即刻填入主题底色，消除冷启动白屏或等待无反应感。
func WindowBackgroundCSS(themeID string) string {
	id := strings.TrimSpace(themeID)
	if id == "" || id == "system" {
		lightBg := specCanvasColor(Resolve("light", false))
		darkBg := specCanvasColor(Resolve("dark", true))
		return fmt.Sprintf("light-dark(%s, %s)", colorToHex(lightBg), colorToHex(darkBg))
	}
	spec := Resolve(id, false)
	return colorToHex(specCanvasColor(spec))
}

func specCanvasColor(spec Spec) ui.Color {
	if spec.CanvasBg.A != 0 {
		return spec.CanvasBg
	}
	if spec.Background.A != 0 {
		return spec.Background
	}
	if spec.Dark {
		return ui.Hex("#13161B")
	}
	return ui.Hex("#E7EBF2")
}

func colorToHex(c ui.Color) string {
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

// BuildUITheme 基于 Spec 构建完整的 *ui.Theme。
func BuildUITheme(spec Spec, uiFont string, uiSize float32) *ui.Theme {
	var t ui.Theme
	if spec.Dark {
		t = *ui.DarkTheme()
	} else {
		t = *ui.LightTheme()
	}
	t.Dark = spec.Dark
	t.Background = spec.Background
	t.Surface = spec.Surface
	t.SurfaceHover = spec.SurfaceHover
	t.SurfacePressed = spec.SurfacePressed
	t.Border = spec.Border
	t.Text = spec.Text
	t.TextMuted = spec.TextMuted
	t.Accent = spec.Accent
	t.AccentHover = spec.AccentHover
	t.AccentPressed = spec.AccentHover
	t.AccentText = spec.AccentText
	if spec.Selection.A > 0 {
		t.Selection = spec.Selection
	} else if spec.Accent.A > 0 {
		if spec.Dark {
			t.Selection = spec.Accent.Alpha(0.28)
		} else {
			t.Selection = spec.Accent.Alpha(0.20)
		}
	}
	t.Font = uiFont
	t.FontSize = uiSize
	return &t
}

// BuildEditorTheme 基于 Spec 构建贴合主题美学的编辑器与代码块语法着色方案。
func BuildEditorTheme(spec Spec, uiTheme *ui.Theme) *editor.Theme {
	ct := editor.DefaultTheme(uiTheme)
	ct.Background = spec.Background
	ct.Text = spec.Text
	ct.ActiveLine = ui.Transparent
	ct.Cursor = spec.Accent
	if uiTheme != nil && uiTheme.Selection.A > 0 {
		ct.Selection = uiTheme.Selection
		ct.InactiveSelection = uiTheme.Selection.Alpha(0.45)
	}

	headingCol := spec.HeadingColor
	if headingCol.A == 0 {
		headingCol = spec.Text
	}
	opCol := spec.TokOperator
	if opCol.A == 0 {
		opCol = spec.TokKeyword
	}
	propCol := spec.TokProperty
	if propCol.A == 0 {
		propCol = spec.TokNumber
	}
	tagCol := spec.TokTag
	if tagCol.A == 0 {
		tagCol = spec.TokString
	}

	ct.Tokens[editor.TokenHeading] = editor.TokenStyle{Color: headingCol, Bold: true}
	ct.Tokens[editor.TokenStrong] = editor.TokenStyle{Color: spec.Text, Bold: true}
	ct.Tokens[editor.TokenEmphasis] = editor.TokenStyle{Color: spec.Text, Italic: true}
	ct.Tokens[editor.TokenCode] = editor.TokenStyle{Color: spec.TokInline}
	ct.Tokens[editor.TokenLink] = editor.TokenStyle{Color: spec.Accent}
	ct.Tokens[editor.TokenComment] = editor.TokenStyle{Color: spec.TokComment, Italic: true}
	ct.Tokens[editor.TokenKeyword] = editor.TokenStyle{Color: spec.TokKeyword}
	ct.Tokens[editor.TokenOperator] = editor.TokenStyle{Color: opCol}
	ct.Tokens[editor.TokenString] = editor.TokenStyle{Color: spec.TokString}
	ct.Tokens[editor.TokenEscape] = editor.TokenStyle{Color: propCol}
	ct.Tokens[editor.TokenRegexp] = editor.TokenStyle{Color: tagCol}
	ct.Tokens[editor.TokenNumber] = editor.TokenStyle{Color: spec.TokNumber}
	ct.Tokens[editor.TokenConstant] = editor.TokenStyle{Color: spec.TokNumber}
	ct.Tokens[editor.TokenFunction] = editor.TokenStyle{Color: spec.TokFunction}
	ct.Tokens[editor.TokenMeta] = editor.TokenStyle{Color: spec.TokFunction}
	ct.Tokens[editor.TokenType] = editor.TokenStyle{Color: spec.TokType}
	ct.Tokens[editor.TokenProperty] = editor.TokenStyle{Color: propCol}
	ct.Tokens[editor.TokenAttribute] = editor.TokenStyle{Color: propCol}
	ct.Tokens[editor.TokenTag] = editor.TokenStyle{Color: tagCol}
	return ct
}

// ==================== VS Code 主题 JSONC 解析与导入 ====================

type vsCodeThemeJSON struct {
	Name        string            `json:"name"`
	Type        string            `json:"type"`
	Colors      map[string]string `json:"colors"`
	TokenColors []struct {
		Scope    any `json:"scope"`
		Settings struct {
			Foreground string `json:"foreground"`
		} `json:"settings"`
	} `json:"tokenColors"`
}

// ImportVSCodeTheme 解析 VS Code 配色主题 JSON 并复制到本地主题目录持久保存。
func ImportVSCodeTheme(srcPath, destDir string) (Spec, error) {
	spec, err := ParseVSCodeThemeFile(srcPath)
	if err != nil {
		return Spec{}, err
	}
	if destDir == "" {
		destDir = DefaultThemesDir()
	}
	if err := os.MkdirAll(destDir, 0o755); err == nil {
		raw, rerr := os.ReadFile(srcPath)
		if rerr == nil {
			baseName := filepath.Base(srcPath)
			dst := filepath.Join(destDir, baseName)
			_ = os.WriteFile(dst, raw, 0o644)
			spec.Source = dst
			updateThemeIndexEntry(destDir, spec.ID, baseName)
		}
	}
	RegisterCustomTheme(spec)
	return spec, nil
}

// ParseVSCodeThemeFile 解析单个 VS Code Color Theme JSON/JSONC 文件。
func ParseVSCodeThemeFile(path string) (Spec, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Spec{}, err
	}
	cleaned := stripJSONCBytes(raw)
	var parsed vsCodeThemeJSON
	if err := json.Unmarshal(cleaned, &parsed); err != nil {
		return Spec{}, fmt.Errorf("解析 VS Code 主题 JSON 失败: %w", err)
	}
	if len(parsed.Colors) == 0 && len(parsed.TokenColors) == 0 {
		return Spec{}, fmt.Errorf("该 JSON 不包含 VS Code 主题颜色字段")
	}

	name := strings.TrimSpace(parsed.Name)
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}

	isDark := strings.EqualFold(parsed.Type, "dark")
	if parsed.Type == "" {
		if bg, ok := pickColor(parsed.Colors, "editor.background"); ok {
			isDark = isColorDark(bg)
		}
	}

	// 以内置深色或浅色为基础，再用 VS Code colors / tokenColors 精准覆盖
	base := builtinSpecByID("light")
	if isDark {
		base = builtinSpecByID("dark")
	}
	base.ID = "vscode:" + sanitizeID(name)
	base.Name = name
	base.Desc = "导入自 VS Code 主题 (" + filepath.Base(path) + ")"
	base.Dark = isDark
	base.Source = path

	if c, ok := pickColor(parsed.Colors, "editor.background"); ok {
		base.Background = c
	}
	if c, ok := pickColor(parsed.Colors, "sideBar.background", "activityBar.background", "editorWidget.background"); ok {
		base.Surface = c
	} else {
		base.Surface = shiftLuminance(base.Background, isDark, 0.03)
	}
	if c, ok := pickColor(parsed.Colors, "list.hoverBackground", "toolbar.hoverBackground"); ok {
		base.SurfaceHover = c
	} else {
		base.SurfaceHover = shiftLuminance(base.Surface, isDark, 0.05)
	}
	base.SurfacePressed = shiftLuminance(base.SurfaceHover, isDark, 0.04)

	if c, ok := pickColor(parsed.Colors, "sideBar.border", "panel.border", "editorGroup.border", "widget.border"); ok {
		base.Border = c
	}
	if c, ok := pickColor(parsed.Colors, "editor.foreground", "foreground"); ok {
		base.Text = c
	}
	if c, ok := pickColor(parsed.Colors, "descriptionForeground", "editorLineNumber.foreground", "tab.inactiveForeground"); ok {
		base.TextMuted = c
	}
	if c, ok := pickColor(parsed.Colors, "textLink.foreground", "button.background", "focusBorder", "activityBarBadge.background"); ok {
		base.Accent = c
		base.AccentHover = c.Alpha(0.85)
		if isColorDark(c) {
			base.AccentText = ui.Hex("#FFFFFF")
		} else {
			base.AccentText = ui.Hex("#111827")
		}
	}

	if c, ok := pickColor(parsed.Colors, "activityBar.background", "titleBar.activeBackground", "editorGroupHeader.tabsBackground"); ok {
		base.CanvasBg = c
	} else {
		base.CanvasBg = shiftLuminance(base.Surface, false, 0.045)
	}
	base.CodeBg = shiftLuminance(base.Background, isDark, 0.025)
	base.CodeHeaderBg = shiftLuminance(base.CodeBg, isDark, 0.03)
	base.CodeBorder = base.Border

	// 提取 tokenColors 语法高亮配色
	for _, tc := range parsed.TokenColors {
		col, ok := parseHexColor(tc.Settings.Foreground)
		if !ok {
			continue
		}
		scopes := extractScopes(tc.Scope)
		for _, sc := range scopes {
			switch {
			case strings.Contains(sc, "comment"):
				base.TokComment = col
			case strings.Contains(sc, "keyword") || strings.Contains(sc, "storage.type"):
				base.TokKeyword = col
			case strings.Contains(sc, "string"):
				base.TokString = col
			case strings.Contains(sc, "constant.numeric"):
				base.TokNumber = col
			case strings.Contains(sc, "entity.name.function") || strings.Contains(sc, "support.function"):
				base.TokFunction = col
			case strings.Contains(sc, "entity.name.type") || strings.Contains(sc, "entity.name.class"):
				base.TokType = col
			case strings.Contains(sc, "markup.inline.raw"):
				base.TokInline = col
			}
		}
	}
	return base, nil
}

// DiscoveredVSCodeTheme 表示从本机 ~/.vscode/extensions 扫描到的 VS Code 主题文件。
type DiscoveredVSCodeTheme struct {
	Label string
	Path  string
}

// DiscoverVSCodeThemes 自动扫描本机已安装的 VS Code 扩展目录中的配色主题。
func DiscoverVSCodeThemes() []DiscoveredVSCodeTheme {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	extDir := filepath.Join(home, ".vscode", "extensions")
	entries, err := os.ReadDir(extDir)
	if err != nil {
		return nil
	}
	var out []DiscoveredVSCodeTheme
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pkgPath := filepath.Join(extDir, e.Name(), "package.json")
		raw, err := os.ReadFile(pkgPath)
		if err != nil {
			continue
		}
		var pkg struct {
			Contributes struct {
				Themes []struct {
					Label string `json:"label"`
					Path  string `json:"path"`
				} `json:"themes"`
			} `json:"contributes"`
		}
		if err := json.Unmarshal(raw, &pkg); err != nil {
			continue
		}
		for _, th := range pkg.Contributes.Themes {
			if th.Path == "" {
				continue
			}
			full := filepath.Join(extDir, e.Name(), filepath.FromSlash(th.Path))
			if st, serr := os.Stat(full); serr == nil && !st.IsDir() {
				label := th.Label
				if label == "" {
					label = strings.TrimSuffix(filepath.Base(full), filepath.Ext(full))
				}
				out = append(out, DiscoveredVSCodeTheme{Label: label, Path: full})
			}
		}
		if len(out) >= 60 {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Label) < strings.ToLower(out[j].Label)
	})
	return out
}

func extractScopes(scope any) []string {
	switch v := scope.(type) {
	case string:
		parts := strings.Split(v, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return parts
	case []any:
		out := make([]string, 0, len(v))
		for _, it := range v {
			if s, ok := it.(string); ok {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	}
	return nil
}

func pickColor(m map[string]string, keys ...string) (ui.Color, bool) {
	for _, k := range keys {
		if raw, ok := m[k]; ok {
			if col, valid := parseHexColor(raw); valid {
				return col, true
			}
		}
	}
	return ui.Color{}, false
}

func parseHexColor(s string) (ui.Color, bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "#") {
		return ui.Color{}, false
	}
	hex := s[1:]
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	if len(hex) != 6 && len(hex) != 8 {
		return ui.Color{}, false
	}
	r, err1 := strconv.ParseUint(hex[0:2], 16, 8)
	g, err2 := strconv.ParseUint(hex[2:4], 16, 8)
	b, err3 := strconv.ParseUint(hex[4:6], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return ui.Color{}, false
	}
	a := float32(1)
	if len(hex) == 8 {
		av, err4 := strconv.ParseUint(hex[6:8], 16, 8)
		if err4 != nil {
			return ui.Color{}, false
		}
		a = float32(av) / 255.0
	}
	return ui.RGBA(uint8(r), uint8(g), uint8(b), a), true
}

func isColorDark(c ui.Color) bool {
	// 相对亮度估算（0~255）
	lum := 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
	return lum < 128
}

func shiftLuminance(c ui.Color, dark bool, delta float32) ui.Color {
	step := int(delta * 255)
	if !dark {
		step = -step
	}
	clamp := func(v int) uint8 {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return uint8(v)
	}
	return ui.Color{
		R: clamp(int(c.R) + step),
		G: clamp(int(c.G) + step),
		B: clamp(int(c.B) + step),
		A: c.A,
	}
}

func sanitizeID(name string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		} else if r == ' ' {
			sb.WriteByte('-')
		}
	}
	if sb.Len() == 0 {
		return "custom"
	}
	return sb.String()
}

// stripJSONCBytes 单遍原地字节过滤移除 JSONC 中的 // 行注释、/* 块注释 */ 与 } / ] 前的尾随逗号（零额外内存分配）。
func stripJSONCBytes(src []byte) []byte {
	w := 0
	inStr := false
	escaped := false
	lastComma := -1
	n := len(src)

	for i := 0; i < n; i++ {
		ch := src[i]
		if inStr {
			src[w] = ch
			w++
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inStr = false
			}
			continue
		}
		if ch == '"' {
			lastComma = -1
			inStr = true
			src[w] = ch
			w++
			continue
		}
		if ch == '/' && i+1 < n {
			next := src[i+1]
			if next == '/' {
				i += 2
				for i < n && src[i] != '\n' {
					i++
				}
				if i < n {
					src[w] = '\n'
					w++
				}
				continue
			}
			if next == '*' {
				i += 2
				for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
					i++
				}
				if i+1 < n {
					i++ // 跳过 '/'
				} else {
					i = n
				}
				continue
			}
		}
		switch ch {
		case ' ', '\t', '\r', '\n':
			src[w] = ch
			w++
		case ',':
			lastComma = w
			src[w] = ch
			w++
		case '}', ']':
			if lastComma >= 0 {
				src[lastComma] = ' '
				lastComma = -1
			}
			src[w] = ch
			w++
		default:
			lastComma = -1
			src[w] = ch
			w++
		}
	}
	return src[:w]
}
