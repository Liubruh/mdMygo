package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Liubruh/mdMygo/internal/ai"
	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/annotstore"
	"github.com/Liubruh/mdMygo/internal/colorpicker"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/integration"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/notepopover"
	"github.com/Liubruh/mdMygo/internal/outline"
	"github.com/Liubruh/mdMygo/internal/palette"
	"github.com/Liubruh/mdMygo/internal/pdfannot"
	"github.com/Liubruh/mdMygo/internal/pdfview"
	"github.com/Liubruh/mdMygo/internal/plugins"
	"github.com/Liubruh/mdMygo/internal/safeguard"
	"github.com/Liubruh/mdMygo/internal/search"
	"github.com/Liubruh/mdMygo/internal/settingsview"
	"github.com/Liubruh/mdMygo/internal/sidebar"
	"github.com/Liubruh/mdMygo/internal/stats"
	"github.com/Liubruh/mdMygo/internal/themes"
	"github.com/Liubruh/mdMygo/internal/uianim"
	"github.com/Liubruh/mdMygo/internal/updater"
	"github.com/Liubruh/mdMygo/internal/version"
	"github.com/Liubruh/mdMygo/internal/workspace"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// DocumentHost 抽象单窗口文档宿主（生产为 *docstore.Manager，单测可注入内存替身）。
type DocumentHost interface {
	Content() string
	Set(content string)
	State() mygo.DocumentState
	OpenFile(path string) (string, error)
	NewUntitled(content, name string)
	Save() error
	SaveAs(path string) error
	SaveAnyway() error
	Revert() error
}

// WindowController 是纯 GPU 原生 UI 主窗口的薄装配器。
// 特点：无系统厚重外框 + 顶部液态玻璃渐进高斯模糊、单窗口原地切换文件、
// 词元级精准即时渲染（Notion 表格 / macOS 代码卡片 / Notion 数学公式 / 全格式 GPU 图片）、
// 多款内置与 VS Code 导入主题/文件图标、以及 Quick Pick（Ctrl+Shift+P）+ 可视化设置画面（Ctrl+,）。
type WindowController struct {
	Host  DocumentHost
	Win   *mygo.Window
	Store *config.Store
	Guard *safeguard.Guard

	Editor   *editor.State
	Sidebar  *sidebar.State
	Palette  *palette.State
	Settings *settingsview.State
	LiveUI   *livepreview.InteractiveState
	Plugins  *plugins.Manager

	// 原生内联 AI 助手浮窗与流式状态（OpenAI 兼容 / 本地 LM Studio）
	AI           aiInlineState
	aiHTTPClient *http.Client

	// 多标签页与水平/垂直分屏状态
	Panes           [2]*EditorPane
	ActivePane      int
	SplitMode       SplitMode
	SplitRatio      float32
	nextTabID       uint64
	wasDraggingFile bool

	// 文档内查找与替换状态（右上角悬浮浮层，支持 Aa / 全词 / 正则 / 替换与全文高亮）
	Finding           bool
	ReplaceOpen       bool
	Query             string
	ReplaceText       string
	MatchIdx          int
	FindCaseSensitive bool
	FindWholeWord     bool
	FindRegex         bool
	FindError         string
	findMatches       []search.Match
	findFocusNeeded   bool
	findCacheValid    bool
	findCacheBuf      *editor.Buffer
	findCacheVer      uint64
	findCacheQuery    string
	findCacheCase     bool
	findCacheWord     bool
	findCacheRegex    bool
	lastPDFSearchRev  uint64
	lastPDFSearchTab  *EditorTab
	// 查找/搜索跳转后的多帧布局收敛状态（待目标附近块高度与软折行实测完成后二次校准居中位置）
	findScrollConverge    int
	findScrollTargetStart int
	findScrollTargetEnd   int
	findScrollAvoidBar    bool

	// 工作区全局全文搜索状态（Ctrl+Shift+F）
	WorkspaceSearchOpen   bool
	wsSearchQuery         string
	wsSearchCase          bool
	wsSearchWord          bool
	wsSearchRegex         bool
	wsSearchResults       []search.WorkspaceMatch
	wsSearchFilesScanned  int
	wsSearchSelected      int
	wsSearchScroll        ui.ScrollState
	wsSearchScrollPending bool
	wsSearchFocusNeeded   bool
	wsSearchGen           uint64
	wsSearchBusy          bool
	wsSearchErr           string

	// 跨项目文档快速查找浮层（Ctrl+P）、文件续读与阅读架进度
	QuickFinderOpen       bool
	qfQuery               string
	qfLastQuery           string
	qfOnlyReadme          bool
	qfOnlyShelf           bool
	qfSelected            int
	qfScroll              ui.ScrollState
	qfScrollPending       bool
	qfFocusNeeded         bool
	qfDocs                []qfDocEntry
	qfLoading             bool
	qfGen                 uint64
	readingHistory        *docstore.ReadingHistory
	readingPosSeq         uint64
	shelfMetaLoadedAt     time.Time
	shelfMetaLoading      bool
	lastTrackedScrollPath string
	lastTrackedScrollPct  int
	lastTrackedScrollY    float64

	// 底部字数统计详情浮层、行内/行首 "/" & "\" 斜杠菜单、左侧 "+" 区块选择器状态
	StatsPopoverOpen       bool
	BlockPickerOpen        bool
	blockPickerInsertBelow bool
	slashSelected          int
	slashScroll            ui.ScrollState
	slashScrollPending     bool
	slashLastQuery         string
	slashDismissedVer      uint64
	slashDismissedLine     int
	fontZoomAccum          float32
	lastZoomEvTime         time.Time

	// 双向链接 [[WikiLink]] 自动补全浮层与底部反向链接（Backlinks）状态
	wikiSelected       int
	wikiScroll         ui.ScrollState
	wikiScrollPending  bool
	wikiLastQuery      string
	wikiDismissedVer   uint64
	wikiDismissedLine  int
	wikiCandidates     []string
	wikiCandidatesRoot string
	wikiCandidatesAt   time.Time
	backlinksPath      string
	backlinksRoot      string
	backlinks          []search.WorkspaceMatch
	backlinksGen       uint64
	sidebarScanGen     map[string]uint64
	backlinksExpanded  bool
	backlinksBusy      bool

	// 论文高亮与富文本 Markdown 批注侧边抽屉状态（块级即时渲染）
	AnnotationPanelOpen     bool
	ActiveAnnotationID      string
	EditingAnnotationID     string
	EditingAnnotationBlock  int    // 正在原地即时编辑的语义块索引（-1 表示未编辑）
	NoteEditPrefix          string // 当前编辑块之前的已渲染块源码（防止输入空行时索引漂移）
	NoteEditSuffix          string // 当前编辑块之后的已渲染块源码
	NoteEditor              *editor.State
	NoteEditorNeedFocus     bool
	NoteEditorPreview       bool
	NoteFilterKind          annotations.TargetKind
	NoteFilterColor         string // 按高亮颜色快速筛选（"" 表示全部颜色）
	RightDrawerTab          string // 右侧知识抽屉页签：""/"notes"=批注, "backlinks"=反向链接
	AnnotationPanelScroll   ui.ScrollState
	AnnotationScrollPending bool
	AnnotationColorPopID    string    // 正在弹出 5 色微浮层的批注 ID
	AnnotationColorPopOpen  bool      // 色点微浮层开关
	SelBarCopiedUntil       time.Time // 划选悬浮条「复制摘录」绿色 ✓ 提示截止时间
	lastTextColor           string
	textColorPicker         textColorPicker
	annColorPicker          colorpicker.State
	annColorPickerSel       editor.Selection
	annColorPickerTabID     uint64
	mdNotePopColorPicker    colorpicker.State
	mdDrawerColorPicker     colorpicker.State
	pdfColorPopID           string
	pdfColorPicker          colorpicker.State
	annDrawerDragActive     bool    // 正在拖拽右侧批注抽屉左边界调宽
	annDrawerDragStartW     float32 // 拖拽起始抽屉宽度
	annDrawerDragAccum      float32 // 本次拖拽累计水平位移（窗口坐标）
	annDrawerWidthLive      float32 // 拖拽期间的实时抽屉宽度（松手后落盘）

	// PDF 抽屉筛选与原地评注编辑器状态
	pdfFilterKind       string
	pdfEditingAnnID     string
	pdfNoteEditor       *editor.State
	pdfNoteNeedFocus    bool
	pdfNotePrefix       string
	pdfNoteSuffix       string
	mdNoteRT            noteEditRuntime
	mdNoteOrigBody      string
	pdfDrawerNoteRT     noteEditRuntime
	pdfPopNoteRTs       map[*pdfview.TabState]*noteEditRuntime
	mdNotePop           notepopover.State
	mdNotePopTabID      uint64
	mdNotePopAnnID      string
	mdNotePopEditingID  string
	mdNotePopEditor     *editor.State
	mdNotePopNeedFocus  bool
	mdNotePopRT         noteEditRuntime
	mdNotePopOrigBody   string
	themeSpec           themes.Spec
	sidebarHasFocus     bool
	rightDrawerHasFocus bool
	lastActiveTab       *EditorTab

	// 界面过渡动效与侧边栏拖拽调宽状态
	sidebarDragActive      bool
	sidebarDragStartW      float32
	sidebarDragAccum       float32
	sidebarWidthLive       float32
	lastRightDrawerTab     string
	rightDrawerDir         float32
	topHeaderLeftCollapsed [2]bool

	// 缓冲区编辑版本号追踪（用于可靠触发 ``` / $$ 回车建块与同步宿主，弥补 editor.View 不设置 Changed 标志的问题）
	lastObservedEditVer uint64

	// 按 Buffer + Version 缓存派生数据，避免每帧重复解析，大文档/运行期支持后台协程按版本号计算
	cachedValid         bool
	cachedBuf           *editor.Buffer
	cachedVer           uint64
	cachedHeadings      []outline.Heading
	cachedStats         stats.DocumentStats
	derivedComputing    bool
	derivedComputingBuf *editor.Buffer
	derivedComputingVer uint64

	// 图片异步加载版本号（用于通知各分屏刷新图片装饰）
	assetEpoch uint64

	// 字体、图标、原生窗口背景与系统集成缓存状态（避免每帧重复系统调用）
	lastCustomFontPath string
	loadedCustomFonts  map[string]bool
	lastIconTheme      string
	lastWinBgTheme     string
	lastVibrancySet    bool
	lastVibrancyOn     bool
	lastVibrant        bool
	lastThemeSrc       mygo.ThemeSource
	ctxMenuInstalled   bool
	ctxMenuChecked     bool
	ctxMenuChecking    bool
	pluginsLoading     bool
	asyncInit          bool
	postInitDone       bool
	pluginInitTimer    *time.Timer
	pendingLaunch      *launchPersist

	// winMu 保护 closed / Win 在后台协程（runOnUI、对话框 Parent）与 UI 线程（Attach/Detach）间的并发读写。
	winMu  sync.Mutex
	closed bool

	// extPollBusy / extRefreshBusy 分别防止后台轮询与显式刷新在磁盘缓慢时重叠执行。
	extPollBusy    atomic.Bool
	extRefreshBusy atomic.Bool
	watchedDoc     *docstore.Manager
	watchedPath    string
	stopDocWatch   context.CancelFunc

	// Hot Exit / 未保存草稿崩溃恢复备份目录与状态（单测可重定向至 t.TempDir()）。
	BackupDir          string
	draftBackupBusy    atomic.Bool
	lastDraftSig       string
	sessionBackupBusy  atomic.Bool
	sessionSaveGen     atomic.Uint64
	sessionWriteMu     sync.Mutex
	lastSessionSig     string
	lastMemReclaimUnix atomic.Int64

	// 设置滑块拖动期间仅更新内存，防抖后统一落盘。
	cfgSaveMu    sync.Mutex
	cfgSaveTimer *time.Timer

	pendingNotice *noticeMsg

	// 应用内 GitHub Releases 自更新状态
	Updater              *updater.Client
	updateMu             sync.Mutex
	updateSnap           updater.Snapshot
	updateDialogOpen     bool
	updateCancel         context.CancelFunc
	updateInitTimer      *time.Timer
	lastUpdateProgressAt time.Time

	// 单测故障注入钩子
	TestHookBeforeSidebar func()
}

type launchPersist struct {
	targetFile     string
	targetDir      string
	isExplicitFile bool
}

type noticeMsg struct {
	title string
	desc  string
	kind  string
}

// NewWindowController 装配纯 GPU 原生窗口控制器并预注册各隔离模块。
// 首屏不阻塞原则：构造阶段绝不执行目录树扫描、插件释放/扫描或注册表检测，全部按需或首帧后异步初始化。
func NewWindowController(host DocumentHost, store *config.Store, guard *safeguard.Guard) *WindowController {
	if guard == nil {
		guard = safeguard.New()
	}
	for _, mod := range []string{
		"sidebar", "outline", "livepreview", "findbar", "statusbar",
		"palette", "settings", "stats", "export", "fonts", "integration", "docstore", "themes", "plugins", "updater", "pdf", "ai",
	} {
		guard.Register(mod)
	}

	initPath := ""
	if host != nil {
		initPath = host.State().Path
	}

	plugMgr := plugins.NewManager()
	if store != nil {
		initCfg := store.Get()
		i18n.Set(string(initCfg.Language))
		plugMgr.SetDisabledList(initCfg.DisabledPlugins)
	}

	ctrl := &WindowController{
		Host:       host,
		Store:      store,
		Guard:      guard,
		BackupDir:  docstore.DefaultBackupDir(),
		SplitRatio: 50,
		Sidebar:    sidebar.New(),
		Palette:    palette.New(),
		Settings:   settingsview.New(),
		Plugins:    plugMgr,
		Updater:    updater.NewClient(version.RepoOwner, version.RepoName, version.Display()),
		updateSnap: updater.Snapshot{CurrentVersion: version.Display(), Status: updater.StatusIdle},
	}
	ctrl.readingHistory = docstore.OpenReadingHistory(ctrl.settingsPath())
	var initTab *EditorTab
	if initPath != "" && workspace.IsPDFFile(initPath) {
		if pdfTab, err := ctrl.newPDFTab(initPath); err == nil && pdfTab != nil {
			initTab = pdfTab
		}
	}
	if initTab == nil {
		initTab = ctrl.newEditorTab(host, nil, initPath)
	}
	ctrl.Panes[0] = &EditorPane{
		ID:        0,
		Tabs:      []*EditorTab{initTab},
		ActiveIdx: 0,
	}
	ctrl.syncActivePointers()
	ctrl.restoreReadingPosition(initTab)

	// 仅记录初始工作区根目录（零磁盘扫描），待窗口首帧后且侧边栏位于「文件」页签时再浅扫第 1 层
	var initRoots []string
	var libRoot string
	if store != nil {
		cfgInit := store.Get()
		libRoot = cfgInit.ActiveLibraryRoot()
		annotstore.SetLibraryRoot(libRoot)
		initRoots = cfgInit.ActiveWorkspaceRoots()
		ctrl.Sidebar.SetCollapsedProjects(cfgInit.CollapsedProjects)
		ctrl.Sidebar.ShelfCollapsed = cfgInit.ShelfCollapsed
	} else {
		annotstore.SetLibraryRoot("")
	}
	if libRoot != "" {
		ctrl.Sidebar.SetProjectRoots([]string{libRoot})
	} else if initPath != "" {
		inExisting := false
		for _, r := range initRoots {
			if isSubPath(r, initPath) {
				inExisting = true
				break
			}
		}
		if inExisting && len(initRoots) > 0 {
			ctrl.Sidebar.SetProjectRoots(initRoots)
		} else {
			ctrl.Sidebar.SetPendingRoot(filepath.Dir(initPath))
		}
	} else if len(initRoots) > 0 {
		ctrl.Sidebar.SetProjectRoots(initRoots)
	}
	return ctrl
}

// ConfigureLaunch 统一收敛命令行启动传入的文件/文件夹参数：
// 不在窗口创建前扫目录或写 settings.json，仅更新内存待加载目录与首帧可见页签状态，
// 历史记录落盘推迟到窗口显示后单次异步写入。
func (w *WindowController) ConfigureLaunch(targetFile, targetDir string, isExplicitFile bool) {
	w.asyncInit = true
	cfg := w.currentConfig()
	libRoot := cfg.ActiveLibraryRoot()
	preserveLibrary := libRoot != "" && isExplicitFile && targetFile != ""
	if targetDir != "" && !preserveLibrary {
		w.Sidebar.SetPendingRoot(targetDir)
		if !isExplicitFile && w.Store != nil {
			// 打开文件夹启动时在内存中先切至「文件」页签，避免首帧闪烁且不阻塞写盘
			w.Store.UpdateMemoryOnly(func(c *config.Config) {
				c.ShowSidebar = true
				c.SidebarTab = config.SidebarFiles
			})
		}
	}
	if targetFile != "" || targetDir != "" {
		w.pendingLaunch = &launchPersist{
			targetFile:     targetFile,
			targetDir:      targetDir,
			isExplicitFile: isExplicitFile,
		}
	}
}

// AttachWindow 绑定原生窗口并订阅配置热更新（含 settings.json 磁盘热加载）。
func (w *WindowController) AttachWindow(win *mygo.Window) {
	w.winMu.Lock()
	w.Win = win
	w.closed = false
	w.winMu.Unlock()
	w.syncWindowTitle()
	themes.SetIconImageLoadedCallback(func() {
		w.runOnUI(func() {})
	})
	if w.Store != nil {
		w.Store.OnChange(func(next config.Config) {
			annotstore.SetLibraryRoot(next.ActiveLibraryRoot())
			w.runOnUI(func() {})
		})
	}
	if win != nil {
		win.Update(func() {
			cfg := w.currentConfig()
			w.ensureAssetsLoaded(cfg)
			w.ensureWorkspaceLoaded(cfg)
			w.triggerPostFirstFrameInit(cfg)
		})
	}
}

// DetachWindow 在原生窗口关闭时解除绑定，防止后台回调操作已销毁窗口。
func (w *WindowController) DetachWindow() {
	w.watchDocument(nil)
	themes.SetIconImageLoadedCallback(nil)
	w.winMu.Lock()
	w.closed = true
	w.Win = nil
	w.winMu.Unlock()
	if w.pluginInitTimer != nil {
		w.pluginInitTimer.Stop()
		w.pluginInitTimer = nil
	}
	if w.updateInitTimer != nil {
		w.updateInitTimer.Stop()
		w.updateInitTimer = nil
	}
	w.CancelAIRun()
	w.cancelAITest()
	w.CancelUpdateDownload()
	// 退出前把滑块拖动等防抖中尚未落盘的配置立即写盘，并释放所有已打开的 PDF 引擎句柄与渲染协程
	w.flushConfigSave()
	_ = w.readingHistory.Flush()
	w.flushAllPDFOnClose()
}

// window 在锁内读取当前绑定的原生窗口，供后台协程（如对话框 Parent）安全使用。
func (w *WindowController) window() *mygo.Window {
	w.winMu.Lock()
	defer w.winMu.Unlock()
	return w.Win
}

// HandleExternalLaunch 处理命令行启动、系统右键打开或单实例二次唤起的文件/文件夹参数。
func (w *WindowController) HandleExternalLaunch(targetFile, targetDir string) {
	isExplicitFile := targetFile != "" && (targetDir == "" || strings.EqualFold(filepath.Clean(targetDir), filepath.Clean(filepath.Dir(targetFile))))
	w.HandleExternalLaunchWithMode(targetFile, targetDir, isExplicitFile)
}

// HandleExternalLaunchWithMode 根据显式文件/文件夹语义处理外部唤起参数。
func (w *WindowController) HandleExternalLaunchWithMode(targetFile, targetDir string, isExplicitFile bool) {
	cfg := w.currentConfig()
	libRoot := cfg.ActiveLibraryRoot()
	preserveLibrary := libRoot != "" && isExplicitFile && targetFile != ""
	if targetDir != "" && !preserveLibrary {
		w.loadFolderInternal(targetDir, targetFile == "")
	}
	if targetFile != "" {
		if err := w.OpenFileInPlace(targetFile); err != nil {
			w.notify("打开文件失败", err.Error(), "error")
		}
	}
	if w.Win != nil {
		w.Win.Show()
		w.Win.Focus()
	}
}

// LoadWorkspaceDir 加载指定文件夹到侧边栏文件树、记录到最近文件夹。
func (w *WindowController) LoadWorkspaceDir(dir string) {
	if dir == "" {
		return
	}
	w.loadFolderInternal(dir, true)
}

func (w *WindowController) loadFolderInternal(dir string, switchToFilesTab bool) {
	if dir == "" {
		return
	}
	abs, err := filepath.Abs(dir)
	if err == nil {
		dir = abs
	}
	w.Sidebar.SetPendingRoot(dir)
	clearedLibrary := false
	w.updateConfig(func(c *config.Config) {
		if lib := c.ActiveLibraryRoot(); lib != "" && !sameFilePathClean(dir, lib) {
			c.LibraryPath = ""
			clearedLibrary = true
		}
		c.LastWorkspace = dir
		c.AddRecentFolder(dir)
		c.ShowSidebar = true
		if switchToFilesTab {
			c.ZenMode = false
			c.SidebarTab = config.SidebarFiles
		}
	})
	if clearedLibrary {
		annotstore.SetLibraryRoot("")
	}
	cfg := w.currentConfig()
	if cfg.ShowSidebar && cfg.SidebarTab == config.SidebarFiles {
		w.loadWorkspaceRootAsync(dir)
	}
}

func sidebarScanKey(kind, root string) string {
	return kind + ":" + strings.ToLower(filepath.Clean(strings.TrimSpace(root)))
}

func (w *WindowController) nextSidebarScanGen(kind, root string) uint64 {
	if w.sidebarScanGen == nil {
		w.sidebarScanGen = make(map[string]uint64)
	}
	k := sidebarScanKey(kind, root)
	w.sidebarScanGen[k]++
	return w.sidebarScanGen[k]
}

func (w *WindowController) isCurrentSidebarScanGen(kind, root string, gen uint64) bool {
	return w.sidebarScanGen[sidebarScanKey(kind, root)] == gen
}

func (w *WindowController) completeWorkspaceRootScan(target string, cacheGen, gen uint64, idx *workspace.TreeIndex, err error) {
	if w.Sidebar.CacheGen != cacheGen || !w.isCurrentSidebarScanGen("docs", target, gen) {
		return
	}
	if strings.EqualFold(filepath.Clean(w.Sidebar.PendingRoot), filepath.Clean(target)) {
		w.Sidebar.ApplyIndex(idx, err)
	} else {
		w.Sidebar.ApplyProjectIndex(target, idx, false, err)
	}
}

func (w *WindowController) loadWorkspaceRootAsync(root string) {
	if root == "" {
		return
	}
	gen := w.nextSidebarScanGen("docs", root)
	cacheGen := w.Sidebar.CacheGen
	w.Sidebar.MarkRootLoading(root)
	if w.Win == nil {
		var idx *workspace.TreeIndex
		err := w.Guard.RunWithError("sidebar", func() error {
			var e error
			idx, e = workspace.NewShallowIndex(root)
			return e
		})
		w.Sidebar.ApplyIndex(idx, err)
		return
	}
	go func(target string) {
		var idx *workspace.TreeIndex
		err := w.Guard.RunWithError("sidebar", func() error {
			var e error
			idx, e = workspace.NewShallowIndex(target)
			return e
		})
		w.runOnUI(func() {
			w.completeWorkspaceRootScan(target, cacheGen, gen, idx, err)
		})
	}(root)
}

func (w *WindowController) loadWorkspaceSubDirAsync(dir string) {
	if dir == "" {
		return
	}
	cacheGen := w.Sidebar.CacheGen
	if w.Win == nil {
		var entries []workspace.Entry
		err := w.Guard.RunWithError("sidebar", func() error {
			var e error
			entries, e = workspace.ListDir(dir)
			return e
		})
		w.Sidebar.ApplyDirEntries(dir, entries, err)
		return
	}
	go func(target string) {
		var entries []workspace.Entry
		err := w.Guard.RunWithError("sidebar", func() error {
			var e error
			entries, e = workspace.ListDir(target)
			return e
		})
		w.runOnUI(func() {
			if w.Sidebar.CacheGen == cacheGen {
				w.Sidebar.ApplyDirEntries(target, entries, err)
			}
		})
	}(dir)
}

func (w *WindowController) ensureWorkspaceLoaded(cfg config.Config) {
	if w.asyncInit && w.Win == nil {
		// 窗口尚未创建完成前绝不扫描目录
		return
	}
	if w.Sidebar != nil && len(w.Sidebar.ProjectRoots()) == 0 {
		if lib := cfg.ActiveLibraryRoot(); lib != "" {
			w.Sidebar.SetProjectRoots([]string{lib})
		} else if roots := cfg.ActiveWorkspaceRoots(); len(roots) > 0 {
			w.Sidebar.SetProjectRoots(roots)
		}
	}
	if !cfg.ShowSidebar || cfg.SidebarTab != config.SidebarFiles {
		return
	}
	w.refreshShelfMetaAsync(false)
	if w.Sidebar != nil {
		needTrees, _ := w.Sidebar.NeedsProjectLoads(config.FileViewDocs)
		for _, root := range needTrees {
			w.loadProjectRootAsync(root, false)
		}
	}
}

func (w *WindowController) ensurePluginsLoadedAsync() {
	if w.Plugins == nil || w.Plugins.IsLoaded() || w.pluginsLoading {
		return
	}
	w.pluginsLoading = true
	if w.Win == nil {
		_ = w.Guard.Run("plugins", func() {
			_ = w.Plugins.EnsureStarterPlugins()
			_, _ = w.Plugins.Reload()
		})
		w.syncActivePluginColorPicker()
		w.pluginsLoading = false
		return
	}
	go func() {
		_ = w.Guard.Run("plugins", func() {
			_ = w.Plugins.EnsureStarterPlugins()
			_, _ = w.Plugins.Reload()
		})
		w.runOnUI(func() {
			w.syncActivePluginColorPicker()
			w.pluginsLoading = false
		})
	}()
}

func (w *WindowController) ensureContextMenuCheckedAsync() {
	if w.ctxMenuChecked || w.ctxMenuChecking {
		return
	}
	w.ctxMenuChecking = true
	if w.Win == nil {
		w.ctxMenuInstalled = integration.IsContextMenuInstalled()
		w.ctxMenuChecked = true
		w.ctxMenuChecking = false
		return
	}
	go func() {
		installed := integration.IsContextMenuInstalled()
		w.runOnUI(func() {
			w.ctxMenuInstalled = installed
			w.ctxMenuChecked = true
			w.ctxMenuChecking = false
		})
	}()
}

