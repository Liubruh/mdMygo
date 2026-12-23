package livepreview

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/themes"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

var commonCodeLanguages = []string{"go", "python", "js", "ts", "bash", "json", "sql", "yaml"}

// languageAliases 将 Markdown 常见代码围栏简写映射到 MyGo editor.Language 名称。
var languageAliases = map[string]string{
	"js":         "javascript",
	"jsx":        "javascript",
	"mjs":        "javascript",
	"ts":         "typescript",
	"tsx":        "typescript",
	"py":         "python",
	"sh":         "bash",
	"shell":      "bash",
	"zsh":        "bash",
	"ps1":        "bash",
	"powershell": "bash",
	"yml":        "yaml",
	"md":         "markdown",
	"rs":         "rust",
	"cpp":        "c++",
	"cc":         "c++",
	"cxx":        "c++",
	"cs":         "c#",
	"csharp":     "c#",
	"golang":     "go",
	"rb":         "ruby",
	"kt":         "kotlin",
	"dockerfile": "docker",
}

func resolveLanguage(raw string) *editor.Language {
	lang := strings.ToLower(strings.TrimSpace(raw))
	if lang == "" {
		return nil
	}
	if fields := strings.Fields(lang); len(fields) > 0 {
		lang = fields[0]
	}
	if alias, ok := languageAliases[lang]; ok {
		lang = alias
	}
	if l := editor.LanguageNamed(lang); l != nil {
		return l
	}
	if l := editor.LanguageFor("file." + lang); l != nil {
		return l
	}
	return nil
}

// FencePrefix 按 CommonMark 规范解析围栏起始行（支持 >=3 个 ` 或 >=3 个 ~；反引号围栏的语言标识中不可再含反引号）。
func FencePrefix(trimmed string) (marker byte, count int, lang string, ok bool) {
	if len(trimmed) < 3 {
		return 0, 0, "", false
	}
	marker = trimmed[0]
	if marker != '`' && marker != '~' {
		return 0, 0, "", false
	}
	for count < len(trimmed) && trimmed[count] == marker {
		count++
	}
	if count < 3 {
		return 0, 0, "", false
	}
	lang = strings.TrimSpace(trimmed[count:])
	if marker == '`' && strings.ContainsRune(lang, '`') {
		return 0, 0, "", false
	}
	return marker, count, lang, true
}

// IsClosingFence 判断 trimmed 是否为可闭合 (marker, minLen) 围栏的结束行（同类字符且长度 >= minLen，无多余文本）。
func IsClosingFence(trimmed string, marker byte, minLen int) bool {
	if len(trimmed) < minLen || minLen < 3 {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != marker {
			return false
		}
	}
	return true
}

// fencedCodeEnd 从围栏起始行 first 向下寻找对应的结束围栏行（支持 >=3 个 ``` 与 ~~~ 嵌套围栏）。
func fencedCodeEnd(b *editor.Buffer, first int) (lang string, last int, closed bool) {
	openLine := strings.TrimSpace(strings.TrimRight(b.Line(first), "\r"))
	marker, fenceLen, lang, ok := FencePrefix(openLine)
	if !ok {
		return "", first, false
	}

	for j := first + 1; j < b.LineCount(); j++ {
		t := strings.TrimSpace(strings.TrimRight(b.Line(j), "\r"))
		if IsClosingFence(t, marker, fenceLen) {
			return lang, j, true
		}
	}
	return lang, b.LineCount() - 1, false
}

// FlushCodeSessions writes back any embedded code-editor buffer edits that have not yet been synced
// to buf during a render pass (e.g. when committing or closing a note immediately after typing).
func FlushCodeSessions(buf *editor.Buffer, uiState *InteractiveState) bool {
	if buf == nil || uiState == nil || len(uiState.CodeSessions) == 0 {
		return false
	}
	lines := make([]int, 0, len(uiState.CodeSessions))
	for ln, sess := range uiState.CodeSessions {
		if sess != nil && sess.State != nil && sess.State.Buffer != nil && sess.State.Buffer.Version() != sess.LastSyncedVer {
			lines = append(lines, ln)
		}
	}
	if len(lines) == 0 {
		return false
	}
	sort.Sort(sort.Reverse(sort.IntSlice(lines)))
	flushed := false
	for _, ln := range lines {
		sess := uiState.CodeSessions[ln]
		if sess == nil || sess.State == nil || sess.State.Buffer == nil {
			continue
		}
		curVer := sess.State.Buffer.Version()
		if curVer == sess.LastSyncedVer {
			continue
		}
		newCode := strings.ReplaceAll(sess.State.Buffer.String(), "\r\n", "\n")
		if syncFencedCodeBody(buf, ln, newCode) {
			sess.LastSyncedVer = curVer
			sess.LastRaw = newCode
			flushed = true
		}
	}
	return flushed
}

