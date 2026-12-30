<div align="center">

<img src="internal/assets/sprout_icon_512.png" alt="mdMygo Logo" width="88" height="88" />

# mdMygo

**像 Typora 一样优雅，像 Zed 一样原生极速**
<br />
基于纯 Go 原生 GPU 渲染管线（Direct3D 11 / Metal / OpenGL）打造的跨平台 Markdown 桌面编辑器

**简体中文** | [English](README.en.md)

[![License: MIT](https://img.shields.io/badge/License-MIT-10b981.svg?style=flat-square)](LICENSE)
[![Go Version](https://img.shields.io/github/go-mod/go-version/Liubruh/mdMygo?style=flat-square&color=00add8)](go.mod)
[![CI](https://img.shields.io/github/actions/workflow/status/Liubruh/mdMygo/ci.yml?style=flat-square&label=CI)](https://github.com/Liubruh/mdMygo/actions/workflows/ci.yml)
[![Latest Release](https://img.shields.io/github/v/release/Liubruh/mdMygo?include_prereleases&style=flat-square&color=6366f1)](https://github.com/Liubruh/mdMygo/releases)
[![Platforms](https://img.shields.io/badge/Platform-Windows%20%7C%20macOS%20%7C%20Linux-334155?style=flat-square)](#安装与运行)

<br />

<!--
=====================================================================
🎬 1. 亮/暗模式自适应主视觉截图（把截图放到 docs/screenshots/ 后取消注释）
   - 亮色 GitHub 自动显示 hero-light.png（纸感白主题）
   - 暗色 GitHub 自动显示 hero-dark.png（Tokyo Night / Dracula 主题）
=====================================================================
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/hero-dark.png" />
  <source media="(prefers-color-scheme: light)" srcset="docs/screenshots/hero-light.png" />
  <img alt="mdMygo Preview" src="docs/screenshots/hero-light.png" width="92%" />
</picture>
-->

</div>

<!--
=====================================================================
🎥 2. 宣传视频嵌入位（GitHub 原生高清 HTML5 播放器）
   使用方法：
   1) 打开本仓库任意 Issue 编辑框（无需提交），把做好的 demo.mp4（建议 <10MB）拖入输入框；
   2) 复制 GitHub 自动生成的 https://github.com/user-attachments/assets/xxxxxxxx 链接；
   3) 取消下方注释，将链接单独占一行粘贴在此即可自动渲染为页内视频播放器。
=====================================================================

## 演示视频

https://github.com/user-attachments/assets/REPLACE_WITH_YOUR_VIDEO_ASSET_ID

-->

---

## 为什么选择 mdMygo？

大多数现代 Markdown 桌面应用基于 Electron / WebView 构建，往往伴随着数百兆体积与浏览器进程内存开销。**mdMygo** 基于 [egoist/mygo](https://github.com/egoist/mygo) 采用 **纯 Go（`CGO_ENABLED=0`）+ 原生 GPU** 从零打造，把无框纸感写作、学术级公式/图表/批注与 IDE 级多项目效率装进一个轻盈的独立可执行文件中：

| 对比维度 | 传统 Electron / WebView 编辑器 | **mdMygo（纯 Go 原生 GPU）** |
| :--- | :--- | :--- |
| **底层渲染** | 内嵌 Chromium 浏览器与 DOM 重排 | **Direct3D 11 / Metal / OpenGL 原生硬件渲染** |
| **产物与启动** | 120 ~ 300 MB 安装包 + 多进程 | **单文件 ~20 MB，零运行时依赖，瞬时启动** |
| **数学与图表** | 依赖 KaTeX / Mermaid.js 前端运行时 | **纯 Go 原生矢量公式（`\sqrt`/矩阵）与 Mermaid** |
| **表格与代码** | 静态预览或点击退回纯源码 | **全边框拖拽调宽调高表格 & 代码块原地高亮编辑** |
| **论文精读批注** | 常需侵入修改正文或安装重型插件 | **无损伴生 `.notes.json` + 块级即时渲染抽屉** |

---

## 核心亮点

### 1. 极简纸感即时渲染 & 交互式表格
- **零噪音无框画布**：Typora 风格即时渲染、27px 超薄底栏、一键源码切换（`Ctrl+/`），大文档（≥300 行）自动首帧两阶段渐进挂载。
- **沉浸写作与灵动动效**：禅模式（`F11`）、打字机居中、当前段落聚焦模式，内置 **Zed 风格纯 GPU 光标物理拖尾**（Zed / 流星 / 粒子 / 猫爪）。
- **极简可视化 GFM 表格（`Ctrl+Shift+T`）**：阅读态极简无外框；编辑态浮现图标浮动栏与 6 点行列手柄，支持**全边框鼠标拖拽自由拉伸列宽与行高**、单元格多行折行、按列排序与格式化对齐。
- **表格默认铺满正文宽度**。内容较长的列会分到更多空间，窗口变窄时文字自动换行。手动拖动分隔线时，只调整对应的列宽或行高。表格过宽时可横向滚动。右键任意表头，选择「恢复整表自适应」即可重置列宽，保留手动设置的行高。

<!--
<p align="center">
  <img src="docs/screenshots/feature-table-preview.gif" alt="交互式表格与即时渲染" width="88%" />
</p>
-->

### 2. 纯 Go 原生 GPU 数学公式、Mermaid 与全格式图片
- **LaTeX 数学公式（`$$...$$` / `$...$`）**：纯 Go 解析 100+ 符号、多行 `aligned`/`cases`、自适应矢量 `\sqrt` 与 `matrix`/`pmatrix`/`bmatrix` 矩阵；行间公式严格居中，方向键上下移动平滑跳过。
- **原生 GPU Mermaid 图表**：零外部依赖绘制流程图、时序图、饼图与状态图，支持超宽图横向滚动、拖拽平移与原地实时编辑源码。
- **原地高亮代码块 & 图片灯箱**：点击代码块原地保持语法高亮编辑（支持 CommonMark 嵌套围栏）；支持 PNG/JPEG/GIF/WebP/BMP/SVG 异步解码、拖拽右下角缩放回写 `width`、点击大图灯箱与 `Ctrl+Shift+V` 剪贴板贴图。

<!--
<p align="center">
  <img src="docs/screenshots/feature-math-mermaid.png" alt="原生 GPU 公式与 Mermaid 图表" width="88%" />
</p>
-->

### 3. 论文精读高亮 & 块级即时渲染批注
- **无损伴生存储**：批注独立保存于 `.mdmygo/<doc>.notes.json`，绝不污染原始 `.md` 正文，编辑重排自动重定位；`Ctrl+Alt+H` 一键彻底隐藏或恢复。
- **正文 + 公式 + 代码全覆盖**：划选正文弹出 5 色柔雅荧光条；支持对数学公式（含子公式选区）与代码块片段直接评注。
- **右侧知识抽屉**：支持在批注内直接写公式、代码与 `Ctrl+V` 贴图并块级即时渲染，一键导出独立 Markdown 读书笔记。

<!--
<p align="center">
  <img src="docs/screenshots/feature-annotations.png" alt="论文精读高亮与右侧批注抽屉" width="88%" />
</p>
-->

### 4. 多项目工作区、README 阅读架 & 开放生态
- **多项目工作区 & 三档视图**：同一工作区挂载多个项目并配固定色标，一键切换「全部 / 文档 / README」三档视图（平铺全部子项目 README 并提取 H1 消歧），支持左右/上下分屏与多标签页。
- **自动续读**　重新打开本地 Markdown、文本或 PDF 文件时，自动回到上次阅读的行或 PDF 页内位置，无需加入阅读架。通过标题链接、页码链接或搜索结果打开时，优先定位到指定位置。文件路径和阅读位置保存在本机配置目录的 `reading-positions.json` 中。
- **文档大纲**　滚动正文时，大纲会高亮当前章节。点击标题跳转，点击箭头单独折叠或展开，悬停在截断的标题上可查看全文。在「显示层级」里选择展开深度或开启 H1–H6 标识。右侧两个按钮可全部展开或折叠。拖动侧栏右边缘调整宽度，松开后自动保存，双击恢复默认宽度。
- **多级列表**　用 `1. ` 或 `- ` 开始列表，或选中多行按 `Ctrl+Shift+O` / `Ctrl+Shift+U` 转为有序 / 无序列表。`Tab` 降一级，`Shift+Tab` 升一级，子项随父项移动。空白子项按回车退一级，顶层空项按回车退出。无序符号按层级显示为 •、◦、▪、▫。在「设置 → 编辑器与功能 → 多级列表编号」中可选择 `1. → a. → i.` 或 `1. → 1.1 → 1.1.1`，两种样式都使用标准 Markdown 源码。
- **外部修改同步**　AI 或其他编辑器保存文件后，mdMygo 会自动更新正文和大纲，尽量保持阅读位置。未保存的编辑会与磁盘上互不重叠的改动自动合并。无法安全合并时会暂停自动保存，可选择「另存为」保留两个版本。编辑代码块或表格时，退出块内编辑后再同步。
- **跨工作区阅读架与快搜**　用 `Ctrl+Alt+D` 收藏到「在读 / 参考」阅读架，用 `Ctrl+P` 跨项目快搜（支持 `@项目名` 与仅 README 过滤）。另支持 `Ctrl+Shift+F` 工作区并发全文检索、`[[WikiLink]]` 双链与反向链接。
- **离线导出、VS Code 主题 & 跨语言插件**：`Ctrl+Shift+E` 导出自包含单文件 HTML（MathML Core + 内联 Mermaid SVG + TOC + Base64 图）、`Ctrl+Shift+D` 无头导出 PDF；支持导入 VS Code 配色与图标主题、JSON-over-stdio 跨语言社区插件（内置 Zotero 引用与 Markdown 翻译）、Hot Exit 崩溃草稿恢复及 `safeguard` 模块级故障隔离。

<!--
<p align="center">
  <img src="docs/screenshots/feature-workspace-shelf.png" alt="多项目工作区、阅读架与暗色主题" width="88%" />
</p>
-->

---

## 安装与运行

### 方式一：下载预编译版本（推荐）

前往 [GitHub Releases](https://github.com/Liubruh/mdMygo/releases) 下载对应平台产物：

- **Windows 安装包（推荐）**：下载 `mdmygo-v*-windows-amd64-setup.exe`（或 `arm64-setup.exe`），免管理员权限安装至当前用户目录，自动创建桌面/开始菜单快捷方式、可选注册右键菜单与 `.md` 关联，并兼容应用内一键自动更新。
- **Windows / macOS / Linux 绿色便携版**：下载对应平台的 `.zip` / `.tar.gz` 压缩包，解压即可直接运行。

### 方式二：通过 `go install` 安装

需要 **Go 1.27.3+**：

```bash
go install github.com/Liubruh/mdMygo/cmd/mdmygo@latest
```

### 方式三：从源码编译运行

```bash
git clone https://github.com/Liubruh/mdMygo.git
cd mdMygo

# 开发直接运行（自带样板演示文档）
go run ./cmd/mdmygo docs/demo_showcase.md
```

构建生产版可执行文件：

```powershell
# Windows（携带 -H=windowsgui 隐藏启动黑框，自动嵌入原生图标）
go build -ldflags="-s -w -H=windowsgui" -o mdmygo.exe ./cmd/mdmygo
```

```bash
# macOS / Linux
go build -ldflags="-s -w" -o mdmygo ./cmd/mdmygo
```

---

## 高频快捷键

> macOS 下将 `Ctrl` 替换为 `Cmd`（`Ctrl + Tab` 除外）。

| 快捷键 | 功能 |
|---|---|
| `Ctrl + Shift + P` | 呼出 **Quick Pick** 命令与配置面板 |
| `Ctrl + P` | 跨项目快速查找文档 / README（`@项目名`、`Tab` 仅 README、`Ctrl+D` 加阅读架） |
| `Ctrl + ,` | 打开可视化设置画面（主题 / 字体实时预览 / 编辑器 / 插件 / 系统集成） |
| `Ctrl + /` | 切换 **即时渲染 ↔ Markdown 源码视图** |
| `F11` / `Ctrl + Shift + Z` | 切换禅模式（Zen Mode） |
| `Ctrl + \` / `Ctrl + Shift + \` | 水平 / 垂直分屏 |
| `/` 或 `\`（行首/行间） | 呼出快捷组件插入菜单（支持鼠标拖拽自定义排序） |
| `Ctrl + Shift + T` | 快捷创建可交互表格 |
| `Ctrl + Shift + M` / `Ctrl + Shift + K` | 插入块级 LaTeX 公式 / 围栏代码块 |
| `Ctrl + Alt + M` / `Ctrl + Alt + H` | 添加论文高亮批注 / 一键隐藏或显示全部批注 |
| `Ctrl + Shift + F` | 工作区并发全局全文搜索 |
| `Ctrl + Shift + E` / `Ctrl + Shift + D` | 导出自包含单文件 HTML / 导出 PDF |

<details>
<summary>展开查看完整快捷键、Windows 右键菜单集成与配置热加载</summary>

- **更多快捷键**：`Ctrl+T`/`Ctrl+W` 新建/关闭标签、`Ctrl+1~6`/`Ctrl+0` 标题切换、`Ctrl+B`/`I`/`E`/`K`/`Shift+X` 行内样式、`Ctrl+Shift+U/O/C/Q/H` 列表/任务/引用/分隔线、`Ctrl+Shift+I`/`V` 插图与剪贴板贴图、`Ctrl+Alt+D` 加入阅读架、`Ctrl+点击`/`F12` 链接与锚点跳转、`Ctrl+滚轮` 缩放字号、`[[` 触发双链补全、`Ctrl+Shift+L` 显隐侧边栏、`Ctrl+R` 最近项目。
- **Windows 右键菜单集成（免管理员权限）**：按 `Ctrl+,` →「系统与文件」（或 `Ctrl+Shift+P` 搜索 `右键`）点击「注册右键菜单」，写入当前用户 `HKCU\Software\Classes`，支持右键文件/文件夹直接打开并复用现有窗口，随时一键还原。
- **配置热加载**：配置文件位于 `%APPDATA%\mdmygo\settings.json`（Windows）、`~/Library/Application Support/mdmygo/settings.json`（macOS）或 `~/.config/mdmygo/settings.json`（Linux），手工修改自动热生效。

</details>

---

## 文档与扩展

- **功能体验演示文档**：[docs/demo_showcase.md](docs/demo_showcase.md)
- **社区插件开发指南（JSON-over-stdio）**：[docs/PLUGIN_DEV.md](docs/PLUGIN_DEV.md)
- **参与贡献**：[CONTRIBUTING.md](CONTRIBUTING.md)

---

## 致谢与许可

- 核心原生 GPU 渲染框架基于 [egoist/mygo](https://github.com/egoist/mygo) 构建。
- 本项目遵循 [MIT License](LICENSE) 开源，欢迎 Star、Issue 与 PR！