func (w *WindowController) triggerPostFirstFrameInit(cfg config.Config) {
	if w.postInitDone || w.Win == nil {
		return
	}
	w.postInitDone = true

	// 1. 命令行启动产生的 RecentFiles / LastWorkspace 变更延后至窗口首帧呈现后单次异步落盘
	if lp := w.pendingLaunch; lp != nil {
		w.pendingLaunch = nil
		store := w.Store
		if store != nil {
			go func(p launchPersist) {
				_ = store.Update(func(c *config.Config) {
					lib := c.ActiveLibraryRoot()
					externalFile := lib != "" && p.isExplicitFile && p.targetFile != "" && !isSubPath(lib, p.targetFile)
					if p.targetDir != "" && !externalFile {
						c.LastWorkspace = p.targetDir
						c.AddRecentFolder(p.targetDir)
						if !p.isExplicitFile {
							c.ShowSidebar = true
							c.SidebarTab = config.SidebarFiles
						}
					}
					if p.targetFile != "" {
						c.AddRecentFile(p.targetFile)
					}
				})
			}(*lp)
		}
	}

	// 2. 首帧呈现 500ms 后后台静默初始化插件系统（若用户提前打开 Ctrl+Shift+P 或设置→插件则会提前按需加载）
	if w.Plugins != nil && !w.Plugins.IsLoaded() {
		w.pluginInitTimer = time.AfterFunc(500*time.Millisecond, func() {
			w.runOnUI(func() {
				w.ensurePluginsLoadedAsync()
			})
		})
	}

	// 3. 首帧呈现 3 秒后静默检查 GitHub Releases 是否有新版本（零启动阻塞）
	if cfg.AutoCheckUpdates {
		w.updateInitTimer = time.AfterFunc(3*time.Second, func() {
			w.CheckForUpdatesAsync(true)
		})
	}

	// 4. 若用户此前已注册旧版 Windows 右键菜单，后台静默补齐 .pdf 关联与「打开方式」并刷新状态
	go func() {
		_ = w.Guard.Run("integration", func() {
			_ = integration.SyncPDFContextMenuIfInstalled()
		})
		installed := integration.IsContextMenuInstalled()
		w.runOnUI(func() {
			w.ctxMenuInstalled = installed
			w.ctxMenuChecked = true
		})
	}()
}

// OpenFolderAndFirstDoc 切换工作区文件夹，并在当前窗口原地打开目录下的 README.md 或首个文档。
func (w *WindowController) OpenFolderAndFirstDoc(dir string) {
	if dir == "" {
		return
	}
	w.resetPrimaryTabsForFolder()
	w.loadFolderInternal(dir, true)
	if first := PickFirstMarkdown(dir); first != "" {
		_ = w.openFileWithMode(0, first, false)
	}
	w.notify("已切换工作区", filepath.Base(dir), "success")
}

// PickFirstMarkdown 在目录中优先选择 README.md，其次选择首个非 PDF 文档，若仅含 PDF 则回退至首个 PDF。
func PickFirstMarkdown(dir string) string {
	entries, err := workspace.ListDir(dir)
	if err != nil {
		return ""
	}
	docFallback := ""
	pdfFallback := ""
	for _, e := range entries {
		if e.IsDir {
			continue
		}
		if strings.EqualFold(e.Name, "README.md") {
			return e.Path
		}
		if workspace.IsPDFFile(e.Path) {
			if pdfFallback == "" {
				pdfFallback = e.Path
			}
			continue
		}
		if docFallback == "" {
			docFallback = e.Path
		}
	}
	if docFallback != "" {
		return docFallback
	}
	return pdfFallback
}

// OpenFileInPlace 在当前同一窗口内打开文档（绝不弹出新编辑器窗口）：
// 同文件夹下依据设置项 SameFolderOpenMode 决定打开新标签页或原地替换当前页。
func (w *WindowController) OpenFileInPlace(path string) error {
	return w.openFileWithMode(w.ActivePane, path, false)
}

// NewDocumentInPlace 在当前活动窗格新建一份空白文档（多标签模式下自动新增标签页）。
func (w *WindowController) NewDocumentInPlace() {
	pane := w.activePane()
	if pane == nil {
		return
	}
	curTab := pane.activeTab()
	prevSnap := w.captureTabPosition(curTab)
	canReplace := w.autoSaveTabIfNeeded(curTab)

	cfg := w.currentConfig()
	if !canReplace || (curTab != nil && curTab.Host != nil && curTab.Host.State().Path != "" && cfg.SameFolderOpenMode != config.OpenModeReplace) {
		mgr := docstore.New("", "Untitled.md")
		w.bindDocManagerRefresh(mgr)
		newTab := w.newEditorTab(mgr, nil, "document.md")
		newTab.needFocus = true
		pane.Tabs = append(pane.Tabs, newTab)
		pane.ActiveIdx = len(pane.Tabs) - 1
	} else if curTab != nil && !curTab.IsPDF && curTab.Host != nil && !w.isHostShared(curTab.Host, curTab) {
		curTab.Host.NewUntitled("", "Untitled.md")
		w.replaceTabContent(curTab, "", "document.md")
		w.rememberTabPositionOnLeave(prevSnap)
	} else {
		mgr := docstore.New("", "Untitled.md")
		w.bindDocManagerRefresh(mgr)
		newTab := w.newEditorTab(mgr, nil, "document.md")
		newTab.needFocus = true
		if len(pane.Tabs) == 0 {
			pane.Tabs = []*EditorTab{newTab}
			pane.ActiveIdx = 0
		} else {
			w.closeTabPDFIfUnused(curTab)
			pane.Tabs[pane.ActiveIdx] = newTab
			w.rememberTabPositionOnLeave(prevSnap)
		}
	}
	w.syncActivePointers()
	w.syncWindowTitle()
	w.notify(i18n.T("已新建空白文档", "New Blank Document"), i18n.T("按 Ctrl+S 可保存到本地", "Press Ctrl+S to save locally"), "info")
}

func (w *WindowController) replaceEditorContent(text, fileNameOrPath string) {
	tab := w.activeTab()
	if tab == nil {
		return
	}
	w.replaceTabContent(tab, text, fileNameOrPath)
	w.syncActivePointers()
}

// ReloadFromHost 同步外部重新加载的文档内容到缓冲区。
func (w *WindowController) ReloadFromHost() {
	if w.Host == nil {
		return
	}
	w.reloadTabsForHost(w.Host)
}

// checkBufferEdited 检测主编辑器缓冲区是否因用户输入（如回车或键入）发生变化，
// 在同帧内立刻触发 ``` / $$ 回车自动建块并同步至文档宿主。
func (w *WindowController) checkBufferEdited() {
	w.checkTabBufferEdited(w.activeTab())
}

// View 是 GPU 渲染窗口的顶层声明式 UI 函数（类 VS Code 悬浮圆弧工作区卡片 + 顶部液态玻璃高斯模糊）。
func (w *WindowController) View(c *ui.Context) {
	livepreview.BeginImageFrame()
	defer w.observeVisibleTabPositions()
	cfg := w.currentConfig()
	if !cfg.UIAnimations {
		c.DisableAnimations()
	}
	i18n.Set(string(cfg.Language))

	w.ensureAssetsLoaded(cfg)
	theme, spec := ApplyTheme(c, cfg)
	w.themeSpec = spec
	wantVibrant := cfg.GlassEffect && !c.Preferences().ReduceTransparency
	if w.Win != nil && (!w.lastVibrancySet || w.lastVibrancyOn != wantVibrant) {
		w.lastVibrancySet = true
		w.lastVibrancyOn = wantVibrant
		if wantVibrant {
			w.Win.SetVibrancy(mygo.VibrancyGlass)
		} else {
			w.Win.SetVibrancy(mygo.VibrancyNone)
		}
	}
	vibrant := wantVibrant && c.Vibrancy()
	w.lastVibrant = vibrant
	if w.Win != nil {
		wantSrc := mygo.ThemeSystem
		if cfg.Theme != config.ThemeSystem || (cfg.PaperTone != "" && cfg.PaperTone != "auto") {
			if spec.Dark {
				wantSrc = mygo.ThemeDark
			} else {
				wantSrc = mygo.ThemeLight
			}
		}
		if wantSrc != w.lastThemeSrc {
			w.lastThemeSrc = wantSrc
			mygo.Theme.SetSource(wantSrc)
		}
	}
	if vibrant {
		c.Root().Background(ui.Transparent)
	} else {
		c.Root().Background(theme.Background)
	}
	winBgKey := string(cfg.Theme) + "|" + cfg.PaperTone
	if w.Win != nil && winBgKey != w.lastWinBgTheme {
		w.lastWinBgTheme = winBgKey
		_ = w.Win.SetBackgroundColor(themes.WindowBackgroundCSSWithTone(string(cfg.Theme), cfg.PaperTone))
	}

	if w.pendingNotice != nil {
		n := w.pendingNotice
		w.pendingNotice = nil
		c.AddToast(ui.Toast{Title: n.title, Description: n.desc, Type: n.kind})
	}

	w.handleShortcuts(c)
	// 先检测上一帧键盘输入导致的 Buffer 变化（让 ``` / $$ + 回车在当前帧零闪烁立刻变块！）
	w.checkVisibleBuffersEdited()
	w.syncActivePointers()
	if w.Win != nil {
		mgr, _ := w.Host.(*docstore.Manager)
		w.watchDocument(mgr)
	}
	w.refreshDerivedData(cfg)

	tb := c.TitleBar()
	w.syncVisiblePanesEditorConfig(theme, spec, cfg, tb)

	sidebarTopInset := float32(0)
	if tb.Left > 0 {
		sidebarTopInset = tb.Bottom
	}

	cardShadow := ui.RGBA(15, 23, 42, 0.06)
	if theme.Dark {
		cardShadow = ui.RGBA(0, 0, 0, 0.30)
	}

	// 无缝一体工作台（Seamless Unified Surface）：
	// 左栏、中央纸面画布、右侧批注/反链抽屉与底栏共用同一顶层无界容器，以 1px 极细发丝分割线衔接，
	// 彻底消除三卡片外框套娃、右侧抽屉直角割裂以及开关侧边栏时的 8px 位移抖动。
	showSidebar := cfg.ShowSidebar && !cfg.ZenMode
	showStatusBar := cfg.ShowStatusBar && !cfg.ZenMode
	immersivePaper := (cfg.ZenMode || !showSidebar) && w.SplitMode == SplitNone

	var centerAreaW float32
	rootCol := ui.Column(c).Fill()
	if !vibrant {
		if cfg.GlassEffect {
			rootCol.Background(spec.CanvasBg)
		} else {
			rootCol.Background(theme.Background)
		}
	}
	rootCol.Children(func() {
		w.renderConflictBanner(c)

		mainRow := ui.Row(c.Key("main-workspace-row")).Grow(1).FillWidth()
		if cfg.GlassEffect {
			mainRow.Padding(8)
		}
		mainRowW := mainRow.LayoutBounds().W
		var usedSidebarW float32
		mainRow.Children(func() {
			if cfg.GlassEffect {
				ui.Box(c.Key("window-top-drag-strip")).Absolute().Top(0).Left(0).Right(0).Height(8).DragWindow()
			}
			w.sidebarHasFocus = false
			if showSidebar {
				sidebarW := cfg.SidebarWidth
				if w.sidebarDragActive && w.sidebarWidthLive > 0 {
					sidebarW = w.sidebarWidthLive
				}
				if sidebarW < 160 {
					sidebarW = 160
				} else if sidebarW > 440 {
					sidebarW = 440
				}
				usedSidebarW = sidebarW + 6
				sbDrawer := ui.Column(c.Key("sidebar-drawer")).Width(sidebarW).FillHeight().Shrink(0).
					Clip().Transition(uianim.DrawerSlideLeft())
				if cfg.GlassEffect {
					liquidglass.ApplyAcrylicDrawer(sbDrawer, theme, vibrant, 16)
				} else {
					sbDrawer.Background(theme.Surface).BorderWidth(0, 1, 0, 0).BorderColor(theme.Border)
				}
				w.sidebarHasFocus = sbDrawer.FocusWithin()
				sbDrawer.Children(func() {
					w.Guard.RenderUI(c, "sidebar", func() {
						if w.TestHookBeforeSidebar != nil {
							w.TestHookBeforeSidebar()
						}
						w.renderSidebar(c, cfg, sidebarTopInset)
					})
				})
				sbSplitter := ui.Box(c.Key("sidebar-drawer-splitter")).KeepFocus().
					Width(6).FillHeight().Shrink(0).Cursor(ui.CursorResizeColumn).
					Label(i18n.T("拖动调整侧边栏宽度", "Drag to resize sidebar")).Tooltip(i18n.T("拖动调整侧边栏宽度（双击恢复默认）", "Drag to resize sidebar (double-click to reset)"))
				dx, _, held := sbSplitter.Dragged()
				if sbSplitter.DoubleClicked() {
					w.sidebarDragActive = false
					w.sidebarDragAccum = 0
					w.sidebarWidthLive = 244
					if w.Store != nil {
						_ = w.Store.Update(func(x *config.Config) {
							x.SidebarWidth = 244
						})
					}
				} else if held {
					if !w.sidebarDragActive {
						w.sidebarDragActive = true
						w.sidebarDragStartW = sidebarW
						w.sidebarDragAccum = 0
						w.sidebarWidthLive = sidebarW
					}
					if dx != 0 {
						w.sidebarDragAccum += dx
						nextW := w.sidebarDragStartW + w.sidebarDragAccum
						if nextW < 160 {
							nextW = 160
						} else if nextW > 440 {
							nextW = 440
						}
						w.sidebarWidthLive = nextW
						c.AnimationFrame()
					}
				} else if w.sidebarDragActive {
					finalW := w.sidebarWidthLive
					if finalW < 160 {
						finalW = 160
					} else if finalW > 440 {
						finalW = 440
					}
					w.sidebarDragActive = false
					w.sidebarDragAccum = 0
					w.sidebarWidthLive = finalW
					if w.Store != nil {
						_ = w.Store.Update(func(x *config.Config) {
							x.SidebarWidth = finalW
						})
					}
				}
				sbSplitHovered := sbSplitter.Hovered()
				sbSplitDragging := w.sidebarDragActive
				sbSplitter.Draw(func(p *ui.Painter, r ui.Rect) {
					if sbSplitDragging || sbSplitHovered {
						lineCol := theme.Accent.Alpha(0.85)
						cx := r.X + (r.W-2)*0.5
						p.Fill(ui.Rect{X: cx, Y: r.Y, W: 2, H: r.H}, lineCol, 0)
						pillH := float32(32)
						if pillH > r.H*0.5 {
							pillH = r.H * 0.5
						}
						py := r.Y + (r.H-pillH)*0.5
						p.Fill(ui.Rect{X: r.X + (r.W-4)*0.5, Y: py, W: 4, H: pillH}, theme.Accent.Alpha(0.9), 2)
					}
				})
			}
			edAreaBox := ui.Box(c.Key("main-editor-area")).Grow(1).MinWidth(0).FillHeight()
			outerPad := float32(0)
			if cfg.GlassEffect {
				outerPad = 16
				edAreaBox.Radius(16).Background(theme.Background).
					Border(1, liquidglass.HairlineBorder(theme.Dark)).
					Shadow(0, 8, 26, -4, cardShadow).Clip()
			}
			centerAreaW = edAreaBox.LayoutBounds().W
			if centerAreaW <= 0 && mainRowW > 0 {
				usedAnnW := float32(0)
				if cfg.ShowAnnotations && w.AnnotationPanelOpen && !cfg.ZenMode {
					usedAnnW = w.effectiveAnnotationPanelWidth(cfg, mainRowW) + 6
				}
				centerAreaW = mainRowW - outerPad - usedSidebarW - usedAnnW
			}
			edAreaBox.Children(func() {
				w.renderEditorArea(c, cfg, tb, cardShadow, centerAreaW)
				if cfg.GlassEffect && showStatusBar {
					w.Guard.RenderUI(c, "statusbar", func() {
						w.renderStatusBar(c, cfg, immersivePaper, centerAreaW)
					})
				}
				// 右上角悬浮查找替换浮层挂载于主编辑区内，避免覆盖右侧批注/PDF 抽屉
				if w.Finding {
					findTop := float32(48)
					if cfg.GlassEffect {
						findTop = 56
					}
					if tab := w.activeTab(); tab != nil && tab.IsPDF {
						findTop = 92
						if cfg.GlassEffect {
							findTop = 104
						}
					}
					w.Guard.RenderUI(c, "findbar", func() {
						w.renderFloatingFindReplace(c, cfg, findTop)
					})
				}
				// 点击底栏字数统计弹出的详细统计浮层挂载于主编辑区内，避开底栏与右侧抽屉
				w.Guard.RenderUI(c, "stats", func() {
					w.renderStatsPopover(c, cfg)
				})
			})

			// 右侧论文批注与反向链接知识抽屉（当 ShowAnnotations 为 false 时一键彻底隐藏；左边界支持鼠标拖拽调宽、双击重置）
			w.rightDrawerHasFocus = false
			if cfg.ShowAnnotations && w.AnnotationPanelOpen && !cfg.ZenMode {
				drawerW := w.effectiveAnnotationPanelWidth(cfg, mainRowW)
				splitter := ui.Box(c.Key("annotation-drawer-splitter")).KeepFocus().
					Width(6).FillHeight().Shrink(0).Cursor(ui.CursorResizeColumn).
					Label(i18n.T("拖动调整批注栏宽度", "Drag to resize annotation panel")).Tooltip(i18n.T("拖动调整批注栏宽度（双击恢复默认）", "Drag to resize annotation panel (double-click to reset)"))
				dx, _, held := splitter.Dragged()
				if splitter.DoubleClicked() {
					w.annDrawerDragActive = false
					w.annDrawerDragAccum = 0
					w.annDrawerWidthLive = 336
					drawerW = 336
					if w.Store != nil {
						_ = w.Store.Update(func(x *config.Config) {
							x.AnnotationPanelWidth = 336
						})
					}
				} else if held {
					if !w.annDrawerDragActive {
						w.annDrawerDragActive = true
						w.annDrawerDragStartW = drawerW
						w.annDrawerDragAccum = 0
						w.annDrawerWidthLive = drawerW
					}
					if dx != 0 {
						w.annDrawerDragAccum += dx
						nextW := w.clampAnnotationPanelWidth(w.annDrawerDragStartW-w.annDrawerDragAccum, mainRowW)
						w.annDrawerWidthLive = nextW
						drawerW = nextW
						c.AnimationFrame()
					}
				} else if w.annDrawerDragActive {
					finalW := w.clampAnnotationPanelWidth(w.annDrawerWidthLive, mainRowW)
					w.annDrawerDragActive = false
					w.annDrawerDragAccum = 0
					w.annDrawerWidthLive = finalW
					drawerW = finalW
					if w.Store != nil {
						_ = w.Store.Update(func(x *config.Config) {
							x.AnnotationPanelWidth = finalW
						})
					}
				}
				splitHovered := splitter.Hovered()
				splitDragging := w.annDrawerDragActive
				splitter.Draw(func(p *ui.Painter, r ui.Rect) {
					if !cfg.GlassEffect {
						lineCol := theme.Border
						lineW := float32(1)
						if splitDragging || splitHovered {
							lineCol = theme.Accent.Alpha(0.85)
							lineW = 2
						}
						cx := r.X + (r.W-lineW)*0.5
						p.Fill(ui.Rect{X: cx, Y: r.Y, W: lineW, H: r.H}, lineCol, 0)
					} else if splitDragging || splitHovered {
						cx := r.X + (r.W-2)*0.5
						p.Fill(ui.Rect{X: cx, Y: r.Y, W: 2, H: r.H}, theme.Accent.Alpha(0.85), 0)
					}
					if splitDragging || splitHovered {
						pillH := float32(36)
						if pillH > r.H*0.28 {
							pillH = r.H * 0.28
						}
						py := r.Y + (r.H-pillH)*0.5
						p.Fill(ui.Rect{X: r.X + (r.W-3)*0.5, Y: py, W: 3, H: pillH}, theme.Accent.Alpha(0.92), 1.5)
					}
				})
				w.renderAnnotationPanel(c, cfg, spec, EditorTheme(spec, theme), cardShadow, drawerW)
			}
		})

		if !cfg.GlassEffect && showStatusBar {
			w.Guard.RenderUI(c, "statusbar", func() {
				w.renderStatusBar(c, cfg, immersivePaper, centerAreaW)
			})
		}
	})

	// 禅模式下在右下角提供轻盈退出胶囊，防止用户迷失找不到侧边栏/底栏控制入口
	if cfg.ZenMode {
		exitPill := ui.Button(c.Key("zen-exit-pill"), i18n.T("退出禅模式 (F11)", "Exit Zen Mode (F11)")).
			Absolute().Right(18).Bottom(16).FontSize(11.5).Padding(5, 11).Radius(999).
			TextColor(theme.TextMuted)
		if cfg.GlassEffect {
			liquidglass.ApplyInteractive(c, "zen-exit-pill", exitPill, theme, liquidglass.KindCapsule, 999).TextColor(theme.Text)
		} else {
			exitPill.Background(theme.Surface.Alpha(0.92)).Border(1, theme.Border).Shadow(0, 4, 14, 0, cardShadow)
		}
		if exitPill.Hovered() {
			if !cfg.GlassEffect {
				exitPill.Background(theme.Surface)
			}
			exitPill.Border(1, theme.Accent.Alpha(0.55)).TextColor(theme.Accent)
		}
		if exitPill.Clicked() {
			w.ToggleZenMode()
		}
	}

	// 点击渲染态图片弹出的窗口内居中大图灯箱
	w.renderImageLightbox(c, cfg)

	// 工作区全局全文搜索浮层（Ctrl+Shift+F）
	w.Guard.RenderUI(c, "findbar", func() {
		w.renderWorkspaceSearchOverlay(c, cfg)
	})

	// 跨项目快速查找与阅读架快速收藏浮层（Ctrl+P）
	w.Guard.RenderUI(c, "palette", func() {
		w.renderQuickFinderOverlay(c, cfg)
	})

	w.Guard.RenderUI(c, "palette", func() {
		w.Palette.GlassEffect = cfg.GlassEffect
		w.Palette.View(c, w.paletteItems)
	})

	w.Guard.RenderUI(c, "settings", func() {
		w.renderSettingsView(c, cfg)
	})

	w.Guard.RenderUI(c, "updater", func() {
		w.renderUpdateDialog(c, cfg)
	})

	w.renderToastViewport(c, cfg, theme, cardShadow)

	// 首帧构建完毕后再触发异步目录浅扫、配置异步落盘与延迟插件初始化，严格保证首屏零阻塞
	w.ensureWorkspaceLoaded(cfg)
	w.triggerPostFirstFrameInit(cfg)

	// 大文档首帧两阶段渐进挂载：第 1 帧仅渲染纯文本视口与骨架后，立即预约第 2 帧挂载复杂块装饰与大纲/统计
	if w.advancePendingPhaseTwo() {
		c.AnimationFrame()
	}
}

func (w *WindowController) ensureAssetsLoaded(cfg config.Config) {
	if w.loadedCustomFonts == nil {
		w.loadedCustomFonts = make(map[string]bool)
	}
	registerFontOnce := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || w.loadedCustomFonts[p] {
			return
		}
		w.loadedCustomFonts[p] = true
		_ = w.Guard.RunWithError("fonts", func() error {
			_, err := fonts.RegisterLocalFont(p)
			return err
		})
	}
	if cfg.CustomFontPath != "" && cfg.CustomFontPath != w.lastCustomFontPath {
		w.lastCustomFontPath = cfg.CustomFontPath
		registerFontOnce(cfg.CustomFontPath)
	}
	for _, p := range cfg.CustomFontPaths {
		registerFontOnce(p)
	}
	if cfg.IconTheme != w.lastIconTheme {
		if w.asyncInit && w.Win == nil {
			// 窗口尚未完成挂载前推迟加载 VS Code 图标包，待 AttachWindow 后走后台协程
			return
		}
		w.lastIconTheme = cfg.IconTheme
		iconPath := cfg.IconTheme
		if iconPath == "" || iconPath == "builtin" {
			themes.ClearCustomIconTheme()
			return
		}
		applyResult := func(reqPath string, pack *themes.IconPack, missing bool) {
			if w.lastIconTheme != reqPath {
				return
			}
			if missing {
				themes.ClearCustomIconTheme()
				w.lastIconTheme = "builtin"
				w.updateConfig(func(c *config.Config) {
					if c.IconTheme == reqPath {
						c.IconTheme = "builtin"
					}
				})
				return
			}
			if pack != nil && pack.Path != "" && !strings.EqualFold(filepath.Clean(pack.Path), filepath.Clean(reqPath)) {
				w.lastIconTheme = pack.Path
				w.updateConfig(func(c *config.Config) {
					if c.IconTheme == reqPath {
						c.IconTheme = pack.Path
					}
				})
			}
		}
		loadIcon := func(p string) (*themes.IconPack, bool, error) {
			var pack *themes.IconPack
			var missing bool
			err := w.Guard.RunWithError("themes", func() error {
				var e error
				pack, e = themes.LoadVSCodeIconTheme(p)
				if errors.Is(e, os.ErrNotExist) {
					missing = true
					return nil
				}
				return e
			})
			return pack, missing, err
		}
		if w.Win == nil {
			pack, missing, err := loadIcon(iconPath)
			if err == nil {
				applyResult(iconPath, pack, missing)
			}
			return
		}
		// VS Code 图标包在后台协程加载（支持二进制缓存快速命中），加载完毕后刷新 UI 图标
		go func(p string) {
			pack, missing, err := loadIcon(p)
			if err == nil {
				w.runOnUI(func() {
					applyResult(p, pack, missing)
				})
			}
		}(iconPath)
	}
}

