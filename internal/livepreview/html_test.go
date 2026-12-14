package livepreview

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/themes"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func hasReplacementCovering(rs []editor.Replacement, sub string, src string) bool {
	idx := strings.Index(src, sub)
	if idx < 0 {
		return false
	}
	end := idx + len(sub)
	for _, r := range rs {
		if r.Start <= idx && r.End >= end {
			return true
		}
	}
	return false
}

func TestHTMLREADMEHeaderAndComments(t *testing.T) {
	raw, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatalf("failed to read README.md: %v", err)
	}
	src := string(raw)
	st := &editor.State{Buffer: editor.NewBuffer(src)}
	st.Select(len(src), len(src)) // 光标放在末尾，顶部完整预览

	dec := Compute(st, Options{
		BaseFontSize: 15,
		BaseDir:      "../..",
		ThemeSpec:    themes.BuiltinSpecs()[0],
	})

	// 1. <div align="center">、</div>、<br /> 与多行 <!-- ... --> 注释必须被隐藏
	for _, token := range []string{`<div align="center">`, `</div>`, `<br />`, `<picture>`, `## 演示视频`} {
		if !hasReplacementCovering(dec.Replacements, token, src) {
			t.Fatalf("expected %q to be hidden in live preview replacements", token)
		}
	}

	// 2. 注释内的 ## 演示视频 与 <picture> 不得被渲染为标题或图片块
	for _, blk := range dec.Blocks {
		if strings.Contains(blk.Label, "演示视频") {
			t.Fatalf("commented heading should not produce block: %+v", blk)
		}
	}

	// 3. 顶部 5 枚 shields.io 徽章必须合并为单个徽章行块，而不是 5 张独立大图卡片
	badgeRows := 0
	for _, blk := range dec.Blocks {
		if strings.Contains(blk.Label, "徽章") || strings.Contains(blk.Label, "Badges") {
			badgeRows++
		}
	}
	if badgeRows != 1 {
		t.Fatalf("expected exactly 1 grouped badge row block for README badges, got %d", badgeRows)
	}

	// 4. 居中容器内的 # mdMygo 必须以居中标题块渲染
	foundCenteredH1 := false
	for _, blk := range dec.Blocks {
		if blk.Label == "H1: mdMygo" {
			foundCenteredH1 = true
			break
		}
	}
	if !foundCenteredH1 {
		t.Fatalf("expected centered H1 block for '# mdMygo' inside <div align=\"center\">")
	}
}

func TestHTMLCommentCaretRevealAndUnclosedSafety(t *testing.T) {
	md := "正文\n\n<!--\n# 注释标题\n![pic](a.png)\n-->\n\n<!-- 未闭合注释\n\n后文保留"
	st := &editor.State{Buffer: editor.NewBuffer(md)}
	// 光标放入注释第 3 行（"# 注释标题"）
	off := st.Buffer.Offset(editor.Pos{Line: 3, Col: 0})
	st.Select(off, off)

	dec := Compute(st, Options{BaseFontSize: 15})
	for _, blk := range dec.Blocks {
		if strings.Contains(blk.Label, "图片") || strings.Contains(blk.Label, "标题") {
			t.Fatalf("commented block should never render as live block even with caret inside: %+v", blk)
		}
	}
	// 未闭合的 <!-- 不得吞掉 "后文保留"
	if hasReplacementCovering(dec.Replacements, "后文保留", md) {
		t.Fatalf("unclosed HTML comment must not hide trailing document content")
	}
}

func TestHTMLBRAndHRAndHeadings(t *testing.T) {
	md := "第一行\n<br />\n第二行\n\n<br />\n\n<hr />\n\n<h2 align=\"right\">右对齐标题</h2>\n\n<p align=\"center\">居中段落</p>\n"
	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(len(md), len(md))

	dec := Compute(st, Options{BaseFontSize: 15})

	if !hasReplacementCovering(dec.Replacements, "<hr />", md) {
		t.Fatalf("expected <hr /> to be hidden and replaced by hrBlock")
	}

	var hasHR, hasSpacer, hasRightH2, hasCenterP bool
	for _, blk := range dec.Blocks {
		switch {
		case blk.Label == "分隔线" || blk.Label == "Horizontal Rule":
			hasHR = true
		case blk.Label == "HTML 换行间距" || blk.Label == "HTML Line Break":
			hasSpacer = true
		case blk.Label == "H2: 右对齐标题":
			hasRightH2 = true
		case blk.Label == "HTML 富文本段落" || blk.Label == "Rich HTML Paragraph":
			hasCenterP = true
		}
	}
	if !hasHR || !hasSpacer || !hasRightH2 || !hasCenterP {
		t.Fatalf("missing expected HTML blocks: hr=%v spacer=%v h2=%v centerP=%v", hasHR, hasSpacer, hasRightH2, hasCenterP)
	}
}

