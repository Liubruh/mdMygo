package docstore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui/editor"
)

func externalFile(t *testing.T, base string) (*Manager, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "external.md")
	if err := os.WriteFile(path, []byte(base), 0600); err != nil {
		t.Fatal(err)
	}
	m := New("", "")
	if _, err := m.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	return m, path
}

func TestExternalMerge(t *testing.T) {
	tests := []struct {
		name, base, local, disk, want string
		conflict                      bool
	}{
		{"different paragraphs", "## 名额\n请求号\n\n正文", "## 名额\n**请求号**\n\n正文", "## 名额\n请求号\n\nAI 的正文", "## 名额\n**请求号**\n\nAI 的正文", false},
		{"same line separate ranges", "中文内容，段落结尾", "**中文**内容，段落结尾", "中文内容，新的结尾", "**中文**内容，新的结尾", false},
		{"several regions", "A\nB\nC\nD\nE\nF\n", "A\nB2\nC\nD\nE2\nF\n", "X\nA\nB\nC\nE\nF\nG\n", "X\nA\nB2\nC\nE2\nF\nG\n", false},
		{"same edit once", "a\nb\nc", "a!\nb\nc", "a!\nb\nc!", "a!\nb\nc!", false},
		{"windows line endings", "A\r\n原文\r\n", "A\r\n**原文**\r\n", "标题\r\nA\r\n原文\r\n", "标题\r\nA\r\n**原文**\r\n", false},
		{"same insertion point", "abc", "a你bc", "a我bc", "a你bc", true},
		{"same passage", "优惠券", "本地草稿", "由 AI 重写", "本地草稿", true},
		{"delete edited line", "one\ntwo\nthree\n", "one\ntwo!\nthree\n", "one\nthree\n", "one\ntwo!\nthree\n", true},
		{"external undo", "foo", "foo!", "foo", "foo!", false},
		{"already identical", "a", "b", "b", "b", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, path := externalFile(t, tt.base)
			m.Set(tt.local)
			if err := os.WriteFile(path, []byte(tt.disk), 0600); err != nil {
				t.Fatal(err)
			}
			change := m.ReadExternalChange(true)
			if change == nil {
				t.Fatal("missing event")
			}
			reloaded, conflict := m.ApplyExternalChange(change)
			if conflict != tt.conflict || m.State().Conflict != tt.conflict || m.Content() != tt.want || reloaded != (tt.local != tt.want) {
				t.Fatalf("got %q, reload=%v conflict=%v", m.Content(), reloaded, conflict)
			}
			if !conflict {
				buf := editor.NewBuffer(tt.local)
				buf.EditRemote(change.Edits...)
				if buf.String() != editor.NewBuffer(tt.want).String() || m.State().Edited != (tt.disk != tt.want) {
					t.Fatalf("buffer %q edited=%v", buf.String(), m.State().Edited)
				}
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != tt.disk {
				t.Fatal("reload modified disk")
			}
		})
	}
}

func TestExternalChangeDuringEditAndSave(t *testing.T) {
	m, path := externalFile(t, "alpha\nbeta\n")
	write := func(s string) {
		t.Helper()
		before, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
		// Save 会原子替换文件。每次都从当前文件的时间推进，不依赖两次写入的间隔。
		next := before.ModTime().Add(2 * time.Second)
		if err := os.Chtimes(path, next, next); err != nil {
			t.Fatal(err)
		}
	}
	write("added\nalpha\nbeta\n")
	stale := m.ReadExternalChange(true)
	m.Set("alpha!\nbeta\n")
	if r, _ := m.ApplyExternalChange(stale); r || m.Content() != "alpha!\nbeta\n" {
		t.Fatal("stale read erased typing")
	}
	if !errors.Is(m.Save(), ErrExternalChange) {
		t.Fatal("saving before the watcher ran should not overwrite the other writer")
	}
	for _, s := range []string{"added", "another change"} {
		write(s + "\nalpha\nbeta\n")
		if r, c := m.CheckExternalChange(); !r || c || m.Content() != s+"\nalpha!\nbeta\n" || !m.HasUnsavedChanges() {
			t.Fatalf("merge: %q", m.Content())
		}
	}
	if err := m.Save(); err != nil || m.HasUnsavedChanges() {
		t.Fatalf("save: %v", err)
	}
	write("another change\nshared\nbeta\n")
	m.Set("another change\npersonal\nbeta\n")
	if r, c := m.CheckExternalChange(); r || !c {
		t.Fatal("overlap should conflict")
	}
	if !errors.Is(m.Save(), ErrExternalChange) {
		t.Fatal("save should preserve both versions")
	}
	disk, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(disk), "shared") {
		t.Fatal("lost disk content")
	}
	if err := m.SaveAnyway(); err != nil || m.State().Conflict {
		t.Fatalf("explicit overwrite: %v", err)
	}
	if disk, err = os.ReadFile(path); err != nil || string(disk) != m.Content() {
		t.Fatal("explicit overwrite did not write the local version")
	}
}

// overwriteSameMetadata 固定文件大小和修改时间，复现文件系统时钟碰撞或外部工具保留时间戳。
func overwriteSameMetadata(t *testing.T, path, text string) {
	t.Helper()
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("expected matching size and modification time")
	}
}

