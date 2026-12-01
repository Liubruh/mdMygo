package i18n

import "testing"

func TestNormalizeAndSwitch(t *testing.T) {
	defer Set(string(ZH))

	if got := Normalize(""); got != ZH {
		t.Fatalf("expected ZH for empty, got %q", got)
	}
	if got := Normalize("zh-CN"); got != ZH {
		t.Fatalf("expected ZH for zh-CN, got %q", got)
	}
	if got := Normalize("en-US"); got != EN {
		t.Fatalf("expected EN for en-US, got %q", got)
	}
	if got := Normalize("English"); got != EN {
		t.Fatalf("expected EN for English, got %q", got)
	}

	Set("en")
	if !IsEN() || Current() != EN {
		t.Fatalf("expected EN after Set(en)")
	}
	if got := T("设置", "Settings"); got != "Settings" {
		t.Fatalf("expected Settings, got %q", got)
	}
	if got := Tf("%d 项", "%d items", 3); got != "3 items" {
		t.Fatalf("expected '3 items', got %q", got)
	}

	Set("zh")
	if IsEN() || Current() != ZH {
		t.Fatalf("expected ZH after Set(zh)")
	}
	if got := T("设置", "Settings"); got != "设置" {
		t.Fatalf("expected 设置, got %q", got)
	}
	if got := Resolve("en").T("设置", "Settings"); got != "Settings" {
		t.Fatalf("expected Resolve(en) to override global ZH, got %q", got)
	}
	if got := Resolve("").T("设置", "Settings"); got != "设置" {
		t.Fatalf("expected Resolve('') to follow global ZH, got %q", got)
	}
	if DisplayName("zh") != "简体中文" || DisplayName("en") != "English" {
		t.Fatalf("unexpected DisplayName values")
	}
}
