package plugins

import (
	"os"
	"path/filepath"
)

// EnsureStarterPlugins 在首次启动（插件目录尚不存在时）自动释放官方示例插件，
// 开箱即用演示 Zotero 文献引用与英文 Markdown 翻译为中文，并作为社区开发者参考模板。
func (m *Manager) EnsureStarterPlugins() error {
	dir := m.PrimaryDir()
	if _, err := os.Stat(dir); err == nil {
		return nil
	}
	_, err := m.InstallStarterPlugins(false)
	return err
}

// InstallStarterPlugins 将内置开源示例插件（Zotero 文献引用 + Markdown 英译中）安装到插件目录。
// overwrite=false 时保留用户已手动修改过的插件文件。
func (m *Manager) InstallStarterPlugins(overwrite bool) (int, error) {
	root := m.PrimaryDir()
	if err := os.MkdirAll(root, 0o755); err != nil {
		return 0, err
	}

	starters := []struct {
		dir   string
		files map[string]string
	}{
		{
			dir: "zotero-cite",
			files: map[string]string{
				"plugin.json": starterZoteroManifest,
				"main.py":     starterZoteroScript,
			},
		},
		{
			dir: "md-translate",
			files: map[string]string{
				"plugin.json": starterTranslateManifest,
				"main.py":     starterTranslateScript,
			},
		},
	}

	installed := 0
	for _, st := range starters {
		targetDir := filepath.Join(root, st.dir)
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return installed, err
		}
		wroteAny := false
		for name, content := range st.files {
			p := filepath.Join(targetDir, name)
			if !overwrite {
				if _, err := os.Stat(p); err == nil {
					continue
				}
			}
			if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
				return installed, err
			}
			wroteAny = true
		}
		if wroteAny {
			installed++
		}
	}
	_, _ = m.Reload()
	return installed, nil
}

const starterZoteroManifest = `{
  "id": "zotero-cite",
  "name": "Zotero 文献引用",
  "version": "1.0.0",
  "author": "mdMygo Community",
  "description": "连接本地 Zotero (Better BibTeX CAYW) 弹窗选文献并插入 Markdown 引用，或从本地 .bib 文件提取参考文献",
  "entry": "python",
  "args": ["main.py"],
  "timeoutMs": 60000,
  "commands": [
    {
      "id": "pick-citation",
      "title": "Zotero：弹出文献选择器并插入引用",
      "description": "调用本地 Zotero Better BibTeX 快捷选文窗口，在光标处插入 [@citekey] 或格式化引文"
    },
    {
      "id": "list-bib",
      "title": "Zotero：从 .bib 文件插入参考文献列表",
      "description": "读取配置的 BibTeX (.bib) 文件并在文末追加格式化参考文献"
    }
  ],
  "settings": [
    {
      "key": "zoteroUrl",
      "label": "Zotero Better BibTeX 地址",
      "default": "http://127.0.0.1:23119/better-bibtex/cayw?format=pandoc",
      "placeholder": "http://127.0.0.1:23119/better-bibtex/cayw?format=pandoc"
    },
    {
      "key": "bibPath",
      "label": "本地 .bib 文件路径（可选）",
      "default": "",
      "placeholder": "例如 C:/Papers/library.bib（留空则自动查找当前工作区 .bib）"
    }
  ]
}
`