func (w *WindowController) handleShortcuts(c *ui.Context) {
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyP) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyP)) {
		w.Settings.Close()
		w.Palette.Toggle()
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyComma) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyComma)) {
		w.Palette.Close()
		w.Settings.Toggle()
		return
	}
	if w.Palette.Open || w.Settings.Open || w.WorkspaceSearchOpen || w.QuickFinderOpen {
		return
	}

	// Ctrl+Shift+F 工作区全局全文搜索（须在 Ctrl+F 之前判定）
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyF) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyF)) {
		w.OpenWorkspaceSearch()
		return
	}

	// Ctrl+Alt+D 将当前文档一键加入 / 移出阅读架
	if c.Shortcut(ui.Cmd|ui.Alt, ui.KeyD) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Alt, ui.KeyD)) {
		w.ToggleActiveDocReadingShelf()
		return
	}

	activeTab := w.activeTab()
	isPDFTab := activeTab != nil && activeTab.IsPDF && activeTab.PDF != nil

	// Ctrl+Alt+H 一键隐藏 / 显示全部论文高亮与批注
	if c.Shortcut(ui.Cmd|ui.Alt, ui.KeyH) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Alt, ui.KeyH)) {
		w.ToggleShowAnnotations()
		return
	}
	// Ctrl+Alt+M 对当前选中段落/公式/代码块添加高亮与富文本 Markdown 批注（仅 Markdown 标签）
	if !isPDFTab && (c.Shortcut(ui.Cmd|ui.Alt, ui.KeyM) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Alt, ui.KeyM))) {
		w.AnnotateCurrentSelectionOrParagraph(w.preferredAnnotationColor(), true)
		return
	}
	// Ctrl+Z / Ctrl+Y / Ctrl+Shift+Z 批注撤销与重做（仅当无可撤回正文或正文版本未变时接管，避免吞掉正文 Ctrl+Z）
	if !isPDFTab && w.EditingAnnotationID == "" && w.mdNotePopEditingID == "" && !w.Finding &&
		(activeTab == nil || activeTab.LiveUI == nil || !activeTab.LiveUI.HasActiveSubEditor()) {
		if w.canUndoAnnotation(activeTab) && (c.Shortcut(ui.Cmd, ui.KeyZ) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyZ))) {
			w.UndoAnnotation(activeTab)
			return
		}
		if w.canRedoAnnotation(activeTab) && (c.Shortcut(ui.Cmd, ui.KeyY) || c.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ) || (ui.Cmd != ui.Ctrl && (c.Shortcut(ui.Ctrl, ui.KeyY) || c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyZ)))) {
			w.RedoAnnotation(activeTab)
			return
		}
	}

	// Ctrl+J 呼出 / 关闭内联 AI 助手浮窗（仅 Markdown 标签）
	if !isPDFTab && (c.Shortcut(ui.Cmd, ui.KeyJ) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyJ))) {
		if w.AI.open && w.AI.target.tab == activeTab {
			w.CloseAIInline()
		} else {
			w.OpenAIInline("")
		}
		return
	}
	if w.AI.open && w.AI.target.tab == activeTab {
		return
	}

	// Ctrl+P 快速跳转工作区文档
	if c.Shortcut(ui.Cmd, ui.KeyP) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyP)) {
		w.OpenQuickOpenPalette()
		return
	}
	// Ctrl+/ 一键切换「即时渲染 ↔ 纯 Markdown 源码视图」（仅 Markdown 标签）
	if !isPDFTab && (c.Shortcut(ui.Cmd, ui.KeySlash) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeySlash))) {
		w.ToggleSourceMode()
		return
	}
	// F11 切换禅模式（避免 Ctrl+Shift+Z 与通用重做快捷键冲突导致误触隐藏全部界面栏）
	if c.Shortcut(0, ui.KeyF11) {
		w.ToggleZenMode()
		return
	}
	if !isPDFTab && (c.Shortcut(ui.Cmd, ui.KeyH) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyH))) {
		w.openFindOverlay(true)
		return
	}

	if c.Shortcut(ui.Cmd, ui.KeyR) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyR)) {
		w.OpenRecentPalette()
		return
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyT) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyT)) {
		w.OpenInsertTablePalette()
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyT) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyT)) {
		w.NewDocumentInPlace()
		return
	}
	if c.Shortcut(ui.Cmd|ui.Alt, ui.KeyN) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Alt, ui.KeyN)) {
		w.TriggerNewFolderInSidebar()
		return
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyN) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyN)) {
		w.TriggerNewFileInSidebar()
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyO) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyO)) {
		w.OpenFileDialog()
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyN) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyN)) {
		w.NewDocumentInPlace()
		return
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyL) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyL)) {
		w.ToggleSidebar()
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyBackslash) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyBackslash)) {
		w.ToggleSplitMode(SplitVertical)
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyBackslash) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyBackslash)) {
		w.ToggleSplitMode(SplitHorizontal)
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyW) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyW)) {
		w.CloseActiveTabOrSplit()
		return
	}
	if c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyTab) {
		w.PrevTab()
		return
	}
	if c.Shortcut(ui.Ctrl, ui.KeyTab) {
		w.NextTab()
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyF) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyF)) {
		w.openFindOverlay(false)
		return
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyS) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyS)) {
		if isPDFTab {
			w.SavePDFWithAnnotations(activeTab)
			return
		}
		w.SaveAsDialog()
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyS) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyS)) {
		if isPDFTab {
			w.commitPDFNoteEdit(activeTab)
			activeTab.PDF.CommitPopoverNoteEdit()
			w.savePDFSidecarAsync(activeTab.PDF.Path, activeTab.PDF.Annot, true)
			return
		}
		w.SaveCurrentOrSaveAs()
		return
	}
	if isPDFTab {
		blockPlain := w.pdfEditingAnnID != "" ||
			activeTab.PDF.IsEditingText() ||
			w.sidebarHasFocus ||
			w.rightDrawerHasFocus ||
			w.Palette.Open ||
			w.Settings.Open ||
			w.QuickFinderOpen ||
			w.Finding ||
			w.Sidebar.InlineMode != sidebar.InlineNone
		_ = w.Guard.Run("pdf", func() {
			_ = activeTab.PDF.HandleShortcuts(c, blockPlain)
		})
		return
	}
	inNonDocInput := w.EditingAnnotationID != "" ||
		w.mdNotePopEditingID != "" ||
		(w.AI.open && w.AI.target.tab == activeTab) ||
		w.rightDrawerHasFocus ||
		w.sidebarHasFocus ||
		w.Palette.Open ||
		w.Settings.Open ||
		w.QuickFinderOpen ||
		w.Finding ||
		w.Sidebar.InlineMode != sidebar.InlineNone
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyE) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyE)) {
		w.ExportHTMLDialog()
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyD) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyD)) {
		w.ExportPDFDialog()
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyI) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyI)) {
		w.InsertLocalImageDialog()
	}
	if !inNonDocInput && (c.Shortcut(ui.Cmd|ui.Alt, ui.KeyC) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Alt, ui.KeyC))) {
		w.openCaretTextColorPicker(activeTab)
		return
	}
	if !inNonDocInput && (c.Shortcut(ui.Cmd|ui.Shift|ui.Alt, ui.KeyC) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift|ui.Alt, ui.KeyC))) {
		w.applyTypingTextColor(activeTab, w.lastUsedTextColor())
		return
	}
	if !inNonDocInput && (c.Shortcut(ui.Cmd|ui.Shift, ui.KeyV) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyV))) {
		w.PasteClipboardImage()
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyM) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyM)) {
		w.InsertMathBlock()
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyK) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyK)) {
		w.InsertCodeBlock()
	}
	// Markdown 快捷排版快捷键（Typora 标准体验）
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyU) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyU)) {
		w.ToggleCurrentLinePrefix("- ")
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyO) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyO)) {
		w.ToggleCurrentLinePrefix("1. ")
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyC) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyC)) {
		w.ToggleCurrentLinePrefix("- [ ] ")
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyQ) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyQ)) {
		w.ToggleCurrentLinePrefix("> ")
	}
	if !inNonDocInput && (c.Shortcut(ui.Cmd|ui.Shift, ui.KeyX) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyX))) {
		w.toggleInlineFormat(activeTab, "~~")
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyH) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyH)) {
		w.InsertHorizontalRule()
	}
	// Ctrl+1 ~ Ctrl+6 切换 H1~H6 标题，Ctrl+0 清除标题恢复正文
	for lvl, key := range []ui.Key{ui.Key0, ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6} {
		if c.Shortcut(ui.Cmd, key) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, key)) {
			w.SetCurrentLineHeading(lvl)
			return
		}
	}
	if c.Shortcut(ui.Cmd, ui.KeyEqual) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyEqual)) {
		w.updateConfig(func(c *config.Config) { c.FontSize++ })
	}
	if c.Shortcut(ui.Cmd, ui.KeyMinus) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyMinus)) {
		w.updateConfig(func(c *config.Config) { c.FontSize-- })
	}
	if !inNonDocInput && (c.Shortcut(ui.Cmd, ui.KeyB) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyB))) {
		w.toggleInlineFormat(activeTab, "**")
	}
	if !inNonDocInput && (c.Shortcut(ui.Cmd, ui.KeyI) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyI))) {
		w.toggleInlineFormat(activeTab, "*")
	}
	if !inNonDocInput && (c.Shortcut(ui.Cmd, ui.KeyE) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyE))) {
		w.toggleInlineFormat(activeTab, "`")
	}
	if c.Shortcut(ui.Cmd, ui.KeyK) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyK)) {
		w.wrapSelection("[", "](https://)", "链接文字")
	}
}

// tryAutoCreateBlockOnEnter 监听用户键入 ```lang / ~~~lang 或 $$ 后按回车，
// 立刻自动补全闭合标记并无缝进入渲染好的 Typedown 代码块 / Notion 数学公式编辑器！
func (w *WindowController) tryAutoCreateBlockOnEnter() {
	w.tryAutoCreateBlockOnEnterForTab(w.activeTab())
}

func (w *WindowController) tryAutoCreateBlockOnEnterForTab(tab *EditorTab) {
	if tab == nil || tab.LiveUI == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}
	b := tab.Editor.Buffer
	pos := tab.Editor.CursorPos()
	if pos.Line <= 0 {
		return
	}
	curLineRaw := strings.TrimRight(b.Line(pos.Line), "\r")
	if strings.TrimSpace(curLineRaw) != "" || pos.Col != len(curLineRaw) {
		return
	}
	prevIdx := pos.Line - 1
	prevLine := strings.TrimSpace(strings.TrimRight(b.Line(prevIdx), "\r"))

	// 1. 输入 ``` / ````markdown / ~~~python 后回车 -> 原样保留围栏符号与长度（支持 4+ 反引号嵌套围栏）
	if marker, fenceLen, lang, isFence := livepreview.FencePrefix(prevLine); isFence && !isInsideUnclosedFenceBefore(b, prevIdx, w.currentConfig().TabWidth) {
		fence := strings.Repeat(string(marker), fenceLen)
		lineStart := b.Offset(editor.Pos{Line: pos.Line, Col: 0})
		lineEnd := b.Offset(editor.Pos{Line: pos.Line, Col: len(curLineRaw)})
		b.Edit(editor.Edit{Start: lineStart, End: lineEnd, Text: "\n" + fence + "\n"})
		// 将主编辑器光标置于代码块下方，立刻触发渲染卡片并聚焦内嵌语法高亮编辑器
		afterLine := pos.Line + 2
		if afterLine >= b.LineCount() {
			afterLine = b.LineCount() - 1
		}
		afterOff := b.Offset(editor.Pos{Line: afterLine, Col: 0})
		tab.Editor.Select(afterOff, afterOff)
		tab.LiveUI.OpenCodeEditor(prevIdx, lang, "")
		return
	}

	// 2. 输入 $$ 后回车 -> 自动生成 Notion 数学公式块并弹出下方实时编辑浮层
	if prevLine == "$$" && !isInsideUnclosedMathBefore(b, prevIdx) {
		lineStart := b.Offset(editor.Pos{Line: pos.Line, Col: 0})
		lineEnd := b.Offset(editor.Pos{Line: pos.Line, Col: len(curLineRaw)})
		b.Edit(editor.Edit{Start: lineStart, End: lineEnd, Text: "\n$$\n"})
		afterLine := pos.Line + 2
		if afterLine >= b.LineCount() {
			afterLine = b.LineCount() - 1
		}
		afterOff := b.Offset(editor.Pos{Line: afterLine, Col: 0})
		tab.Editor.Select(afterOff, afterOff)
		tab.LiveUI.OpenMathEditor(prevIdx, "")
		return
	}
}

// isInsideUnclosedFenceBefore 按 CommonMark 规范扫描 0..lineIdx-1，正确追踪 ``` / ```` / ~~~ / ~~~~ 与列表内围栏状态。
func isInsideUnclosedFenceBefore(b *editor.Buffer, lineIdx, tabWidth int) bool {
	if tabWidth <= 0 {
		tabWidth = 4
	}
	fs := fenceState{openLine: -1, containerCol: -1}
	for i := 0; i < lineIdx && i < b.LineCount(); i++ {
		fs.step(i, b.Line(i), tabWidth)
	}
	if fs.minLen == 0 {
		return false
	}
	if fs.containerCol >= 0 && lineIdx < b.LineCount() {
		line := b.Line(lineIdx)
		if strings.TrimSpace(line) != "" && lineIndentColumns(line, tabWidth) < fs.containerCol {
			return false
		}
	}
	return true
}

func isInsideUnclosedMathBefore(b *editor.Buffer, lineIdx int) bool {
	open := false
	for i := 0; i < lineIdx; i++ {
		t := strings.TrimSpace(strings.TrimRight(b.Line(i), "\r"))
		if t == "$$" {
			open = !open
		}
	}
	return open
}

func (w *WindowController) wrapSelection(prefix, suffix, placeholder string) {
	if w.Editor == nil || w.Editor.Buffer == nil {
		return
	}
	w.escapeReplacedBlockForEdit(w.activeTab(), "")
	sels := w.Editor.Selections()
	if len(sels) == 0 {
		return
	}
	s := sels[0]
	start, end := s.Start(), s.End()
	inner := placeholder
	if end > start {
		inner = w.Editor.Buffer.Slice(start, end)
	}
	replacement := prefix + inner + suffix
	w.Editor.Buffer.Edit(editor.Edit{Start: start, End: end, Text: replacement})
	w.Editor.Select(start+len(prefix), start+len(prefix)+len(inner))
	w.syncBufferToHost()
}

func (w *WindowController) insertBlockSnippet(snippet string, selectInsideOffset int) {
	w.insertBlockSnippetCore(w.activeTab(), snippet, selectInsideOffset, false)
}

// YAML 的闭合分隔线可能被 Markdown 解析器当作 Setext 标题下划线。
// 与正文共用属性区识别规则，并保留原始行号和字节偏移。
func bodyHeadings(buf *editor.Buffer, headings []outline.Heading) []outline.Heading {
	if _, end, ok := livepreview.ParseFrontmatter(buf); ok {
		for len(headings) > 0 && headings[0].Line <= end {
			headings = headings[1:]
		}
	}
	return headings
}

func (w *WindowController) refreshDerivedData(cfg config.Config) {
	if w.Editor == nil || w.Editor.Buffer == nil {
		return
	}
	buf := w.Editor.Buffer
	ver := buf.Version()
	if w.cachedValid && w.cachedBuf == buf && ver == w.cachedVer {
		return
	}
	// 切换了不同标签页缓冲区时先清空旧文档大纲，避免短暂残留上一篇文档的标题
	if w.cachedBuf != buf {
		w.cachedHeadings = nil
		w.cachedStats = stats.DocumentStats{}
	}

	// 大文档第 1 帧（Two-Phase First Frame 阶段 1）：跳过全文字符串拷贝与大纲/字数扫描，延后至第 2 帧后台计算
	if tab := w.activeTab(); tab != nil && !tab.complexMounted {
		return
	}

	// 真实窗口运行期：将 outline.Extract / stats.Analyze 放入后台协程按 (Buffer, Version) 计算，彻底避免大文件阻塞 UI 帧
	if w.Win != nil {
		if w.derivedComputing && w.derivedComputingBuf == buf && w.derivedComputingVer == ver {
			return
		}
		src := buf.String()
		w.derivedComputing = true
		w.derivedComputingBuf = buf
		w.derivedComputingVer = ver
		wantOutline := cfg.EnableOutline
		wantStats := cfg.EnableStats

		go func(targetBuf *editor.Buffer, targetVer uint64, text string) {
			var headings []outline.Heading
			hasHeadings := false
			if wantOutline && w.Guard.IsHealthy("outline") {
				if h, err := safeguard.RunWithFallback(w.Guard, "outline", nil, func() []outline.Heading {
					return outline.Extract(text)
				}); err == nil {
					headings = h
					hasHeadings = true
				}
			}
			var st stats.DocumentStats
			hasStats := false
			if wantStats && w.Guard.IsHealthy("stats") {
				if s, err := safeguard.RunWithFallback(w.Guard, "stats", stats.DocumentStats{}, func() stats.DocumentStats {
					return stats.Analyze(text)
				}); err == nil {
					st = s
					hasStats = true
				}
			}
			w.runOnUI(func() {
				if w.derivedComputingBuf == targetBuf && w.derivedComputingVer == targetVer {
					w.derivedComputing = false
				}
				if w.Editor != nil && w.Editor.Buffer == targetBuf && targetBuf.Version() == targetVer {
					if hasHeadings {
						w.cachedHeadings = bodyHeadings(targetBuf, headings)
					}
					if hasStats {
						w.cachedStats = st
					}
					w.cachedBuf = targetBuf
					w.cachedVer = targetVer
					w.cachedValid = true
				}
			})
		}(buf, ver, src)
		return
	}

	src := buf.String()
	if cfg.EnableOutline && w.Guard.IsHealthy("outline") {
		headings, _ := safeguard.RunWithFallback(w.Guard, "outline", w.cachedHeadings, func() []outline.Heading {
			return outline.Extract(src)
		})
		w.cachedHeadings = bodyHeadings(buf, headings)
	}
	if cfg.EnableStats && w.Guard.IsHealthy("stats") {
		st, _ := safeguard.RunWithFallback(w.Guard, "stats", w.cachedStats, func() stats.DocumentStats {
			return stats.Analyze(src)
		})
		w.cachedStats = st
	}
	w.cachedBuf = buf
	w.cachedVer = ver
	w.cachedValid = true
}

func (w *WindowController) renderConflictBanner(c *ui.Context) {
	host := w.Host
	if host == nil || !host.State().Conflict {
		return
	}
	t := c.Theme()
	ui.Row(c.Key("conflict-bar")).FillWidth().Padding(8, 16).Gap(8).AlignItems(ui.Center).
		Background(t.Warning.Alpha(0.15)).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).
		Clip().Transition(uianim.Collapse()).Children(func() {
		ui.Text(c, i18n.T("本地和磁盘改动有重叠，已暂停自动保存。另存为可保留两个版本。", "Edits overlap. Auto-save is paused. Use Save As to keep both versions.")).FontSize(t.FontSize).Grow(1)
		if ui.Button(c.Key("btn-conflict-save-as"), i18n.T("另存为…", "Save As…")).Padding(4, 12).Radius(8).Clicked() {
			w.SaveAsDialog()
		}
		if ui.Button(c.Key("btn-revert"), i18n.T("恢复磁盘版本", "Revert to Disk")).Padding(4, 12).Radius(8).Clicked() {
			go func() {
				if err := host.Revert(); err == nil {
					w.runOnUI(func() {
						w.reloadTabsForHost(host)
						w.notify(i18n.T("已恢复磁盘版本", "Reverted to Disk"), "", "success")
					})
				} else {
					w.runOnUI(func() { w.notify(i18n.T("恢复失败", "Reload Failed"), err.Error(), "error") })
				}
			}()
		}
		if ui.PrimaryButton(c.Key("btn-save-anyway"), i18n.T("覆盖保存", "Overwrite")).Padding(4, 12).Radius(8).Clicked() {
			go func() {
				if err := host.SaveAnyway(); err == nil {
					w.runOnUI(func() { w.notify(i18n.T("已覆盖保存", "Overwritten"), "", "success") })
				} else {
					w.runOnUI(func() { w.notify(i18n.T("保存失败", "Save Failed"), err.Error(), "error") })
				}
			}()
		}
	})
}

func (w *WindowController) renderSidebar(c *ui.Context, cfg config.Config, topInset float32) {
	activePath := ""
	if w.Host != nil {
		activePath = w.Host.State().Path
	}
	totalLines := 1
	if w.Editor != nil && w.Editor.Buffer != nil {
		totalLines = w.Editor.Buffer.LineCount()
	}
	wsRoots := w.activeWorkspaceRoots(cfg)
	unhealthy := w.Guard.UnhealthyCount()
	showUpd, updSnap := w.shouldShowUpdatePill(cfg)
	settingsBadgeKind := ""
	settingsTip := i18n.T("设置 (Ctrl+,)", "Settings (Ctrl+,)")
	if unhealthy > 0 {
		settingsBadgeKind = "danger"
		settingsTip = i18n.Tf("设置 (Ctrl+,) · %d 个模块降级", "Settings (Ctrl+,) · %d degraded", unhealthy)
	} else if showUpd {
		settingsBadgeKind = "accent"
		if updSnap.Release != nil {
			settingsTip = i18n.Tf("设置 (Ctrl+,) · 发现新版 %s", "Settings (Ctrl+,) · Update %s available", updSnap.Release.Version)
		} else {
			settingsTip = i18n.T("设置 (Ctrl+,) · 更新进行中", "Settings (Ctrl+,) · Updating")
		}
	}
	props := sidebar.Props{
		GlassMode:         cfg.GlassEffect,
		SettingsOpen:      w.Settings.Open,
		SettingsBadgeKind: settingsBadgeKind,
		SettingsTooltip:   settingsTip,
		OnOpenSettings: func() {
			w.Palette.Close()
			if !w.Settings.Open && w.Guard.UnhealthyCount() > 0 {
				w.Settings.OpenTab(settingsview.TabHealth)
				return
			}
			if !w.Settings.Open {
				if hasUpd, _ := w.shouldShowUpdatePill(w.currentConfig()); hasUpd {
					w.Settings.OpenTab(settingsview.TabSystem)
					return
				}
			}
			w.Settings.Toggle()
		},
		ActiveTab:         cfg.SidebarTab,
		Headings:          w.cachedHeadings,
		ShowOutlineLevels: cfg.ShowOutlineLevels,
		OnShowOutlineLevels: func(show bool) {
			w.updateConfig(func(x *config.Config) { x.ShowOutlineLevels = show })
		},
		TotalLines:            totalLines,
		ActivePath:            activePath,
		OutlineOn:             cfg.EnableOutline,
		UIFontSize:            float32(cfg.UIFontSize),
		TopInset:              topInset,
		RecentFolders:         cfg.RecentFolders,
		WorkspaceName:         w.activeWorkspaceName(cfg),
		WorkspaceRoots:        wsRoots,
		FileViewMode:          cfg.FileViewMode,
		ReadingShelf:          cfg.ReadingShelf,
		OnChangeTab:           w.SetSidebarTab,
		OnJumpHeading:         w.JumpToLine,
		OnOpenFolder:          w.OpenOrCreateLibraryDialog,
		OnAddProjectFolder:    w.AddProjectFolderDialog,
		OnRemoveProjectFolder: w.RemoveProjectFolder,
		OnImportFiles:         w.ImportFilesDialog,
		OnImportFolder:        w.ImportFolderDialog,
		OnImportPaths: func(paths []string, targetDir string) {
			w.ImportPathsToLibrary(paths, targetDir, false)
		},
		OnInitDefaultLibrary: w.InitDefaultLibrary,
		OnOpenWorkspaces:     w.OpenWorkspacePalette,
		OnOpenRecentFolder:   w.OpenFolderAndFirstDoc,
		OnOpenRecents:        w.OpenRecentPalette,
		OnChangeFileViewMode: w.SetFileViewMode,
		OnRefreshDir:         w.RefreshWorkspace,
		OnLoadDir:            w.loadWorkspaceSubDirAsync,
		OnLoadProjectDir:     w.loadProjectSubDirAsync,
		OnOpenFile:           w.openFileFromTree,
		OnToggleShelf:        w.ToggleReadingShelf,
		OnAddToShelfGroup:    w.AddToReadingShelf,
		OnSetShelfGroup:      w.SetReadingShelfGroup,
		OnMoveShelfItem:      w.MoveReadingShelfItem,
		OnResetShelfProgress: w.ResetReadingProgress,
		OnCollapsedProjectsChange: func(collapsed []string) {
			w.updateConfig(func(c *config.Config) {
				c.CollapsedProjects = collapsed
			})
		},
		OnShelfCollapsedChange: func(collapsed bool) {
			w.updateConfig(func(c *config.Config) {
				c.ShelfCollapsed = collapsed
			})
		},
		OnCopyPath:        w.copyTextToClipboard,
		OnOpenQuickFinder: w.OpenQuickOpenPalette,
		OnOpenInNewTab: func(path string) {
			if err := w.OpenFileInNewTab(path); err != nil {
				w.notify(i18n.T("打开文件失败", "Failed to Open File"), err.Error(), "error")
			}
		},
		OnOpenSplitHorizontal: func(path string) {
			if err := w.OpenFileInSplit(path, SplitHorizontal); err != nil {
				w.notify(i18n.T("分屏打开文件失败", "Failed to Open in Split"), err.Error(), "error")
			}
		},
		OnOpenSplitVertical: func(path string) {
			if err := w.OpenFileInSplit(path, SplitVertical); err != nil {
				w.notify(i18n.T("分屏打开文件失败", "Failed to Open in Split"), err.Error(), "error")
			}
		},
		OnCreateFile: func(dir, name string) {
			_ = w.CreateFileInWorkspace(dir, name)
		},
		OnCreateFolder: func(dir, name string) {
			_ = w.CreateFolderInWorkspace(dir, name)
		},
		OnRenamePath: func(oldPath, newName string) {
			_ = w.RenamePathInWorkspace(oldPath, newName)
		},
		OnMovePath: func(srcPath, targetDir string) {
			_ = w.MovePathInWorkspace(srcPath, targetDir)
		},
		OnDeletePath:  w.ConfirmDeletePathInWorkspace,
		OnRevealPath:  w.revealPath,
		OnOpenDefault: w.openWithDefaultApp,
	}

	if tab := w.activeTab(); tab != nil && !tab.IsPDF && tab.Editor != nil && tab.Editor.Buffer != nil {
		props.Outline = &tab.outlineState
		props.CurrentLine = tab.outlineLine()
	}
	if tab := w.activeTab(); tab != nil && tab.IsPDF && tab.PDF != nil {
		ts := tab.PDF
		props.IsPDF = true
		props.PDFPageCount = ts.PageCount()
		props.PDFCurrentPage = ts.ActivePageIdx
		props.PDFPaperDark = ts.PaperFilter == pdfannot.PaperDarkPaper
		props.PDFBookmarks = ts.Bookmarks

		if cfg.ShowSidebar && cfg.SidebarTab == config.SidebarOutline {
			annCounts := make(map[string]int, len(ts.Annot.Items))
			for _, it := range ts.Annot.Items {
				if it.Type == pdfannot.AnnInk && strings.TrimSpace(it.Body) == "" {
					continue
				}
				annCounts[it.PageUID]++
			}
			thumbs := make([]sidebar.PDFThumbInfo, len(ts.Annot.PageEdits))
			for i, op := range ts.Annot.PageEdits {
				thumbs[i] = sidebar.PDFThumbInfo{
					PageIndex:  i,
					PageNum:    i + 1,
					AnnCount:   annCounts[op.PageUID],
					Rotation:   op.Rotation,
					IsNotePage: op.SourcePage < 0,
				}
			}
			props.PDFThumbs = thumbs
		}
		props.OnRenderPDFThumb = ts.RenderThumbnailImage
		props.OnPDFMapSourcePage = ts.LogicalIndexOfSourcePage
		props.OnPDFJumpPage = ts.JumpToPage
		props.OnPDFRotatePage = ts.RotatePage
		props.OnPDFInsertNotePage = func(afterIdx int) { ts.InsertNotePageAfter(afterIdx) }
		props.OnPDFDeletePage = func(idx int) { ts.DeleteNotePage(idx) }
	}

	w.Sidebar.View(c, props)
}

