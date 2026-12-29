# mdMygo 插件开发指南

mdMygo 提供跨语言、零编译、高隔离的 **JSON-over-stdio 插件协议**。开发者可以用 **Python、Node.js、Go、Rust、PowerShell 或任意可执行文件** 为 mdMygo 编写扩展（例如 Zotero 文献引用、英文 Markdown 翻译为中文、图表生成、自动排版、知识库同步等）。

---

## 1. 插件存放目录

将每个插件放入独立子文件夹，放在以下标准目录即可被 mdMygo 自动发现：

- **Windows**: `%AppData%\mdmygo\plugins\<plugin-id>\`
- **macOS**: `~/Library/Application Support/mdmygo/plugins/<plugin-id>/`
- **Linux**: `~/.config/mdmygo/plugins/<plugin-id>/`
- **便携/本地开发目录**：可执行文件同级或当前工作目录下的 `./plugins/<plugin-id>/`（若与用户目录存在同 `id` 插件，优先加载用户目录版本）

> 在 mdMygo 中按 `Ctrl + ,` → **插件扩展** → 点击 **「打开插件目录」** 可一键定位该文件夹；修改或新增插件后点击 **「重新扫描插件」** 立即生效。

---

## 2. 目录结构与 `plugin.json` 清单

每个插件文件夹至少包含一个 `plugin.json` 和你的入口脚本/程序：

```text
my-plugin/
├── plugin.json
└── main.py
```

`plugin.json` 字段说明：

```json
{
  "id": "my-awesome-plugin",
  "name": "我的 Markdown 插件",
  "version": "1.0.0",
  "author": "YourName",
  "description": "一句话说明插件功能",
  "entry": "python",
  "args": ["main.py"],
  "timeoutMs": 30000,
  "commands": [
    {
      "id": "run-action",
      "title": "在 Ctrl+Shift+P 中显示的命令名称",
      "description": "命令详细说明"
    }
  ],
  "settings": [
    {
      "key": "apiKey",
      "label": "API Key",
      "default": "",
      "placeholder": "sk-...",
      "secret": true
    }
  ]
}
```

- `entry`: 既可以是系统命令（`python`、`node`、`powershell`、`pwsh`、`sh`），也可以是插件目录内的相对可执行文件路径（如 `./myplugin.exe`）。
- `commands`: 注册的所有命令都会自动出现在 **`Ctrl + Shift + P` Quick Pick 面板** 与 **`Ctrl + ,` 插件扩展中心** 中。
- `settings`: 声明的配置项会自动在设置画面生成对应输入框，并持久化保存到 `settings.json`。

---

## 3. 通信协议（JSON-over-stdio）

当用户触发某个插件命令时，mdMygo 会在后台异步启动该插件进程（绝不阻塞 GPU 主界面），并通过 **`stdin`** 传入如下 JSON：

```json
{
  "protocolVersion": 1,
  "command": "translate-selection-zh",
  "document": {
    "path": "C:/Notes/paper.md",
    "name": "paper.md",
    "content": "# Full document markdown...",
    "selection": "Selected paragraph...",
    "selectionStart": 120,
    "selectionEnd": 240,
    "cursorLine": 8,
    "cursorCol": 0
  },
  "workspace": "C:/Notes",
  "config": {
    "apiKey": "sk-..."
  }
}
```

插件处理完成后，向 **`stdout`** 输出一段 JSON 响应：

```json
{
  "ok": true,
  "action": "replace_selection",
  "text": "处理后的 Markdown 内容",
  "notice": "已完成翻译",
  "noticeType": "success"
}
```

### 支持的 `action` 动作类型

| `action` | 行为说明 |
| :--- | :--- |
| `insert_at_cursor` | 在当前光标处插入 `text`（如 Zotero 文献引用 `[@Author2024]`） |
| `replace_selection` | 用 `text` 替换当前选区（无选区则在光标处插入） |
| `replace_document` | 用 `text` 替换整篇文档（如整篇英译中） |
| `append_document` | 将 `text` 追加到文档末尾（如生成参考文献列表） |
| `open_file` | 在当前窗口原地打开 `filePath` 指定的文档 |
| `set_text_color` | 将当前选区设置为 `color`（合法 `#RGB`/`#RRGGBB`，保留 Live Preview 与代码/公式保护） |
| `set_annotation_color` | 将批注默认记忆色更新为预设色名或合法 `#RRGGBB`（`color` 字段） |
| `notify` | 仅弹出 Toast 提示，不修改正文 |

---

## 3.1 声明式 UI 扩展槽（`uiContributions.colorPickers`）

对于需要 60fps 原生渲染动效且无需启动外部进程的扩展（例如 `plugins/cozy-color-picker/`），可在 `plugin.json` 中省略 `entry` / `commands`，直接声明 `uiContributions.colorPickers`：

```json
{
  "id": "cozy-color-picker",
  "name": "Cozy Rosette 取色器",
  "version": "1.0.0",
  "uiContributions": {
    "colorPickers": [
      {
        "id": "cozy-rosette",
        "style": "rosette",
        "glowRing": true,
        "diameter": 212,
        "outerRing": ["#FF5D4B", "#FF8B2E", "..."],
        "innerRing": ["#F4EDE8", "#FFF3BF", "..."],
        "centerColor": "#FFFFFF"
      }
    ]
  }
}
```

启用该插件后，全部内置取色入口将切换为对应的花瓣色盘；禁用或移除后自动回退为内置 DiceUI 取色器。

---

## 4. 最小 Python 插件示例（5 行代码）

```python
import json, sys

req = json.loads(sys.stdin.read())
sel = req["document"].get("selection", "")
print(json.dumps({
    "ok": True,
    "action": "replace_selection",
    "text": sel.upper(),
    "notice": "已转为大写",
    "noticeType": "success"
}, ensure_ascii=False))
```

内置参考实现可在插件目录查看：
- **`zotero-cite/`**：连接本地 Zotero Better BibTeX CAYW 弹窗插入引用 & 读取 `.bib` 生成参考文献；
- **`md-translate/`**：保护代码块与 LaTeX 公式的英文 Markdown 翻译中文插件（支持 OpenAI / DeepSeek / Ollama 兼容 API 或免 Key 免费翻译）。