const starterZoteroScript = `#!/usr/bin/env python3
"""mdMygo 插件示例：Zotero 文献引用 (Better BibTeX CAYW + 本地 .bib 支持)"""
import json
import os
import re
import sys
import urllib.error
import urllib.request


def respond(obj):
    sys.stdout.write(json.dumps(obj, ensure_ascii=False))
    sys.stdout.flush()


def pick_from_zotero(url):
    try:
        req = urllib.request.Request(url, headers={"User-Agent": "mdMygo-Zotero-Plugin/1.0"})
        with urllib.request.urlopen(req, timeout=55) as resp:
            text = resp.read().decode("utf-8", errors="replace").strip()
            if not text:
                return respond({
                    "ok": True,
                    "action": "notify",
                    "notice": "已取消 Zotero 文献选择",
                    "noticeType": "info",
                })
            return respond({
                "ok": True,
                "action": "insert_at_cursor",
                "text": text,
                "notice": "已插入 Zotero 文献引用",
                "noticeType": "success",
            })
    except urllib.error.URLError:
        return respond({
            "ok": False,
            "error": "无法连接本地 Zotero (端口 23119)。请先启动 Zotero 并安装 Better BibTeX 插件，或在设置中配置本地 .bib 路径。",
        })


def parse_bib_entries(bib_path):
    with open(bib_path, "r", encoding="utf-8", errors="replace") as f:
        raw = f.read()
    entries = re.split(r"(?m)^@\w+\s*\{", raw)[1:]
    items = []
    for chunk in entries[:50]:
        key = chunk.split(",", 1)[0].strip()
        title_m = re.search(r"title\s*=\s*[\{\"](.+?)[\}\"]\s*,?", chunk, re.I | re.S)
        author_m = re.search(r"author\s*=\s*[\{\"](.+?)[\}\"]\s*,?", chunk, re.I | re.S)
        year_m = re.search(r"year\s*=\s*[\{\"]?(\d{4})[\}\"]?", chunk, re.I)
        title = re.sub(r"\s+", " ", title_m.group(1)).strip("{}") if title_m else key
        author = re.sub(r"\s+", " ", author_m.group(1)).strip("{}") if author_m else "Unknown"
        year = year_m.group(1) if year_m else "n.d."
        items.append(f"- **[@{key}]** {author} ({year}). *{title}*.")
    return items


def find_bib_file(cfg_path, workspace):
    if cfg_path and os.path.isfile(cfg_path):
        return cfg_path
    if workspace and os.path.isdir(workspace):
        for name in os.listdir(workspace):
            if name.lower().endswith(".bib"):
                return os.path.join(workspace, name)
    return ""


def main():
    req = json.loads(sys.stdin.read() or "{}")
    cmd = req.get("command", "")
    cfg = req.get("config") or {}
    workspace = req.get("workspace", "")

    if cmd == "pick-citation":
        url = cfg.get("zoteroUrl") or "http://127.0.0.1:23119/better-bibtex/cayw?format=pandoc"
        return pick_from_zotero(url)

    if cmd == "list-bib":
        bib_file = find_bib_file(cfg.get("bibPath", ""), workspace)
        if not bib_file:
            return respond({
                "ok": False,
                "error": "未找到 .bib 文件。请在「设置 -> 插件 -> Zotero 文献引用」中填写 .bib 路径，或在工作区放入 .bib 文件。",
            })
        items = parse_bib_entries(bib_file)
        if not items:
            return respond({"ok": False, "error": f"{os.path.basename(bib_file)} 中未解析到文献条目"})
        block = "\n\n## 参考文献\n\n" + "\n".join(items) + "\n"
        return respond({
            "ok": True,
            "action": "append_document",
            "text": block,
            "notice": f"已从 {os.path.basename(bib_file)} 追加 {len(items)} 条参考文献",
            "noticeType": "success",
        })

    respond({"ok": False, "error": f"未知命令: {cmd}"})


if __name__ == "__main__":
    main()
`

const starterTranslateManifest = `{
  "id": "md-translate",
  "name": "英文 Markdown 翻译为中文",
  "version": "1.0.0",
  "author": "mdMygo Community",
  "description": "将英文 Markdown 选中段落或整篇文档翻译为流畅中文，自动保护代码块与 LaTeX 数学公式不被破坏",
  "entry": "python",
  "args": ["main.py"],
  "timeoutMs": 60000,
  "commands": [
    {
      "id": "translate-selection-zh",
      "title": "翻译：将选中英文 Markdown 翻译为中文",
      "description": "保留代码块、行内代码与 LaTeX 公式，直接替换选中内容为中文译文"
    },
    {
      "id": "translate-doc-zh",
      "title": "翻译：将整篇英文 Markdown 翻译为中文",
      "description": "保留全部标题层级、列表、代码块与数学公式，翻译整篇文档"
    }
  ],
  "settings": [
    {
      "key": "apiBase",
      "label": "OpenAI 兼容接口地址（留空使用免费翻译）",
      "default": "",
      "placeholder": "例如 https://api.openai.com/v1 或 DeepSeek / 本地 Ollama 地址"
    },
    {
      "key": "apiKey",
      "label": "API Key（可选）",
      "default": "",
      "placeholder": "sk-...",
      "secret": true
    },
    {
      "key": "model",
      "label": "模型名称",
      "default": "gpt-4o-mini",
      "placeholder": "gpt-4o-mini / deepseek-chat / qwen2.5"
    }
  ]
}
`