func TestHTMLDetailsAndReconcile(t *testing.T) {
	md := strings.Join([]string{
		"序言",
		"",
		"<details>",
		"<summary>点击展开</summary>",
		"",
		"- 内容一项",
		"",
		"</details>",
		"",
		"<details open>",
		"<summary>默认展开</summary>",
		"正文说明",
		"</details>",
	}, "\n")

	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(0, 0)
	uiState := NewInteractiveState()
	uiState.DetailsOpen[2] = true

	dec := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
	detCount := 0
	for _, blk := range dec.Blocks {
		if strings.HasPrefix(blk.Label, "折叠详情:") || strings.HasPrefix(blk.Label, "Details:") {
			detCount++
		}
	}
	if detCount != 2 {
		t.Fatalf("expected 2 details blocks, got %d", detCount)
	}

	// 在顶部插入 2 行，验证 DetailsOpen 行号平滑迁移
	st.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "新增1\n新增2\n"})
	uiState.ReconcileBuffer(st.Buffer)
	if !uiState.DetailsOpen[4] || uiState.DetailsOpen[2] {
		t.Fatalf("expected DetailsOpen[2] to migrate to DetailsOpen[4], got %+v", uiState.DetailsOpen)
	}
}

func TestHTMLTableBlockquoteListPreAndPicture(t *testing.T) {
	md := strings.Join([]string{
		"前导正文",
		"",
		"<table>",
		"  <tr><th align=\"left\">项目</th><th align=\"right\">状态</th></tr>",
		"  <tr><td>mdMygo</td><td align=\"right\"><b>就绪</b></td></tr>",
		"</table>",
		"",
		"<blockquote>",
		"  <p>引用第一句</p>",
		"</blockquote>",
		"",
		"<ol>",
		"  <li>第一步</li>",
		"  <li>第二步</li>",
		"</ol>",
		"",
		"<pre><code class=\"language-go\">fmt.Println(&quot;hi&quot;)</code></pre>",
		"",
		"<picture>",
		"  <source media=\"(prefers-color-scheme: dark)\" srcset=\"dark.png\" />",
		"  <source media=\"(prefers-color-scheme: light)\" srcset=\"light.png\" />",
		"  <img alt=\"Preview\" src=\"fallback.png\" width=\"80%\" />",
		"</picture>",
	}, "\n")

	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(0, 0) // 光标在首行正文，以下所有 HTML 块均应即时渲染

	decDark := Compute(st, Options{
		BaseFontSize: 15,
		ThemeSpec:    themes.Spec{Dark: true},
	})

	var hasTbl, hasBQ, hasList, hasPre bool
	for _, blk := range decDark.Blocks {
		switch {
		case strings.Contains(blk.Label, "HTML 表格") || strings.Contains(blk.Label, "HTML Table"):
			hasTbl = true
		case strings.Contains(blk.Label, "引用") || strings.Contains(blk.Label, "Quote"):
			hasBQ = true
		case strings.Contains(blk.Label, "HTML 列表") || strings.Contains(blk.Label, "HTML List"):
			hasList = true
		case strings.Contains(blk.Label, "HTML 代码块") || strings.Contains(blk.Label, "HTML Code Block"):
			hasPre = true
		}
	}
	if !hasTbl || !hasBQ || !hasList || !hasPre {
		t.Fatalf("expected all HTML blocks: tbl=%v bq=%v list=%v pre=%v", hasTbl, hasBQ, hasList, hasPre)
	}

	// 验证 <picture> 暗色/亮色源选择
	picLine := 18
	spDark, lastDark, okDark := detectImageRangeWithContext(st.Buffer, picLine, true, ui.Center, false)
	if !okDark || lastDark != 22 || spDark.Src != "dark.png" {
		t.Fatalf("expected dark.png from <picture>, got ok=%v last=%d spec=%+v", okDark, lastDark, spDark)
	}
	spLight, _, okLight := detectImageRangeWithContext(st.Buffer, picLine, false, ui.Center, false)
	if !okLight || spLight.Src != "light.png" {
		t.Fatalf("expected light.png from <picture>, got ok=%v spec=%+v", okLight, spLight)
	}
}

