package fonts

import "testing"

func TestDiscoverSystemFonts(t *testing.T) {
	list := DiscoverSystemFonts(true)
	if len(list) == 0 {
		t.Fatalf("expected at least one installed system font on host OS")
	}
	// 第二次调用应命中缓存并返回一致数量
	cached := DiscoverSystemFonts(false)
	if len(cached) != len(list) {
		t.Fatalf("expected cached count %d, got %d", len(list), len(cached))
	}
}

func TestBuildFontStackAndResolveFontChain(t *testing.T) {
	// 1. 首选 + 回退列表 + 兜底栈拼接与大小写不敏感去重，且西文字体位于中文字体之前
	stack := BuildFontStack(`"NonExistentFont", Consolas`, []string{"consolas", "Segoe UI"}, DefaultProseStack)
	want := "NonExistentFont, Consolas, Segoe UI, Inter, Segoe UI Variable Text, SF Pro Text, PingFang SC, Microsoft YaHei UI, Microsoft YaHei, sans-serif"
	if stack != want {
		t.Fatalf("BuildFontStack mismatch:\n got: %q\nwant: %q", stack, want)
	}

	// 2. 空首选时回退至自定义列表与默认兜底栈（西文优先于中文）
	emptyPrimaryStack := BuildFontStack("", []string{"Arial"}, DefaultProseStack)
	wantEmpty := "Arial, " + DefaultProseStack
	if emptyPrimaryStack != wantEmpty {
		t.Fatalf("unexpected stack with empty primary:\n got: %q\nwant: %q", emptyPrimaryStack, wantEmpty)
	}

	// 3. 首选字体与第一回退均未安装时，ResolveFontChain 自动顺延并标记首个命中的字体
	avail := []FontInfo{
		{Family: "Microsoft YaHei"},
		{Family: "Segoe UI"},
	}
	chain := ResolveFontChain("MissingPrimary", []string{"AlsoMissing", "Segoe UI", "Microsoft YaHei"}, DefaultProseStack, avail)
	if got := FirstHitFamily(chain); got != "Segoe UI" {
		t.Fatalf("expected FirstHitFamily 'Segoe UI', got %q (chain=%+v)", got, chain)
	}
	if chain[0].Installed || chain[0].ActivePrimary {
		t.Fatalf("expected MissingPrimary not installed and not active: %+v", chain[0])
	}
	if chain[1].Installed || chain[1].ActivePrimary {
		t.Fatalf("expected AlsoMissing not installed and not active: %+v", chain[1])
	}
	if !chain[2].Installed || !chain[2].ActivePrimary || chain[2].Family != "Segoe UI" {
		t.Fatalf("expected Segoe UI installed and ActivePrimary: %+v", chain[2])
	}
}

func TestUITypeScale(t *testing.T) {
	def := UITypeScale(13)
	if def != (TypeScale{Micro: 11, Caption: 12, Body: 13, Title: 14, Heading: 18}) {
		t.Fatalf("unexpected default UITypeScale(13): %+v", def)
	}
	fallback := UITypeScale(0)
	if fallback != def {
		t.Fatalf("expected UITypeScale(0) to fall back to default 13 scale, got %+v", fallback)
	}
	minFloor := UITypeScale(11)
	if minFloor.Micro != 11 || minFloor.Caption != 11 || minFloor.Body != 11 || minFloor.Title != 12 || minFloor.Heading != 16 {
		t.Fatalf("expected 11px floor enforced for UITypeScale(11), got %+v", minFloor)
	}
	scaled := UITypeScale(15)
	if scaled != (TypeScale{Micro: 13, Caption: 14, Body: 15, Title: 16, Heading: 20}) {
		t.Fatalf("unexpected UITypeScale(15): %+v", scaled)
	}
}
