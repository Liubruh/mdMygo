package ai

import (
	"fmt"
	"strings"

	"github.com/Liubruh/mdMygo/internal/i18n"
)

// TaskKind 表示内置的选区/文档内联 AI 任务类型。
type TaskKind string

const (
	TaskTranslateAuto TaskKind = "translate-auto"
	TaskTranslateEN   TaskKind = "translate-en"
	TaskTranslateZH   TaskKind = "translate-zh"
	TaskToTable       TaskKind = "to-table"
	TaskExtractKey    TaskKind = "extract-key"
	TaskCustom        TaskKind = "custom"
)

// Preset 描述一个可在悬浮 AI 面板中一键触发的快捷技能。
type Preset struct {
	Kind      TaskKind
	LabelZH   string
	LabelEN   string
	DescZH    string
	DescEN    string
	ProtectMD bool
}

// Label 返回当前界面语言下的快捷技能短名称。
func (p Preset) Label() string {
	return i18n.T(p.LabelZH, p.LabelEN)
}

// Desc 返回当前界面语言下的快捷技能说明。
func (p Preset) Desc() string {
	return i18n.T(p.DescZH, p.DescEN)
}

// BuiltinPresets 返回 Phase 1 内置的快捷 AI 技能列表。
func BuiltinPresets() []Preset {
	return []Preset{
		{
			Kind:      TaskTranslateAuto,
			LabelZH:   "中 ↔ 英翻译",
			LabelEN:   "ZH ↔ EN",
			DescZH:    "自动识别中英文并互译，保护代码块、公式与链接",
			DescEN:    "Auto-detect Chinese/English and translate while preserving code, math & links",
			ProtectMD: true,
		},
		{
			Kind:      TaskTranslateEN,
			LabelZH:   "→ EN",
			LabelEN:   "→ EN",
			DescZH:    "将选中内容翻译为自然流畅的英文",
			DescEN:    "Translate selection into natural English",
			ProtectMD: true,
		},
		{
			Kind:      TaskTranslateZH,
			LabelZH:   "→ 中文",
			LabelEN:   "→ ZH",
			DescZH:    "将选中内容翻译为自然准确的简体中文",
			DescEN:    "Translate selection into natural Simplified Chinese",
			ProtectMD: true,
		},
		{
			Kind:      TaskToTable,
			LabelZH:   "整理成表格",
			LabelEN:   "To Table",
			DescZH:    "将文本或列表整理为标准 GFM Markdown 表格",
			DescEN:    "Convert text or lists into a clean GFM Markdown table",
			ProtectMD: false,
		},
		{
			Kind:      TaskExtractKey,
			LabelZH:   "提取关键要点",
			LabelEN:   "Key Points",
			DescZH:    "从长文本中提炼核心结论与结构化要点",
			DescEN:    "Extract core takeaway and structured bullet points from long text",
			ProtectMD: false,
		},
	}
}

// TaskRequest 描述构建 AI 提示词所需的上下文。
type TaskRequest struct {
	Kind              TaskKind
	Selection         string
	CustomPrompt      string
	DocTitle          string
	ExtraSystemPrompt string
}

// BuildMessages 根据任务类型构造发送给 OpenAI 兼容接口的 messages 以及待还原的 Markdown 占位符列表。
func BuildMessages(req TaskRequest) ([]Message, []string) {
	sel := strings.TrimSpace(req.Selection)
	var sys string
	var user string
	var tokens []string

	switch req.Kind {
	case TaskTranslateAuto:
		lang := DetectPrimaryLanguage(sel)
		var protected string
		protected, tokens = ProtectMarkdown(req.Selection)
		if lang == "zh" {
			sys = "You are a precise technical translator. Translate the user's Chinese Markdown into natural, accurate English. Strictly preserve all Markdown formatting (headings, lists, tables, links, line breaks) and keep every @@MDMYGO_TOK_N@@ placeholder verbatim without translating or modifying it. Output ONLY the translated Markdown with no commentary or outer code fence."
			user = protected
		} else {
			sys = "You are a precise technical translator. Translate the user's English Markdown into natural, accurate Simplified Chinese. Strictly preserve all Markdown formatting (headings, lists, tables, links, line breaks) and keep every @@MDMYGO_TOK_N@@ placeholder verbatim without translating or modifying it. Output ONLY the translated Markdown with no commentary or outer code fence."
			user = protected
		}

	case TaskTranslateEN:
		var protected string
		protected, tokens = ProtectMarkdown(req.Selection)
		sys = "You are a precise technical translator. Translate the user's text into natural, accurate English. Strictly preserve all Markdown formatting (headings, lists, tables, links, line breaks) and keep every @@MDMYGO_TOK_N@@ placeholder verbatim without translating or modifying it. Output ONLY the translated Markdown with no commentary or outer code fence."
		user = protected

	case TaskTranslateZH:
		var protected string
		protected, tokens = ProtectMarkdown(req.Selection)
		sys = "You are a precise technical translator. Translate the user's text into natural, accurate Simplified Chinese. Strictly preserve all Markdown formatting (headings, lists, tables, links, line breaks) and keep every @@MDMYGO_TOK_N@@ placeholder verbatim without translating or modifying it. Output ONLY the translated Markdown with no commentary or outer code fence."
		user = protected

	case TaskToTable:
		sys = "You are a Markdown formatting expert. Convert the user's text into a single clean, well-structured GFM Markdown table. Choose concise, meaningful column headers that match the language of the input. Use <br> for line breaks inside a cell instead of raw newlines. Every row MUST start and end with '|'. Include the header separator row (e.g. | :--- | :--- |). Output ONLY the Markdown table with no explanations and no outer code fence."
		user = sel

	case TaskExtractKey:
		sys = "You are a concise research and writing assistant. Extract the key content from the user's text in the SAME language as the input. Start with a 1-2 sentence core takeaway, followed by a concise bulleted list of key points with **bold** lead-ins. Include key numbers, conclusions, or action items only if present in the source. Do not invent facts. Output ONLY clean Markdown with no conversational filler."
		user = sel

	default: // TaskCustom
		prompt := strings.TrimSpace(req.CustomPrompt)
		sys = "You are an expert Markdown writing assistant integrated into a note editor. Follow the user's instruction accurately and output ONLY the final Markdown result without conversational preamble or outer ```markdown code fences."
		if sel != "" {
			if prompt != "" {
				user = fmt.Sprintf("Instruction:\n%s\n\nSelected Markdown:\n%s", prompt, req.Selection)
			} else {
				user = req.Selection
			}
		} else {
			user = prompt
		}
	}

	if title := strings.TrimSpace(req.DocTitle); title != "" {
		sys += fmt.Sprintf("\nDocument title: %s", title)
	}
	if extra := strings.TrimSpace(req.ExtraSystemPrompt); extra != "" {
		sys += "\nAdditional user preferences:\n" + extra
	}

	return []Message{
		{Role: "system", Content: sys},
		{Role: "user", Content: user},
	}, tokens
}