func TestSVGBadgeNaturalSizeAndFit(t *testing.T) {
	svgData := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="88" height="20"><rect width="88" height="20" fill="#10b981"/></svg>`)
	entry := decodeImageBytes("https://img.shields.io/badge/License-MIT-10b981.svg", svgData, time.Now())
	if entry == nil || entry.errMsg != "" || entry.src == nil {
		t.Fatalf("expected valid decoded SVG entry, got %+v", entry)
	}
	if entry.width != 88 || entry.height != 20 {
		t.Fatalf("expected natural SVG size 88x20 (not 420x260), got %dx%d", entry.width, entry.height)
	}
	rw, rh := fitImageSize(entry.width, entry.height, imageSpec{}, 320, 160)
	if rw != 88 || rh != 20 {
		t.Fatalf("expected badge size preserved at 88x20 without 64x48 inflation, got %vx%v", rw, rh)
	}
}

func TestInlineHTMLParsingAndNonHTMLSafety(t *testing.T) {
	src := `<b>Bold</b> <i>Ital</i> <u>Under</u> <s>Del</s> <code>fn()</code> <kbd>Ctrl+P</kbd> <mark>Hi</mark> H<sub>2</sub>O 2<sup>10</sup> <small>sm</small> <span style="color:#e11d48">Red</span> <font color="blue">Blue</font> <a href="https://example.com">Site</a> A<br />B &copy; &mdash; <!-- gone -->`
	segs := parseInlineMarkdownSegs(src)

	joined := ""
	var foundKbd, foundMark, foundSub, foundSup, foundUnder, foundStrike, foundRed, foundBlue, foundLink, foundBR, foundEntity bool
	for _, seg := range segs {
		joined += seg.text
		if seg.isKbd && seg.text == "Ctrl+P" {
			foundKbd = true
		}
		if seg.isMark && seg.text == "Hi" {
			foundMark = true
		}
		if seg.sub && seg.text == "2" {
			foundSub = true
		}
		if seg.sup && seg.text == "10" {
			foundSup = true
		}
		if seg.underline && seg.text == "Under" {
			foundUnder = true
		}
		if seg.strike && seg.text == "Del" {
			foundStrike = true
		}
		if seg.color == ui.RGB(0xe1, 0x1d, 0x48) && seg.text == "Red" {
			foundRed = true
		}
		if seg.color == ui.RGB(37, 99, 235) && seg.text == "Blue" {
			foundBlue = true
		}
		if seg.url == "https://example.com" && seg.text == "Site" {
			foundLink = true
		}
		if strings.Contains(seg.text, "A\nB") {
			foundBR = true
		}
		if strings.Contains(seg.text, "© —") {
			foundEntity = true
		}
	}
	if strings.Contains(joined, "gone") {
		t.Fatalf("inline comment content should be stripped, got %q", joined)
	}
	if !foundKbd || !foundMark || !foundSub || !foundSup || !foundUnder || !foundStrike || !foundRed || !foundBlue || !foundLink || !foundBR || !foundEntity {
		t.Fatalf("missing inline HTML segment feature: kbd=%v mark=%v sub=%v sup=%v under=%v strike=%v red=%v blue=%v link=%v br=%v ent=%v (segs=%+v)",
			foundKbd, foundMark, foundSub, foundSup, foundUnder, foundStrike, foundRed, foundBlue, foundLink, foundBR, foundEntity, segs)
	}

	// 泛型与比较表达式绝不能被误解析为 HTML 标签
	safeSrc := "List<string> and a < b && c > d"
	safeSegs := parseInlineMarkdownSegs(safeSrc)
	reconstructed := ""
	for _, seg := range safeSegs {
		reconstructed += seg.text
	}
	if reconstructed != safeSrc {
		t.Fatalf("non-HTML angle brackets should remain verbatim: want %q, got %q", safeSrc, reconstructed)
	}
	if lineHasStyledInlineHTML(safeSrc, nil, nil) {
		t.Fatalf("List<string> and comparison operators must not trigger lineHasStyledInlineHTML")
	}

	// 围栏代码块内部的 HTML 绝不能渲染为实时 HTML
	codeMD := "```html\n<div align=\"center\">\n<br />\n<b>code</b>\n</div>\n```"
	codeSt := &editor.State{Buffer: editor.NewBuffer(codeMD)}
	codeSt.Select(len(codeMD), len(codeMD))
	codeDec := Compute(codeSt, Options{BaseFontSize: 15})
	if len(codeDec.Blocks) != 1 || !strings.HasPrefix(codeDec.Blocks[0].Label, "代码块") {
		t.Fatalf("expected fenced ```html block to stay a code block, got %+v", codeDec.Blocks)
	}

	// 光标所在行的词元级 HTML 标签隐藏与 <a href> 跳转识别
	caretLine := `Click <a href="https://example.com">Docs</a> or press <kbd>F1</kbd>`
	caretSt := &editor.State{Buffer: editor.NewBuffer(caretLine)}
	caretSt.Select(0, 0) // 光标在行首，远离标签
	caretDec := Compute(caretSt, Options{
		BaseFontSize: 15,
		OnOpenLink:   func(string) {},
	})
	if !hasReplacementCovering(caretDec.Replacements, "<kbd>", caretLine) {
		t.Fatalf("expected token-level <kbd> tag hidden when caret is outside it on same line")
	}
	if target, ok := LinkTargetAtOffset(caretSt.Buffer, strings.Index(caretLine, "Docs")+1); !ok || target != "https://example.com" {
		t.Fatalf("expected LinkTargetAtOffset to detect <a href>, got ok=%v target=%q", ok, target)
	}
}