func (w *WindowController) renderStatusBar(c *ui.Context, cfg config.Config, immersivePaper bool, centerAreaW float32) {
	t := c.Theme()
	fs := float32(cfg.UIFontSize) - 1
	if fs < 10.5 {
		fs = 10.5
	}
	iconSz := max(float32(17), fs+5)
	textSz := max(float32(12.5), fs+1)

	availW := centerAreaW - 24
	if !cfg.GlassEffect || centerAreaW <= 0 {
		availW = 900
	}
	ultraNarrow := cfg.GlassEffect && availW < 420

	activeTab := w.activeTab()
	isPDF := activeTab != nil && activeTab.IsPDF && activeTab.PDF != nil

	hoverFill := t.Border.Alpha(0.32)
	if cfg.GlassEffect {
		hoverFill = liquidglass.FillSubtle(t.Dark)
	}

	ghostIconBtn := func(key, tip string, svg *ui.SVG, active bool, activeCol, activeBg ui.Color) ui.Element {
		btn := ui.Box(c.Key(key)).Role(ui.RoleButton).KeepFocus().Shrink(0).
			Size(34, 34).Radius(9).Center().Cursor(ui.CursorPointer).
			Label(tip).Tooltip(tip).Background(ui.Transparent)
		icCol := t.TextMuted.Alpha(0.68)
		if active {
			icCol = activeCol
			if activeBg.A > 0 {
				btn.Background(activeBg)
			}
		} else if btn.Hovered() {
			btn.Background(hoverFill)
			icCol = t.Text
		}
		btn.Children(func() {
			ui.Icon(c, svg).FontSize(iconSz).TextColor(icCol)
		})
		return btn
	}

	renderLeftControls := func() {
		sideBtn := ghostIconBtn(
			"sb-sidebar",
			i18n.T("切换侧边栏 (Ctrl+Shift+L)", "Toggle Sidebar (Ctrl+Shift+L)"),
			icons.Sidebar,
			cfg.ShowSidebar,
			t.Text.Alpha(0.88),
			ui.Transparent,
		)
		if sideBtn.Clicked() {
			w.ToggleSidebar()
		}

		if !isPDF {
			srcMode := !cfg.EnableLivePreview
			srcBtn := ghostIconBtn(
				"sb-source-mode",
				i18n.T("源码视图 (Ctrl+/)", "Source View (Ctrl+/)"),
				icons.CodeSource,
				srcMode,
				t.Accent,
				t.Accent.Alpha(0.13),
			)
			if srcBtn.Clicked() {
				w.ToggleSourceMode()
			}
		}
	}

	renderRightControls := func() {
		noteCount := 0
		if isPDF {
			pgLabel := fmt.Sprintf("%d/%d", activeTab.PDF.ActivePageIdx+1, max(1, activeTab.PDF.PageCount()))
			pgBtn := ui.Row(c.Key("sb-pdf-page")).Role(ui.RoleButton).KeepFocus().Shrink(0).
				Height(30).Padding(0, 8).Radius(7).AlignItems(ui.Center).Cursor(ui.CursorPointer).
				Label(pgLabel).Tooltip(i18n.T("点击跳转至下一页", "Click for next page"))
			pgCol := t.TextMuted.Alpha(0.72)
			if pgBtn.Hovered() {
				pgBtn.Background(hoverFill)
				pgCol = t.Text
			}
			pgBtn.Children(func() {
				ui.Text(c, pgLabel).FontSize(textSz).FontFeatures("tnum").TextColor(pgCol).SingleLine()
			})
			if pgBtn.Clicked() && activeTab.PDF.PageCount() > 0 {
				activeTab.PDF.JumpToPage((activeTab.PDF.ActivePageIdx + 1) % activeTab.PDF.PageCount())
			}

			if !ultraNarrow {
				ui.Text(c, fmt.Sprintf("%d%%", int(activeTab.PDF.Zoom*100+0.5))).
					FontSize(textSz).FontFeatures("tnum").TextColor(t.TextMuted.Alpha(0.70)).Padding(0, 3).SingleLine()
			}
			noteCount = pdfMeaningfulNoteCount(activeTab.PDF.Annot.Items)
		} else if activeTab != nil {
			noteCount = len(activeTab.Notes)
		}

		if !cfg.ShowAnnotations {
			hideAnnBtn := ghostIconBtn(
				"sb-ann-hide",
				i18n.T("当前已隐藏批注 — 点击恢复显示 (Ctrl+Alt+H)", "Annotations hidden — click to show (Ctrl+Alt+H)"),
				icons.EyeOff,
				true,
				t.Warning,
				t.Warning.Alpha(0.12),
			)
			if hideAnnBtn.Clicked() {
				w.ToggleShowAnnotations()
			}
		}

		annTip := i18n.T("打开 / 收起批注栏", "Toggle Annotations Panel")
		annBtn := ui.Row(c.Key("sb-ann-panel")).Role(ui.RoleButton).KeepFocus().Shrink(0).
			Height(34).MinWidth(34).Padding(0, 8).Gap(4).Radius(9).
			Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorPointer).
			Label(annTip).Tooltip(annTip).Background(ui.Transparent)
		annCol := t.TextMuted.Alpha(0.72)
		if cfg.ShowAnnotations && w.AnnotationPanelOpen {
			annBtn.Background(t.Accent.Alpha(0.12))
			annCol = t.Accent
		} else if annBtn.Hovered() {
			annBtn.Background(hoverFill)
			annCol = t.Text
		}
		annBtn.Children(func() {
			ui.Icon(c, icons.Comment).FontSize(iconSz).TextColor(annCol)
			if noteCount > 0 {
				ui.Text(c, fmt.Sprintf("%d", noteCount)).FontSize(max(float32(12), fs+0.5)).FontFeatures("tnum").TextColor(annCol).SingleLine()
			}
		})
		if annBtn.Clicked() {
			w.ToggleAnnotationPanel()
		}
	}

	if cfg.GlassEffect {
		ui.Row(c.Key("bottom-statusbar")).Absolute().Left(12).Right(12).Bottom(10).
			AlignItems(ui.Center).PassThrough().Children(func() {
			ui.Row(c.Key("sb-glass-left")).Height(36).Gap(4).AlignItems(ui.Center).Shrink(0).Children(renderLeftControls)
			ui.Spacer(c).MinWidth(8).PassThrough()
			ui.Row(c.Key("sb-glass-right")).Height(36).Gap(4).AlignItems(ui.Center).Shrink(0).Children(renderRightControls)
		})
		return
	}

	barH := float32(38)
	barBg := t.Surface
	if immersivePaper {
		barBg = t.Background
	}
	bar := ui.Row(c.Key("bottom-statusbar")).Height(barH).FillWidth().Shrink(0).Padding(0, 8).Gap(3).AlignItems(ui.Center).
		Background(barBg).BorderWidth(1, 0, 0, 0).BorderColor(t.Border.Alpha(0.55))
	bar.Children(func() {
		renderLeftControls()
		ui.Box(c).Grow(1)
		renderRightControls()
	})
}

func (w *WindowController) renderToastViewport(c *ui.Context, cfg config.Config, theme *ui.Theme, cardShadow ui.Color) {
	bottomOffset := float32(42)
	if cfg.GlassEffect {
		bottomOffset = 56
	}
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		viewport.Bottom(bottomOffset).AlignItems(ui.Center).Gap(8)
		for _, ts := range toasts {
			p := ui.ToastBase(c, ts)
			dotCol := theme.Accent
			switch ts.Type {
			case "error":
				dotCol = theme.Danger
			case "success":
				dotCol = theme.Success
			case "warning":
				dotCol = theme.Warning
			}
			root := p.Root.Row().AlignItems(ui.Center).Gap(10).Padding(10, 14).MaxWidth(520).TextColor(theme.Text)
			if cfg.GlassEffect {
				liquidglass.Apply(root, theme, liquidglass.KindStrong, 14)
			} else {
				root.Radius(10).
					Background(theme.Surface).
					Border(1, theme.Border).
					Shadow(0, 6, 20, 0, cardShadow)
			}
			root.Children(func() {
				ui.Box(c).Size(7, 7).Radius(4).Background(dotCol).Shrink(0)
				ui.Column(c).Shrink(1).Gap(2).Children(func() {
					ui.Text(c, ts.Title).FontSize(12.5).Bold()
					if ts.Description != "" {
						ui.Text(c, ts.Description).FontSize(11.5).TextColor(theme.TextMuted)
					}
				})
				if ts.Action != "" {
					p.ActionButton().Padding(4, 10).Radius(999).Background(theme.Accent.Alpha(0.14)).TextColor(theme.Accent).
						Children(func() {
							ui.Text(c, ts.Action).FontSize(11.5).Bold()
						})
				}
				p.CloseButton().Label(i18n.T("关闭通知", "Close notification")).Size(22, 22).Radius(999).Center().
					TextColor(theme.TextMuted).Children(func() {
					ui.Icon(c, icons.Close).FontSize(12)
				})
			})
		}
	})
}

func (w *WindowController) renderSettingsView(c *ui.Context, cfg config.Config) {
	if !w.Settings.Open {
		return
	}
	// 打开设置页时按需异步检测右键菜单注册表状态，切至插件页签时按需加载插件
	w.ensureContextMenuCheckedAsync()
	if w.Settings.ActiveTab == settingsview.TabPlugins {
		w.ensurePluginsLoadedAsync()
	}

	var plugList []plugins.Plugin
	plugDir := plugins.DefaultPluginsDir()
	if w.Plugins != nil {
		plugList = w.Plugins.List()
		plugDir = w.Plugins.PrimaryDir()
	}
	aiConn := w.AI.connSnapshot()
	w.Settings.View(c, settingsview.Props{
		Config:               cfg,
		SettingsPath:         w.settingsPath(),
		PluginsDir:           plugDir,
		Plugins:              plugList,
		PluginsLoading:       w.pluginsLoading,
		ContextMenuInstalled: w.ctxMenuInstalled,
		Health:               w.Guard.Snapshot(),
		UpdateSnapshot:       w.UpdateSnapshot(),
		AITesting:            aiConn.Testing,
		AIStatusMessage:      aiConn.Message,
		AIStatusOK:           aiConn.OK,
		AIDiscoveredModels:   aiConn.Models,
		OnTestAIConnection:   w.TestAIConnectionAsync,
		OnRequestUI:          w.requestUI,
		OnUpdateConfig:       w.updateConfig,
		OnUpdateConfigLive:   w.updateConfigLive,
		OnCheckUpdates:       func() { w.CheckForUpdatesAsync(false) },
		OnInstallUpdate:      w.StartUpdateInstall,
		OnCancelUpdate:       w.CancelUpdateDownload,
		OnOpenUpdateDialog:   w.OpenUpdateDialog,
		OnOpenReleasesPage:   w.OpenReleasesPage,
		OnResetConfig: func() {
			if w.Store != nil {
				_ = w.Store.Reset()
				themes.ClearCustomIconTheme()
				w.notify(i18n.T("已恢复默认配置", "Defaults Restored"), i18n.T("所有设置已重置为 Typora 默认值", "All settings have been reset to defaults"), "success")
			}
		},
		OnOpenSettingsJSON:      w.OpenSettingsJSON,
		OnImportLocalFont:       w.ImportLocalFontDialog,
		OnImportVSCodeTheme:     w.ImportVSCodeThemeDialog,
		OnScanVSCodeThemes:      w.OpenScanVSCodeThemesPalette,
		OnImportIconTheme:       w.ImportVSCodeIconThemeDialog,
		OnResetIconTheme:        w.ResetIconTheme,
		OnInstallContextMenu:    w.installContextMenuAsync,
		OnRemoveContextMenu:     w.removeContextMenuAsync,
		OnReloadPlugins:         w.ReloadPlugins,
		OnOpenPluginsDir:        w.OpenPluginsDir,
		OnInstallStarterPlugins: w.InstallStarterPlugins,
		OnTogglePlugin:          w.TogglePluginEnabled,
		OnRunPluginCommand:      w.RunPluginCommand,
		OnSetPluginSetting:      w.SetPluginSetting,
		OnClearRecents: func() {
			w.updateConfig(func(x *config.Config) { x.ClearRecents() })
			w.notify(i18n.T("已清空最近项目记录", "Recent History Cleared"), "", "success")
		},
		OnResetModule: func(name string) {
			w.Guard.Reset(name)
			w.notify(i18n.T("模块已恢复", "Module Recovered"), name, "success")
		},
		OnResetAllModules: func() {
			w.Guard.ResetAll()
			w.notify(i18n.T("已恢复全部模块", "All Modules Recovered"), i18n.T("故障状态已重置", "Fault state cleared"), "success")
		},
		OnSelectFont: func(fam string, isUI bool) {
			// 本机系统字体直接将 Family 名传给 ui.Font.Family（走 DirectWrite 原生索引），无需再读盘重注册
			w.updateConfig(func(x *config.Config) {
				if isUI {
					x.UIFontFamily = fam
				} else {
					x.FontFamily = fam
				}
			})
		},
	})
}

// ==================== VS Code Quick Pick 项构建 ====================

