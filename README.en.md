<div align="center">

<img src="internal/assets/sprout_icon_512.png" alt="mdMygo Logo" width="88" height="88" />

# mdMygo

**Typora-like Elegance, Zed-like Native GPU Speed**
<br />
A pure-Go cross-platform Markdown desktop editor powered by native GPU rendering (Direct3D 11 / Metal / OpenGL)

[简体中文](README.md) | **English**

[![License: MIT](https://img.shields.io/badge/License-MIT-10b981.svg?style=flat-square)](LICENSE)
[![Go Version](https://img.shields.io/github/go-mod/go-version/Liubruh/mdMygo?style=flat-square&color=00add8)](go.mod)
[![CI](https://github.com/Liubruh/mdMygo/actions/workflows/ci.yml/badge.svg?style=flat-square)](https://github.com/Liubruh/mdMygo/actions/workflows/ci.yml)
[![Latest Release](https://img.shields.io/github/v/release/Liubruh/mdMygo?include_prereleases&style=flat-square&color=6366f1)](https://github.com/Liubruh/mdMygo/releases)
[![Platforms](https://img.shields.io/badge/Platform-Windows%20%7C%20macOS%20%7C%20Linux-334155?style=flat-square)](#installation--usage)

<br />

<!--
=====================================================================
1. Light/Dark Adaptive Hero Screenshot (uncomment after adding files):
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/hero-dark.png" />
  <source media="(prefers-color-scheme: light)" srcset="docs/screenshots/hero-light.png" />
  <img alt="mdMygo Preview" src="docs/screenshots/hero-light.png" width="92%" />
</picture>
=====================================================================
-->

</div>

<!--
=====================================================================
2. Demo Video (GitHub Native HTML5 Video Player):
   Drag your demo.mp4 (<10MB) into a GitHub issue draft box, copy the
   generated https://github.com/user-attachments/assets/... URL, and
   paste it on its own line below.
=====================================================================

## Demo Video

https://github.com/user-attachments/assets/REPLACE_WITH_YOUR_VIDEO_ASSET_ID

-->

---

## Why mdMygo?

Most modern Markdown desktop editors wrap Chromium via Electron or WebView. **mdMygo** is built from the ground up in **pure Go (`CGO_ENABLED=0`)** on top of [egoist/mygo](https://github.com/egoist/mygo), packing a frameless live-preview canvas, native academic blocks, and multi-project IDE workflows into a single lightweight native binary:

| Dimension | Electron / WebView Editors | **mdMygo (Pure-Go Native GPU)** |
|---|---|---|
| **Rendering Pipeline** | Bundled Chromium DOM & CSS layout | **Direct3D 11 / Metal / OpenGL hardware GPU** |
| **Distribution** | 120–300 MB bundle + multi-process RAM | **Single ~20 MB binary, zero runtime deps** |
| **Math & Diagrams** | KaTeX / Mermaid.js JS runtimes | **Pure-Go vector `\sqrt`/matrix & Mermaid** |
| **Tables & Code** | Static preview or raw-text fallback | **All-border resizable tables & in-place code highlighting** |
| **Paper Annotations** | Often mutates `.md` or needs heavy plugins | **Non-destructive `.notes.json` sidecar & live drawer** |

---

## Highlights

### 1. Distraction-Free Live Preview & Interactive Tables
- Frameless paper-like canvas with Typora-style live preview, one-key source toggle (`Ctrl+/`), two-phase progressive mounting for large files, Zen / Typewriter / Focus modes, and built-in **Zed-style GPU cursor trail animations**.
- Minimalist GFM tables (`Ctrl+Shift+T`) with floating icon toolbar, 6-dot row/column handles, drag-to-resize column widths and row heights across every border, multiline cell editing, sorting, and source alignment.
- **Tables fill the editor pane** by default. Longer columns get more space, and text wraps as the pane narrows. Dragging a divider resizes only that column or row. Wider tables scroll horizontally. Right-click any header and choose **Restore Automatic Widths** to reset column widths while keeping custom row heights.

### 2. Native GPU LaTeX Math, Mermaid & Full-Format Images
- Pure-Go LaTeX parser and vector GPU renderer supporting 100+ symbols, `aligned`/`cases`, scalable `\sqrt`, and matrix environments with centered layout and smooth vertical caret skipping.
- Pure-Go Mermaid rendering (`flowchart`, `sequenceDiagram`, `pie`, `stateDiagram`) with horizontal drag-to-pan and in-place source editing.
- In-place syntax-highlighted code blocks, async GPU image decoding (PNG/JPEG/GIF/WebP/BMP/SVG), drag-corner resizing written back to `width`, lightbox preview, and clipboard paste (`Ctrl+Shift+V`).

### 3. Non-Destructive Paper Highlighting & Live Annotations
- Highlights and notes are stored cleanly in sidecar `.mdmygo/<doc>.notes.json` files—never polluting your Markdown source—and can be toggled globally with `Ctrl+Alt+H`.
- Supports 5-color text highlights, formula/code block comment pins, Typora-style live-rendered annotation drawer (with math & image paste), and one-click Markdown reading note export.

### 4. Multi-Project Workspaces, Reading Shelf & Extensibility
- Reopen any local Markdown, text, or PDF file to **resume reading automatically** at the last line or position on the page. Heading links, page links, and search results take priority. File paths and positions stay in `reading-positions.json` in the local configuration directory.
- The **document outline** highlights the current section as you scroll. Click a heading to jump to it, click its arrow to fold a branch, or hover over a truncated title to see it in full. Use **Levels** to choose the depth or show H1–H6 labels. The two buttons beside it expand or collapse all sections. Drag the sidebar edge to save a new width or double-click to reset it.
- **Nested lists** start with `1. ` or `- `. Select lines and press `Ctrl+Shift+O` for numbering or `Ctrl+Shift+U` for bullets. Use `Tab` or `Shift+Tab` to move a branch in or out. Enter on an empty item moves it up one level or exits the list at the top. Bullets cycle through •, ◦, ▪ and ▫. Choose `1. → a. → i.` or `1. → 1.1 → 1.1.1` under **Settings → Editor & Features → Nested list numbering**. Both styles keep standard Markdown source.
- **External changes** from an AI or another editor update the text and outline while keeping your place where possible. Independent changes merge with unsaved edits automatically. If edits conflict, auto-save pauses. Choose **Save As** to keep both versions. When editing inside a code block or table, leave the block to resume syncing.
- Mount multiple repositories with color badges, switch between `All / Docs / README` views, and pin documents to a cross-workspace **Reading Shelf**. Use `Ctrl+P` for quick access, `Ctrl+Shift+F` for workspace search, `[[WikiLink]]` for links between notes, and backlinks to find references.
- Offline single-file HTML export (MathML Core, inline Mermaid SVG, TOC, Base64 images) & headless PDF export; 7 built-in themes + VS Code color/icon theme import; JSON-over-stdio plugins (Python / Node.js / Go / Shell); Hot Exit crash recovery and per-module fault isolation (`internal/safeguard`).

---

## Installation & Usage

### Pre-built Binaries (Recommended)

Download the latest release assets for Windows, macOS, or Linux from [GitHub Releases](https://github.com/Liubruh/mdMygo/releases):

- **Windows User Installer (Recommended)**: Download `mdmygo-v*-windows-amd64-setup.exe` (or `arm64-setup.exe`) to install per-user without admin privileges, with Start Menu / desktop shortcuts, optional Explorer context menu & `.md` file association, and full compatibility with in-app auto-updates.
- **Portable Archives (Windows / macOS / Linux)**: Download the `.zip` or `.tar.gz` archive for your platform, extract, and run directly.

### Install via `go install`

Requires **Go 1.27.3+**:

```bash
go install github.com/Liubruh/mdMygo/cmd/mdmygo@latest
```

### Build from Source

```bash
git clone https://github.com/Liubruh/mdMygo.git
cd mdMygo

# Run directly with the built-in showcase document
go run ./cmd/mdmygo docs/demo_showcase.md

# Windows GUI binary (hides console window & embeds native icon)
go build -ldflags="-s -w -H=windowsgui" -o mdmygo.exe ./cmd/mdmygo

# macOS / Linux binary
go build -ldflags="-s -w" -o mdmygo ./cmd/mdmygo
```

---

## Documentation

- **Showcase Document for Trying Out Features**: [docs/demo_showcase.md](docs/demo_showcase.md)
- **Community Plugin Development Guide**: [docs/PLUGIN_DEV.md](docs/PLUGIN_DEV.md)
- **Contributing Guide**: [CONTRIBUTING.md](CONTRIBUTING.md)

---

## Acknowledgements & License

- Built on top of [egoist/mygo](https://github.com/egoist/mygo).
- Licensed under the [MIT License](LICENSE).