func TestHTMLREADMEBlocksLayoutOrderNoOverlap(t *testing.T) {
	raw, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatalf("failed to read README.md: %v", err)
	}
	src := string(raw)

	for _, tc := range []struct {
		name      string
		caretOff  int
		checkLine []int // 0-based README lines: logo(2), H1(4), sub1(6), sub2(8), lang(10), badges(12)
	}{
		{
			name:      "caret_at_line_0",
			caretOff:  0,
			checkLine: []int{2, 4, 6, 8, 10, 12},
		},
		{
			name:      "caret_at_end",
			caretOff:  len(src),
			checkLine: []int{2, 4, 6, 8, 10, 12},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &editor.State{
				Buffer:     editor.NewBuffer(src),
				SoftWrap:   true,
				LineHeight: 1.5,
			}
			st.Select(tc.caretOff, tc.caretOff)

			assetReady := make(chan struct{}, 8)
			const topSpacer = float32(48)
			applyDecs := func() map[int]ui.Rect {
				dec := Compute(st, Options{
					BaseFontSize:      15,
					TopSpacerHeight:   topSpacer,
					CompactBlankLines: true,
					BaseDir:           "../..",
					ThemeSpec:         themes.BuiltinSpecs()[0],
					OnOpenLink:        func(string) {},
					OnAssetLoaded: func() {
						select {
						case assetReady <- struct{}{}:
						default:
						}
					},
				})
				boundsByLine := make(map[int]ui.Rect, len(dec.Blocks))
				for k := range dec.Blocks {
					orig := dec.Blocks[k].Content
					ln := dec.Blocks[k].Line
					above := dec.Blocks[k].Above
					dec.Blocks[k].Content = func(c *ui.Context, e ui.Element, b editor.Block) {
						orig(c, e, b)
						if above {
							return
						}
						if r := e.LayoutBounds(); r.W > 0 {
							boundsByLine[ln] = r
						}
					}
				}
				st.SetReplacements(dec.Replacements)
				st.SetBlocks(dec.Blocks)
				st.SetLineStyles(dec.LineStyles)
				return boundsByLine
			}

			boundsByLine := applyDecs()
			tt := ui.NewTester(func(c *ui.Context) {
				editor.View(c, st).Fill()
			}, 1000, 820)

			// 首帧触发本地 logo 异步解码；等待完成并回到顶部视口再刷新装饰与多帧收敛
			tt.Frame()
			st.SetScrollY(0)
			tt.Frame()
			select {
			case <-assetReady:
				boundsByLine = applyDecs()
				st.SetScrollY(0)
			case <-time.After(2 * time.Second):
			}
			for range 4 {
				st.SetScrollY(0)
				tt.Frame()
			}

			for i, ln := range tc.checkLine {
				r, ok := boundsByLine[ln]
				if !ok {
					t.Fatalf("missing rendered block bounds for README line %d (got=%+v)", ln, boundsByLine)
				}
				if r.H <= 0 {
					t.Fatalf("block on README line %d collapsed to zero height (detached child?): %+v", ln, r)
				}
				if r.Y < topSpacer-1 {
					t.Fatalf("block on README line %d slipped into top spacer (Y=%.1f < %.1f): %+v", ln, r.Y, topSpacer, r)
				}
				if i > 0 {
					prevLn := tc.checkLine[i-1]
					prev := boundsByLine[prevLn]
					if prev.Y+prev.H > r.Y+2 {
						t.Fatalf("block overlap/out-of-order: line %d (%+v) overlaps line %d (%+v)", prevLn, prev, ln, r)
					}
				}
			}
		})
	}
}