func (w *WindowController) paletteItems() []palette.Item {
	// 首次打开 Ctrl+Shift+P 时按需加载插件列表与异步检测右键菜单状态
	w.ensurePluginsLoadedAsync()
	w.ensureContextMenuCheckedAsync()

	cfg := w.currentConfig()
	onOff := func(b bool) string {
		if b {
			return i18n.T("已开启", "On")
		}
		return i18n.T("已关闭", "Off")
	}
	curThemeName := i18n.T("跟随系统", "System")
	if cfg.Theme != config.ThemeSystem {
		curThemeName = themes.Resolve(string(cfg.Theme), false).Name
	}

	widthLabel := i18n.T("铺满全宽", "Full Width")
	if cfg.ContentMaxWidth > 0 {
		widthLabel = fmt.Sprintf("%d px", cfg.ContentMaxWidth)
	}
	fontLabel := cfg.FontFamily
	if fontLabel == "" {
		fontLabel = i18n.T("默认", "Default")
	}
	uiFontLabel := cfg.UIFontFamily
	if uiFontLabel == "" {
		uiFontLabel = i18n.T("默认", "Default")
	}
	ctxMenuTag := i18n.T("未注册", "Not Registered")
	if w.ctxMenuInstalled {
		ctxMenuTag = i18n.T("已注册", "Registered")
	}
	openModeLabel := i18n.T("多标签页打开", "Tabs")
	if cfg.SameFolderOpenMode == config.OpenModeReplace {
		openModeLabel = i18n.T("原地替换当前页", "Replace")
	}
	splitModeLabel := i18n.T("单屏", "Single")
	switch w.SplitMode {
	case SplitHorizontal:
		splitModeLabel = i18n.T("左右分屏", "Split Right")
	case SplitVertical:
		splitModeLabel = i18n.T("上下分屏", "Split Down")
	}
	recentCount := len(cfg.RecentFolders) + len(cfg.RecentFiles)

	items := []palette.Item{
		{
			ID: "open-settings-view", Category: i18n.T("配置", "Settings"), Title: i18n.T("打开可视化设置画面", "Open Visual Settings"), Shortcut: "Ctrl+,",
			Desc:     i18n.T("完整图形化配置界面（语言、主题画廊、插件扩展、图标导入、宽度滑块、字体）", "Full visual settings (language, themes, plugins, icons, width slider, fonts)"),
			Keywords: "settings preferences ui panel language 设置 画面 界面 偏好 语言",
			Run:      func() bool { w.Settings.OpenTab(settingsview.TabAppearance); return false },
		},
		{
			ID: "language", Category: i18n.T("配置", "Settings"), Title: i18n.T("切换界面语言（简体中文 / English）", "Switch Interface Language (English / 简体中文)"),
			Desc:      i18n.T("在简体中文与英文界面之间即时热切换", "Switch between English and Simplified Chinese immediately"),
			Keywords:  "language locale i18n chinese english zh en 语言 切换 中文 英文",
			ValueText: i18n.DisplayName(string(cfg.Language)),
			SubStep:   w.languagePickerStep,
		},
		{
			ID: "open-plugins-center", Category: i18n.T("插件", "Plugins"), Title: i18n.T("打开插件扩展中心（Zotero / 翻译 / 自定义插件）", "Open Plugins Center (Zotero / Translate / Custom)"),
			Desc:     i18n.T("管理、配置、安装或重新扫描社区插件", "Manage, configure, install, or rescan community plugins"),
			Keywords: "plugins extension zotero translate 插件 扩展 翻译 文献",
			Run:      func() bool { w.Settings.OpenTab(settingsview.TabPlugins); return false },
		},
		{
			ID: "ai-inline-open", Category: i18n.T("AI 助手", "AI"), Title: i18n.T("打开 AI 助手浮窗（翻译 / 转表格 / 提炼要点）", "Open Inline AI Popover (Translate / Table / Key Points)"), Shortcut: "Ctrl+J",
			Desc:     i18n.T("针对选中文本或当前段落呼出内联 AI 浮窗（OpenAI 兼容 / LM Studio）", "Invoke inline AI on selection or paragraph (OpenAI-compatible / LM Studio)"),
			Keywords: "ai agent llm lmstudio openai 翻译 表格 要点 助手",
			Run:      func() bool { w.OpenAIInline(""); return false },
		},
		{
			ID: "ai-translate-auto", Category: i18n.T("AI 助手", "AI"), Title: i18n.T("AI：翻译选中内容（中 ↔ 英）", "AI: Translate Selection (ZH ↔ EN)"),
			Desc:     i18n.T("自动识别中英文方向并互译，保护代码块与 LaTeX 公式", "Auto-detect Chinese/English direction while preserving code and math"),
			Keywords: "ai translate chinese english 翻译 中译英 英译中",
			Run:      func() bool { w.OpenAIInline(ai.TaskTranslateAuto); return false },
		},
		{
			ID: "ai-to-table", Category: i18n.T("AI 助手", "AI"), Title: i18n.T("AI：将选中内容整理为表格", "AI: Convert Selection to Table"),
			Desc:     i18n.T("将杂乱文字或列表整理为标准 GFM 可交互表格", "Turn text or lists into an interactive GFM table"),
			Keywords: "ai table convert 整理 表格 转换",
			Run:      func() bool { w.OpenAIInline(ai.TaskToTable); return false },
		},
		{
			ID: "ai-extract-key", Category: i18n.T("AI 助手", "AI"), Title: i18n.T("AI：提取选中内容的关键要点", "AI: Extract Key Points from Selection"),
			Desc:     i18n.T("从长文本中提炼核心结论与结构化要点", "Summarize long text into core takeaway and key bullet points"),
			Keywords: "ai summary extract key points 提取 要点 总结 提炼",
			Run:      func() bool { w.OpenAIInline(ai.TaskExtractKey); return false },
		},
		{
			ID: "ai-open-settings", Category: i18n.T("AI 助手", "AI"), Title: i18n.T("打开 AI 模型与接口设置（OpenAI 兼容 / LM Studio）", "Open AI Endpoint & Model Settings"),
			Desc:     i18n.T("配置自定义 OpenAI 兼容接口地址、API Key 与本地 LM Studio 模型", "Configure custom OpenAI-compatible base URL, API key, and local LM Studio"),
			Keywords: "ai settings api key lmstudio openai deepseek 设置 接口 模型",
			Run:      func() bool { w.Settings.OpenTab(settingsview.TabAI); return false },
		},
		{
			ID: "workspace-manager", Category: i18n.T("文档库", "Library"), Title: i18n.T("切换 / 管理文档库…", "Switch / Manage Library…"),
			Desc:     i18n.T("切换统一文档库、导入外部文件/文件夹或打开兼容工作区", "Switch unified library, import files/folders, or open legacy workspaces"),
			Keywords: "library workspace folder switch import 文档库 工作区 切换 导入",
			ValueText: func() string {
				if lib := cfg.ActiveLibraryRoot(); lib != "" {
					return filepath.Base(lib)
				}
				return i18n.Tf("%d 个项目", "%d projects", len(w.activeWorkspaceRoots(cfg)))
			}(),
			SubStep: w.workspaceManagerStep,
		},
		{
			ID: "library-import-files", Category: i18n.T("文档库", "Library"), Title: i18n.T("导入文件到文档库…", "Import Files to Library…"),
			Desc:     i18n.T("选择外部 Markdown / PDF 复制导入文档库（保留原文件与批注）", "Copy external Markdown / PDF into library keeping originals & annotations"),
			Keywords: "import files library copy markdown pdf 导入 文件 文档库 复制",
			Run:      func() bool { w.ImportFilesDialog(""); return false },
		},
		{
			ID: "library-import-folder", Category: i18n.T("文档库", "Library"), Title: i18n.T("导入文件夹到文档库…", "Import Folder to Library…"),
			Desc:     i18n.T("复制外部文件夹中的文档、图片与批注到文档库", "Copy folder of docs, images & annotations into library"),
			Keywords: "import folder library copy 导入 文件夹 文档库",
			Run:      func() bool { w.ImportFolderDialog(""); return false },
		},
		{
			ID: "quick-finder", Category: i18n.T("工作区", "Workspace"), Title: i18n.T("跨项目快速查找文档 / README…", "Quick Open File / README…"), Shortcut: "Ctrl+P",
			Desc:     i18n.T("模糊匹配全部项目路径与 H1 标题，支持 @项目名、Tab 仅 README 与 Ctrl+D 加入阅读架", "Fuzzy match paths & headings across projects (@project, Tab README only, Ctrl+D Shelf)"),
			Keywords: "quick open finder readme shelf search 快速 查找 阅读架",
			Run:      func() bool { w.OpenQuickOpenPalette(); return false },
		},
		{
			ID: "toggle-reading-shelf", Category: i18n.T("阅读架", "Shelf"), Title: i18n.T("将当前文档加入 / 移出阅读架", "Toggle Current Doc on Reading Shelf"), Shortcut: "Ctrl+Alt+D",
			Desc:      i18n.T("加入后置顶于文件区顶部阅读架，自动记录滚动进度与文档更新提示", "Pin to top Reading Shelf with automatic progress tracking and update indicator"),
			Keywords:  "reading shelf star pin bookmark readme 阅读架 收藏 置顶 长期阅读",
			ValueText: i18n.Tf("%d 篇", "%d items", len(cfg.ReadingShelf)),
			Run:       func() bool { w.ToggleActiveDocReadingShelf(); return false },
		},
		{
			ID: "recent-projects", Category: i18n.T("文件", "File"), Title: i18n.T("切换最近打开的项目（文件夹 / 文件）…", "Switch Recent Projects (Folders / Files)…"), Shortcut: "Ctrl+R",
			Desc:      i18n.T("在当前窗口原地切换最近打开的文件夹或文档", "Quickly switch to a recently opened folder or file"),
			Keywords:  "recent project folder file switch history 最近 项目 切换 历史",
			ValueText: i18n.Tf("%d 项", "%d items", recentCount),
			SubStep:   w.recentProjectsStep,
		},
		{
			ID: "theme", Category: i18n.T("主题", "Theme"), Title: i18n.T("切换配色主题（经典 Typora 主题 + VS Code 主题）", "Switch Color Theme (Classic Typora + VS Code)"),
			Desc:      "GitHub / Night / Newsprint / Vue / Lapis / Pixyll / Gothic / Whitey / Drake / Nord / Catppuccin",
			Keywords:  "theme typora github night newsprint vue lapis pixyll gothic whitey drake dark light nord catppuccin tokyo dracula vscode 主题 暗黑 亮色",
			ValueText: curThemeName,
			SubStep:   w.themePickerStep,
		},
		{
			ID: "paper-tone", Category: i18n.T("主题", "Theme"), Title: i18n.T("切换纸张与文字明暗模式（跟随主题 / 亮色 / 暖纸 / 暗色）", "Paper & Text Mode (Auto / Light / Sepia / Dark)"),
			Desc:      i18n.T("在保留当前主题强调色的基础上独立切换纸面与文字明暗", "Independently toggle light, sepia, or dark paper and ink while keeping accent color"),
			Keywords:  "paper text tone light dark sepia mode 纸张 文字 亮色 暗色 暖纸 明暗",
			ValueText: cfg.PaperTone,
			SubStep: func() palette.Step {
				return palette.Step{
					Title: i18n.T("纸张与文字明暗模式", "Paper & Text Mode"),
					Items: func() []palette.Item {
						cur := w.currentConfig().PaperTone
						opts := []struct{ id, title string }{
							{"auto", i18n.T("跟随主题 (Auto)", "Follow Theme (Auto)")},
							{"light", i18n.T("亮色纸面 (Light)", "Light Paper & Ink")},
							{"sepia", i18n.T("护眼暖纸 (Sepia)", "Sepia Paper")},
							{"dark", i18n.T("暗色纸面 (Dark)", "Dark Paper & Ink")},
						}
						out := make([]palette.Item, 0, len(opts))
						for _, o := range opts {
							opt := o
							tag := ""
							if cur == opt.id || (cur == "" && opt.id == "auto") {
								tag = i18n.T("当前", "Active")
							}
							out = append(out, palette.Item{
								ID: "paper-tone-" + opt.id, Icon: icons.PDFPaperSepia, Title: opt.title, ValueText: tag,
								Run: func() bool {
									w.updateConfig(func(c *config.Config) { c.PaperTone = opt.id })
									return false
								},
							})
						}
						return out
					},
				}
			},
		},
		{
			ID: "icon-tone", Category: i18n.T("主题", "Theme"), Title: i18n.T("切换文件图标明暗模式（跟随主题 / 亮色 / 暗色）", "Icon Theme Tone (Auto / Light / Dark)"),
			Desc:      i18n.T("独立控制侧边栏与标签页文件图标适配亮色或暗色主题", "Independently choose light or dark variant for file and folder icons"),
			Keywords:  "icon tone light dark theme 图标 明暗 亮色 暗色",
			ValueText: cfg.IconTone,
			SubStep: func() palette.Step {
				return palette.Step{
					Title: i18n.T("图标明暗模式", "Icon Tone"),
					Items: func() []palette.Item {
						cur := w.currentConfig().IconTone
						opts := []struct{ id, title string }{
							{"auto", i18n.T("跟随主题 (Auto)", "Follow Theme (Auto)")},
							{"light", i18n.T("亮色图标 (Light)", "Light Icons")},
							{"dark", i18n.T("暗色图标 (Dark)", "Dark Icons")},
						}
						out := make([]palette.Item, 0, len(opts))
						for _, o := range opts {
							opt := o
							tag := ""
							if cur == opt.id || (cur == "" && opt.id == "auto") {
								tag = i18n.T("当前", "Active")
							}
							out = append(out, palette.Item{
								ID: "icon-tone-" + opt.id, Icon: icons.Palette, Title: opt.title, ValueText: tag,
								Run: func() bool {
									w.updateConfig(func(c *config.Config) { c.IconTone = opt.id })
									return false
								},
							})
						}
						return out
					},
				}
			},
		},
		{
			ID: "import-vscode-theme", Category: i18n.T("主题", "Theme"), Title: i18n.T("导入 VS Code 配色主题 (.json)…", "Import VS Code Color Theme (.json)…"),
			Desc:     i18n.T("从硬盘选择任意 VS Code Color Theme JSON 文件即时生效", "Pick any VS Code Color Theme JSON file to apply immediately"),
			Keywords: "import vscode theme json color 导入 主题",
			Run:      func() bool { w.ImportVSCodeThemeDialog(); return false },
		},
		{
			ID: "scan-vscode-themes", Category: i18n.T("主题", "Theme"), Title: i18n.T("扫描本机已安装的 VS Code 主题…", "Scan Local VS Code Themes…"),
			Desc:     i18n.T("自动扫描 ~/.vscode/extensions 下的配色与文件图标主题", "Discover color and file icon themes in ~/.vscode/extensions"),
			Keywords: "scan discover vscode extensions themes icons 扫描 主题 图标",
			SubStep:  w.scanVSCodeThemesStep,
		},
		{
			ID: "import-vscode-icons", Category: i18n.T("主题", "Theme"), Title: i18n.T("导入 VS Code 文件图标主题 (icon-theme.json)…", "Import VS Code File Icon Theme…"),
			Desc:     i18n.T("当前：", "Active: ") + themes.ActiveIconThemeName(),
			Keywords: "import vscode icon theme file icons 图标 文件图标",
			Run:      func() bool { w.ImportVSCodeIconThemeDialog(); return false },
		},
		{
			ID: "glass-effect", Category: i18n.T("外观", "Appearance"), Title: i18n.T("顶部液态玻璃与渐进高斯模糊", "Top Liquid Glass & Blur"),
			Desc:      i18n.T("文章上拉时顶部边缘呈现 macOS 风格高斯模糊过渡", "Render macOS-style progressive blur at top scroll edge"),
			Keywords:  "glass blur frosted liquid 液态玻璃 高斯模糊 磨砂",
			ValueText: onOff(cfg.GlassEffect),
			Run:       func() bool { w.updateConfig(func(c *config.Config) { c.GlassEffect = !c.GlassEffect }); return false },
		},
		{
			ID: "ui-animations", Category: i18n.T("外观", "Appearance"), Title: i18n.T("界面过渡动画", "UI Animations"),
			Desc:      i18n.T("开启或关闭侧边栏切换、设置弹窗与浮层的 GPU 过渡动画", "Toggle smooth GPU transitions for sidebar tabs, modals, and popovers"),
			Keywords:  "animation motion transition gpu 动画 过渡 动效",
			ValueText: onOff(cfg.UIAnimations),
			Run:       func() bool { w.updateConfig(func(c *config.Config) { c.UIAnimations = !c.UIAnimations }); return false },
		},
		{
			ID: "insert-table", Category: i18n.T("插入", "Insert"), Title: i18n.T("快捷创建 Notion 风格可视化表格…", "Insert Visual Table…"), Shortcut: "Ctrl+Shift+T",
			Desc:     i18n.T("选择行列模板插入标准 GFM 表格（原地编辑、边缘 + 号增行列）", "Choose table size to insert an interactive GFM table"),
			Keywords: "table insert create grid notion 表格 插入 创建",
			SubStep:  w.insertTableStep,
		},
		{
			ID: "new-doc-tab", Category: i18n.T("文件", "File"), Title: i18n.T("新建 Markdown 标签页 / 空白文档", "New Markdown Tab / Blank Document"), Shortcut: "Ctrl+T",
			Desc:     i18n.T("在当前窗格新建一份空白 Markdown 标签页（亦支持 Ctrl+N）", "Create a new blank Markdown tab in the current pane"),
			Keywords: "new tab markdown file untitled 新建 标签页 文档",
			Run:      func() bool { w.NewDocumentInPlace(); return false },
		},
		{
			ID: "new-workspace-file", Category: i18n.T("文件", "File"), Title: i18n.T("在当前工作区新建 Markdown 文件…", "New Markdown File in Workspace…"), Shortcut: "Ctrl+Shift+N",
			Desc:     i18n.T("展开文件树并在当前目录直接输入文件名创建 .md 文档", "Create a new .md file directly inside the file tree"),
			Keywords: "create file new markdown workspace 新建 文件",
			Run:      func() bool { w.TriggerNewFileInSidebar(); return false },
		},
		{
			ID: "new-workspace-folder", Category: i18n.T("文件", "File"), Title: i18n.T("在当前工作区新建文件夹…", "New Folder in Workspace…"), Shortcut: "Ctrl+Alt+N",
			Desc:     i18n.T("展开文件树并在当前目录新建子文件夹", "Create a new subfolder inside the file tree"),
			Keywords: "create folder dir mkdir workspace 新建 文件夹 目录",
			Run:      func() bool { w.TriggerNewFolderInSidebar(); return false },
		},
		{
			ID: "text-color-picker", Category: i18n.T("格式", "Format"), Title: i18n.T("设置字体颜色…", "Text Color…"), Shortcut: "Ctrl+Alt+C",
			Desc:     i18n.T("在光标或选区处打开字体颜色选择器，直接续写延续颜色", "Open text color picker at caret or selection"),
			Keywords: "color text colour font 字体 颜色 变色",
			Run:      func() bool { w.openCaretTextColorPicker(w.activeTab()); return false },
		},
		{
			ID: "text-color-last", Category: i18n.T("格式", "Format"), Title: i18n.T("应用上次字体颜色", "Apply Last Text Color"), Shortcut: "Ctrl+Shift+Alt+C",
			Keywords: "color last repeat 上次 颜色",
			Run:      func() bool { w.applyTypingTextColor(w.activeTab(), w.lastUsedTextColor()); return false },
		},
		{
			ID: "text-color-reset", Category: i18n.T("格式", "Format"), Title: i18n.T("恢复默认文字颜色", "Reset Text Color"),
			Keywords: "color reset default 恢复 默认 颜色",
			Run:      func() bool { w.applyTypingTextColor(w.activeTab(), ""); return false },
		},
		{
			ID: "toggle-bullet-list", Category: i18n.T("格式", "Format"), Title: i18n.T("切换无序列表 (- )", "Toggle Bullet List (- )"), Shortcut: "Ctrl+Shift+U",
			Keywords: "list bullet unordered ul 无序 列表",
			Run:      func() bool { w.ToggleCurrentLinePrefix("- "); return false },
		},
		{
			ID: "toggle-ordered-list", Category: i18n.T("格式", "Format"), Title: i18n.T("切换有序列表 (1. )", "Toggle Ordered List (1. )"), Shortcut: "Ctrl+Shift+O",
			Keywords: "list ordered number ol 有序 列表 编号",
			Run:      func() bool { w.ToggleCurrentLinePrefix("1. "); return false },
		},
		{
			ID: "toggle-task-list", Category: i18n.T("格式", "Format"), Title: i18n.T("切换任务复选框 (- [ ] )", "Toggle Task Checkbox (- [ ] )"), Shortcut: "Ctrl+Shift+C",
			Keywords: "task todo checkbox 任务 复选框 清单",
			Run:      func() bool { w.ToggleCurrentLinePrefix("- [ ] "); return false },
		},
		{
			ID: "toggle-quote", Category: i18n.T("格式", "Format"), Title: i18n.T("切换引用块 (> )", "Toggle Blockquote (> )"), Shortcut: "Ctrl+Shift+Q",
			Keywords: "quote blockquote 引用",
			Run:      func() bool { w.ToggleCurrentLinePrefix("> "); return false },
		},
		{
			ID: "insert-hr", Category: i18n.T("插入", "Insert"), Title: i18n.T("插入水平分隔线 (---)", "Insert Horizontal Rule (---)"), Shortcut: "Ctrl+Shift+H",
			Keywords: "hr divider line rule 分隔线 分割线",
			Run:      func() bool { w.InsertHorizontalRule(); return false },
		},
		{
			ID: "insert-image", Category: i18n.T("插入", "Insert"), Title: i18n.T("插入本地图片…", "Insert Local Image…"), Shortcut: "Ctrl+Shift+I",
			Desc:     i18n.T("选择 PNG/JPG/GIF/WebP/SVG 图片并在正文中真实 GPU 渲染", "Pick PNG/JPG/GIF/WebP/SVG to render natively on GPU"),
			Keywords: "image photo picture insert 图片 插入 本地",
			Run:      func() bool { w.InsertLocalImageDialog(); return false },
		},
		{
			ID: "paste-image", Category: i18n.T("插入", "Insert"), Title: i18n.T("粘贴剪贴板图片到文档", "Paste Clipboard Image"), Shortcut: "Ctrl+Shift+V",
			Desc:     i18n.T("自动保存剪贴板截图至 assets/ 目录并插入 Markdown 图片语法", "Save clipboard screenshot into assets/ and insert Markdown image"),
			Keywords: "paste clipboard screenshot image 剪贴板 截图 粘贴 图片",
			Run:      func() bool { w.PasteClipboardImage(); return false },
		},
		{
			ID: "insert-inline-math", Category: i18n.T("插入", "Insert"), Title: i18n.T("插入行内数学公式 ($...$)", "Insert Inline Math ($...$)"),
			Desc:     i18n.T("在光标处插入行内 LaTeX 数学公式（亦可随时输入 / 或 \\ 触发）", "Insert inline LaTeX math at cursor (or type / or \\)"),
			Keywords: "inline math latex formula equation 行内 数学 公式",
			Run:      func() bool { w.InsertInlineMath(); return false },
		},
		{
			ID: "insert-math", Category: i18n.T("插入", "Insert"), Title: i18n.T("插入块级数学公式 ($$...$$)", "Insert Math Block ($$...$$)"), Shortcut: "Ctrl+Shift+M",
			Desc:     i18n.T("插入 Notion 风格 LaTeX 数学公式块（亦可输入 $$ 回车直接创建）", "Insert display LaTeX math block (or type $$ + Enter)"),
			Keywords: "math latex formula equation 数学 公式",
			Run:      func() bool { w.InsertMathBlock(); return false },
		},
		{
			ID: "insert-meeting-notes", Category: i18n.T("插入", "Insert"), Title: i18n.T("插入会议记录模板", "Insert Meeting Notes Template"),
			Desc:     i18n.T("快速插入含日期、参会人、讨论要点与待办行动项的会议记录", "Insert template with date, attendees, notes, and action items"),
			Keywords: "meeting notes template 会议 记录 模板",
			Run:      func() bool { w.InsertMeetingNotes(); return false },
		},
		{
			ID: "insert-code", Category: i18n.T("插入", "Insert"), Title: i18n.T("插入围栏代码块", "Insert Fenced Code Block"), Shortcut: "Ctrl+Shift+K",
			Desc:     i18n.T("插入高颜值原地编辑代码块（亦可输入 ```go 回车直接创建）", "Insert syntax-highlighted code block (or type ```lang + Enter)"),
			Keywords: "code block fence snippet 代码块",
			Run:      func() bool { w.InsertCodeBlock(); return false },
		},
		{
			ID: "insert-mermaid", Category: i18n.T("插入", "Insert"), Title: i18n.T("插入 Mermaid 图表（流程图 / 时序图 / 饼图）", "Insert Mermaid Diagram"),
			Desc:     i18n.T("插入原生 GPU 渲染的 Mermaid 流程图并支持点击展开源码实时预览", "Insert native GPU Mermaid diagram with live source editing"),
			Keywords: "mermaid diagram flowchart sequence pie chart 流程图 时序图 饼图 图表",
			Run:      func() bool { w.InsertMermaidBlock(); return false },
		},
		{
			ID: "toggle-cursor-anim", Category: i18n.T("插件", "Plugins"), Title: i18n.T("切换 Zed 风格光标动效与拖尾插件（Cursor Animation）", "Toggle Zed Cursor Animation"),
			Desc:      i18n.T("平滑弹性光标拖尾（支持 Zed 拖尾 / 流星光晕 / 灵动粒子 / 萌宠猫爪）", "Smooth GPU cursor interpolation and trail effects"),
			Keywords:  "cursor animation animal zed trail smooth smear 光标 动效 拖尾 猫爪",
			ValueText: onOff(cfg.CursorAnimEnabled),
			Run: func() bool {
				w.updateConfig(func(c *config.Config) { c.CursorAnimEnabled = !c.CursorAnimEnabled })
				return false
			},
		},
		{
			ID: "font-family", Category: i18n.T("字体", "Fonts"), Title: i18n.T("正文字体（读取本机系统字体）", "Body Font Family (System Fonts)"), Desc: i18n.T("搜索并实时切换本地已安装字体", "Search and preview installed system fonts"),
			Keywords: "font family local system 正文 字体 本地", ValueText: fontLabel,
			SubStep: func() palette.Step { return w.fontPickerStep(i18n.T("正文字体", "Body Font"), false) },
		},
		{
			ID: "ui-font-family", Category: i18n.T("字体", "Fonts"), Title: i18n.T("UI 界面字体（侧边栏 / 底栏 / 面板）", "UI Font Family (Sidebar / Panels)"), Desc: i18n.T("搜索并实时切换侧边栏与界面字体", "Search and switch sidebar and UI font"),
			Keywords: "ui sidebar font family 侧边栏 界面 字体", ValueText: uiFontLabel,
			SubStep: func() palette.Step { return w.fontPickerStep(i18n.T("UI 界面字体", "UI Font"), true) },
		},
		{
			ID: "ui-font-size", Category: i18n.T("字体", "Fonts"), Title: i18n.T("UI 界面字号（侧边栏 / 底栏 / 面板）", "UI Font Size"), Desc: i18n.T("调整旁边大纲、文件树与面板字号", "Adjust sidebar, file tree, and panel font size"),
			Keywords: "ui sidebar font size 侧边栏 界面 字号 大小", ValueText: fmt.Sprintf("%d px", cfg.UIFontSize),
			SubStep: func() palette.Step {
				return palette.Step{
					Title: i18n.T("UI 界面字号", "UI Font Size"),
					Items: func() []palette.Item {
						cur := w.currentConfig().UIFontSize
						var out []palette.Item
						for _, sz := range []int{11, 12, 13, 14, 15, 16, 17, 18} {
							s := sz
							tag := ""
							if cur == s {
								tag = i18n.T("当前", "Active")
							}
							out = append(out, palette.Item{
								ID: fmt.Sprintf("uisz-%d", s), Icon: icons.TypeFont, Title: fmt.Sprintf("%d px", s), ValueText: tag,
								Run: func() bool { w.updateConfig(func(c *config.Config) { c.UIFontSize = s }); return false },
							})
						}
						return out
					},
				}
			},
		},
		{
			ID: "import-local-font", Category: i18n.T("字体", "Fonts"), Title: i18n.T("导入本地字体文件 (.ttf / .otf / .ttc)…", "Import Local Font File (.ttf / .otf / .ttc)…"),
			Desc:     i18n.T("从硬盘选择字体文件并立即热加载应用到正文与 UI", "Register a local font file with instant hot reload"),
			Keywords: "import load local font ttf otf 导入 本地 字体 热加载",
			Run:      func() bool { w.ImportLocalFontDialog(); return false },
		},
		{
			ID: "font-size", Category: i18n.T("配置", "Settings"), Title: i18n.T("正文字号", "Body Font Size"), Desc: i18n.T("调整写作正文与标题基准字号", "Adjust base body and heading font size"),
			Keywords: "font size 正文 字体 大小", ValueText: fmt.Sprintf("%d px", cfg.FontSize),
			SubStep: func() palette.Step {
				return palette.Step{
					Title: i18n.T("正文字号", "Body Font Size"),
					Items: func() []palette.Item {
						cur := w.currentConfig().FontSize
						var out []palette.Item
						for _, sz := range []int{12, 13, 14, 15, 16, 17, 18, 20, 22, 24} {
							s := sz
							tag := ""
							if cur == s {
								tag = i18n.T("当前", "Active")
							}
							out = append(out, palette.Item{
								ID: fmt.Sprintf("sz-%d", s), Icon: icons.TypeFont, Title: fmt.Sprintf("%d px", s), ValueText: tag,
								Run: func() bool { w.updateConfig(func(c *config.Config) { c.FontSize = s }); return false },
							})
						}
						return out
					},
				}
			},
		},
		{
			ID: "compact-blanks", Category: i18n.T("配置", "Settings"), Title: i18n.T("紧凑空行显示", "Compact Blank Lines"),
			Desc:      i18n.T("缩小即时预览中的空行高度，显示行号时保持标准高度", "Reduce blank line spacing in live preview when line numbers are hidden"),
			Keywords:  "compact blank lines spacing 空行 间距 紧凑",
			ValueText: onOff(cfg.CompactBlankLines),
			Run: func() bool {
				w.updateConfig(func(c *config.Config) { c.CompactBlankLines = !c.CompactBlankLines })
				return false
			},
		},
		{
			ID: "line-height", Category: i18n.T("配置", "Settings"), Title: i18n.T("正文行高", "Line Height"), Desc: i18n.T("调整段落行距倍率", "Adjust paragraph line spacing multiplier"),
			Keywords: "line height spacing 行距", ValueText: fmt.Sprintf("%.2f", cfg.LineHeight),
			SubStep: func() palette.Step {
				return palette.Step{
					Title: i18n.T("正文行高", "Line Height"),
					Items: func() []palette.Item {
						cur := w.currentConfig().LineHeight
						var out []palette.Item
						for _, v := range []float32{1.45, 1.60, 1.70, 1.85, 2.00} {
							lh := v
							tag := ""
							if math.Abs(float64(cur-lh)) < 0.04 {
								tag = i18n.T("当前", "Active")
							}
							out = append(out, palette.Item{
								ID: fmt.Sprintf("lh-%.2f", lh), Icon: icons.TypeFont, Title: i18n.Tf("%.2f 倍行高", "%.2fx Line Height", lh), ValueText: tag,
								Run: func() bool { w.updateConfig(func(c *config.Config) { c.LineHeight = lh }); return false },
							})
						}
						return out
					},
				}
			},
		},
		{
			ID: "paper-width", Category: i18n.T("配置", "Settings"), Title: i18n.T("正文纸张宽度（亦可在设置画面拖动滑块）", "Paper Max Width (Slider in Settings)"),
			Desc:      i18n.T("按 Ctrl+, 可使用连续滑块自由拉伸（480 ~ 1600 px）", "Press Ctrl+, to adjust paper width continuously (480 ~ 1600 px)"),
			Keywords:  "width paper max slider 纸张 宽度 滑块",
			ValueText: widthLabel,
			Run:       func() bool { w.Settings.OpenTab(settingsview.TabAppearance); return false },
		},
		{
			ID: "open-file", Category: i18n.T("文件", "File"), Title: i18n.T("打开本地文件（当前窗口原地切换）…", "Open Local File…"), Shortcut: "Ctrl+O",
			Keywords: "open file markdown 打开 文件",
			Run:      func() bool { w.OpenFileDialog(); return false },
		},
		{
			ID: "open-folder", Category: i18n.T("文件", "File"), Title: i18n.T("打开笔记文件夹…", "Open Folder…"),
			Keywords: "folder workspace directory 目录 文件夹",
			Run:      func() bool { w.OpenFolderDialog(); return false },
		},
		{
			ID: "new-doc", Category: i18n.T("文件", "File"), Title: i18n.T("新建空白文档", "New Blank Document"), Shortcut: "Ctrl+N",
			Keywords: "new untitled blank 新建 空白",
			Run:      func() bool { w.NewDocumentInPlace(); return false },
		},
		{
			ID: "save", Category: i18n.T("文件", "File"), Title: i18n.T("保存当前文档", "Save Document"), Shortcut: "Ctrl+S",
			Keywords: "save 保存",
			Run:      func() bool { w.SaveCurrentOrSaveAs(); return false },
		},
		{
			ID: "save-as", Category: i18n.T("文件", "File"), Title: i18n.T("另存为…", "Save As…"), Shortcut: "Ctrl+Shift+S",
			Keywords: "save as 另存为",
			Run:      func() bool { w.SaveAsDialog(); return false },
		},
		{
			ID: "add-annotation", Category: i18n.T("批注", "Notes"), Title: i18n.T("为当前段落 / 选区 / 公式添加高亮与批注", "Highlight & Annotate Selection"), Shortcut: "Ctrl+Alt+M",
			Desc:     i18n.T("支持荧光笔高亮、完整 Markdown 格式、LaTeX 数学公式与 Ctrl+V 粘贴截图", "Highlight text and attach Markdown / LaTeX / image annotations"),
			Keywords: "annotate comment highlight note paper 批注 注释 高亮 论文 评论",
			Run:      func() bool { w.AnnotateCurrentSelectionOrParagraph(w.preferredAnnotationColor(), true); return false },
		},
		{
			ID: "toggle-annotation-panel", Category: i18n.T("批注", "Notes"), Title: i18n.T("打开 / 收起论文批注与高亮侧边栏", "Toggle Annotations Side Panel"),
			Desc:     i18n.T("查看或编辑当前文档的全部段落、公式与代码评价注释", "View and edit all paragraph, math, and code annotations"),
			Keywords: "annotation panel drawer notes 批注栏 注释 面板",
			Run:      func() bool { w.ToggleAnnotationPanel(); return false },
		},
		{
			ID: "toggle-show-annotations", Category: i18n.T("批注", "Notes"), Title: i18n.T("一键隐藏 / 显示全部高亮与注释", "Toggle Highlights & Annotations Visibility"), Shortcut: "Ctrl+Alt+H",
			Desc:      i18n.T("一键关闭所有荧光笔高亮、公式/代码评价按钮与批注栏，回归纯净阅读模式", "Hide all highlights, comment badges, and notes drawer for clean reading"),
			Keywords:  "hide show annotations comments toggle 隐藏 注释 批注 高亮",
			ValueText: onOff(cfg.ShowAnnotations),
			Run:       func() bool { w.ToggleShowAnnotations(); return false },
		},
		{
			ID: "workspace-search", Category: i18n.T("搜索", "Search"), Title: i18n.T("工作区全局全文搜索（跨文件检索）…", "Search Across Workspace…"), Shortcut: "Ctrl+Shift+F",
			Desc:     i18n.T("并发检索工作区内所有 .md / .txt 文档，展示上下文并一键跳转对应行", "Full-text search across all workspace Markdown and text files"),
			Keywords: "search find grep workspace global fulltext 全文 搜索 跨文件 检索",
			Run:      func() bool { w.OpenWorkspaceSearch(); return false },
		},
		{
			ID: "export-html", Category: i18n.T("导出", "Export"), Title: i18n.T("导出为自包含单文件 HTML…", "Export Self-Contained HTML…"), Shortcut: "Ctrl+Shift+E",
			Desc:     i18n.T("内置 MathML 公式、Mermaid SVG、侧边悬浮目录（TOC）与 Base64 本地图片内嵌，跟随当前亮/暗主题", "Includes MathML, Mermaid SVG, floating TOC, and Base64 images"),
			Keywords: "export html toc mathml mermaid base64 导出 网页",
			Run:      func() bool { w.ExportHTMLDialog(); return false },
		},
		{
			ID: "export-pdf", Category: i18n.T("导出", "Export"), Title: i18n.T("一键导出为 PDF 文档…", "Export to PDF…"), Shortcut: "Ctrl+Shift+D",
			Desc:     i18n.T("调用系统 Edge / Chrome 无头打印，自动应用 @media print 防跨页断裂排版", "Headless Edge/Chrome print with clean @media print pagination"),
			Keywords: "export pdf print edge chrome 导出 打印",
			Run:      func() bool { w.ExportPDFDialog(); return false },
		},
		{
			ID: "export-embed-images", Category: i18n.T("导出", "Export"), Title: i18n.T("HTML 导出内嵌本地图片（Base64）", "Embed Local Images in HTML Export"),
			Desc:      i18n.T("导出单文件 HTML 时将相对路径本地图片编码为 data URI", "Encode local images as Base64 data URIs in exported HTML"),
			Keywords:  "export embed images base64 data uri 图片 内嵌",
			ValueText: onOff(cfg.ExportEmbedImages),
			Run: func() bool {
				w.updateConfig(func(c *config.Config) { c.ExportEmbedImages = !c.ExportEmbedImages })
				return false
			},
		},
		{
			ID: "export-include-toc", Category: i18n.T("导出", "Export"), Title: i18n.T("HTML 导出生成侧边悬浮目录（TOC）", "Include Floating TOC in HTML Export"),
			Desc:      i18n.T("自动为标题注入锚点 id 并展示可跳转悬浮目录", "Inject heading IDs and generate a floating table of contents"),
			Keywords:  "export toc outline sidebar 导出 目录",
			ValueText: onOff(cfg.ExportIncludeTOC),
			Run: func() bool {
				w.updateConfig(func(c *config.Config) { c.ExportIncludeTOC = !c.ExportIncludeTOC })
				return false
			},
		},
		{
			ID: "clean-unused-assets", Category: i18n.T("工作区", "Workspace"), Title: i18n.T("清理工作区未引用图片（Unused Assets）…", "Clean Unused Workspace Images…"),
			Desc:     i18n.T("扫描 assets/ 目录中未被任何文档引用的废弃截图，确认后安全移入系统回收站", "Scan assets/ for unreferenced images and safely move them to Recycle Bin"),
			Keywords: "clean unused assets images garbage trash 清理 图片 冗余 附件 回收站",
			Run:      func() bool { w.CleanUnusedAssetsDialog(); return false },
		},
		{
			ID: "toggle-backlinks", Category: i18n.T("视图", "View"), Title: i18n.T("显示 / 隐藏底部反向链接（Backlinks）", "Toggle Document Backlinks"),
			Desc:      i18n.T("在当前笔记底部展示引用了本篇文档的所有 [[WikiLink]] 与链接", "Show notes referencing the current document via [[WikiLink]] or Markdown links"),
			Keywords:  "backlinks wikilink graph reference 反向链接 双向链接 引用",
			ValueText: onOff(cfg.ShowBacklinks),
			Run: func() bool {
				w.updateConfig(func(c *config.Config) { c.ShowBacklinks = !c.ShowBacklinks })
				return false
			},
		},
		{
			ID: "context-menu-install", Category: i18n.T("系统", "System"), Title: i18n.T("注册右键菜单与「打开方式」（文件 / PDF / 文件夹）", "Register Windows Context Menu (.md / .pdf / Folders)"),
			Desc:      i18n.T("在 Windows 资源管理器右键 .md / .pdf 文件或文件夹直接用 mdMygo 打开（无需管理员权限）", "Add \"Open with mdMygo\" for .md, .pdf, and folders in Windows Explorer (HKCU, no admin needed)"),
			Keywords:  "explorer context menu right click open with pdf 右键 打开方式 关联",
			ValueText: ctxMenuTag,
			Run:       func() bool { w.installContextMenuAsync(); return false },
		},
		{
			ID: "context-menu-remove", Category: i18n.T("系统", "System"), Title: i18n.T("移除 Windows 右键菜单集成", "Remove Windows Context Menu"),
			Keywords: "uninstall remove context menu 移除 右键",
			Run:      func() bool { w.removeContextMenuAsync(); return false },
		},
		{
			ID: "sidebar", Category: i18n.T("视图", "View"), Title: i18n.T("显示 / 隐藏左侧边栏", "Toggle Left Sidebar"), Shortcut: "Ctrl+Shift+L",
			Keywords: "sidebar outline files 侧边栏 大纲", ValueText: onOff(cfg.ShowSidebar),
			Run: func() bool { w.ToggleSidebar(); return false },
		},
		{
			ID: "split-horizontal", Category: i18n.T("视图", "View"), Title: i18n.T("左右分屏（水平排列 / 垂直分割）", "Split Right (Side by Side)"), Shortcut: "Ctrl+\\",
			Desc:     i18n.T("开启或关闭左右双栏分屏视图，支持同文档实时对照或独立打开不同文件", "Toggle horizontal split panes for side-by-side editing"),
			Keywords: "split horizontal vertical left right 左右 水平 垂直 分屏 双栏", ValueText: splitModeLabel,
			Run: func() bool { w.ToggleSplitMode(SplitHorizontal); return false },
		},
		{
			ID: "split-vertical", Category: i18n.T("视图", "View"), Title: i18n.T("上下分屏（垂直排列 / 水平分割）", "Split Down (Top & Bottom)"), Shortcut: "Ctrl+Shift+\\",
			Desc:     i18n.T("开启或关闭上下双栏分屏视图，支持拖动分割条调整比例", "Toggle vertical split panes with draggable divider"),
			Keywords: "split vertical horizontal top bottom 上下 垂直 水平 分屏 双栏", ValueText: splitModeLabel,
			Run: func() bool { w.ToggleSplitMode(SplitVertical); return false },
		},
		{
			ID: "split-switch-pane", Category: i18n.T("视图", "View"), Title: i18n.T("切换分屏焦点窗格", "Switch Split Pane Focus"),
			Desc:     i18n.T("在分屏模式下将输入焦点切换至另一侧编辑窗格", "Move input focus to the other split pane"),
			Keywords: "split focus switch pane 切换 分屏 焦点",
			Run:      func() bool { w.SwitchActivePane(); return false },
		},
		{
			ID: "split-close", Category: i18n.T("视图", "View"), Title: i18n.T("关闭当前分屏（恢复单屏）", "Close Current Split Pane"),
			Keywords: "split close unsplit single 关闭 取消 分屏 单屏",
			Run:      func() bool { w.CloseSplit(w.ActivePane); return false },
		},
		{
			ID: "close-tab", Category: i18n.T("文件", "File"), Title: i18n.T("关闭当前标签页 / 分屏", "Close Current Tab / Split"), Shortcut: "Ctrl+W",
			Keywords: "tab close 关闭 标签页",
			Run:      func() bool { w.CloseActiveTabOrSplit(); return false },
		},
		{
			ID: "same-folder-open-mode", Category: i18n.T("配置", "Settings"), Title: i18n.T("切换同文件夹下打开文件的方式（多标签页 / 原地替换）", "Toggle Same-Folder Open Mode (Tabs / Replace)"),
			Desc:     i18n.T("多标签页模式在打开 2 个以上文件时显示 VS Code 风格标签栏，仅 1 个标签页时自动隐藏", "Show tab bar when 2+ files are open, or replace in place"),
			Keywords: "tab open mode folder replace 标签页 打开方式 文件夹 替换", ValueText: openModeLabel,
			Run: func() bool {
				w.updateConfig(func(c *config.Config) {
					if c.SameFolderOpenMode == config.OpenModeReplace {
						c.SameFolderOpenMode = config.OpenModeTab
					} else {
						c.SameFolderOpenMode = config.OpenModeReplace
					}
				})
				return false
			},
		},
		{
			ID: "statusbar", Category: i18n.T("配置", "Settings"), Title: i18n.T("显示底部状态栏", "Show Bottom Status Bar"),
			Keywords: "statusbar footer 状态栏", ValueText: onOff(cfg.ShowStatusBar),
			Run: func() bool {
				w.updateConfig(func(c *config.Config) { c.ShowStatusBar = !c.ShowStatusBar })
				return false
			},
		},
		{
			ID: "linenumbers", Category: i18n.T("配置", "Settings"), Title: i18n.T("显示行号", "Show Line Numbers"), Desc: i18n.T("Typora 默认隐藏左侧行号槽", "Hidden by default for a clean paper canvas"),
			Keywords: "line number gutter 行号", ValueText: onOff(cfg.ShowLineNumbers),
			Run: func() bool {
				w.updateConfig(func(c *config.Config) { c.ShowLineNumbers = !c.ShowLineNumbers })
				return false
			},
		},
		{
			ID: "softwrap", Category: i18n.T("配置", "Settings"), Title: i18n.T("自动换行", "Toggle Soft Wrap"),
			Keywords: "wrap soft 换行", ValueText: onOff(cfg.SoftWrap),
			Run: func() bool { w.updateConfig(func(c *config.Config) { c.SoftWrap = !c.SoftWrap }); return false },
		},
		{
			ID: "quick-open-file", Category: i18n.T("文件", "File"), Title: i18n.T("快速跳转工作区文档…", "Quick Open Workspace File…"), Shortcut: "Ctrl+P",
			Desc:     i18n.T("按文件名、路径或 @项目名 模糊检索并打开跨项目文档，支持 Ctrl+D 加入阅读架", "Fuzzy open files by name, path, or @project"),
			Keywords: "quick open file search jump goto readme 快速 跳转 文件 搜索",
			Run:      func() bool { w.OpenQuickOpenPalette(); return false },
		},
		{
			ID: "toggle-source-mode", Category: i18n.T("视图", "View"), Title: i18n.T("切换纯 Markdown 源码视图 / 即时渲染", "Toggle Source Mode / Live Preview"), Shortcut: "Ctrl+/",
			Desc:      i18n.T("在 Typora 即时渲染与纯源码编辑之间一键无缝切换", "Switch seamlessly between Live Preview and raw Markdown"),
			Keywords:  "source mode markdown raw live preview 源码 视图 切换",
			ValueText: onOff(!cfg.EnableLivePreview),
			Run:       func() bool { w.ToggleSourceMode(); return false },
		},
		{
			ID: "zen-mode", Category: i18n.T("视图", "View"), Title: i18n.T("切换禅模式（专注无界白纸）", "Toggle Zen Mode"), Shortcut: "F11",
			Desc:      i18n.T("隐藏侧边栏、底栏与外框边距，沉浸于整张无界纸面写作", "Hide sidebar and status bar for distraction-free writing"),
			Keywords:  "zen mode focus distraction free fullscreen 禅模式 专注 沉浸",
			ValueText: onOff(cfg.ZenMode),
			Run:       func() bool { w.ToggleZenMode(); return false },
		},
		{
			ID: "typewriter-mode", Category: i18n.T("视图", "View"), Title: i18n.T("打字机居中滚动模式 (Typewriter Mode)", "Toggle Typewriter Mode"),
			Desc:      i18n.T("输入或移动光标时自动将当前行保持在视口中段", "Keep the active line vertically centered"),
			Keywords:  "typewriter center scroll 打字机 居中 滚动",
			ValueText: onOff(cfg.TypewriterMode),
			Run: func() bool {
				w.updateConfig(func(c *config.Config) { c.TypewriterMode = !c.TypewriterMode })
				return false
			},
		},
		{
			ID: "focus-mode", Category: i18n.T("视图", "View"), Title: i18n.T("当前段落聚焦模式 (Focus Mode)", "Toggle Focus Mode"),
			Desc:      i18n.T("柔和淡化非当前编辑段落，专注正在书写的内容", "Dim inactive paragraphs to focus on current text"),
			Keywords:  "focus mode paragraph dim 聚焦 段落 专注",
			ValueText: onOff(cfg.FocusMode),
			Run:       func() bool { w.updateConfig(func(c *config.Config) { c.FocusMode = !c.FocusMode }); return false },
		},
		{
			ID: "find", Category: i18n.T("编辑", "Edit"), Title: i18n.T("文档内查找", "Find in Document"), Shortcut: "Ctrl+F",
			Keywords: "find search 查找 搜索",
			Run:      func() bool { w.openFindOverlay(false); return false },
		},
		{
			ID: "replace", Category: i18n.T("编辑", "Edit"), Title: i18n.T("文档内查找与替换（支持 Aa / 全词 / 正则）", "Find and Replace (Case / Word / Regex)"), Shortcut: "Ctrl+H",
			Keywords: "replace find regex 替换 查找 正则",
			Run:      func() bool { w.openFindOverlay(true); return false },
		},
		{
			ID: "mod-live", Category: i18n.T("容错", "Safety"), Title: i18n.T("启用即时渲染引擎", "Enable Live Preview Engine"), Desc: i18n.T("关闭后安全降级为纯文本编辑", "Disable to fall back to plain source editing"),
			Keywords: "module livepreview fallback 容错 降级", ValueText: onOff(cfg.EnableLivePreview),
			Run: func() bool {
				w.updateConfig(func(c *config.Config) { c.EnableLivePreview = !c.EnableLivePreview })
				return false
			},
		},
		{
			ID: "check-updates", Category: i18n.T("系统", "System"), Title: i18n.T("检查软件更新 (GitHub Releases)", "Check for Updates (GitHub Releases)"),
			Desc:      i18n.Tf("当前版本 %s · 自动检查、SHA-256 校验并原地替换重启", "Current %s · Check, verify SHA-256, and update in-place", version.Display()),
			Keywords:  "update upgrade release github 检查更新 升级 版本",
			ValueText: version.Display(),
			Run:       func() bool { w.CheckForUpdatesAsync(false); return false },
		},
		{
			ID: "health", Category: i18n.T("诊断", "Diagnostics"), Title: i18n.T("查看模块健康状态与故障隔离日志", "Inspect Module Health & Fault Isolation"),
			Keywords: "health safeguard panic debug 健康 模块 诊断",
			SubStep:  w.healthStep,
		},
		{
			ID: "open-settings-json", Category: i18n.T("配置", "Settings"), Title: i18n.T("打开用户配置文件 (settings.json · 保存自动热加载)", "Open settings.json (Hot Reload)"),
			Desc:     w.settingsPath(),
			Keywords: "json settings file hot reload 配置文件 热加载",
			Run:      func() bool { w.OpenSettingsJSON(); return false },
		},
		{
			ID: "reset-config", Category: i18n.T("配置", "Settings"), Title: i18n.T("恢复全部默认配置", "Reset All Settings to Defaults"),
			Keywords: "reset default 重置 默认",
			Run: func() bool {
				if w.Store != nil {
					_ = w.Store.Reset()
					themes.ClearCustomIconTheme()
					w.notify(i18n.T("已恢复默认配置", "Defaults Restored"), i18n.T("所有设置已重置为 Typora 默认值", "All settings have been reset to defaults"), "success")
				}
				return false
			},
		},
	}

	if activePDFTab := w.activeTab(); activePDFTab != nil && activePDFTab.IsPDF && activePDFTab.PDF != nil {
		pdfTab := activePDFTab
		items = append([]palette.Item{
			{
				ID: "pdf-export-annotated", Category: "PDF", Title: i18n.T("导出带 ISO 32000 批注的 PDF 副本", "Export Annotated PDF Copy"), Shortcut: "Ctrl+Shift+S",
				Keywords: "pdf export save annot writeback 导出 保存 批注",
				Run:      func() bool { w.SavePDFWithAnnotations(pdfTab); return false },
			},
			{
				ID: "pdf-export-md", Category: "PDF", Title: i18n.T("导出 PDF 批注为 Markdown 读书笔记", "Export PDF Annotations as Markdown"),
				Keywords: "pdf markdown notes export 读书笔记 导出",
				Run:      func() bool { w.ExportPDFAnnotationsMarkdown(pdfTab); return false },
			},
			{
				ID: "pdf-cycle-paper", Category: "PDF", Title: i18n.T("切换 PDF 纸面护眼滤镜（原纸 / 护眼 / 暗夜纸）", "Cycle PDF Paper Filter (Original / Sepia / Dark)"),
				Keywords: "pdf paper sepia dark filter 纸面 护眼 暗夜",
				Run:      func() bool { w.CyclePDFPaperFilter(pdfTab); return false },
			},
			{
				ID: "pdf-toggle-click-show-note", Category: "PDF", Title: i18n.T("切换点击 PDF 评注文本时就地显示评注", "Toggle Show Note Popover on Annotated PDF Text"),
				Keywords: "pdf click note popover 评注 批注 浮层 开关",
				Run: func() bool {
					w.updateConfig(func(c *config.Config) {
						c.PDFClickShowNote = !c.PDFClickShowNote
					})
					return false
				},
			},
			{
				ID: "pdf-toggle-spread", Category: "PDF", Title: i18n.T("切换 PDF 单页 / 双页视图", "Toggle PDF Single / Spread Layout"),
				Keywords: "pdf single spread layout 单页 双页",
				Run: func() bool {
					if pdfTab.PDF.Layout == pdfview.LayoutSingle {
						pdfTab.PDF.Layout = pdfview.LayoutSpread
					} else {
						pdfTab.PDF.Layout = pdfview.LayoutSingle
					}
					return false
				},
			},
			{
				ID: "pdf-insert-note-page", Category: "PDF", Title: i18n.T("在当前页后插入空白手写笔记页", "Insert Blank Note Page After Current Page"),
				Keywords: "pdf insert note page scratchpad 插入 笔记页 空白页",
				Run:      func() bool { pdfTab.PDF.InsertNotePageAfter(pdfTab.PDF.ActivePageIdx); return false },
			},
			{
				ID: "pdf-rotate-page", Category: "PDF", Title: i18n.T("顺时针旋转当前 PDF 页面 90°", "Rotate Current PDF Page 90°"),
				Keywords: "pdf rotate page 旋转",
				Run:      func() bool { pdfTab.PDF.RotatePage(pdfTab.PDF.ActivePageIdx); return false },
			},
		}, items...)
	}

	// 动态注入全部已启用插件注册的命令，供 Ctrl+Shift+P 模糊搜索与一键执行
	if w.Plugins != nil {
		for _, pl := range w.Plugins.List() {
			if !pl.Enabled {
				continue
			}
			for _, cm := range pl.Manifest.Commands {
				plugID := pl.Manifest.ID
				plugName := pl.Manifest.Name
				cmdID := cm.ID
				cmdTitle := cm.Title
				items = append(items, palette.Item{
					ID:        "plugin:" + plugID + ":" + cmdID,
					Category:  i18n.T("插件", "Plugin"),
					Title:     cmdTitle,
					Desc:      cm.Description,
					Shortcut:  cm.Shortcut,
					ValueText: plugName,
					Keywords:  "plugin 插件 " + plugID + " " + plugName + " " + cmdID + " " + cmdTitle,
					Run: func() bool {
						w.RunPluginCommand(plugID, cmdID, cmdTitle)
						return false
					},
				})
			}
		}
	}
	for i := range items {
		if items[i].Icon == nil {
			items[i].Icon = resolvePaletteItemIcon(items[i].ID, items[i].Category)
		}
	}
	return items
}