const starterTranslateScript = `#!/usr/bin/env python3
"""mdMygo 插件示例：英文 Markdown 翻译为中文（自动保护代码块与 LaTeX 公式）"""
import json
import re
import sys
import urllib.parse
import urllib.request


def respond(obj):
    sys.stdout.write(json.dumps(obj, ensure_ascii=False))
    sys.stdout.flush()


PROTECT_RE = re.compile(
    r"(\x60\x60\x60[\s\S]*?\x60\x60\x60|~~~[\s\S]*?~~~|\$\$[\s\S]*?\$\$|\x60[^\x60\n]+\x60|\$[^$\n]+\$)",
    re.MULTILINE,
)


def protect_markdown(text):
    tokens = []

    def repl(m):
        idx = len(tokens)
        tokens.append(m.group(0))
        return f"@@MDTOKEN_{idx}@@"

    return PROTECT_RE.sub(repl, text), tokens


def restore_markdown(text, tokens):
    for idx, orig in enumerate(tokens):
        text = text.replace(f"@@MDTOKEN_{idx}@@", orig)
    return text


def translate_openai(text, api_base, api_key, model):
    url = api_base.rstrip("/") + "/chat/completions"
    body = json.dumps({
        "model": model or "gpt-4o-mini",
        "temperature": 0.2,
        "messages": [
            {
                "role": "system",
                "content": (
                    "You are a professional technical translator. Translate the user's English Markdown "
                    "into natural, accurate Simplified Chinese. Strictly preserve all Markdown syntax "
                    "(headings, lists, tables, links) and keep every @@MDTOKEN_N@@ placeholder untouched. "
                    "Output ONLY the translated Markdown."
                ),
            },
            {"role": "user", "content": text},
        ],
    }).encode("utf-8")
    headers = {"Content-Type": "application/json"}
    if api_key:
        headers["Authorization"] = f"Bearer {api_key}"
    req = urllib.request.Request(url, data=body, headers=headers, method="POST")
    with urllib.request.urlopen(req, timeout=50) as resp:
        data = json.loads(resp.read().decode("utf-8"))
        return data["choices"][0]["message"]["content"]


def translate_free(text):
    """无需 API Key 的轻量分段翻译（调用 Google Translate 公开接口）"""
    chunks = []
    cur = []
    cur_len = 0
    for line in text.splitlines(keepends=True):
        if cur_len + len(line) > 1400 and cur:
            chunks.append("".join(cur))
            cur = [line]
            cur_len = len(line)
        else:
            cur.append(line)
            cur_len += len(line)
    if cur:
        chunks.append("".join(cur))

    translated_parts = []
    for chunk in chunks:
        q = urllib.parse.quote(chunk)
        url = f"https://translate.googleapis.com/translate_a/single?client=gtx&sl=auto&tl=zh-CN&dt=t&q={q}"
        req = urllib.request.Request(url, headers={"User-Agent": "Mozilla/5.0"})
        with urllib.request.urlopen(req, timeout=20) as resp:
            data = json.loads(resp.read().decode("utf-8"))
            translated_parts.append("".join(seg[0] for seg in data[0] if seg and seg[0]))
    return "".join(translated_parts)


def run_translate(src, cfg):
    protected, tokens = protect_markdown(src)
    api_base = (cfg.get("apiBase") or "").strip()
    api_key = (cfg.get("apiKey") or "").strip()
    model = (cfg.get("model") or "gpt-4o-mini").strip()
    if api_base:
        out = translate_openai(protected, api_base, api_key, model)
    else:
        out = translate_free(protected)
    return restore_markdown(out, tokens)


def main():
    req = json.loads(sys.stdin.read() or "{}")
    cmd = req.get("command", "")
    doc = req.get("document") or {}
    cfg = req.get("config") or {}

    try:
        if cmd == "translate-selection-zh":
            sel = doc.get("selection", "")
            if not sel.strip():
                return respond({
                    "ok": False,
                    "error": "请先在编辑器中选中一段英文 Markdown 文本，再执行此翻译命令。",
                })
            translated = run_translate(sel, cfg)
            return respond({
                "ok": True,
                "action": "replace_selection",
                "text": translated,
                "notice": "选中内容已翻译为中文（代码块与公式已自动保留）",
                "noticeType": "success",
            })

        if cmd == "translate-doc-zh":
            content = doc.get("content", "")
            if not content.strip():
                return respond({"ok": False, "error": "当前文档为空"})
            translated = run_translate(content, cfg)
            return respond({
                "ok": True,
                "action": "replace_document",
                "text": translated,
                "notice": "整篇 Markdown 已翻译为中文",
                "noticeType": "success",
            })

        respond({"ok": False, "error": f"未知命令: {cmd}"})
    except Exception as exc:
        respond({"ok": False, "error": f"翻译失败: {exc}"})


if __name__ == "__main__":
    main()
`
