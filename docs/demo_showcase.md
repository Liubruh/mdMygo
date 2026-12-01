---
title: Transformer 与原生 GPU 实时排版笔记
author: mdMygo Showcase
tags: [Deep Learning, Attention, Native GPU, Paper Notes]
date: 2026-12-01
---

# Transformer 架构精读与原生排版演示

> [!TIP]
> **为专注写作与论文精读而生** — 本文档完整展示了 **mdMygo** 的原生 GPU 即时渲染能力：零 WebView 进程、矢量数学公式、原生 Mermaid 图表、全边框可拖拽表格以及无损伴生批注[^1]。

在传统 Markdown 编辑器中，长文档与复杂数学公式往往会触发昂贵的 DOM 重排。而在 **mdMygo** 中，所有行内样式——包括 **`原生 GPU 加速`**、***嵌套粗斜体***、~~冗余外框噪音~~、行内公式 $d_k = 64$ 以及双向笔记链接 [[README]]——均在纯 Go 渲染管线中以 60/120fps 丝滑绘制。

---

## 1. 核心公式推导（原生 GPU 矢量排版）

Scaled Dot-Product Attention 通过缩放点积避免维度 $d_k$ 较大时 Softmax 梯度消失，其核心计算定义为：

$$
\text{Attention}(Q, K, V) = \text{softmax}\!\left(\frac{Q K^\top}{\sqrt{d_k}}\right) V
$$

将多头注意力投影写成显式矩阵与分块求和形式（可直接点击卡片右上角 `💬` 评注，或划选子公式精准批注）：

$$
\begin{aligned}
\text{MultiHead}(Q, K, V) &= \text{Concat}(\text{head}_1, \dots, \text{head}_h) W^O \\
\mathbf{P} &= \begin{bmatrix} \alpha_{11} & \alpha_{12} & \cdots & \alpha_{1n} \\ \alpha_{21} & \alpha_{22} & \cdots & \alpha_{2n} \\ \vdots & \vdots & \ddots & \vdots \\ \alpha_{n1} & \alpha_{n2} & \cdots & \alpha_{nn} \end{bmatrix}, \quad \sum_{j=1}^{n} \alpha_{ij} = 1
\end{aligned}
$$

> [!IMPORTANT]
> **论文精读演示动作**：划选上方任意正文段落即可弹出 5 色纸感荧光条；批注无损保存在 `.mdmygo/` 伴生文件中，按 `Ctrl + Alt + H` 可一键隐藏全部高亮，绝不污染原始 `.md` 文档。

---

## 2. 渲染管线架构（纯 Go 原生 Mermaid 图表）

无需加载任何浏览器内核，点击图表右上角可原地编辑 Mermaid 源码，超宽图表支持鼠标直接拖拽平移：

```mermaid
flowchart LR
    A[Markdown Buffer] --> B(LivePreview Scanner)
    B --> C{Block Type}
    C -->|Math| D[mathfmt Vector GPU]
    C -->|Mermaid| E[Native Vector Canvas]
    C -->|Table| F[Resizable Grid Widget]
    C -->|Code| G[In-Place Highlight Editor]
    D & E & F & G --> H((D3D11 / Metal / OpenGL))
```

---

## 3. 架构对比表（点击编辑 · 拖拽全边框调宽调高）

点击任意单元格即可呼出浮动图标工具栏与 6 点行列手柄；鼠标悬停在列分隔线或行底边即可实时拖拽调整尺寸：

| 维度 | 传统 Electron / WebView 编辑器 | **mdMygo（纯 Go 原生 GPU）** | 备注 |
| :--- | :--- | :--- | :---: |
| **渲染管线** | Chromium DOM + CSS 重排 | **Direct3D 11 / Metal / OpenGL** | 零 WebView |
| **安装体积** | `120 ~ 300 MB` | **`~20 MB` 单可执行文件** | `CGO_ENABLED=0` |
| **数学与图表** | 依赖 KaTeX / Mermaid.js 运行时 | **纯 Go 矢量 `\sqrt` 矩阵 & Mermaid** | 离线零依赖 |
| **论文精读批注** | 修改正文或依赖第三方插件 | **伴生 `.notes.json` + 块级即时渲染** | 正文零污染 |

---

## 4. 代码块原地高亮编辑（点击永不退回源码）

点击代码块任意位置即可原地增删代码，全程保持语法高亮与平滑光标跟随；在末行按 `↓` 或 `Esc` 即可自然移出：

```go
package main

import "github.com/Liubruh/mdMygo/internal/safeguard"

// 模块级故障隔离：单模块异常自动局部降级，永不拖垮主写作画布
func renderWorkspace(guard *safeguard.Guard, draw func()) {
	guard.Run("livepreview", func() {
		draw() // 60/120fps native GPU frame
	})
}
```

---

## 5. 宣传片录屏检查清单（可直接点击复选框）

- [x] **无框纸感白画布**：展示顶部极简多标签栏与 27px 超薄底栏
- [x] **交互块三连击**：公式居中与光标跳过 → 拖拽表格列宽 → 平移 Mermaid 流程图
- [x] **论文精读批注**：划选段落高亮 + 给公式卡片写一条带 `$E=mc^2$` 的批注
- [ ] **主题切换收尾**：按 `Ctrl + Shift + P` 一键切换至 `Tokyo Night` 或 `Dracula` 暗色主题

[^1]: 本演示文档位于 `docs/demo_showcase.md`，专为展示 mdMygo 原生 GPU 渲染与论文精读工作流而编写。