var paletteIDIcons = map[string]*ui.SVG{
	"open-settings-view":         icons.Settings,
	"open-settings-json":         icons.Settings,
	"reset-config":               icons.Refresh,
	"check-updates":              icons.Update,
	"context-menu-install":       icons.Settings,
	"context-menu-remove":        icons.Trash,
	"language":                   icons.Globe,
	"open-plugins-center":        icons.Puzzle,
	"toggle-cursor-anim":         icons.Puzzle,
	"workspace-manager":          icons.BenchoLibrary,
	"library-import-files":       icons.BenchoImport,
	"library-import-folder":      icons.BenchoImport,
	"quick-finder":               icons.Search,
	"quick-open-file":            icons.Search,
	"workspace-search":           icons.Search,
	"find":                       icons.Search,
	"replace":                    icons.Search,
	"toggle-reading-shelf":       icons.Star,
	"recent-projects":            icons.History,
	"theme":                      icons.Palette,
	"paper-tone":                 icons.PDFPaperSepia,
	"icon-tone":                  icons.Palette,
	"import-vscode-theme":        icons.Palette,
	"scan-vscode-themes":         icons.Palette,
	"import-vscode-icons":        icons.Palette,
	"glass-effect":               icons.Palette,
	"ui-animations":              icons.Palette,
	"insert-table":               icons.Table,
	"new-doc-tab":                icons.FilePlus,
	"new-doc":                    icons.FilePlus,
	"new-workspace-file":         icons.FilePlus,
	"new-workspace-folder":       icons.FolderPlus,
	"open-file":                  icons.FileText,
	"open-folder":                icons.FolderOpen,
	"save":                       icons.PDFSave,
	"save-as":                    icons.PDFSave,
	"close-tab":                  icons.Close,
	"toggle-bullet-list":         icons.ListBullet,
	"toggle-ordered-list":        icons.ListOrdered,
	"toggle-task-list":           icons.ListTodo,
	"toggle-quote":               icons.Quote,
	"insert-hr":                  icons.Divider,
	"insert-image":               icons.Image,
	"paste-image":                icons.Image,
	"clean-unused-assets":        icons.Trash,
	"insert-inline-math":         icons.MathFormula,
	"insert-math":                icons.MathFormula,
	"insert-meeting-notes":       icons.MeetingNotes,
	"insert-code":                icons.CodeSource,
	"insert-mermaid":             icons.MermaidDiagram,
	"font-family":                icons.TypeFont,
	"ui-font-family":             icons.TypeFont,
	"ui-font-size":               icons.TypeFont,
	"import-local-font":          icons.TypeFont,
	"font-size":                  icons.TypeFont,
	"line-height":                icons.TypeFont,
	"add-annotation":             icons.Comment,
	"toggle-annotation-panel":    icons.Comment,
	"toggle-show-annotations":    icons.EyeOff,
	"export-html":                icons.BenchoShare,
	"export-pdf":                 icons.PDFSave,
	"export-embed-images":        icons.Image,
	"export-include-toc":         icons.Outline,
	"toggle-backlinks":           icons.Link,
	"sidebar":                    icons.Sidebar,
	"split-horizontal":           icons.SplitHorizontal,
	"split-vertical":             icons.SplitVertical,
	"split-switch-pane":          icons.Workspace,
	"split-close":                icons.Workspace,
	"toggle-source-mode":         icons.CodeSource,
	"text-color-picker":          icons.TextColor,
	"text-color-last":            icons.TextColor,
	"text-color-reset":           icons.TextColor,
	"zen-mode":                   icons.FocusTarget,
	"typewriter-mode":            icons.FocusTarget,
	"focus-mode":                 icons.FocusTarget,
	"mod-live":                   icons.ShieldCheck,
	"health":                     icons.ShieldCheck,
	"pdf-export-annotated":       icons.PDFSave,
	"pdf-export-md":              icons.PDFSave,
	"pdf-cycle-paper":            icons.PDFPaperSepia,
	"pdf-toggle-click-show-note": icons.Comment,
	"pdf-toggle-spread":          icons.PDFLayoutSpread,
	"pdf-insert-note-page":       icons.FilePlus,
	"pdf-rotate-page":            icons.PDFRotate,
	"ai-inline-open":             icons.Sparkles,
	"ai-translate-auto":          icons.Translate,
	"ai-to-table":                icons.Table,
	"ai-extract-key":             icons.FileText,
	"ai-open-settings":           icons.Settings,
}

func resolvePaletteItemIcon(id, category string) *ui.SVG {
	if ic, ok := paletteIDIcons[id]; ok {
		return ic
	}
	if strings.HasPrefix(id, "plugin:") {
		return icons.Puzzle
	}
	switch category {
	case i18n.T("配置", "Settings"), i18n.T("系统", "System"):
		return icons.Settings
	case i18n.T("主题", "Theme"), i18n.T("外观", "Appearance"):
		return icons.Palette
	case i18n.T("字体", "Fonts"):
		return icons.TypeFont
	case i18n.T("文档库", "Library"):
		return icons.BenchoLibrary
	case i18n.T("工作区", "Workspace"):
		return icons.Workspace
	case i18n.T("文件", "File"):
		return icons.FileText
	case i18n.T("格式", "Format"):
		return icons.Paragraph
	case i18n.T("插入", "Insert"):
		return icons.Plus
	case i18n.T("视图", "View"):
		return icons.Sidebar
	case i18n.T("编辑", "Edit"), i18n.T("搜索", "Search"):
		return icons.Search
	case i18n.T("批注", "Notes"):
		return icons.Comment
	case i18n.T("导出", "Export"):
		return icons.PDFSave
	case i18n.T("插件", "Plugin"), "Plugins":
		return icons.Puzzle
	case i18n.T("容错", "Safety"), i18n.T("诊断", "Diagnostics"):
		return icons.ShieldCheck
	case i18n.T("阅读架", "Shelf"):
		return icons.Star
	case i18n.T("AI 助手", "AI"):
		return icons.Sparkles
	default:
		return icons.Command
	}
}

func (w *WindowController) languagePickerStep() palette.Step {
	return palette.Step{
		Title:       i18n.T("选择界面语言", "Select Interface Language"),
		Placeholder: i18n.T("选择简体中文或 English…", "Choose English or 简体中文…"),
		Items: func() []palette.Item {
			cur := i18n.Normalize(string(w.currentConfig().Language))
			zhTag, enTag := "", ""
			if cur == i18n.EN {
				enTag = i18n.T("当前", "Active")
			} else {
				zhTag = i18n.T("当前", "Active")
			}
			return []palette.Item{
				{
					ID: "lang-zh", Category: "Language", Icon: icons.Globe, Title: "简体中文", Desc: "Simplified Chinese",
					Keywords: "zh zh-cn chinese 简体 中文", ValueText: zhTag,
					Run: func() bool {
						w.updateConfig(func(c *config.Config) { c.Language = config.LangZH })
						i18n.Set(string(config.LangZH))
						w.notify("已切换为简体中文", "界面语言已立即生效", "success")
						return false
					},
				},
				{
					ID: "lang-en", Category: "Language", Icon: icons.Globe, Title: "English", Desc: "英文界面",
					Keywords: "en en-us english 英文 英语", ValueText: enTag,
					Run: func() bool {
						w.updateConfig(func(c *config.Config) { c.Language = config.LangEN })
						i18n.Set(string(config.LangEN))
						w.notify("Switched to English", "Interface language updated", "success")
						return false
					},
				},
			}
		},
	}
}

func (w *WindowController) themePickerStep() palette.Step {
	return palette.Step{
		Title:       i18n.T("选择配色主题", "Select Color Theme"),
		Placeholder: i18n.T("搜索内置或已导入的 VS Code 主题名称…", "Search built-in or imported VS Code themes…"),
		Items: func() []palette.Item {
			cur := string(w.currentConfig().Theme)
			themes.EnsureAllCustomThemesLoadedAsync(w.requestUI)
			all := themes.AllSpecs()
			out := make([]palette.Item, 0, len(all)+3)
			sysTag := ""
			if cur == string(config.ThemeSystem) {
				sysTag = i18n.T("当前", "Active")
			}
			out = append(out, palette.Item{
				ID: "th-system", Category: i18n.T("自动", "Auto"), Icon: icons.Palette, Title: i18n.T("跟随操作系统外观", "Follow System Appearance"), ValueText: sysTag,
				Run: func() bool { w.updateConfig(func(c *config.Config) { c.Theme = config.ThemeSystem }); return false },
			})
			for _, sp := range all {
				spec := sp
				tag := ""
				if cur == spec.ID {
					tag = i18n.T("当前", "Active")
				}
				cat := i18n.T("内置", "Built-in")
				if spec.Source != "builtin" {
					cat = "VS Code"
				}
				out = append(out, palette.Item{
					ID: "th-" + spec.ID, Category: cat, Icon: icons.Palette, Title: spec.Name, Desc: spec.Desc, ValueText: tag,
					Run: func() bool {
						w.updateConfig(func(c *config.Config) { c.Theme = config.ThemeMode(spec.ID) })
						return false
					},
				})
			}
			out = append(out,
				palette.Item{
					ID: "th-import", Category: i18n.T("导入", "Import"), Icon: icons.FolderOpen, Title: i18n.T("导入外部 VS Code 主题 JSON 文件…", "Import VS Code Theme JSON…"),
					Run: func() bool { w.ImportVSCodeThemeDialog(); return false },
				},
				palette.Item{
					ID: "th-scan", Category: i18n.T("扫描", "Scan"), Icon: icons.Search, Title: i18n.T("扫描本机已安装的 VS Code 主题与图标包…", "Scan Local VS Code Themes & Icons…"),
					SubStep: w.scanVSCodeThemesStep,
				},
			)
			return out
		},
	}
}

