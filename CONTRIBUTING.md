# Contributing to mdMygo

感谢你对 **mdMygo** 的关注与支持！欢迎提交 Bug 报告、功能建议、文档改进、社区插件或 Pull Request。

Thank you for your interest in contributing to **mdMygo**! Bug reports, feature requests, documentation improvements, community plugins, and Pull Requests are all welcome.

---

## 开发环境 / Development Setup

- **Go**: `1.27.3+`（纯 Go `CGO_ENABLED=0`，无 WebView / Node.js 依赖）
- **操作系统 / OS**: Windows (Direct3D 11) / macOS (Metal) / Linux (OpenGL)

```bash
# 克隆仓库 / Clone repository
git clone https://github.com/Liubruh/mdMygo.git
cd mdMygo

# 运行测试与静态检查 / Run vet and tests
go vet ./...
go test -count=1 ./...

# 开发运行 / Run locally
go run ./cmd/mdmygo
```

Windows 下构建无黑框 GUI 可执行文件：

```powershell
go build -ldflags="-s -w -H=windowsgui" -o mdmygo.exe ./cmd/mdmygo
```

如修改了 `internal/assets/sprout_icon.ico`，可使用内置纯 Go 工具重新生成 Windows PE 图标资源：

```powershell
go run ./tools/genicon
```

---

## 代码结构与规范 / Architecture & Conventions
### 核心交互原则（原地编辑，永不退回原始 Markdown/HTML 形式）

- **所见即所得，就在原本格式下修改**：在即时渲染（Live Preview）模式下，**绝不因用户点击、编辑、拖拽选中或复制而把已渲染的组件/卡片退回显示为原始 Markdown 或原始 HTML 标签形式**；一切选择、复制与内容增删改都应在保留原本视觉格式的原地卡片/编辑器中完成，仅用户主动通过 `Ctrl+/` 切换全局源码模式时才显示原始源码。

- 项目采用**工程化模块化 + 故障隔离（`internal/safeguard`）**架构，核心入口位于 `cmd/mdmygo/`，各功能包位于 `internal/`。
- 社区插件开发（Python / Node.js / Go / Shell）请参阅 [docs/PLUGIN_DEV.md](docs/PLUGIN_DEV.md)。
- 提交代码前请确保：
  1. 使用 `gofmt` / `goimports` 格式化代码；
  2. `go vet ./...` 零警告；
  3. `go test -count=1 ./...` 全部通过，并为新增功能或修复补充相应的单元测试；
  4. UI 渲染与事件路径遵循故障隔离边界，避免在主渲染线程执行阻塞磁盘/网络 I/O。

---

## 提交 Pull Request 流程 / Submitting a Pull Request

1. Fork 本仓库并从 `main` 创建特性分支（如 `feat/table-csv-export` 或 `fix/math-caret-skip`）；
2. 保持每个 PR 聚焦单一主题，提交信息建议遵循 Conventional Commits（`feat:`、`fix:`、`docs:`、`refactor:`、`test:`、`chore:`）；
3. 推送分支并向 `main` 发起 Pull Request，按 PR 模板填写改动说明与验证方式（涉及 UI 改动请尽量附上截图或录屏）。

---

## 许可协议 / License

向本仓库提交贡献即表示你同意你的贡献遵循项目的 [MIT License](LICENSE)。