// syncFencedCodeBody 仅替换围栏起始行与结束行之间的正文区间（严格从 openLine+1 第 0 列开始），
// 不触碰 openLine 行首偏移，避免 mygo editor.moveBlocks (biasRight) 将块锚点推至结束行导致
// setBlocks 分配新 block.id、卸载内嵌编辑器并丢失键盘光标。
func syncFencedCodeBody(buf *editor.Buffer, openLine int, newCode string) bool {
	if buf == nil || openLine < 0 || openLine >= buf.LineCount() {
		return false
	}
	_, endLine, closed := fencedCodeEnd(buf, openLine)
	if !closed || endLine <= openLine {
		return false
	}
	normalized := strings.ReplaceAll(newCode, "\r\n", "\n")
	bodyStart := buf.Offset(editor.Pos{Line: openLine + 1, Col: 0})
	bodyEnd := buf.Offset(editor.Pos{Line: endLine, Col: 0})
	replacement := ""
	if normalized != "" {
		replacement = normalized + "\n"
	}
	buf.Edit(editor.Edit{Start: bodyStart, End: bodyEnd, Text: replacement})
	return true
}

// syncFencedCodeLang 仅修改围栏起始行定界符（``` / ~~~）之后的语言标识符，
// 同样不触碰 openLine 行首偏移，保持块 id 与内嵌编辑器焦点稳定。
func syncFencedCodeLang(buf *editor.Buffer, openLine int, newLang string) bool {
	if buf == nil || openLine < 0 || openLine >= buf.LineCount() {
		return false
	}
	openRaw := strings.TrimRight(buf.Line(openLine), "\r")
	lead := 0
	for lead < len(openRaw) && (openRaw[lead] == ' ' || openRaw[lead] == '\t') {
		lead++
	}
	rest := openRaw[lead:]
	var marker byte
	if strings.HasPrefix(rest, "```") {
		marker = '`'
	} else if strings.HasPrefix(rest, "~~~") {
		marker = '~'
	} else {
		return false
	}
	fenceLen := 0
	for fenceLen < len(rest) && rest[fenceLen] == marker {
		fenceLen++
	}
	langStart := buf.Offset(editor.Pos{Line: openLine, Col: lead + fenceLen})
	langEnd := buf.Offset(editor.Pos{Line: openLine, Col: len(openRaw)})
	buf.Edit(editor.Edit{Start: langStart, End: langEnd, Text: strings.TrimSpace(newLang)})
	return true
}

// exitFencedBlock 将键盘光标与焦点从内嵌围栏编辑器平滑移出到主文档的下方（down=true）或上方（down=false）正文行。
// 若代码块位于文档末尾且向下移出，自动在末尾补一行空行便于继续写作。
func exitFencedBlock(st *editor.State, openLine int, down bool, uiState *InteractiveState, onModify func()) {
	if st == nil || st.Buffer == nil {
		return
	}
	buf := st.Buffer
	if down {
		_, endLine, closed := fencedCodeEnd(buf, openLine)
		if !closed {
			endLine = buf.LineCount() - 1
		}
		nextLine := endLine + 1
		var targetOff int
		if nextLine >= buf.LineCount() {
			buf.Edit(editor.Edit{Start: buf.Len(), End: buf.Len(), Text: "\n"})
			if onModify != nil {
				onModify()
			}
			targetOff = buf.Len()
		} else {
			targetOff = buf.Offset(editor.Pos{Line: nextLine, Col: 0})
		}
		st.Select(targetOff, targetOff)
	} else if openLine > 0 {
		prevLine := openLine - 1
		prevRaw := strings.TrimRight(buf.Line(prevLine), "\r")
		targetOff := buf.Offset(editor.Pos{Line: prevLine, Col: len(prevRaw)})
		st.Select(targetOff, targetOff)
	}
	if uiState != nil {
		uiState.CloseCodeEditor()
		uiState.NeedMainEditorFocus = true
	}
}