func (w *WindowController) scanVSCodeThemesStep() palette.Step {
	return palette.Step{
		Title:       i18n.T("本机 VS Code 扩展主题", "Local VS Code Themes"),
		Placeholder: i18n.T("搜索 ~/.vscode/extensions 中扫描到的主题或图标包…", "Search themes or icon packs in ~/.vscode/extensions…"),
		Items: func() []palette.Item {
			vscThemes := themes.DiscoverVSCodeThemes()
			vscIcons := themes.DiscoverVSCodeIconThemes()
			out := make([]palette.Item, 0, len(vscThemes)+len(vscIcons)+2)

			for i, it := range vscIcons {
				iconItem := it
				out = append(out, palette.Item{
					ID:       fmt.Sprintf("vsc-icon-%d", i),
					Category: i18n.T("图标包", "Icon Pack"),
					Icon:     icons.Palette,
					Title:    iconItem.Label,
					Desc:     filepath.Base(iconItem.Path),
					Run: func() bool {
						w.applyVSCodeIconTheme(iconItem.Path)
						return false
					},
				})
			}
			for i, th := range vscThemes {
				themeItem := th
				out = append(out, palette.Item{
					ID:       fmt.Sprintf("vsc-th-%d", i),
					Category: i18n.T("配色主题", "Color Theme"),
					Icon:     icons.Palette,
					Title:    themeItem.Label,
					Desc:     filepath.Base(themeItem.Path),
					Run: func() bool {
						w.importVSCodeThemePath(themeItem.Path)
						return false
					},
				})
			}
			if len(out) == 0 {
				out = append(out,
					palette.Item{
						ID: "vsc-none-th", Category: i18n.T("提示", "Tip"), Icon: icons.FolderOpen, Title: i18n.T("未在 ~/.vscode/extensions 检测到主题，点击手动导入 JSON…", "No themes found in ~/.vscode/extensions — click to import JSON…"),
						Run: func() bool { w.ImportVSCodeThemeDialog(); return false },
					},
					palette.Item{
						ID: "vsc-none-ic", Category: i18n.T("提示", "Tip"), Icon: icons.FolderOpen, Title: i18n.T("手动导入 VS Code 文件图标主题 JSON…", "Manually import VS Code File Icon Theme JSON…"),
						Run: func() bool { w.ImportVSCodeIconThemeDialog(); return false },
					},
				)
			}
			return out
		},
	}
}

func (w *WindowController) recentProjectsStep() palette.Step {
	return palette.Step{
		Title:       i18n.T("最近打开的项目", "Recent Projects"),
		Placeholder: i18n.T("输入文件名或文件夹名快速切换（当前窗口原地打开）…", "Filter recent folders or files…"),
		Items: func() []palette.Item {
			cfg := w.currentConfig()
			out := make([]palette.Item, 0, len(cfg.RecentFolders)+len(cfg.RecentFiles)+2)
			curPath := ""
			if w.Host != nil {
				curPath = w.Host.State().Path
			}
			curDir := w.Sidebar.RootPath()

			for i, dir := range cfg.RecentFolders {
				d := dir
				tag := ""
				if curDir != "" && strings.EqualFold(filepath.Clean(curDir), filepath.Clean(d)) {
					tag = i18n.T("当前目录", "Current")
				}
				out = append(out, palette.Item{
					ID:        fmt.Sprintf("rec-dir-%d", i),
					Category:  i18n.T("文件夹", "Folder"),
					Icon:      icons.Folder,
					Title:     filepath.Base(d),
					Desc:      d,
					ValueText: tag,
					Keywords:  "folder dir workspace 文件夹 目录 " + d,
					Run: func() bool {
						w.OpenFolderAndFirstDoc(d)
						return false
					},
				})
			}

			for i, f := range cfg.RecentFiles {
				fp := f
				tag := ""
				if curPath != "" && strings.EqualFold(filepath.Clean(curPath), filepath.Clean(fp)) {
					tag = i18n.T("当前文件", "Current")
				}
				out = append(out, palette.Item{
					ID:        fmt.Sprintf("rec-file-%d", i),
					Category:  i18n.T("文件", "File"),
					Icon:      icons.FileText,
					Title:     filepath.Base(fp),
					Desc:      filepath.Dir(fp),
					ValueText: tag,
					Keywords:  "file doc markdown 文件 " + fp,
					Run: func() bool {
						if err := w.OpenFileInPlace(fp); err != nil {
							w.notify(i18n.T("打开文件失败", "Failed to Open File"), err.Error(), "error")
						}
						return false
					},
				})
			}

			if len(out) == 0 {
				out = append(out,
					palette.Item{
						ID: "rec-open-folder", Category: i18n.T("操作", "Action"), Icon: icons.FolderOpen, Title: i18n.T("打开笔记文件夹…", "Open Folder…"),
						Run: func() bool { w.OpenFolderDialog(); return false },
					},
					palette.Item{
						ID: "rec-open-file", Category: i18n.T("操作", "Action"), Icon: icons.File, Title: i18n.T("打开本地文件…", "Open Local File…"),
						Run: func() bool { w.OpenFileDialog(); return false },
					},
				)
			} else {
				out = append(out, palette.Item{
					ID: "rec-clear", Category: i18n.T("管理", "Manage"), Icon: icons.Trash, Title: i18n.T("清空最近打开的项目记录", "Clear Recent Projects History"),
					Run: func() bool {
						w.updateConfig(func(c *config.Config) { c.ClearRecents() })
						w.notify(i18n.T("已清空最近项目记录", "Recent History Cleared"), "", "success")
						return false
					},
				})
			}
			return out
		},
	}
}

func (w *WindowController) insertTableStep() palette.Step {
	return palette.Step{
		Title:       i18n.T("快捷创建 Notion 表格", "Insert Visual Table"),
		Placeholder: i18n.T("选择行列规格（回车立即插入可视化表格）…", "Choose dimensions (Enter to insert)…"),
		Items: func() []palette.Item {
			presets := []struct {
				rows, cols int
				title      string
				desc       string
			}{
				{2, 3, i18n.T("3 列 × 3 行（标准表）", "3 Cols × 3 Rows (Standard)"), i18n.T("表头 + 2 行数据，适合常见对比说明", "Header + 2 data rows")},
				{2, 2, i18n.T("2 列 × 3 行（双栏简表）", "2 Cols × 3 Rows (Key-Value)"), i18n.T("键值 / 参数说明表", "Compact 2-column table")},
				{3, 4, i18n.T("4 列 × 4 行（多维对比表）", "4 Cols × 4 Rows (Comparison)"), i18n.T("表头 + 3 行数据", "Header + 3 data rows")},
				{4, 5, i18n.T("5 列 × 5 行（数据明细表）", "5 Cols × 5 Rows (Data Grid)"), i18n.T("表头 + 4 行数据", "Header + 4 data rows")},
				{5, 3, i18n.T("3 列 × 6 行（纵向清单表）", "3 Cols × 6 Rows (Checklist)"), i18n.T("表头 + 5 行数据", "Header + 5 data rows")},
			}
			out := make([]palette.Item, 0, len(presets))
			for _, p := range presets {
				r, col := p.rows, p.cols
				out = append(out, palette.Item{
					ID:        fmt.Sprintf("tbl-%dx%d", r, col),
					Category:  i18n.T("表格", "Table"),
					Icon:      icons.Table,
					Title:     p.title,
					Desc:      p.desc,
					ValueText: fmt.Sprintf("%d×%d", r+1, col),
					Run: func() bool {
						w.InsertTable(r, col)
						return false
					},
				})
			}
			return out
		},
	}
}

func (w *WindowController) fontPickerStep(title string, isUI bool) palette.Step {
	return palette.Step{
		Title:       title,
		Placeholder: i18n.T("输入本机字体名称搜索（支持实时热切换）…", "Search system fonts (live preview)…"),
		Items: func() []palette.Item {
			cur := w.currentConfig().FontFamily
			if isUI {
				cur = w.currentConfig().UIFontFamily
			}
			applyFont := func(fam string) {
				// 本机系统字体直接将 Family 名传给 ui.Font.Family，无需再读盘重注册
				w.updateConfig(func(c *config.Config) {
					if isUI {
						c.UIFontFamily = fam
					} else {
						c.FontFamily = fam
					}
				})
			}

			sysFonts, _ := safeguard.RunWithFallback(w.Guard, "fonts", nil, func() []fonts.FontInfo {
				return fonts.DiscoverSystemFonts(false)
			})

			out := make([]palette.Item, 0, len(sysFonts)+2)
			defTag := ""
			if cur == "" {
				defTag = i18n.T("当前", "Active")
			}
			out = append(out,
				palette.Item{
					ID: "font-default", Category: i18n.T("预设", "Preset"), Icon: icons.TypeFont, Title: i18n.T("默认无衬线排版字体", "Default Sans Font Stack"), ValueText: defTag,
					Run: func() bool { applyFont(""); return false },
				},
				palette.Item{
					ID: "font-import", Category: i18n.T("本地", "Local"), Icon: icons.FolderOpen, Title: i18n.T("导入本地字体文件 (.ttf / .otf / .ttc)…", "Import Local Font File (.ttf / .otf / .ttc)…"),
					Run: func() bool { w.ImportLocalFontDialog(); return false },
				},
			)
			for _, f := range sysFonts {
				fam := f.Family
				tag := ""
				if strings.EqualFold(cur, fam) {
					tag = i18n.T("当前", "Active")
				}
				desc := ""
				if f.Registered {
					desc = i18n.T("已导入本地字体", "Imported local font")
				} else if f.Monospaced {
					desc = i18n.T("等宽字体", "Monospace")
				}
				out = append(out, palette.Item{
					ID:          "sysfont-" + fam,
					Category:    i18n.T("本机字体", "System Font"),
					Icon:        icons.TypeFont,
					Title:       fam,
					Desc:        desc,
					ValueText:   tag,
					PreviewFont: fam,
					Run: func() bool {
						applyFont(fam)
						w.notify(i18n.T("字体已热切换", "Font Updated"), fam, "success")
						return false
					},
				})
			}
			return out
		},
	}
}

func (w *WindowController) healthStep() palette.Step {
	return palette.Step{
		Title:       i18n.T("模块健康状态", "Module Health"),
		Placeholder: i18n.T("筛选模块名称，选中异常模块可重置恢复…", "Filter modules — select an isolated module to recover…"),
		Items: func() []palette.Item {
			snaps := w.Guard.Snapshot()
			out := make([]palette.Item, 0, len(snaps)+1)
			out = append(out, palette.Item{
				ID: "reset-all-health", Category: i18n.T("操作", "Action"), Icon: icons.Refresh, Title: i18n.T("一键恢复所有异常模块", "Recover All Isolated Modules"),
				Run: func() bool {
					w.Guard.ResetAll()
					w.notify(i18n.T("已恢复全部模块", "All Modules Recovered"), i18n.T("故障状态已重置", "Fault state cleared"), "success")
					return true
				},
			})
			for _, m := range snaps {
				mod := m
				tag := i18n.T("正常", "Healthy")
				desc := i18n.T("运行稳定（GPU 隔离边界内）", "Running smoothly in isolated guard boundary")
				if !mod.Healthy {
					tag = i18n.Tf("已隔离 (%d)", "Isolated (%d)", mod.PanicCount)
					desc = mod.LastError
				}
				out = append(out, palette.Item{
					ID: "mod-" + mod.Name, Category: i18n.T("模块", "Module"), Icon: icons.ShieldCheck, Title: mod.Name, Desc: desc, ValueText: tag,
					Run: func() bool {
						w.Guard.Reset(mod.Name)
						return true
					},
				})
			}
			return out
		},
	}
}

// OpenHealthPalette 直接打开模块健康状态列表。
func (w *WindowController) OpenHealthPalette() {
	w.Settings.Close()
	w.Palette.OpenStep(w.healthStep())
}

// OpenRecentPalette 直接打开最近打开的项目（文件 / 文件夹）切换面板。
func (w *WindowController) OpenRecentPalette() {
	w.Settings.Close()
	w.Palette.OpenStep(w.recentProjectsStep())
}

// OpenInsertTablePalette 直接打开快捷创建表格面板。
func (w *WindowController) OpenInsertTablePalette() {
	w.Settings.Close()
	w.Palette.OpenStep(w.insertTableStep())
}

// OpenScanVSCodeThemesPalette 打开扫描本机 VS Code 主题/图标包的 Quick Pick 面板。
func (w *WindowController) OpenScanVSCodeThemesPalette() {
	w.Settings.Close()
	w.Palette.OpenStep(w.scanVSCodeThemesStep())
}

// --- 动作方法 ---

func (w *WindowController) ToggleSidebar() {
	w.updateConfig(func(c *config.Config) {
		if c.ZenMode {
			c.ZenMode = false
			c.ShowSidebar = true
			return
		}
		c.ShowSidebar = !c.ShowSidebar
	})
	w.ensureWorkspaceLoaded(w.currentConfig())
}

func (w *WindowController) SetSidebarTab(tab config.SidebarTab) {
	if tab == config.SidebarSearch {
		tab = config.SidebarOutline
	}
	w.updateConfig(func(c *config.Config) { c.SidebarTab = tab })
	w.ensureWorkspaceLoaded(w.currentConfig())
}

func (w *WindowController) InsertTable(dataRows, cols int) {
	tbl := livepreview.NewTableMarkdown(dataRows, cols)
	w.insertBlockSnippet(tbl, -1)
	w.notify(i18n.T("已插入 Notion 风格表格", "Table Inserted"), i18n.T("点击任意单元格原地编辑，右侧/底部「+」可快速增行列", "Click any cell to edit; use edge \"+\" handles to add rows/columns"), "success")
}

func (w *WindowController) InsertMathBlock() {
	snippet := "$$\n\\sum_{i=1}^{n} x_i^2 = \\frac{n(n+1)(2n+1)}{6}\n$$"
	w.insertBlockSnippet(snippet, -1)
}

// InsertInlineMath 在当前光标位置插入行内 LaTeX 数学公式 $...$，并选中占位符便于直接输入。
func (w *WindowController) InsertInlineMath() {
	w.wrapSelection("$", "$", "x")
}

// InsertMeetingNotes 插入结构化会议记录 Markdown 模板（含日期、参会人、讨论要点与行动项）。
func (w *WindowController) InsertMeetingNotes() {
	today := time.Now().Format("2006-01-02")
	snippet := i18n.Tf(
		"## 会议记录（%s）\n\n- **参会人**：\n- **会议主题**：\n\n### 讨论要点\n\n- \n\n### 行动项\n\n- [ ] ",
		"## Meeting Notes (%s)\n\n- **Attendees**: \n- **Topic**: \n\n### Discussion\n\n- \n\n### Action Items\n\n- [ ] ",
		today,
	)
	w.insertBlockSnippet(snippet, -1)
	w.notify(i18n.T("已插入会议记录模板", "Meeting Notes Inserted"), i18n.T("可直接填写参会人、讨论要点与待办行动项", "Ready for attendees, discussion notes, and action items"), "success")
}

func (w *WindowController) InsertCodeBlock() {
	snippet := i18n.T("```go\n// 在此输入代码\nfmt.Println(\"Hello mdMygo\")\n```", "```go\n// Type code here\nfmt.Println(\"Hello mdMygo\")\n```")
	w.insertBlockSnippet(snippet, -1)
}

func (w *WindowController) InsertMermaidBlock() {
	snippet := i18n.T(
		"```mermaid\nflowchart TD\n    A[开始写作] --> B{是否包含图表?}\n    B -->|是| C[原生 GPU 渲染 Mermaid]\n    B -->|否| D[纯净纸感写作]\n    C --> E([导出或保存])\n    D --> E\n```",
		"```mermaid\nflowchart TD\n    A[Start Writing] --> B{Include Diagrams?}\n    B -->|Yes| C[Native GPU Mermaid]\n    B -->|No| D[Clean Paper Writing]\n    C --> E([Export or Save])\n    D --> E\n```",
	)
	w.insertBlockSnippet(snippet, -1)
	w.notify(i18n.T("已插入 Mermaid 图表", "Mermaid Diagram Inserted"), i18n.T("点击右上角「编辑源码」可实时修改并预览", "Click \"Edit Source\" to modify and preview live"), "success")
}

func (w *WindowController) ImportVSCodeThemeDialog() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: w.window(),
			Title:  i18n.T("选择 VS Code 配色主题文件 (.json)", "Select VS Code Color Theme (.json)"),
			Filters: []mygo.FileFilter{
				{Name: i18n.T("VS Code 主题 JSON", "VS Code Theme JSON"), Extensions: []string{"json", "jsonc"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		w.runOnUI(func() {
			w.importVSCodeThemePath(paths[0])
		})
	}()
}

func (w *WindowController) importVSCodeThemePath(path string) {
	var spec themes.Spec
	err := w.Guard.RunWithError("themes", func() error {
		var e error
		spec, e = themes.ImportVSCodeTheme(path, "")
		return e
	})
	if err != nil {
		w.notify(i18n.T("导入 VS Code 主题失败", "Failed to Import VS Code Theme"), err.Error(), "error")
		return
	}
	w.updateConfig(func(c *config.Config) {
		c.Theme = config.ThemeMode(spec.ID)
	})
	w.notify(i18n.T("已导入并应用主题", "Theme Imported & Applied"), spec.Name, "success")
}

func (w *WindowController) ImportVSCodeIconThemeDialog() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: w.window(),
			Title:  i18n.T("选择 VS Code 文件图标主题 (icon-theme.json)", "Select VS Code File Icon Theme (icon-theme.json)"),
			Filters: []mygo.FileFilter{
				{Name: i18n.T("VS Code 图标主题 JSON", "VS Code Icon Theme JSON"), Extensions: []string{"json"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		w.runOnUI(func() {
			w.applyVSCodeIconTheme(paths[0])
		})
	}()
}

func (w *WindowController) applyVSCodeIconTheme(path string) {
	var pack *themes.IconPack
	err := w.Guard.RunWithError("themes", func() error {
		var e error
		pack, e = themes.LoadVSCodeIconTheme(path)
		return e
	})
	if err != nil {
		w.notify(i18n.T("导入文件图标主题失败", "Failed to Import Icon Theme"), err.Error(), "error")
		return
	}
	resolvedPath := path
	if pack != nil && pack.Path != "" {
		resolvedPath = pack.Path
	}
	w.lastIconTheme = resolvedPath
	w.updateConfig(func(c *config.Config) {
		c.IconTheme = resolvedPath
	})
	name := filepath.Base(path)
	if pack != nil {
		name = pack.Name
	}
	w.notify(i18n.T("已应用文件图标主题", "File Icon Theme Applied"), name, "success")
}

func (w *WindowController) ResetIconTheme() {
	themes.ClearCustomIconTheme()
	w.lastIconTheme = "builtin"
	w.updateConfig(func(c *config.Config) {
		c.IconTheme = "builtin"
	})
	w.notify(i18n.T("已恢复内置彩色文件图标", "Built-in File Icons Restored"), "", "success")
}

func (w *WindowController) InsertLocalImageDialog() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: w.window(),
			Title:  i18n.T("选择要插入的本地图片", "Select Local Image"),
			Filters: []mygo.FileFilter{
				{Name: i18n.T("图片文件", "Image Files"), Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "bmp", "svg"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		imgPath := paths[0]
		w.runOnUI(func() {
			linkPath := imgPath
			if w.Host != nil && w.Host.State().Path != "" {
				docDir := filepath.Dir(w.Host.State().Path)
				if rel, e := filepath.Rel(docDir, imgPath); e == nil && !strings.HasPrefix(rel, ".."+string(filepath.Separator)+"..") {
					linkPath = filepath.ToSlash(rel)
				}
			}
			alt := strings.TrimSuffix(filepath.Base(imgPath), filepath.Ext(imgPath))
			w.insertBlockSnippet(fmt.Sprintf("![%s](%s)", alt, linkPath), -1)
			w.notify(i18n.T("已插入图片", "Image Inserted"), filepath.Base(imgPath), "success")
		})
	}()
}

func (w *WindowController) PasteClipboardImage() {
	w.pasteClipboardImageIntoTab(w.activeTab(), false)
}

func (w *WindowController) JumpToLine(line int) {
	if tab := w.activeTab(); tab != nil {
		tab.restoreScrollFrames = 0
		tab.outlinePos.cursor = -1
	}
	if line < 0 {
		line = 0
	}
	if line >= w.Editor.Buffer.LineCount() {
		line = w.Editor.Buffer.LineCount() - 1
	}
	off := w.Editor.Buffer.Offset(editor.Pos{Line: line, Col: 0})
	w.Editor.Select(off, off)
	top := w.Editor.LineTop(line)
	if top > 48 {
		w.Editor.SetScrollY(top - 48)
	} else {
		w.Editor.SetScrollY(0)
	}
}

func (w *WindowController) SaveCurrentOrSaveAs() {
	host := w.Host
	if host == nil {
		return
	}
	if host.State().Path == "" {
		w.SaveAsDialog()
		return
	}
	go func() {
		err := w.saveDocument(host.Save)
		w.runOnUI(func() {
			if err != nil {
				w.notify(i18n.T("保存失败", "Save Failed"), err.Error(), "error")
			} else {
				w.notify(i18n.T("已保存", "Saved"), filepath.Base(host.State().Path), "success")
			}
		})
	}()
}

func (w *WindowController) SaveAsDialog() {
	host := w.Host
	if host == nil {
		return
	}
	defaultName := "Untitled.md"
	if st := host.State(); st.Name != "" {
		defaultName = st.Name
		if filepath.Ext(defaultName) == "" {
			defaultName += ".md"
		}
	}
	go func() {
		dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      w.window(),
			Title:       i18n.T("保存 Markdown 文档", "Save Markdown Document"),
			DefaultPath: defaultName,
			Filters: []mygo.FileFilter{
				{Name: i18n.T("Markdown 文档", "Markdown Files"), Extensions: []string{"md", "markdown"}},
				{Name: i18n.T("纯文本", "Plain Text"), Extensions: []string{"txt"}},
			},
		})
		if err != nil || dest == "" {
			return
		}
		saveErr := w.saveDocument(func() error {
			return host.SaveAs(dest)
		})
		w.runOnUI(func() {
			if saveErr != nil {
				w.notify(i18n.T("保存失败", "Save Failed"), saveErr.Error(), "error")
				return
			}
			w.updateConfig(func(c *config.Config) { c.AddRecentFile(dest) })
			w.syncWindowTitle()
			w.RefreshWorkspace()
			w.notify(i18n.T("已保存", "Saved"), filepath.Base(dest), "success")
		})
	}()
}

func (w *WindowController) OpenFileDialog() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: w.window(),
			Title:  i18n.T("选择本地 Markdown / PDF / 文本文件", "Open Markdown / PDF / Text File"),
			Filters: []mygo.FileFilter{
				{Name: i18n.T("文档与 PDF", "Markdown / PDF / Text"), Extensions: []string{"md", "markdown", "mdown", "mkd", "txt", "pdf", "json"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		target := paths[0]
		w.runOnUI(func() {
			if err := w.OpenFileInPlace(target); err != nil {
				w.notify(i18n.T("打开文件失败", "Failed to Open File"), err.Error(), "error")
			}
		})
	}()
}

func (w *WindowController) ImportLocalFontDialog() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: w.window(),
			Title:  i18n.T("选择本地字体文件", "Select Local Font File"),
			Filters: []mygo.FileFilter{
				{Name: i18n.T("字体文件", "Font Files"), Extensions: []string{"ttf", "otf", "ttc", "otc"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		fontPath := paths[0]
		var family string
		regErr := w.Guard.RunWithError("fonts", func() error {
			var e error
			family, e = fonts.RegisterLocalFont(fontPath)
			return e
		})
		w.runOnUI(func() {
			if regErr != nil {
				w.notify(i18n.T("加载本地字体失败", "Failed to Load Local Font"), regErr.Error(), "error")
				return
			}
			w.lastCustomFontPath = fontPath
			if w.loadedCustomFonts == nil {
				w.loadedCustomFonts = make(map[string]bool)
			}
			w.loadedCustomFonts[fontPath] = true
			w.updateConfig(func(c *config.Config) {
				c.CustomFontPath = fontPath
				c.CustomFontPaths = append(c.CustomFontPaths, fontPath)
				c.FontFamily = family
				c.UIFontFamily = family
			})
			w.notify(i18n.T("本地字体已热加载", "Local Font Loaded"), i18n.Tf("已应用字体：%s", "Applied font: %s", family), "success")
		})
	}()
}

func (w *WindowController) OpenFolderDialog() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    w.window(),
			Title:     i18n.T("选择 Markdown 笔记文件夹", "Select Markdown Folder"),
			Directory: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		dir := paths[0]
		w.runOnUI(func() {
			w.OpenFolderAndFirstDoc(dir)
		})
	}()
}

func (w *WindowController) RefreshWorkspace() {
	cfg := w.currentConfig()
	roots := w.activeWorkspaceRoots(cfg)
	if len(roots) == 0 {
		return
	}
	openDirs := w.Sidebar.OpenDirs()
	allMode := cfg.FileViewMode == config.FileViewAll
	viewMode := cfg.FileViewMode

	refreshOne := func(root string, listAll bool) (*workspace.TreeIndex, error) {
		var idx *workspace.TreeIndex
		var err error
		if listAll {
			idx, err = workspace.NewShallowAllIndex(root)
		} else {
			idx, err = workspace.NewShallowIndex(root)
		}
		if err != nil {
			return nil, err
		}
		for _, d := range openDirs {
			if !isSubPath(root, d) {
				continue
			}
			var entries []workspace.Entry
			var derr error
			if listAll {
				entries, derr = workspace.ListDirAll(d)
			} else {
				entries, derr = workspace.ListDir(d)
			}
			if derr == nil {
				idx.ApplyDirEntries(d, entries)
			}
		}
		return idx, nil
	}

	w.Sidebar.InvalidateCaches()
	w.Sidebar.SetProjectRoots(roots)
	cacheGen := w.Sidebar.CacheGen
	w.refreshShelfMetaAsync(true)

	for _, r := range roots {
		targetRoot := r
		docsGen := w.nextSidebarScanGen("docs", targetRoot)
		var allGen uint64
		if allMode {
			allGen = w.nextSidebarScanGen("all", targetRoot)
		}
		var readmeGen uint64
		if viewMode == config.FileViewReadme {
			readmeGen = w.nextSidebarScanGen("readme", targetRoot)
		}
		if w.Win == nil {
			var idx *workspace.TreeIndex
			err := w.Guard.RunWithError("sidebar", func() error {
				var e error
				idx, e = refreshOne(targetRoot, false)
				return e
			})
			w.Sidebar.ApplyProjectIndex(targetRoot, idx, false, err)
			if allMode {
				allIdx, aerr := refreshOne(targetRoot, true)
				w.Sidebar.ApplyProjectIndex(targetRoot, allIdx, true, aerr)
			}
			if viewMode == config.FileViewReadme {
				w.Sidebar.ApplyProjectReadmes(targetRoot, workspace.ScanReadmes(targetRoot, 400))
			}
			continue
		}
		w.Sidebar.MarkProjectLoading(targetRoot, false)
		if allMode {
			w.Sidebar.MarkProjectLoading(targetRoot, true)
		}
		if viewMode == config.FileViewReadme {
			w.Sidebar.MarkProjectReadmesLoading(targetRoot)
		}
		go func(root string, dGen, aGen, rGen uint64) {
			var idx *workspace.TreeIndex
			err := w.Guard.RunWithError("sidebar", func() error {
				var e error
				idx, e = refreshOne(root, false)
				return e
			})
			var allIdx *workspace.TreeIndex
			var allErr error
			if allMode {
				allErr = w.Guard.RunWithError("sidebar", func() error {
					var e error
					allIdx, e = refreshOne(root, true)
					return e
				})
			}
			var readmes []workspace.DocMeta
			if viewMode == config.FileViewReadme {
				readmes = workspace.ScanReadmes(root, 400)
			}
			w.runOnUI(func() {
				if w.Sidebar.CacheGen != cacheGen {
					return
				}
				if w.isCurrentSidebarScanGen("docs", root, dGen) {
					w.Sidebar.ApplyProjectIndex(root, idx, false, err)
				}
				if allMode && w.isCurrentSidebarScanGen("all", root, aGen) {
					w.Sidebar.ApplyProjectIndex(root, allIdx, true, allErr)
				}
				if viewMode == config.FileViewReadme && w.isCurrentSidebarScanGen("readme", root, rGen) {
					w.Sidebar.ApplyProjectReadmes(root, readmes)
				}
			})
		}(targetRoot, docsGen, allGen, readmeGen)
	}
}