func TestExternalSameMetadataCheck(t *testing.T) {
	const base = "another change\nalpha!\nbeta\n"
	const disk = "another change\nshared\nbeta\n"
	const draft = "another change\npersonal\nbeta\n"
	for _, tc := range []struct {
		name, local, want string
		edited, conflict  bool
	}{
		{"clean reload", base, disk, false, false},
		{"independent edits", "local\nalpha!\nbeta\n", "local\nshared\nbeta\n", true, false},
		{"same edit", disk, disk, false, false},
		{"overlap after save", draft, draft, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, path := externalFile(t, "initial")
			m.Set(base)
			if err := m.Save(); err != nil {
				t.Fatal(err)
			}
			// 即使后台刚核对过旧版本，显式刷新也不能沿用这次结果。
			m.ReadExternalChange(false)
			overwriteSameMetadata(t, path, disk)
			m.Set(tc.local)
			reloaded, conflict := m.CheckExternalChange()
			st := m.State()
			if reloaded != (tc.local != tc.want) || conflict != tc.conflict || st.Conflict != tc.conflict || st.Edited != tc.edited || m.Content() != tc.want {
				t.Fatalf("reloaded=%v conflict=%v state=%+v content=%q", reloaded, conflict, st, m.Content())
			}
			if conflict && !errors.Is(m.Save(), ErrExternalChange) {
				t.Fatal("conflict should block a normal save")
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != disk {
				t.Fatal("disk content lost")
			}
		})
	}
}

func TestExternalSameMetadataPolling(t *testing.T) {
	const base, disk = "alpha!\n", "shared\n"
	now := time.Now()
	m, path := externalFile(t, base)
	if change := m.readExternalChange(false, now); change != nil {
		t.Fatal("unchanged document should not schedule a UI update")
	}
	overwriteSameMetadata(t, path, disk)
	if change := m.readExternalChange(false, now.Add(contentVerifyInterval-time.Nanosecond)); change != nil {
		t.Fatal("clean document should use the fast path between content checks")
	}
	due := now.Add(contentVerifyInterval)
	if r, c := m.ApplyExternalChange(m.readExternalChange(false, due)); !r || c || m.Content() != disk {
		t.Fatal("poll missed an equal-size overwrite after the verification interval")
	}

	// 有未保存修改时，即使上一次核对刚结束也必须检测冲突。
	m.readExternalChange(false, due)
	m.Set("personal\n")
	overwriteSameMetadata(t, path, base)
	if r, c := m.ApplyExternalChange(m.readExternalChange(false, due)); r || !c || !m.State().Conflict {
		t.Fatal("poll missed a conflict with a local edit")
	}
	overwriteSameMetadata(t, path, disk)
	m.ApplyExternalChange(m.readExternalChange(false, due))
	if m.State().Conflict || !m.HasUnsavedChanges() || m.Content() != "personal\n" {
		t.Fatal("external undo should clear the conflict and preserve the draft")
	}
}

func TestExternalLargeDirtyFileThrottlesUnchangedPolling(t *testing.T) {
	pad := strings.Repeat("a", largeFilePollVerifyBytes)
	base := "alpha!\n" + pad
	disk := "shared\n" + pad
	draft := "draft!\n" + pad
	now := time.Now()
	m, path := externalFile(t, base)
	// 先建立一次空闲核对缓存，再模拟首次编辑应立即清空节流并检查磁盘。
	if ch := m.readExternalChange(false, now); ch != nil {
		t.Fatal("unexpected change on clean file")
	}
	m.Set(draft)
	overwriteSameMetadata(t, path, disk)
	if r, c := m.ApplyExternalChange(m.readExternalChange(false, now.Add(time.Second))); r || !c || !m.State().Conflict {
		t.Fatal("first edit on a large file must verify immediately")
	}

	// 恢复到磁盘未变基线后，大文件未保存态应走 contentVerifyInterval 节流。
	overwriteSameMetadata(t, path, base)
	m.ApplyExternalChange(m.readExternalChange(false, now.Add(2*time.Second)))
	t0 := now.Add(3 * time.Second)
	if ch := m.readExternalChange(false, t0); ch != nil {
		t.Fatal("unchanged large dirty file should return nil")
	}
	overwriteSameMetadata(t, path, disk)
	if ch := m.readExternalChange(false, t0.Add(contentVerifyInterval-time.Nanosecond)); ch != nil {
		t.Fatal("large dirty file should throttle unchanged background polls")
	}
	if r, c := m.ApplyExternalChange(m.readExternalChange(true, t0.Add(time.Second))); r || !c || !m.State().Conflict {
		t.Fatal("force refresh must bypass large dirty file throttle")
	}
	overwriteSameMetadata(t, path, base)
	m.ApplyExternalChange(m.readExternalChange(true, t0.Add(2*time.Second)))
	t1 := t0.Add(3 * time.Second)
	if ch := m.readExternalChange(false, t1); ch != nil {
		t.Fatal("expected clean-disk check to arm throttle window")
	}
	overwriteSameMetadata(t, path, disk)
	if r, c := m.ApplyExternalChange(m.readExternalChange(false, t1.Add(contentVerifyInterval))); r || !c || !m.State().Conflict {
		t.Fatal("large dirty file must detect conflict once throttle interval expires")
	}
}

func TestExternalChangesWhileClosed(t *testing.T) {
	m, _ := externalFile(t, "AI 修改的标题\n请求号\n")
	base := "标题\n请求号\n"
	m.RestoreDraft(DraftSnapshot{Content: "标题\n**请求号**\n", BaseContent: &base})
	if m.State().Conflict || !m.State().Edited || m.Content() != "AI 修改的标题\n**请求号**\n" {
		t.Fatalf("restored merged draft = %q, state %+v", m.Content(), m.State())
	}
}

func TestExternalSameSizeAtomicReplacement(t *testing.T) {
	m, path := externalFile(t, "旧内容")
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(path, []byte("新内容")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if r, c := m.ApplyExternalChange(m.ReadExternalChange(true)); !r || c || m.Content() != "新内容" {
		t.Fatal("write event should force a content check")
	}
}