func TestInitialCaretOffsetSkipsLeadingHTMLAndFrontmatter(t *testing.T) {
	// 1. README.md 顶部是 <div align="center">，初始光标应自动越过第 0 行使开屏隐藏 HTML 容器标签
	raw, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatalf("failed to read README.md: %v", err)
	}
	src := string(raw)
	st := &editor.State{Buffer: editor.NewBuffer(src)}
	initOff := InitialCaretOffset(st.Buffer)
	if initOff <= 0 {
		t.Fatalf("expected InitialCaretOffset > 0 on README.md, got %d", initOff)
	}
	st.Select(initOff, initOff)
	dec := Compute(st, Options{
		BaseFontSize: 15,
		BaseDir:      "../..",
		ThemeSpec:    themes.BuiltinSpecs()[0],
	})
	if !hasReplacementCovering(dec.Replacements, `<div align="center">`, src) {
		t.Fatalf("expected <div align=\"center\"> to be hidden when caret starts at InitialCaretOffset=%d", initOff)
	}

	// 2. 带 Frontmatter 的文档应跳过 --- ... --- 折叠区
	fmSrc := "---\ntitle: Demo\n---\n\n# 标题\n"
	fmBuf := editor.NewBuffer(fmSrc)
	fmOff := InitialCaretOffset(fmBuf)
	if fmBuf.Pos(fmOff).Line <= 2 {
		t.Fatalf("expected InitialCaretOffset after frontmatter closing line 2, got line %d", fmBuf.Pos(fmOff).Line)
	}

	// 3. 普通 Markdown 文档保持在偏移 0
	plainBuf := editor.NewBuffer("# 普通标题\n\n正文\n")
	if got := InitialCaretOffset(plainBuf); got != 0 {
		t.Fatalf("expected InitialCaretOffset == 0 for plain markdown, got %d", got)
	}
}

func TestSubEditorFocusCollapsesMainInlineMarkdown(t *testing.T) {
	md := "请按 `Ctrl+Shift+E` 导出。\n\n```bash\ngo install example\n```\n"
	st := &editor.State{Buffer: editor.NewBuffer(md)}
	uiState := NewInteractiveState()

	// 1. 光标落在行内代码 `Ctrl+Shift+E` 内部时，反引号应展开可见
	inCodeOff := strings.Index(md, "Ctrl+Shift+E") + 2
	st.Select(inCodeOff, inCodeOff)
	dec1 := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
	if hasReplacementCovering(dec1.Replacements, "`", md) {
		t.Fatalf("expected inline code backticks unfolded when caret is inside `Ctrl+Shift+E`")
	}

	// 2. 点击/聚焦下方代码块后，主编辑器行内代码反引号应立刻重新收起隐藏
	uiState.EnsureCodeSession(2, "bash", "go install example")
	uiState.FocusCodeBlock(2, "bash")
	if !uiState.HasActiveSubEditor() || !uiState.HasPendingSubEditorFocus() {
		t.Fatalf("expected active and pending sub-editor focus after FocusCodeBlock")
	}
	dec2 := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
	openTick := strings.Index(md, "`")
	closeTick := strings.LastIndex(md[:strings.Index(md, "\n")], "`")
	hasOpenHide, hasCloseHide := false, false
	for _, r := range dec2.Replacements {
		if r.Start <= openTick && r.End >= openTick+1 {
			hasOpenHide = true
		}
		if r.Start <= closeTick && r.End >= closeTick+1 {
			hasCloseHide = true
		}
	}
	if !hasOpenHide || !hasCloseHide {
		t.Fatalf("expected inline backticks re-collapsed while code block sub-editor is active (open=%v close=%v)", hasOpenHide, hasCloseHide)
	}

	// 3. 退出代码块激活态后，若主编辑器光标仍在 `Ctrl+Shift+E` 内，恢复展开
	uiState.CloseCodeEditor()
	if uiState.HasActiveSubEditor() {
		t.Fatalf("expected HasActiveSubEditor false after CloseCodeEditor")
	}
	dec3 := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
	if hasReplacementCovering(dec3.Replacements, "`Ctrl+Shift+E`", md) {
		t.Fatalf("expected inline code unfolded again after closing sub-editor")
	}
}

