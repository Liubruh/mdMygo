package workspace

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// ExportPDF 利用系统已安装的 Edge / Chrome 无头打印能力（--headless --print-to-pdf）
// 将 Markdown 直接导出为高质量 PDF，无需在应用内打包 Chromium，零体积膨胀。
func ExportPDF(ctx context.Context, destPDF, markdownSrc string, opts ExportOptions) error {
	browser := findHeadlessBrowser()
	if browser == "" {
		return fmt.Errorf("未检测到系统 Microsoft Edge 或 Google Chrome，请先导出 HTML 后使用浏览器打印为 PDF")
	}

	// PDF 导出强制内嵌本地图片、隐藏侧边悬浮目录并使用打印友好配色
	pdfOpts := opts
	pdfOpts.EmbedImages = true
	pdfOpts.IncludeTOC = false
	pdfOpts.DarkTheme = false
	pdfOpts.BgColor = ""
	pdfOpts.SurfaceColor = ""
	pdfOpts.TextColor = ""
	pdfOpts.MutedColor = ""
	pdfOpts.BorderColor = ""

	tmpFile, err := os.CreateTemp("", "mdmygo-pdf-*.html")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer os.Remove(tmpPath)

	if err := WriteExportHTMLWithOptions(tmpPath, markdownSrc, pdfOpts); err != nil {
		return err
	}

	absPDF, err := filepath.Abs(destPDF)
	if err != nil {
		absPDF = destPDF
	}
	if err := os.MkdirAll(filepath.Dir(absPDF), 0o755); err != nil {
		return err
	}

	fileURL := pathToFileURL(tmpPath)
	runCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	args := []string{
		"--headless=new",
		"--disable-gpu",
		"--no-pdf-header-footer",
		"--print-to-pdf=" + absPDF,
		fileURL,
	}
	cmd := exec.CommandContext(runCtx, browser, args...)
	hidePDFCmdWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		// 兼容旧版 Edge/Chrome（不支持 --headless=new 时回退 --headless）
		args[0] = "--headless"
		cmd2 := exec.CommandContext(runCtx, browser, args...)
		hidePDFCmdWindow(cmd2)
		if out2, err2 := cmd2.CombinedOutput(); err2 != nil {
			return fmt.Errorf("无头浏览器导出 PDF 失败: %v (%s)", err2, string(out2))
		}
		_ = out
	}
	if _, statErr := os.Stat(absPDF); statErr != nil {
		return fmt.Errorf("PDF 文件未生成: %v", statErr)
	}
	return nil
}

func pathToFileURL(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	slashed := filepath.ToSlash(abs)
	if runtime.GOOS == "windows" {
		return "file:///" + (&url.URL{Path: slashed}).EscapedPath()
	}
	return (&url.URL{Scheme: "file", Path: slashed}).String()
}