func (w *WindowController) OpenSettingsJSON() {
	if w.Store == nil {
		return
	}
	path := w.Store.Path()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		_ = w.Store.Update(func(_ *config.Config) {})
	}
	if err := w.OpenFileInPlace(path); err != nil {
		w.notify(i18n.T("打开配置文件失败", "Failed to Open Settings File"), err.Error(), "error")
	}
}

func exportColorHex(c ui.Color) string {
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

func (w *WindowController) buildExportOptions(title string, forPDF bool) workspace.ExportOptions {
	cfg := w.currentConfig()
	spec := themes.Resolve(string(cfg.Theme), false)
	if forPDF {
		// PDF 打印采用清爽亮纸配色以保证阅读与打印清晰度，同时仍保留 MathML / Mermaid SVG / Base64 图片
		spec = themes.Resolve("light", false)
	}
	baseDir := ""
	if w.Host != nil {
		if p := w.Host.State().Path; p != "" {
			baseDir = filepath.Dir(p)
		}
	}
	if baseDir == "" && w.Sidebar != nil {
		baseDir = w.Sidebar.RootPath()
	}
	isDark := spec.Dark
	return workspace.ExportOptions{
		Title:        title,
		BaseDir:      baseDir,
		EmbedImages:  cfg.ExportEmbedImages || forPDF,
		IncludeTOC:   cfg.ExportIncludeTOC && !forPDF,
		DarkTheme:    isDark,
		BgColor:      exportColorHex(spec.Background),
		SurfaceColor: exportColorHex(spec.Surface),
		TextColor:    exportColorHex(spec.Text),
		MutedColor:   exportColorHex(spec.TextMuted),
		BorderColor:  exportColorHex(spec.Border),
		AccentColor:  exportColorHex(spec.Accent),
		RenderMermaid: func(src string) string {
			return livepreview.RenderMermaidSVG(src, isDark)
		},
	}
}

func (w *WindowController) ExportHTMLDialog() {
	src := w.Editor.Buffer.String()
	title := "Untitled"
	defaultName := "document.html"
	if w.Host != nil {
		st := w.Host.State()
		if st.Name != "" {
			base := strings.TrimSuffix(st.Name, filepath.Ext(st.Name))
			title = base
			defaultName = base + ".html"
		}
	}
	opts := w.buildExportOptions(title, false)
	go func() {
		dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      w.window(),
			Title:       i18n.T("导出为自包含单文件 HTML", "Export Self-Contained HTML"),
			DefaultPath: defaultName,
			Filters:     []mygo.FileFilter{{Name: i18n.T("HTML 文件", "HTML Files"), Extensions: []string{"html", "htm"}}},
		})
		if err != nil || dest == "" {
			return
		}
		exportErr := w.Guard.RunWithError("export", func() error {
			return workspace.WriteExportHTMLWithOptions(dest, src, opts)
		})
		w.runOnUI(func() {
			if exportErr != nil {
				w.notify(i18n.T("导出 HTML 失败", "HTML Export Failed"), exportErr.Error(), "error")
			} else {
				w.notify(i18n.T("已导出自包含 HTML", "Exported Self-Contained HTML"), filepath.Base(dest), "success")
			}
		})
	}()
}

// ExportPDFDialog 弹出保存对话框并调用系统 Edge / Chrome 无头打印引擎一键导出高质量 PDF。
func (w *WindowController) ExportPDFDialog() {
	src := w.Editor.Buffer.String()
	title := "Untitled"
	defaultName := "document.pdf"
	if w.Host != nil {
		st := w.Host.State()
		if st.Name != "" {
			base := strings.TrimSuffix(st.Name, filepath.Ext(st.Name))
			title = base
			defaultName = base + ".pdf"
		}
	}
	opts := w.buildExportOptions(title, true)
	go func() {
		dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      w.window(),
			Title:       i18n.T("导出为 PDF 文档", "Export to PDF"),
			DefaultPath: defaultName,
			Filters:     []mygo.FileFilter{{Name: i18n.T("PDF 文件", "PDF Files"), Extensions: []string{"pdf"}}},
		})
		if err != nil || dest == "" {
			return
		}
		w.runOnUI(func() {
			w.notify(i18n.T("正在导出 PDF…", "Exporting PDF…"), filepath.Base(dest), "info")
		})
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		exportErr := w.Guard.RunWithError("export", func() error {
			return workspace.ExportPDF(ctx, dest, src, opts)
		})
		w.runOnUI(func() {
			if exportErr != nil {
				w.notify(i18n.T("导出 PDF 失败", "PDF Export Failed"), exportErr.Error(), "error")
			} else {
				w.notify(i18n.T("已导出 PDF", "Exported PDF"), filepath.Base(dest), "success")
			}
		})
	}()
}

// CleanUnusedAssetsDialog 扫描工作区 assets/ 目录下的未引用冗余图片，弹窗二次确认后安全移入系统回收站。
func (w *WindowController) CleanUnusedAssetsDialog() {
	root := w.workspaceRootDir()
	if root == "" {
		w.notify(i18n.T("请先打开工作区文件夹", "Open a Workspace Folder First"), i18n.T("未打开笔记文件夹时无法扫描 assets/ 目录", "Cannot scan assets/ without an open workspace folder"), "warning")
		return
	}
	w.notify(i18n.T("正在扫描未引用图片…", "Scanning Unused Images…"), filepath.Base(root), "info")
	go func(wsRoot string) {
		rep, err := workspace.FindUnusedAssets(wsRoot)
		if err != nil {
			w.runOnUI(func() {
				w.notify(i18n.T("扫描图片失败", "Asset Scan Failed"), err.Error(), "error")
			})
			return
		}
		if len(rep.UnusedPaths) == 0 {
			w.runOnUI(func() {
				w.notify(i18n.T("工作区很整洁", "Workspace Is Clean"), i18n.Tf("共检查 %d 张图片，未发现冗余未引用图片", "Checked %d images; no unused assets found", rep.TotalAssets), "success")
			})
			return
		}
		var preview strings.Builder
		limit := min(len(rep.UnusedPaths), 6)
		for i := 0; i < limit; i++ {
			rel, rerr := filepath.Rel(wsRoot, rep.UnusedPaths[i])
			if rerr != nil {
				rel = filepath.Base(rep.UnusedPaths[i])
			}
			preview.WriteString("• ")
			preview.WriteString(filepath.ToSlash(rel))
			preview.WriteByte('\n')
		}
		if len(rep.UnusedPaths) > limit {
			fmt.Fprintf(&preview, i18n.T("… 等共 %d 张未引用图片\n", "… and %d unused images in total\n"), len(rep.UnusedPaths))
		}
		sizeKB := float64(rep.TotalBytes) / 1024.0
		sizeLabel := fmt.Sprintf("%.1f KB", sizeKB)
		if sizeKB >= 1024 {
			sizeLabel = fmt.Sprintf("%.2f MB", sizeKB/1024.0)
		}

		res, dlgErr := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:             w.window(),
			Type:               mygo.MessageWarning,
			Title:              i18n.T("清理工作区未引用图片", "Clean Unused Workspace Images"),
			Message:            i18n.Tf("在 assets 目录中发现 %d 张未被引用的冗余图片（共约 %s）", "Found %d unreferenced images in assets/ (~%s)", len(rep.UnusedPaths), sizeLabel),
			Detail:             preview.String() + i18n.T("\n点击「移入回收站」将把这些图片安全移至系统回收站，可随时还原。", "\nClick \"Move to Trash\" to safely move these images to the system recycle bin."),
			Buttons:            []string{i18n.T("移入回收站", "Move to Trash"), i18n.T("取消", "Cancel")},
			DefaultButton:      1,
			CancelButton:       1,
			DestructiveButtons: []int{0},
		})
		if dlgErr != nil || res.Button != 0 {
			return
		}
		moved := 0
		failed := 0
		for _, p := range rep.UnusedPaths {
			if err := moveToTrash(p); err != nil {
				failed++
			} else {
				moved++
			}
		}
		w.runOnUI(func() {
			if failed > 0 {
				w.notify(i18n.T("部分图片移入回收站失败", "Some Images Failed to Move to Trash"), i18n.Tf("成功 %d 张，失败 %d 张", "%d moved, %d failed", moved, failed), "warning")
			} else {
				w.notify(i18n.T("已清理未引用图片", "Unused Images Cleaned"), i18n.Tf("已将 %d 张冗余图片安全移入回收站（释放约 %s）", "Moved %d unused images to trash (~%s freed)", moved, sizeLabel), "success")
			}
		})
	}(root)
}

func (w *WindowController) installContextMenuAsync() {
	go func() {
		err := w.Guard.RunWithError("integration", func() error {
			return integration.InstallContextMenu("")
		})
		w.runOnUI(func() {
			if err != nil {
				w.notify(i18n.T("注册右键菜单失败", "Failed to Register Context Menu"), err.Error(), "error")
			} else {
				w.ctxMenuInstalled = true
				w.ctxMenuChecked = true
				w.ctxMenuChecking = false
				w.notify(i18n.T("已注册系统右键菜单", "Context Menu Registered"), i18n.T("现在可以右键任意文件或文件夹选择「用 mdMygo 打开」", "Right-click any file or folder in Explorer to \"Open with mdMygo\""), "success")
			}
		})
	}()
}

func (w *WindowController) removeContextMenuAsync() {
	go func() {
		_ = integration.UninstallContextMenu()
		w.runOnUI(func() {
			w.ctxMenuInstalled = false
			w.ctxMenuChecked = true
			w.ctxMenuChecking = false
			w.notify(i18n.T("已移除右键菜单", "Context Menu Removed"), i18n.T("已清理用户级注册表项", "User registry entries cleaned"), "success")
		})
	}()
}

func (w *WindowController) openFileFromTree(path string) {
	if err := w.OpenFileInPlace(path); err != nil {
		w.notify(i18n.T("打开文件失败", "Failed to Open File"), err.Error(), "error")
	}
}

func (w *WindowController) copyTextToClipboard(text string) {
	mygo.Clipboard.WriteText(text)
	w.notify(i18n.T("已复制到剪贴板", "Copied to Clipboard"), "", "success")
}

func (w *WindowController) revealPath(path string) {
	go func() {
		if err := integration.RevealInFileManager(path); err != nil {
			w.runOnUI(func() {
				w.notify(i18n.T("无法打开资源管理器", "Unable to Reveal in File Manager"), err.Error(), "error")
			})
		}
	}()
}

func (w *WindowController) openWithDefaultApp(path string) {
	go func() {
		if err := integration.OpenWithDefaultApp(path); err != nil {
			w.runOnUI(func() {
				w.notify(i18n.T("无法用默认程序打开", "Unable to Open with Default App"), err.Error(), "error")
			})
		}
	}()
}

func (w *WindowController) syncWindowTitle() {
	if w.Win == nil || w.Host == nil {
		return
	}
	name := w.Host.State().Name
	if name == "" {
		w.Win.SetTitle("mdMygo")
	} else {
		w.Win.SetTitle(name + " - mdMygo")
	}
}

func (w *WindowController) currentConfig() config.Config {
	if w.Store == nil {
		return config.Default()
	}
	return w.Store.Get()
}

func (w *WindowController) settingsPath() string {
	if w.Store == nil {
		return ""
	}
	return w.Store.Path()
}

func (w *WindowController) updateConfig(mutate func(*config.Config)) {
	if w.Store == nil {
		return
	}
	// Update 会把内存中的最新配置（含防抖中未落盘的部分）一并写盘，因此取消待执行的防抖写入
	w.cancelPendingConfigSave()
	_ = w.Store.Update(mutate)
	cfg := w.Store.Get()
	if !cfg.EnableLivePreview {
		for _, pane := range w.Panes {
			if pane == nil {
				continue
			}
			for _, tab := range pane.Tabs {
				w.clearTypingStyle(tab)
			}
		}
	}
	i18n.Set(string(cfg.Language))
}

// configSaveDebounce 是滑块等高频控件变更后延迟落盘的防抖间隔。
const configSaveDebounce = 300 * time.Millisecond

// updateConfigLive 供滑块拖动等高频交互使用：仅更新内存配置（下一帧即生效），
// 并在停止变化 configSaveDebounce 后统一落盘一次，避免每帧同步写盘与热重载自激。
func (w *WindowController) updateConfigLive(mutate func(*config.Config)) {
	if w.Store == nil {
		return
	}
	w.Store.UpdateMemoryOnly(mutate)
	w.cfgSaveMu.Lock()
	if w.cfgSaveTimer != nil {
		w.cfgSaveTimer.Stop()
	}
	w.cfgSaveTimer = time.AfterFunc(configSaveDebounce, w.flushConfigSave)
	w.cfgSaveMu.Unlock()
}

func (w *WindowController) cancelPendingConfigSave() bool {
	w.cfgSaveMu.Lock()
	defer w.cfgSaveMu.Unlock()
	if w.cfgSaveTimer == nil {
		return false
	}
	w.cfgSaveTimer.Stop()
	w.cfgSaveTimer = nil
	return true
}

// flushConfigSave 立即落盘防抖中的配置（无待写入时为空操作）。
func (w *WindowController) flushConfigSave() {
	if w.cancelPendingConfigSave() && w.Store != nil {
		_ = w.Store.Save()
	}
}

func (w *WindowController) ReloadPlugins() {
	if w.Plugins == nil {
		return
	}
	cfg := w.currentConfig()
	w.Plugins.SetDisabledList(cfg.DisabledPlugins)
	var count int
	_ = w.Guard.Run("plugins", func() {
		list, _ := w.Plugins.Reload()
		count = len(list)
	})
	w.syncActivePluginColorPicker()
	w.notify(i18n.T("已重新扫描插件", "Plugins Rescanned"), i18n.Tf("当前共发现 %d 个插件", "Found %d plugins", count), "success")
}

func (w *WindowController) OpenPluginsDir() {
	dir := plugins.DefaultPluginsDir()
	if w.Plugins != nil {
		dir = w.Plugins.PrimaryDir()
	}
	_ = os.MkdirAll(dir, 0o755)
	w.revealPath(dir)
}

func (w *WindowController) InstallStarterPlugins() {
	if w.Plugins == nil {
		return
	}
	var count int
	err := w.Guard.RunWithError("plugins", func() error {
		var e error
		count, e = w.Plugins.InstallStarterPlugins(true)
		return e
	})
	if err != nil {
		w.notify(i18n.T("安装示例插件失败", "Failed to Install Starter Plugins"), err.Error(), "error")
		return
	}
	w.notify(i18n.T("示例插件已就绪", "Starter Plugins Ready"), i18n.Tf("已安装 %d 个插件（Zotero 文献引用 / 英文 Markdown 翻译）", "Installed %d plugins (Zotero Citation / Markdown Translator)", count), "success")
}

func (w *WindowController) TogglePluginEnabled(id string, enabled bool) {
	w.updateConfig(func(c *config.Config) {
		out := make([]string, 0, len(c.DisabledPlugins)+1)
		for _, d := range c.DisabledPlugins {
			if d != id {
				out = append(out, d)
			}
		}
		if !enabled {
			out = append(out, id)
		}
		c.DisabledPlugins = out
	})
	if w.Plugins != nil {
		w.Plugins.SetDisabledList(w.currentConfig().DisabledPlugins)
		w.syncActivePluginColorPicker()
	}
}

func (w *WindowController) SetPluginSetting(pluginID, key, value string) {
	w.updateConfig(func(c *config.Config) {
		if c.PluginSettings == nil {
			c.PluginSettings = make(map[string]map[string]string)
		}
		if c.PluginSettings[pluginID] == nil {
			c.PluginSettings[pluginID] = make(map[string]string)
		}
		c.PluginSettings[pluginID][key] = value
	})
	w.syncActivePluginColorPicker()
}

func (w *WindowController) syncActivePluginColorPicker() {
	if w.Plugins == nil {
		colorpicker.SetActiveRosette(nil)
		return
	}
	plug, cp, ok := w.Plugins.ActiveColorPicker(w.currentConfig().PluginSettings)
	if !ok || !strings.EqualFold(cp.Style, "rosette") {
		colorpicker.SetActiveRosette(nil)
		return
	}
	parseColors := func(list []string) []ui.Color {
		out := make([]ui.Color, 0, len(list))
		for _, hx := range list {
			if col, valid := colorpicker.ParseHex(hx); valid {
				out = append(out, col)
			}
		}
		return out
	}
	spec := &colorpicker.RosetteSpec{
		PluginID:  plug.Manifest.ID,
		GlowRing:  cp.GlowRing,
		Diameter:  cp.Diameter,
		OuterRing: parseColors(cp.OuterRing),
		InnerRing: parseColors(cp.InnerRing),
	}
	if center, valid := colorpicker.ParseHex(cp.CenterColor); valid {
		spec.CenterColor = center
	}
	colorpicker.SetActiveRosette(spec)
}

// RunPluginCommand 在后台协程与 safeguard 故障边界中异步执行插件命令，避免阻塞 GPU 主线程。
func (w *WindowController) RunPluginCommand(pluginID, cmdID, cmdTitle string) {
	if w.Plugins == nil {
		return
	}
	b := w.Editor.Buffer
	// 绑定发起时的目标标签页 / 编辑器 / 缓冲区与版本号，插件异步返回后只写回到原文档
	target := pluginTarget{
		tab:     w.activeTab(),
		editor:  w.Editor,
		buf:     b,
		host:    w.Host,
		version: b.Version(),
	}
	content := b.String()
	selStart, selEnd := 0, 0
	selText := ""
	if sels := w.Editor.Selections(); len(sels) > 0 {
		selStart, selEnd = sels[0].Start(), sels[0].End()
		if selEnd < selStart {
			selStart, selEnd = selEnd, selStart
		}
		if selEnd > selStart {
			selText = b.Slice(selStart, selEnd)
		}
	}
	pos := w.Editor.CursorPos()
	docPath, docName := "", "Untitled.md"
	if w.Host != nil {
		st := w.Host.State()
		docPath = st.Path
		if st.Name != "" {
			docName = st.Name
		}
	}
	target.selStart, target.selEnd = selStart, selEnd
	target.path = docPath
	wsRoot := w.Sidebar.RootPath()
	var userCfg map[string]string
	if ps := w.currentConfig().PluginSettings; ps != nil {
		if m, ok := ps[pluginID]; ok {
			userCfg = make(map[string]string, len(m))
			for k, v := range m {
				userCfg[k] = v
			}
		}
	}

	req := plugins.Request{
		Document: plugins.DocumentContext{
			Path:           docPath,
			Name:           docName,
			Content:        content,
			Selection:      selText,
			SelectionStart: selStart,
			SelectionEnd:   selEnd,
			CursorLine:     pos.Line,
			CursorCol:      pos.Col,
		},
		Workspace: wsRoot,
	}

	w.notify(i18n.T("正在运行插件", "Running Plugin"), cmdTitle, "info")

	go func() {
		var resp plugins.Response
		err := w.Guard.RunWithError("plugins", func() error {
			var e error
			resp, e = w.Plugins.Execute(context.Background(), pluginID, cmdID, req, userCfg)
			return e
		})
		w.runOnUI(func() {
			if err != nil {
				w.notify(i18n.T("插件执行失败", "Plugin Execution Failed"), err.Error(), "error")
				return
			}
			w.applyPluginResponse(resp, target)
		})
	}()
}

// pluginTarget 记录插件命令发起时的目标文档，防止异步回调期间切换标签或继续输入后写串文档。
type pluginTarget struct {
	tab      *EditorTab
	editor   *editor.State
	buf      *editor.Buffer
	host     DocumentHost
	path     string
	version  uint64
	selStart int
	selEnd   int
}

// pluginTargetAlive 判断发起插件时的目标文档是否仍然打开且仍绑定同一缓冲区与磁盘路径。
func (w *WindowController) pluginTargetAlive(t pluginTarget) bool {
	if t.buf == nil || t.editor == nil || t.editor.Buffer != t.buf {
		return false
	}
	if t.host != nil && t.host.State().Path != t.path {
		return false
	}
	if t.tab == nil {
		return w.Editor == t.editor
	}
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, tab := range pane.Tabs {
			if tab == t.tab {
				return tab.Editor == t.editor && tab.Host == t.host
			}
		}
	}
	return false
}

func (w *WindowController) applyPluginResponse(resp plugins.Response, t pluginTarget) {
	editsDoc := false
	switch resp.Action {
	case plugins.ActionReplaceSelection, plugins.ActionInsertAtCursor, plugins.ActionReplaceDocument, plugins.ActionAppendDocument, plugins.ActionSetTextColor:
		editsDoc = true
	}
	if editsDoc {
		alive := w.pluginTargetAlive(t)
		// 追加到文末与偏移量无关，仅要求目标文档仍在；其余操作依赖发起时的偏移/内容，要求版本未变
		stale := !alive || (resp.Action != plugins.ActionAppendDocument && t.buf.Version() != t.version)
		if stale {
			if resp.Text != "" {
				mygo.Clipboard.WriteText(resp.Text)
			}
			w.notify(i18n.T("插件结果未写回", "Plugin Output Not Applied"), i18n.T("运行期间文档已被切换、关闭或修改，为避免写错位置已放弃写回；结果已复制到剪贴板", "Document changed or closed while running; output copied to clipboard instead"), "warning")
			return
		}
	}

	b := t.buf
	clamp := func(v int) int {
		if v < 0 {
			return 0
		}
		if v > b.Len() {
			return b.Len()
		}
		return v
	}
	afterEdit := func() {
		ver := b.Version()
		if t.tab != nil {
			t.tab.lastObservedEditVer = ver
			if t.tab == w.activeTab() {
				w.lastObservedEditVer = ver
			}
			w.syncTabBufferToHost(t.tab)
		} else {
			w.lastObservedEditVer = ver
			if t.host != nil {
				t.host.Set(b.String())
			}
		}
		w.cachedValid = false
	}

	switch resp.Action {
	case plugins.ActionReplaceSelection:
		s, e := clamp(t.selStart), clamp(t.selEnd)
		b.Edit(editor.Edit{Start: s, End: e, Text: resp.Text})
		t.editor.Select(s+len(resp.Text), s+len(resp.Text))
		afterEdit()
	case plugins.ActionInsertAtCursor:
		s := clamp(t.selEnd)
		b.Edit(editor.Edit{Start: s, End: s, Text: resp.Text})
		t.editor.Select(s+len(resp.Text), s+len(resp.Text))
		afterEdit()
	case plugins.ActionReplaceDocument:
		b.Edit(editor.Edit{Start: 0, End: b.Len(), Text: resp.Text})
		t.editor.Select(0, 0)
		afterEdit()
	case plugins.ActionAppendDocument:
		end := b.Len()
		b.Edit(editor.Edit{Start: end, End: end, Text: resp.Text})
		t.editor.Select(b.Len(), b.Len())
		afterEdit()
	case plugins.ActionOpenFile:
		if resp.FilePath != "" {
			if err := w.OpenFileInPlace(resp.FilePath); err != nil {
				w.notify(i18n.T("插件打开文件失败", "Plugin Failed to Open File"), err.Error(), "error")
				return
			}
		}
	case plugins.ActionSetTextColor:
		if hex, ok := livepreview.NormalizeTextColor(resp.Color); ok && t.editor != nil {
			s, e := clamp(t.selStart), clamp(t.selEnd)
			if e > s {
				t.editor.Select(s, e)
				if livepreview.SetSelectionTextColor(t.editor, hex) {
					afterEdit()
				}
			}
		}
	case plugins.ActionSetAnnotationColor:
		if strings.TrimSpace(resp.Color) != "" {
			w.setAnnotationColorPreference(resp.Color)
		}
	}

	if resp.Notice != "" {
		kind := resp.NoticeType
		if kind == "" {
			kind = "success"
		}
		w.notify(i18n.T("插件完成", "Plugin Finished"), resp.Notice, kind)
	}
}

func (w *WindowController) syncBufferToHost() {
	if tab := w.activeTab(); tab != nil {
		w.syncTabBufferToHost(tab)
		return
	}
	if w.Host != nil && w.Editor != nil && w.Editor.Buffer != nil {
		w.Host.Set(docstore.BufferText(w.Editor.Buffer))
	}
}

func (w *WindowController) notify(title, desc, kind string) {
	w.pendingNotice = &noticeMsg{title: title, desc: desc, kind: kind}
}

func (w *WindowController) requestUI() {
	w.runOnUI(func() {})
}

func (w *WindowController) runOnUI(fn func()) bool {
	// 在锁内同时快照 closed 与 Win，避免判空后被 DetachWindow 置 nil 引发空指针。
	w.winMu.Lock()
	closed, win := w.closed, w.Win
	w.winMu.Unlock()
	if closed {
		return false
	}
	if win != nil {
		win.Update(fn)
		return true
	}
	if fn != nil {
		fn()
	}
	return true
}

func isSubPath(root, target string) bool {
	if root == "" || target == "" {
		return false
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

var _ DocumentHost = (*docstore.Manager)(nil)
