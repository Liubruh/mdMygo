# Cozy Rosette 取色器插件

基于 Tobias Renström（`@tbsrnstrm`）在 CollectUI 展示的 **Cozy Color Picker** 设计的 mdMygo 声明式 UI 扩展插件。

## 安装与使用

- **开箱即用**：位于仓库根目录或 `mdmygo.exe` 同级的 `plugins/cozy-color-picker/` 会被 mdMygo 自动发现。
- **用户级覆盖**：如需自定义配色，也可将整个文件夹复制到：
  - Windows：`%AppData%\mdmygo\plugins\cozy-color-picker\`
  - macOS：`~/Library/Application Support/mdmygo/plugins/cozy-color-picker/`
  - Linux：`~/.config/mdmygo/plugins/cozy-color-picker/`
- **启停切换**：打开 **设置 (`Ctrl + ,`) → 插件扩展**，找到 **Cozy Rosette 取色器** 开关：
  - **启用**：全部取色入口（划选批注色、划选字体色、批注浮层/抽屉、PDF 工具条）切换为同心花瓣圆形色盘。
  - **禁用**：自动回退为内置 DiceUI 取色器。
- **自定义配色与尺寸**：修改 `plugin.json` 中的 `outerRing`、`innerRing`、`centerColor`，或在插件卡片中调整 `glowRing` / `diameter`，点击 **重新扫描插件** 即可生效。
