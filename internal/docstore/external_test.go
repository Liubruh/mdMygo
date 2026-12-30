package docstore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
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