// codeBlockWidget 构建 Typedown 极简风格代码块：
//   - 纯净淡灰圆角容器 + 细边框 + 右上角极简复制图标按钮（无红黄绿三点、无厚重顶栏、无行号噪音）；
//   - 内嵌原生 GPU 语法高亮编辑器（editor.View + FitContent）：点中任意文字编辑时与阅读态 100% 保持一致的语法高亮样式，绝不退回 ``` Markdown；
//   - 仅当代码块内容全部清空后，再按 Backspace / Delete 才会移除整个代码块。
func codeBlockWidget(st *editor.State, first, last int, lang string, baseSize float32, spec themes.Spec, edTheme *editor.Theme, uiState *InteractiveState, onModify func(), onCopy func(string), annCtx blockAnnotationCtx, findMatches []FindMatch, compactNote bool) editor.Block {
	b := st.Buffer
	codeLines := make([]string, 0, max(0, last-first-1))
	for i := first + 1; i < last; i++ {
		codeLines = append(codeLines, strings.TrimRight(b.Line(i), "\r"))
	}
	rawCode := strings.Join(codeLines, "\n")

	displayLang := strings.TrimSpace(lang)
	if displayLang == "" {
		displayLang = "plain"
	}

	codeFontSize := baseSize * 0.88
	if codeFontSize < 12.5 {
		codeFontSize = 12.5
	}
	lineMul := float32(1.62)
	estHeight := float32(max(1, len(codeLines)))*(codeFontSize*lineMul) + 34
	if compactNote {
		codeFontSize = max(float32(11), baseSize-1)
		lineMul = 1.5
		estHeight = float32(max(1, len(codeLines)))*(codeFontSize*lineMul) + 22
		if strings.TrimSpace(lang) != "" {
			estHeight += baseSize
		}
	}

	return editor.Block{
		Line:        first,
		Height:      estHeight,
		Interactive: true,
		Label:       i18n.T("代码块: ", "Code Block: ") + displayLang,
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			t := c.Theme()
			activeEdTheme := edTheme
			if activeEdTheme == nil {
				activeEdTheme = editor.DefaultTheme(t)
			}

			cardBg := spec.CodeBg
			borderCol := spec.CodeBorder
			if cardBg.A == 0 {
				if t.Dark {
					cardBg = ui.Hex("#232730")
					borderCol = ui.Hex("#323846")
				} else {
					cardBg = ui.Hex("#F8F9FA")
					borderCol = ui.Hex("#E8EAED")
				}
			}

			syncCodeBodyToBuffer := func(newCode string) {
				if syncFencedCodeBody(st.Buffer, blk.Line, newCode) && onModify != nil {
					onModify()
				}
			}

			syncCodeLangToBuffer := func(newLang string) {
				if syncFencedCodeLang(st.Buffer, blk.Line, newLang) && onModify != nil {
					onModify()
				}
			}

			deleteCodeBlock := func() {
				buf := st.Buffer
				_, endLine, closed := fencedCodeEnd(buf, blk.Line)
				if !closed {
					if uiState != nil {
						uiState.RemoveCodeSession(blk.Line)
					}
					return
				}
				startOff, endOff := linesByteRange(buf, blk.Line, endLine)
				buf.Edit(editor.Edit{Start: startOff, End: endOff, Text: ""})
				if uiState != nil {
					uiState.RemoveCodeSession(blk.Line)
				}
				if onModify != nil {
					onModify()
				}
			}

			// 实时从主缓冲区读取最新代码块内容与语言，避免多 pass 渲染时读取到旧闭包快照
			liveLang := lang
			liveCode := rawCode
			if curLang, curLast, ok := fencedCodeEnd(st.Buffer, blk.Line); ok {
				liveLang = curLang
				liveLines := make([]string, 0, max(0, curLast-blk.Line-1))
				for ln := blk.Line + 1; ln < curLast; ln++ {
					liveLines = append(liveLines, strings.TrimRight(st.Buffer.Line(ln), "\r"))
				}
				liveCode = strings.Join(liveLines, "\n")
			}

			// 克隆语法高亮主题并把底色融进代码卡片背景，确保点中编辑时视觉样式完全不变
			codeEdTheme := *activeEdTheme
			if compactNote {
				cardBg = t.Surface
			}
			codeEdTheme.Background = cardBg
			codeEdTheme.ActiveLine = TransparentEditorColor

			var sess *CodeBlockSession
			if uiState != nil {
				sess = uiState.EnsureCodeSession(blk.Line, liveLang, liveCode)
			}

			outerPadV := float32(6)
			if compactNote {
				outerPadV = 4
			}
			e.Padding(outerPadV, 0).Children(func() {
				var card ui.Element
				if compactNote {
					card = ui.Box(c.Key(fmt.Sprintf("code-card-%d", blk.Line))).FillWidth().
						Background(cardBg).Radius(6).Clip()
				} else {
					card = ui.Box(c.Key(fmt.Sprintf("code-card-%d", blk.Line))).FillWidth().
						Background(cardBg).Border(1, borderCol).Radius(8).Clip()
				}
				if annBorder, ok := annCtx.borderColor(); ok {
					card.Border(1.4, annBorder)
				}
				for _, fm := range findMatches {
					if fm.Active {
						card.Border(1.6, ui.RGBA(249, 115, 22, 0.85))
						break
					}
				}
				// 点击代码块外部任意区域时立刻清除 CodeLine 激活标记，修复聚焦模式停留在旧代码块的问题！
				if uiState != nil && uiState.CodeLine == blk.Line && !uiState.HasPendingSubEditorFocus() && card.PressedOutside() {
					uiState.CodeLine = -1
					uiState.Rev++
					c.AnimationFrame()
				}

				// 在代码块内嵌编辑器中同步绘制已批注代码片段与 Ctrl+F 搜索命中的高亮底纹
				if sess != nil && sess.State != nil && sess.State.Buffer != nil {
					codeText := sess.State.Buffer.String()
					codeLen := len(codeText)
					var codeBgs []editor.TextBackground
					if annCtx.enabled && len(annCtx.notes) > 0 {
						for _, n := range annCtx.notes {
							q := strings.TrimSpace(n.Quote)
							if q == "" {
								continue
							}
							if idx := strings.Index(codeText, q); idx >= 0 {
								codeBgs = append(codeBgs, editor.TextBackground{
									Start: idx,
									End:   idx + len(q),
									Color: HighlightBgColor(n.Color, t.Dark, n.ID == annCtx.activeID),
								})
							}
						}
					}
					if len(findMatches) > 0 {
						otherCol := ui.RGBA(250, 204, 21, 0.36)
						activeCol := ui.RGBA(249, 115, 22, 0.56)
						if t.Dark {
							otherCol = ui.RGBA(251, 191, 36, 0.34)
							activeCol = ui.RGBA(249, 115, 22, 0.60)
						}
						for _, fm := range findMatches {
							s := max(0, fm.Start)
							eOff := min(codeLen, fm.End)
							if eOff > s {
								col := otherCol
								if fm.Active {
									col = activeCol
								}
								codeBgs = append(codeBgs, editor.TextBackground{Start: s, End: eOff, Color: col})
							}
						}
					}
					sess.State.TextBackgrounds = codeBgs
				}

				var edEl ui.Element
				var barBtnClicked bool
				card.Children(func() {
					// 代码主体区：使用原生 GPU editor.View（带实时语法高亮与自适应高度），
					// 点击任意文字均可直接定位光标编辑且完整保留语法高亮与排版样式！
					bodyCol := ui.Column(c).FillWidth()
					if compactNote {
						bodyCol.Padding(7, 10).Gap(3)
					} else {
						bodyCol.Padding(14, 48, 14, 18)
					}
					bodyCol.Children(func() {
						if compactNote && strings.TrimSpace(liveLang) != "" {
							ui.Text(c, strings.TrimSpace(liveLang)).Font(MonoFont).FontSize(max(float32(9), baseSize-2.5)).TextColor(t.TextMuted.Alpha(0.75))
						}
						if sess != nil {
							sess.State.Font = ui.Font{Family: MonoFont, Size: codeFontSize}
							sess.State.LineHeight = lineMul
							sess.State.Theme = &codeEdTheme
							sess.State.SoftWrap = true
							sess.State.FitContent = true
							sess.State.NoScrollbars = true
							sess.State.NoActiveLine = true
							sess.State.NoFolding = true
							sess.State.NoIndentGuides = true
							sess.State.LineNumbers = editor.LineNumbersOff
							sess.State.OnInput = func(ev ui.InputEvent) bool {
								if ev.Kind == ui.InputPointerDown {
									// editor.Block(Interactive: true) 会在外层容器挂 KeepFocus，
									// 导致点击内嵌编辑器时系统不会自动转移键盘焦点；此处显式请求聚焦并放行事件以精确定位光标。
									CollapseMainEditorSelection(st, uiState)
									if uiState != nil {
										uiState.FocusCodeBlock(blk.Line, sess.Lang)
									} else {
										sess.NeedFocus = true
									}
									c.AnimationFrame()
									return false
								}
								if ev.Kind == ui.InputKeyDown {
									// 代码块已完全清空时，再按 Backspace / Delete 移除整个代码块
									if (ev.Key == ui.KeyBackspace || ev.Key == ui.KeyDelete) && sess.State.Buffer.Len() == 0 {
										deleteCodeBlock()
										if uiState != nil {
											uiState.NeedMainEditorFocus = true
										}
										return true
									}
									// 在代码块末行再按 ↓：平滑移出代码块并聚焦到主文档下一行
									if ev.Key == ui.KeyDown && ev.Mods == 0 {
										sels := sess.State.Selections()
										if len(sels) == 1 && sels[0].Start() == sels[0].End() {
											pos := sess.State.CursorPos()
											if pos.Line >= sess.State.Buffer.LineCount()-1 {
												rCur, ok1 := sess.State.Rect(sels[0].Head)
												rEnd, ok2 := sess.State.Rect(sess.State.Buffer.Len())
												if !ok1 || !ok2 || rCur.Y+rCur.H*0.5 >= rEnd.Y {
													exitFencedBlock(st, blk.Line, true, uiState, onModify)
													return true
												}
											}
										}
									}
									// 在代码块首行再按 ↑：平滑移出代码块并回到上方正文行
									if ev.Key == ui.KeyUp && ev.Mods == 0 && blk.Line > 0 {
										sels := sess.State.Selections()
										if len(sels) == 1 && sels[0].Start() == sels[0].End() {
											pos := sess.State.CursorPos()
											if pos.Line == 0 {
												rCur, ok1 := sess.State.Rect(sels[0].Head)
												rStart, ok2 := sess.State.Rect(0)
												if !ok1 || !ok2 || rCur.Y <= rStart.Y+2 {
													exitFencedBlock(st, blk.Line, false, uiState, onModify)
													return true
												}
											}
										}
									}
									if ev.Key == ui.KeyEscape {
										exitFencedBlock(st, blk.Line, true, uiState, onModify)
										return true
									}
								}
								return false
							}

							edEl = editor.View(c.Key(fmt.Sprintf("cb-ed-%d", blk.Line)), sess.State).
								FillWidth().FocusRingColor(ui.Transparent)
							if sess.NeedFocus {
								edEl.Focus()
								sess.NeedFocus = false
								c.AnimationFrame()
							}

							// 检测内嵌编辑器内容变化并实时回写 Markdown 围栏源码（仅替换正文行区间以保持 block.id 与焦点）
							if curVer := sess.State.Buffer.Version(); curVer != sess.LastSyncedVer {
								newCode := strings.ReplaceAll(sess.State.Buffer.String(), "\r\n", "\n")
								sess.LastSyncedVer = curVer
								sess.LastRaw = newCode
								if uiState != nil {
									uiState.PinScrollForBlockEdit(st.ScrollY(), blk.Line)
									c.AnimationFrame()
								}
								syncCodeBodyToBuffer(newCode)
							}
						} else {
							// 无 UIState 时的降级只读语法高亮渲染
							langSpec := resolveLanguage(lang)
							var tokState uint64
							var tokBuf []editor.Token
							for _, codeLine := range codeLines {
								if codeLine == "" {
									ui.Text(c, " ").Font(MonoFont).FontSize(codeFontSize)
									continue
								}
								if langSpec != nil && langSpec.Tokenizer != nil {
									tokBuf, tokState = langSpec.Tokenizer.Tokenize(codeLine, tokState, tokBuf[:0])
									spans := buildCodeSpans(codeLine, tokBuf, activeEdTheme, t.Text)
									if len(spans) > 0 {
										ui.RichText(c, spans...).Font(MonoFont).FontSize(codeFontSize)
										continue
									}
								}
								ui.Text(c, codeLine).Font(MonoFont).FontSize(codeFontSize).TextColor(t.Text)
							}
						}
					})

					if compactNote {
						return
					}
					// 右上角极简悬浮操作：卡片悬停/聚焦时渐显完整操作栏，支持无语言块补选语言（plain ▾）与 1.5s 绿色 ✓ 复制反馈
					cardHovered := card.Hovered()
					isFocused := uiState != nil && (uiState.CodeLine == blk.Line || uiState.EditLangLine == blk.Line)
					isCopied := uiState != nil && uiState.CopiedCodeLine == blk.Line && c.Now().Before(uiState.CopiedUntil)
					if isCopied {
						c.AnimationFrame()
					}
					trimmedLang := strings.TrimSpace(liveLang)
					showControls := cardHovered || isFocused || isCopied

					applyLang := func(nextLang string) {
						nextLang = strings.TrimSpace(nextLang)
						if sess != nil {
							sess.Lang = nextLang
							sess.State.Buffer.SetLanguage(resolveLanguage(nextLang))
						}
						syncCodeLangToBuffer(nextLang)
						if uiState != nil {
							uiState.EditLangLine = -1
							uiState.Rev++
						}
					}

					// 检测用户在代码块内部划选的代码片段，直接呈现「评注选中代码」快捷胶囊
					selectedCodeSnippet := ""
					if sess != nil && sess.State != nil && sess.State.Buffer != nil {
						if csels := sess.State.Selections(); len(csels) > 0 && csels[0].End() > csels[0].Start() {
							selectedCodeSnippet = strings.TrimSpace(sess.State.Buffer.Slice(csels[0].Start(), csels[0].End()))
						}
					}
					if showControls || trimmedLang != "" || (annCtx.enabled && (len(annCtx.notes) > 0 || selectedCodeSnippet != "")) {
						microBar := ui.Row(c).Absolute().Top(7).Right(9).Gap(3).AlignItems(ui.Center).
							Padding(2, 5).Radius(7)
						if showControls {
							microBar.Background(t.Background.Alpha(0.90)).Border(1, borderCol.Alpha(0.95))
						}
						microBar.Children(func() {
							if annCtx.enabled && selectedCodeSnippet != "" && annCtx.onAnnotate != nil {
								snipBtn := ui.Button(c.Key(fmt.Sprintf("cb-ann-sel-%d", blk.Line)), i18n.T("评注选中代码", "Annotate Selection")).
									KeepFocus().Label(i18n.T("为选中的代码片段添加批注 (Ctrl+Alt+M)", "Annotate selected code snippet (Ctrl+Alt+M)")).
									FontSize(10.5).Bold().Padding(2, 8).Radius(999).
									Border(1, t.Accent.Alpha(0.45)).Background(t.Accent.Alpha(0.14)).TextColor(t.Accent)
								if snipBtn.Hovered() {
									snipBtn.Background(t.Accent.Alpha(0.24))
								}
								if snipBtn.Clicked() {
									barBtnClicked = true
									annCtx.onAnnotate(annotations.TargetCode, blk.Line, selectedCodeSnippet)
								}
							}
							// 语言微标：有语言时常驻淡显，无语言时悬停显示 "plain ▾" 供点击补选语言
							if uiState != nil && uiState.EditLangLine == blk.Line {
								ui.Row(c).Gap(3).AlignItems(ui.Center).Padding(2, 4).Radius(6).
									Background(t.Background).Border(1, t.Border).Children(func() {
									li := ui.TextInput(c.Key(fmt.Sprintf("cb-lang-in-%d", blk.Line)), &uiState.EditLangDraft).
										Font(MonoFont).FontSize(10.5).Width(72).Radius(4).Placeholder(i18n.T("语言", "Language")).AutoFocus()
									if li.Submitted() {
										barBtnClicked = true
										applyLang(uiState.EditLangDraft)
									}
									for _, preset := range commonCodeLanguages {
										pl := preset
										if ui.Button(c.Key(fmt.Sprintf("cb-lp-%d-%s", blk.Line, pl)), pl).
											KeepFocus().Font(MonoFont).FontSize(9.5).Padding(1, 5).Radius(4).
											Border(0, ui.Transparent).Background(t.Surface).TextColor(t.TextMuted).Clicked() {
											barBtnClicked = true
											applyLang(pl)
										}
									}
								})
							} else if trimmedLang != "" {
								alpha := float32(0.55)
								if showControls {
									alpha = 0.85
								}
								langBtn := ui.Button(c.Key(fmt.Sprintf("cb-lang-%d", blk.Line)), trimmedLang).
									KeepFocus().Font(MonoFont).FontSize(10.5).Padding(2, 6).Radius(5).
									Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted.Alpha(alpha))
								if langBtn.Hovered() {
									langBtn.Background(t.Border.Alpha(0.45)).TextColor(t.Text)
								}
								if langBtn.Clicked() && uiState != nil {
									barBtnClicked = true
									uiState.EditLangLine = blk.Line
									uiState.EditLangDraft = trimmedLang
									uiState.Rev++
								}
							} else if showControls {
								plainBtn := ui.Button(c.Key(fmt.Sprintf("cb-lang-plain-%d", blk.Line)), "plain ▾").
									KeepFocus().Font(MonoFont).FontSize(10.5).Padding(2, 6).Radius(5).
									Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted.Alpha(0.68))
								if plainBtn.Hovered() {
									plainBtn.Background(t.Border.Alpha(0.45)).TextColor(t.Text)
								}
								if plainBtn.Clicked() && uiState != nil {
									barBtnClicked = true
									uiState.EditLangLine = blk.Line
									uiState.EditLangDraft = ""
									uiState.Rev++
								}
							}

							if showControls {
								copyBtn := ui.Button(c.Key(fmt.Sprintf("cb-copy-%d", blk.Line)), "").
									Label(i18n.T("复制代码", "Copy Code")).KeepFocus().Padding(4, 5).Radius(6).
									Border(0, ui.Transparent)
								if isCopied {
									copyBtn.Background(t.Success.Alpha(0.14)).TextColor(t.Success)
								} else {
									copyBtn.Background(ui.Transparent).TextColor(t.TextMuted.Alpha(0.72))
									if copyBtn.Hovered() {
										copyBtn.Background(t.Border.Alpha(0.45)).TextColor(t.Text)
									}
								}
								copyBtn.Children(func() {
									if isCopied {
										ui.Icon(c, icons.Check).FontSize(14)
									} else {
										ui.Icon(c, icons.Copy).FontSize(14)
									}
								})
								if copyBtn.Clicked() {
									barBtnClicked = true
									if uiState != nil {
										uiState.MarkCodeCopied(blk.Line, c.Now())
										c.AnimationFrame()
									}
									if onCopy != nil {
										txt := liveCode
										if sess != nil {
											txt = sess.State.Buffer.String()
										}
										onCopy(txt)
									}
								}
							}

							// 代码块评价/注释按钮（悬停/聚焦显现，已有注释时常驻显示彩色计数）
							codeQuote := strings.TrimSpace(liveLang)
							if firstLine := strings.TrimSpace(strings.Split(liveCode, "\n")[0]); firstLine != "" {
								if codeQuote != "" {
									codeQuote += ": " + firstLine
								} else {
									codeQuote = firstLine
								}
							}
							if renderBlockCommentButton(c, fmt.Sprintf("cb-ann-%d", blk.Line), annotations.TargetCode, blk.Line, codeQuote, annCtx, showControls) {
								barBtnClicked = true
							}
						})
					}
				})
				if card.Clicked() && !barBtnClicked && sess != nil {
					CollapseMainEditorSelection(st, uiState)
					if uiState != nil {
						uiState.FocusCodeBlock(blk.Line, sess.Lang)
					}
					edEl.Focus()
					c.AnimationFrame()
				}
			})
		},
	}
}

func buildCodeSpans(line string, tokens []editor.Token, edTheme *editor.Theme, fallback ui.Color) []ui.Span {
	if len(tokens) == 0 {
		return []ui.Span{{Text: line, Color: fallback}}
	}
	spans := make([]ui.Span, 0, len(tokens)+1)
	pos := 0
	for _, tok := range tokens {
		end := tok.End
		if end <= pos {
			continue
		}
		if end > len(line) {
			end = len(line)
		}
		col := edTheme.TokenColor(tok.Kind)
		if col.A == 0 {
			col = fallback
		}
		style := edTheme.Tokens[tok.Kind]
		w := 0
		if style.Bold {
			w = 600
		}
		spans = append(spans, ui.Span{
			Text:   line[pos:end],
			Color:  col,
			Weight: w,
			Italic: style.Italic,
		})
		pos = end
	}
	if pos < len(line) {
		spans = append(spans, ui.Span{Text: line[pos:], Color: fallback})
	}
	return spans
}