func TestHTMLDetailsSelectableCopyAndClickToEdit(t *testing.T) {
	md := strings.Join([]string{
		"标题",
		"",
		"<details>",
		"<summary>展开查看完整快捷键</summary>",
		"- **更多快捷键**：`Ctrl+T` 新建标签",
		"- **配置热加载**：`settings.json`",
		"</details>",
	}, "\n")

	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(0, 0)
	uiState := NewInteractiveState()
	uiState.DetailsOpen[2] = true

	copiedText := ""
	lastVer := uint64(0)
	lastCaret := -1
	lastUIRev := uint64(0)

	applyDec := func() {
		dec := Compute(st, Options{
			BaseFontSize: 15,
			UIState:      uiState,
			OnCopyText:   func(s string) { copiedText = s },
		})
		st.SetReplacements(dec.Replacements)
		st.SetBlocks(dec.Blocks)
		st.SetLineStyles(dec.LineStyles)
	}
	applyDec()

	tester := ui.NewTester(func(c *ui.Context) {
		caret := st.Selection().Head
		ver := st.Buffer.Version()
		if ver != lastVer || caret != lastCaret || uiState.Rev != lastUIRev {
			applyDec()
			lastVer = ver
			lastCaret = caret
			lastUIRev = uiState.Rev
		}
		edEl := editor.View(c.Key("test-details-ed"), st).Fill().Padding(16, 20)
		if uiState.NeedMainEditorFocus {
			edEl.Focus()
			uiState.NeedMainEditorFocus = false
		}
	}, 900, 620)
	tester.Frame()

	// 1. 拖拽选中 <details> 正文文本并 Ctrl+C 复制，不应意外跳出编辑源码
	r1, ok := tester.Find("更多快捷键：Ctrl+T 新建标签")
	if !ok {
		t.Fatalf("expected rendered details bullet text to be visible")
	}
	tester.Press(r1.X+4, r1.Y+r1.H*0.5)
	tester.Move(r1.X+120, r1.Y+r1.H*0.5)
	tester.Release(r1.X+120, r1.Y+r1.H*0.5)
	tester.Frame()

	if st.CursorPos().Line != 0 {
		t.Fatalf("expected drag-select not to jump main caret, got line %d", st.CursorPos().Line)
	}
	tester.Key(ui.Cmd, ui.KeyC)
	tester.Frame()
	clip := tester.Clipboard()
	if strings.TrimSpace(clip) == "" {
		t.Fatalf("expected Cmd/Ctrl+C inside selectable details body to populate clipboard")
	}
	if strings.Contains(clip, "•\n") {
		t.Fatalf("expected unselectable bullet not to leak into copied text, got %q", clip)
	}

	// 2. 点击标题栏「复制」按钮，应复制完整正文且保持展开状态
	if err := tester.Click("复制"); err != nil {
		t.Fatalf("click copy button failed: %v", err)
	}
	tester.Frame()
	if !strings.Contains(copiedText, "更多快捷键") || !strings.Contains(copiedText, "settings.json") {
		t.Fatalf("expected copiedText to contain details body, got %q", copiedText)
	}
	if !uiState.DetailsOpen[2] {
		t.Fatalf("expected clicking copy button to keep details expanded")
	}

	// 3. 轻点 <details> 正文第二行，应在折叠卡片内部原地进入编辑态（绝不退回原始 <details> HTML），
	//    光标定位到第 2 行（idx=1），立即可键入修改且实时回写主文档
	r2, ok := tester.Find("配置热加载：settings.json")
	if !ok {
		t.Fatalf("expected second details bullet line to be visible")
	}
	tester.ClickAt(r2.X+20, r2.Y+r2.H*0.5)
	tester.Frame()
	if uiState.DetailsLine != 2 || uiState.DetailsBodyEditor == nil {
		t.Fatalf("expected in-place details editor opened at line 2, got DetailsLine=%d ed=%v", uiState.DetailsLine, uiState.DetailsBodyEditor != nil)
	}
	if bg := uiState.DetailsBodyEditor.Theme.Background; bg.A != 0 || bg == (ui.Color{}) {
		t.Fatalf("expected DetailsBodyEditor Background to use non-zero transparent sentinel, got %+v", bg)
	}
	if al := uiState.DetailsBodyEditor.Theme.ActiveLine; al.A != 0 || al == (ui.Color{}) {
		t.Fatalf("expected DetailsBodyEditor ActiveLine to use non-zero transparent sentinel, got %+v", al)
	}
	if got := uiState.DetailsBodyEditor.CursorPos().Line; got != 1 {
		t.Fatalf("expected clicked body line focused at line 1 in DetailsBodyEditor, got %d", got)
	}
	if !tester.HasText("完成") {
		t.Fatalf("expected details card to stay rendered in-place with 完成 button (never revert to raw <details>)")
	}
	if st.CursorPos().Line != 0 {
		t.Fatalf("expected main editor caret not to jump into raw <details> tags, got line %d", st.CursorPos().Line)
	}
	// 主文档 Decorations 必须依然保留 <details> 折叠块卡片，绝不因进入编辑退回源码
	decEditing := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
	hasDetBlock := false
	for _, blk := range decEditing.Blocks {
		if blk.Line == 2 && (strings.HasPrefix(blk.Label, "折叠详情:") || strings.HasPrefix(blk.Label, "Details:")) {
			hasDetBlock = true
			break
		}
	}
	if !hasDetBlock {
		t.Fatalf("expected details block to remain rendered while editing in-place")
	}

	tester.Type("!")
	tester.Frame()
	if gotLine := st.Buffer.Line(5); !strings.Contains(gotLine, "!") {
		t.Fatalf("expected in-place typing to update main buffer line 5, got %q", gotLine)
	}
	if !strings.Contains(st.Buffer.String(), "<details>") || !strings.Contains(st.Buffer.String(), "<summary>展开查看完整快捷键</summary>") || !strings.Contains(st.Buffer.String(), "</details>") {
		t.Fatalf("expected surrounding <details>/<summary>/</details> structure preserved, got:\n%s", st.Buffer.String())
	}

	// 点击「完成」退出编辑态，卡片仍保持折叠渲染态并展示更新后的内容
	if err := tester.Click("完成"); err != nil {
		t.Fatalf("click done button failed: %v", err)
	}
	tester.Frame()
	if uiState.DetailsLine != -1 {
		t.Fatalf("expected DetailsLine == -1 after clicking Done, got %d", uiState.DetailsLine)
	}
	if !tester.HasText("配置热加载：settings.json!") {
		t.Fatalf("expected updated text rendered inside details card after Done")
	}

	// 4. 收起状态点击标题栏「编辑」按钮，也应直接在卡片内展开并进入原地编辑（同样不退回源码）
	uiState.DetailsOpen[2] = false
	uiState.Rev++
	tester.Frame()

	if err := tester.Click("编辑"); err != nil {
		t.Fatalf("click edit button failed: %v", err)
	}
	tester.Frame()
	if uiState.DetailsLine != 2 || !uiState.DetailsOpen[2] {
		t.Fatalf("expected clicking Edit button on collapsed details to expand and open in-place editor, DetailsLine=%d open=%v", uiState.DetailsLine, uiState.DetailsOpen[2])
	}
	if !tester.HasText("完成") {
		t.Fatalf("expected details card to remain rendered with 完成 button after clicking Edit")
	}
}

