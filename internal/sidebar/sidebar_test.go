package sidebar

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/egoist/mygo/ui"
)

func setupSidebarInlineTest(t *testing.T) (*State, string, string, string, *[]string, *[]string, *ui.Tester) {
	t.Helper()

	tmpDir := t.TempDir()
	readmePath := filepath.Join(tmpDir, "README.md")
	planPath := filepath.Join(tmpDir, "backend_replication_plan.md")
	if err := os.WriteFile(readmePath, []byte("# README\n"), 0o644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}
	if err := os.WriteFile(planPath, []byte("# Plan\n"), 0o644); err != nil {
		t.Fatalf("write backend_replication_plan.md: %v", err)
	}

	st := New()
	if err := st.LoadFolder(tmpDir); err != nil {
		t.Fatalf("LoadFolder: %v", err)
	}

	var renamedCalls []string
	var createdFiles []string
	props := Props{
		ActiveTab:      config.SidebarFiles,
		WorkspaceRoots: []string{tmpDir},
		FileViewMode:   config.FileViewDocs,
		OnRenamePath: func(oldPath, newName string) {
			renamedCalls = append(renamedCalls, oldPath+"->"+newName)
		},
		OnCreateFile: func(dir, name string) {
			createdFiles = append(createdFiles, dir+"->"+name)
		},
	}

	tester := ui.NewTester(func(c *ui.Context) {
		st.View(c, props)
	}, 320, 520)
	tester.Frame()

	return st, tmpDir, readmePath, planPath, &renamedCalls, &createdFiles, tester
}

func TestInlineRenameCancelOnOutsideClick(t *testing.T) {
	st, _, _, planPath, renamedCalls, _, tester := setupSidebarInlineTest(t)

	planRect, ok := tester.Find("backend_replication_plan.md")
	if !ok {
		t.Fatalf("expected backend_replication_plan.md in sidebar, got texts=%v", tester.Texts())
	}

	// 1. BeginRename activates inline rename row.
	st.BeginRename(planPath)
	tester.Frame()
	if st.InlineMode != InlineRename {
		t.Fatalf("expected InlineMode=InlineRename, got %v", st.InlineMode)
	}

	// 2. Clicking inside the inline input row keeps rename active.
	tester.ClickAt(planRect.X+40, planRect.Y+planRect.H*0.5)
	tester.Frame()
	if st.InlineMode != InlineRename {
		t.Fatalf("expected clicking inside inline row to keep InlineRename active, got %v", st.InlineMode)
	}

	// 3. Clicking blank area outside the inline row cancels rename without committing.
	tester.ClickAt(160, 480)
	tester.Frame()
	if st.InlineMode != InlineNone {
		t.Fatalf("expected clicking blank area outside inline row to cancel rename, got %v", st.InlineMode)
	}
	if len(*renamedCalls) != 0 {
		t.Fatalf("expected no OnRenamePath call on outside click, got %v", *renamedCalls)
	}
	if !tester.HasText("backend_replication_plan.md") {
		t.Fatalf("expected original file name restored in tree, got texts=%v", tester.Texts())
	}
}

func TestInlineNewFileCancelOnOutsideClick(t *testing.T) {
	st, tmpDir, _, _, _, createdFiles, tester := setupSidebarInlineTest(t)

	st.BeginNewFile(tmpDir)
	tester.Frame()
	if st.InlineMode != InlineNewFile {
		t.Fatalf("expected InlineMode=InlineNewFile, got %v", st.InlineMode)
	}

	// Clicking blank area outside the inline creation row cancels without creating a file.
	tester.ClickAt(160, 480)
	tester.Frame()
	if st.InlineMode != InlineNone {
		t.Fatalf("expected clicking blank area to cancel InlineNewFile, got %v", st.InlineMode)
	}
	if len(*createdFiles) != 0 {
		t.Fatalf("expected no OnCreateFile call on outside click, got %v", *createdFiles)
	}
}

