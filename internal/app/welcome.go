package app

// WelcomeMarkdown 是新建未命名文档时的默认示例，直观呈现纯 GPU 即时渲染：
// 标题、任务清单、可交互表格、语法高亮代码块、行内与块级数学公式及快捷键。
const WelcomeMarkdown = `# mdMygo 写作体验设计

这是一款基于 **egoist/mygo** 原生 GPU 渲染管线（Windows Direct3D 11 / macOS Metal / Linux OpenGL）打造的极简 Markdown 编辑器。去掉冗余工具栏和视觉噪音，只保留干净纸面与专注写作。

## 一、核心快捷键

- **Ctrl + Shift + P**：呼出 **VS Code 风格 Quick Pick 配置与命令面板**（模糊搜索、↑↓ 跟随滚动、二级钻取）
- **Ctrl + ,**：打开 **可视化设置画面**（主题、字体与本机字体库、编辑器、系统右键集成、模块健康）
- **Ctrl + R**：快速切换 **最近打开的项目**（文件夹 / 文件原地切换，不弹出多余窗口）
- **Ctrl + T**：快捷创建 **可交互 Markdown 表格**（支持直接增删行/列、左中右对齐）
- **Ctrl + Shift + I / Ctrl + Shift + V**：插入本地图片 / 粘贴剪贴板图片
- **Ctrl + Shift + L / Ctrl + F / Ctrl + S**：切换侧边栏 / 文档查找 / 保存文档

## 二、行内即时渲染与数学公式

把光标移开某一行时，Markdown 标记会自动隐藏并呈现排版样式；点击任意块即可原位展开源码编辑。支持行内数学公式如 $E = mc^2$、$\alpha + \beta = \gamma$ 与 $x \in \mathbb{R}$，也支持块级公式渲染：

$$
x = \frac{-b \pm \sqrt{b^2 - 4ac}}{2a}
$$

> 把常用配置收进 ` + "`Ctrl + Shift + P`" + ` 与 ` + "`Ctrl + ,`" + `，把画布完全还给文字本身。

### 待办任务清单（可直接点击矢量复选框）

- [x] 纯 Go 原生 GPU 渲染，无 WebView 进程，启动瞬间完成
- [x] 代码块语法高亮卡片 + 一键复制与原位编辑
- [x] 可交互 GFM 表格（+ 行 / - 行 / + 列 / - 列 / 对齐切换）
- [ ] 点击这个复选框试试直接回写 Markdown 源码

## 三、模块化与故障隔离架构（可交互表格）

| 模块 | 职责说明 | 故障隔离 |
| :--- | :--- | :---: |
| livepreview | 纯 GPU 即时渲染（代码块 / 表格 / 图片 / 公式） | 异常自动降级 |
| settingsview | 独立可视化设置画面（Ctrl+,） | 独立异常边界 |
| docstore | 单窗口原地切换与磁盘冲突检测 | 原子落盘 |
| safeguard | 模块健康追踪与一键恢复 | 零崩溃保障 |

` + "```go" + `
// 模块级故障边界：单个子模块出错绝不拖垮主编辑器
guard.RenderUI(c, "sidebar", func() {
    w.renderSidebar(c, cfg, topInset)
})
` + "```" + `

---

现在就开始写作吧！随时按 **Ctrl + Shift + P** 或 **Ctrl + ,** 调整你的专属写作环境。
`