func TestHorizontalRuleNeverRevertsOnCaretOrClick(t *testing.T) {
	md := strings.Join([]string{
		"---",
		"title: Demo",
		"---",
		"",
		"前文段落",
		"",
		"---",
		"",
		"中间段落",
		"",
		"<hr />",
		"",
		"后文段落",
	}, "\n")

	st := &editor.State{Buffer: editor.NewBuffer(md)}
	uiState := NewInteractiveState()

	if HorizontalRuleAt(st.Buffer, 0) || HorizontalRuleAt(st.Buffer, 2) {
		t.Fatalf("expected YAML frontmatter delimiters NOT to be classified as horizontal rules")
	}
	if !HorizontalRuleAt(st.Buffer, 6) || !HorizontalRuleAt(st.Buffer, 10) {
		t.Fatalf("expected lines 6 (---) and 10 (<hr />) to be detected as horizontal rules")
	}

	// 将主光标直接放置到 --- 与 <hr /> 行，Compute 仍必须渲染可交互水平分隔线块并隐藏原始文本
	for _, hrLine := range []int{6, 10} {
		off := st.Buffer.Offset(editor.Pos{Line: hrLine, Col: 1})
		st.Select(off, off)
		dec := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
		hasHR := false
		for _, blk := range dec.Blocks {
			if blk.Line == hrLine && blk.Interactive && (blk.Label == "分隔线" || blk.Label == "Horizontal Rule") {
				hasHR = true
				break
			}
		}
		if !hasHR {
			t.Fatalf("expected line %d horizontal rule to remain rendered as interactive block when caret is on line", hrLine)
		}
		lineStart, lineEnd := linesByteRange(st.Buffer, hrLine, hrLine)
		covered := false
		for _, r := range dec.Replacements {
			if r.Start <= lineStart && r.End >= lineEnd {
				covered = true
				break
			}
		}
		if !covered {
			t.Fatalf("expected raw line %q at line %d to remain hidden when caret is on line", st.Buffer.Line(hrLine), hrLine)
		}
	}

	// 在 UI 中点击渲染后的分隔线，绝不退回显示 "---" 或 "<hr />" 源码
	line4Off := st.Buffer.Offset(editor.Pos{Line: 4, Col: 0})
	st.Select(line4Off, line4Off)
	lastVer := uint64(0)
	lastCaret := -1
	lastUIRev := uint64(0)
	applyDec := func() {
		dec := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
		st.SetReplacements(dec.Replacements)
		st.SetBlocks(dec.Blocks)
		st.SetLineStyles(dec.LineStyles)
	}
	applyDec()

	tester := ui.NewTester(func(c *ui.Context) {
		caret := st.Selection().Head
		ver := st.Buffer.Version()
		if ver != lastVer || caret != lastCaret || uiState.Rev != lastUIRev {
			applyDec()
			lastVer = ver
			lastCaret = caret
			lastUIRev = uiState.Rev
		}
		editor.View(c.Key("test-hr-ed"), st).Fill().Padding(16, 20)
	}, 860, 620)
	tester.Frame()

	var hrBounds ui.Rect
	for _, a := range tester.AccessAll() {
		if (a.Name == "分隔线" || a.Name == "Horizontal Rule") && a.Bounds.W > 0 && a.Bounds.H > 0 {
			hrBounds = a.Bounds
			break
		}
	}
	if hrBounds.W == 0 {
		t.Fatalf("expected rendered horizontal rule access node visible, access=%+v", tester.AccessAll())
	}
	tester.ClickAt(hrBounds.X+hrBounds.W*0.5, hrBounds.Y+hrBounds.H*0.5)
	tester.Frame()
	if tester.HasText("---") || tester.HasText("<hr />") {
		t.Fatalf("expected clicking horizontal rule NEVER to revert to raw Markdown/HTML source, texts=%v", tester.Texts())
	}
	start6 := st.Buffer.Offset(editor.Pos{Line: 6, Col: 0})
	end6 := start6 + len(st.Buffer.Line(6))
	covered6 := false
	for _, r := range st.Replacements() {
		if r.Start <= start6 && r.End >= end6 {
			covered6 = true
			break
		}
	}
	if !covered6 {
		t.Fatalf("expected line 6 (---) to remain hidden after clicking HR block, repls=%+v", st.Replacements())
	}

	// 悬停分隔线应显现简洁删除按钮，点击可直接删除该分隔线并保留前后段落
	tester.Move(hrBounds.X+hrBounds.W*0.5, hrBounds.Y+hrBounds.H*0.5)
	tester.Frame()
	if _, ok := tester.Access("删除分隔线"); !ok {
		if _, okEn := tester.Access("Delete horizontal rule"); !okEn {
			t.Fatalf("expected hover delete button on horizontal rule")
		}
	}
	if err := tester.Click("删除分隔线"); err != nil {
		if errEn := tester.Click("Delete horizontal rule"); errEn != nil {
			t.Fatalf("click delete horizontal rule button failed: %v / %v", err, errEn)
		}
	}
	tester.Frame()
	if HorizontalRuleAt(st.Buffer, 6) {
		t.Fatalf("expected line 6 horizontal rule deleted after clicking delete button, got:\n%s", st.Buffer.String())
	}
	if !strings.Contains(st.Buffer.String(), "前文段落") || !strings.Contains(st.Buffer.String(), "中间段落") {
		t.Fatalf("expected surrounding paragraphs preserved after deleting HR, got:\n%s", st.Buffer.String())
	}
}
