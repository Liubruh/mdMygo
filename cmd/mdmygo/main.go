package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Liubruh/mdMygo/internal/app"
	"github.com/Liubruh/mdMygo/internal/assets"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/safeguard"
	"github.com/Liubruh/mdMygo/internal/themes"
	"github.com/Liubruh/mdMygo/internal/updater"
	"github.com/Liubruh/mdMygo/internal/workspace"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func main() {
	app.ConfigureRuntimeMemory()
	mygo.App.SetName("mdMygo")

	// 若由应用内自更新重启拉起，先等待旧进程释放单实例锁与可执行文件句柄
	if waitPID := updater.ParseWaitPIDArg(os.Args[1:]); waitPID > 0 {
		updater.WaitForProcessExit(waitPID, 12*time.Second)
		time.Sleep(150 * time.Millisecond)
	}

	// 1. 单实例锁：若已有 mdMygo 窗口在运行，右键打开新文件时自动复用现有窗口原地切换，不弹出多余窗口
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	// 异步清理自更新后遗留的 .old / .new 临时文件（零启动阻塞）
	go updater.CleanupOldBinary()

	// 2. 解析命令行参数（精准区分 Windows 右键打开单个文件 vs 右键打开整个文件夹）
	targetFile, targetDir, isExplicitFile := parseLaunchArgs(os.Args[1:])

	// 3. 初始化故障隔离器与用户配置存储
	guard := safeguard.New()
	store, err := config.LoadStore(config.DefaultPath())
	if err != nil {
		log.Printf("warning: failed to load settings (%v), fallback to defaults", err)
	}

	// 启动时仅按 ID 加载当前生效的那一个自定义 VS Code 主题（内置主题零 I/O）；
	// 其余自定义主题与 VS Code 图标包均推迟到按需或窗口首帧后异步加载。
	cfg := store.Get()
	if cfg.ZenMode {
		_ = store.Update(func(c *config.Config) {
			c.ZenMode = false
		})
		cfg = store.Get()
	}
	app.EnsureInitialLibrary(store, config.DefaultLibraryPath())
	cfg = store.Get()
	i18n.Set(string(cfg.Language))
	themes.LoadCustomThemeByID(string(cfg.Theme), "")

	// 启动时仅在用户手动导入了外部未安装字体文件时预先热注册
	if customPath := cfg.CustomFontPath; customPath != "" {
		_, _ = fonts.RegisterLocalFont(customPath)
	}

	// 4. 启动配置文件磁盘热加载监听（编辑 settings.json 保存后自动热生效，无需重启）
	stopBg := make(chan struct{})
	defer close(stopBg)
	store.StartHotReload(450*time.Millisecond, stopBg, nil, func(err error) {
		log.Printf("warning: settings hot-reload failed: %v", err)
	})

	// 5. 初始化单窗口文档管理器：
	//    - 若右键打开了具体非 PDF 文件，立即直接加载该文件内容（彻底修复误打开欢迎页的问题）
	//    - 若目标为 PDF 文件，绝不把二进制 PDF 文本读入 Markdown 编辑器，而是走独立原生 GPU PDF 标签页管线
	//    - 仅在首次启动（无会话记录且无最近文件）时展示演示欢迎文档，避免老用户每次闪烁演示页
	initialContent := app.WelcomeMarkdown
	if targetFile == "" && targetDir == "" && (docstore.HasSession(docstore.DefaultBackupDir()) || len(cfg.RecentFiles) > 0) {
		initialContent = ""
	}
	docMgr := docstore.New(initialContent, "Untitled.md")
	initialPDF := ""
	if targetFile != "" {
		if workspace.IsPDFFile(targetFile) {
			initialPDF = targetFile
		} else if _, err := docMgr.OpenFile(targetFile); err != nil {
			log.Printf("warning: failed to open initial file %q: %v", targetFile, err)
			targetFile = ""
		}
	}

	// 统一收敛启动目录与历史记录入口：窗口创建前零目录扫描、零 settings.json 写入，
	// 全部推迟至首帧呈现后异步浅扫与单次落盘。
	ctrl := app.NewWindowController(docMgr, store, guard)
	ctrl.ConfigureLaunch(targetFile, targetDir, isExplicitFile)

	registry := app.NewRegistry()

	var mainWin *mygo.Window

	// 6. 必须在 App.WhenReady 回调内调用 mygo.NewWindow（Run() 启动事件循环前调用会永久死锁！）
	mygo.App.WhenReady(func() {
		if runtime.GOOS == "darwin" {
			lastMenuLang := i18n.Current()
			mygo.App.SetMenu(registry.BuildMenu())
			store.OnChange(func(next config.Config) {
				nextLang := i18n.Set(string(next.Language))
				if nextLang != lastMenuLang {
					lastMenuLang = nextLang
					if mainWin != nil {
						mainWin.Update(func() {
							mygo.App.SetMenu(registry.BuildMenu())
						})
					}
				}
			})
		}

		win := mygo.NewWindow(mygo.WindowOptions{
			Title:             "mdMygo",
			Width:             1140,
			Height:            760,
			MinWidth:          640,
			MinHeight:         460,
			TitleBarStyle:     mygo.TitleBarHidden,
			HideWindowButtons: runtime.GOOS != "darwin",
			Vibrancy:          mygo.VibrancyGlass,
			BackgroundColor:   themes.WindowBackgroundCSSWithTone(string(cfg.Theme), cfg.PaperTone),
			StateKey:          "mdmygo-native-gpu-v3",
			Content:           ui.View(ctrl.View),
		})
		mainWin = win
		_ = win.SetIcon(assets.AppIconPNG)
		ctrl.AttachWindow(win)
		registry.Register(win, ctrl)

		// 若命令行或右键启动目标为 PDF，在窗口就绪后异步打开原生 PDF 标签页（零首屏阻塞），并异步恢复会话与草稿
		win.Update(func() {
			if initialPDF != "" {
				if err := ctrl.OpenFileInPlace(initialPDF); err != nil {
					log.Printf("warning: failed to open initial pdf %q: %v", initialPDF, err)
				}
			}
			ctrl.RestoreStartupAsync(targetFile == "" && targetDir == "" && initialPDF == "")
		})

		docMgr.SetOnChange(func() {
			win.Update(func() {})
		})
		win.OnClose(func(_ *mygo.CloseEvent) {
			// 关闭窗口前静默保存全部已打开标签页中绑定磁盘路径的修改，并同步持久化会话与未命名草稿以供下次无感恢复
			ctrl.SaveAllModified()
			ctrl.SaveSessionSync()
			ctrl.FlushDraftBackupsSync()
			ctrl.DetachWindow()
			registry.Unregister(win)
		})

		// 后台轮询所有已打开文件是否被外部程序修改，并每 10 秒异步做一次会话与未保存草稿快照（Hot Exit 崩溃恢复）
		go func() {
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			tickCount := 0
			for {
				select {
				case <-stopBg:
					return
				case <-ticker.C:
					ctrl.PollExternalChangesAsync()
					tickCount++
					if tickCount%5 == 0 {
						ctrl.SaveSessionAsync()
						ctrl.SaveDraftBackupsAsync()
					}
					if tickCount == 10 {
						ctrl.ScheduleMemoryReclaimAsync(false)
					}
				}
			}
		}()
	})

	// 7. 监听单实例二次启动与操作系统 OpenFile 事件：全部在当前同一窗口内原地切换
	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		f, d, isExplicitFile := parseSecondInstanceArgs(args, workingDir)
		if mainWin == nil {
			return
		}
		mainWin.Update(func() {
			if f != "" || d != "" {
				ctrl.HandleExternalLaunchWithMode(f, d, isExplicitFile)
			} else {
				mainWin.Show()
				mainWin.Focus()
			}
		})
	})

	mygo.App.OnOpenFile(func(path string) {
		f, d, isExplicitFile := parseLaunchArgs([]string{path})
		if mainWin == nil {
			return
		}
		mainWin.Update(func() {
			ctrl.HandleExternalLaunchWithMode(f, d, isExplicitFile)
		})
	})

	mygo.App.OnWindowAllClosed(func() {
		mygo.App.Quit()
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// parseLaunchArgs 精准解析命令行参数：
//   - 若传入文件路径：直接返回该文件作为 targetFile，同时返回其父目录作为 targetDir，且 isExplicitFile=true；
//   - 若传入文件夹路径：返回 targetDir，并自动挑选目录下的 README.md 或首个文档作为 targetFile，isExplicitFile=false。
func parseLaunchArgs(args []string) (targetFile, targetDir string, isExplicitFile bool) {
	for _, raw := range args {
		cleaned := strings.TrimSpace(strings.Trim(raw, `"`))
		if cleaned == "" || strings.HasPrefix(cleaned, "-") {
			continue
		}
		abs, err := filepath.Abs(cleaned)
		if err != nil {
			abs = cleaned
		}
		info, err := os.Stat(abs)
		if err != nil {
			continue
		}
		if info.IsDir() {
			targetDir = abs
			if targetFile == "" {
				targetFile = app.PickFirstMarkdown(abs)
			}
			continue
		}
		// 显式指定了文件：优先打开该文件，同时将其父目录作为侧边栏目录
		targetFile = abs
		targetDir = filepath.Dir(abs)
		isExplicitFile = true
		return targetFile, targetDir, isExplicitFile
	}
	return targetFile, targetDir, isExplicitFile
}

func parseSecondInstanceArgs(args []string, workingDir string) (targetFile, targetDir string, isExplicitFile bool) {
	if len(args) == 0 {
		return "", "", false
	}
	// OnSecondInstance 通常携带完整 os.Args（args[0] 为可执行文件本身），跳过自身 exe 路径
	start := 0
	if len(args) > 0 && strings.HasSuffix(strings.ToLower(args[0]), ".exe") {
		start = 1
	}
	normalized := make([]string, 0, len(args)-start)
	for _, a := range args[start:] {
		cleaned := strings.TrimSpace(strings.Trim(a, `"`))
		if cleaned == "" || strings.HasPrefix(cleaned, "-") {
			continue
		}
		if !filepath.IsAbs(cleaned) && workingDir != "" {
			cleaned = filepath.Join(workingDir, cleaned)
		}
		normalized = append(normalized, cleaned)
	}
	return parseLaunchArgs(normalized)
}