func TestInlineRenameCancelButtonEscAndSubmit(t *testing.T) {
	st, _, _, planPath, renamedCalls, _, tester := setupSidebarInlineTest(t)

	// 1. Clicking the cancel (×) button cancels rename.
	st.BeginRename(planPath)
	tester.Frame()
	info, ok := tester.Access("取消 (Esc)")
	if !ok {
		info, ok = tester.Access("Cancel (Esc)")
	}
	if !ok {
		t.Fatalf("expected inline cancel button in accessibility tree")
	}
	tester.ClickAt(info.Bounds.X+info.Bounds.W*0.5, info.Bounds.Y+info.Bounds.H*0.5)
	tester.Frame()
	if st.InlineMode != InlineNone {
		t.Fatalf("expected clicking cancel button to cancel rename, got %v", st.InlineMode)
	}
	if len(*renamedCalls) != 0 {
		t.Fatalf("expected no OnRenamePath call on cancel button click, got %v", *renamedCalls)
	}

	// 2. Pressing Esc cancels rename.
	st.BeginRename(planPath)
	tester.Frame()
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if st.InlineMode != InlineNone {
		t.Fatalf("expected pressing Escape to cancel rename, got %v", st.InlineMode)
	}
	if len(*renamedCalls) != 0 {
		t.Fatalf("expected no OnRenamePath call on Escape, got %v", *renamedCalls)
	}

	// 3. Pressing Enter commits rename with edited draft.
	st.BeginRename(planPath)
	st.InlineDraft = "renamed_plan.md"
	tester.Frame()
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if st.InlineMode != InlineNone {
		t.Fatalf("expected InlineMode=InlineNone after Enter commit, got %v", st.InlineMode)
	}
	want := planPath + "->renamed_plan.md"
	if len(*renamedCalls) != 1 || (*renamedCalls)[0] != want {
		t.Fatalf("expected OnRenamePath %q, got %v", want, *renamedCalls)
	}
}

func TestSidebarTabAndFileViewTransitions(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "README.md"), []byte("# Title\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	st := New()
	if err := st.LoadFolder(tmpDir); err != nil {
		t.Fatal(err)
	}

	activeTab := config.SidebarOutline
	viewMode := config.FileViewDocs

	tester := ui.NewTester(func(c *ui.Context) {
		st.View(c, Props{
			ActiveTab:      activeTab,
			WorkspaceRoots: []string{tmpDir},
			FileViewMode:   viewMode,
			OutlineOn:      true,
			OnChangeTab: func(tab config.SidebarTab) {
				activeTab = tab
			},
			OnChangeFileViewMode: func(m config.FileViewMode) {
				viewMode = m
			},
		})
	}, 320, 560)
	tester.Frame()

	// Outline -> Files
	if err := tester.Click("文件"); err != nil {
		t.Fatalf("click 文件 tab failed: %v", err)
	}
	tester.Frame()
	if activeTab != config.SidebarFiles || st.tabDir != 1 {
		t.Fatalf("expected Outline->Files with tabDir=1, got tab=%v dir=%v", activeTab, st.tabDir)
	}
	if !tester.HasText("README.md") {
		t.Fatalf("expected file tree rendered after switching to Files")
	}

	// Switch file view mode Docs -> All
	if err := tester.Click("全部"); err != nil {
		t.Fatalf("click 全部 view mode failed: %v", err)
	}
	tester.Frame()
	if viewMode != config.FileViewAll {
		t.Fatalf("expected FileViewAll after clicking 全部, got %v", viewMode)
	}

	// Files -> Search
	if err := tester.Click("搜索"); err != nil {
		t.Fatalf("click 搜索 tab failed: %v", err)
	}
	tester.Frame()
	if activeTab != config.SidebarSearch || st.tabDir != 1 {
		t.Fatalf("expected Files->Search with tabDir=1, got tab=%v dir=%v", activeTab, st.tabDir)
	}

	// Search -> Outline (reverse direction)
	if err := tester.Click("大纲"); err != nil {
		t.Fatalf("click 大纲 tab failed: %v", err)
	}
	tester.Frame()
	if activeTab != config.SidebarOutline || st.tabDir != -1 {
		t.Fatalf("expected Search->Outline with tabDir=-1, got tab=%v dir=%v", activeTab, st.tabDir)
	}
}

func TestSidebarActiveTabLabelVisibleOverPill(t *testing.T) {
	st := New()
	tester := ui.NewTester(func(c *ui.Context) {
		st.View(c, Props{
			ActiveTab: config.SidebarOutline,
			OutlineOn: true,
		})
	}, 320, 400)
	tester.Frame()

	rect, ok := tester.Find("大纲")
	if !ok || rect.W <= 0 || rect.H <= 0 {
		t.Fatalf("expected 大纲 label bounds, ok=%v rect=%+v", ok, rect)
	}

	img := tester.Image()
	bg := img.RGBAAt(int(rect.X)-1, int(rect.Y))
	darkInkPixels := 0
	for y := int(rect.Y); y < int(rect.Y+rect.H); y++ {
		for x := int(rect.X); x < int(rect.X+rect.W); x++ {
			px := img.RGBAAt(x, y)
			// Count pixels noticeably darker than the white pill background (text glyphs).
			if px != bg && int(px.R)+int(px.G)+int(px.B) < int(bg.R)+int(bg.G)+int(bg.B)-60 {
				darkInkPixels++
			}
		}
	}
	if darkInkPixels < 8 {
		t.Fatalf("expected visible 大纲 text glyphs over active pill background, got only %d dark pixels (bg=%v)", darkInkPixels, bg)
	}
}
