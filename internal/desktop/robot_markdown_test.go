package desktop

import "testing"

func TestParseSafeMarkdownBlocksAndInlines(t *testing.T) {
	raw := "### 生产告警\n" +
		"> 级别：**P1**，请 @所有人 关注\n\n" +
		"- 服务：`order-api`\n" +
		"- 耗时：*120ms* ~~正常~~\n" +
		"1. 检查日志 [Grafana](https://grafana.local/d/1)\n" +
		"2. 拒绝非法链接 [XSS](javascript:alert(1))\n\n" +
		"```bash\nkubectl get pods\n```\n" +
		"---\n" +
		"![监控图](https://img.local/cpu.png)\n"

	parsed := parseSafeMarkdown(raw)
	if parsed == nil || len(parsed.blocks) != 9 {
		t.Fatalf("unexpected block count: %d (%+v)", len(parsed.blocks), parsed)
	}
	if parsed.blocks[0].kind != mdBlockHeading || parsed.blocks[0].level != 3 {
		t.Fatalf("block[0] = %+v, want H3", parsed.blocks[0])
	}
	if parsed.blocks[1].kind != mdBlockQuote {
		t.Fatalf("block[1] = %+v, want quote", parsed.blocks[1])
	}
	hasBold, hasMention := false, false
	for _, sp := range parsed.blocks[1].spans {
		if sp.kind == mdSpanBold && sp.text == "P1" {
			hasBold = true
		}
		if sp.kind == mdSpanMention && sp.text == "@所有人" {
			hasMention = true
		}
	}
	if !hasBold || !hasMention {
		t.Fatalf("quote spans missing bold/mention: %+v", parsed.blocks[1].spans)
	}
	if parsed.blocks[2].kind != mdBlockUL || parsed.blocks[3].kind != mdBlockUL {
		t.Fatalf("expected UL items at 2,3: %+v %+v", parsed.blocks[2], parsed.blocks[3])
	}
	if parsed.blocks[4].kind != mdBlockOL {
		t.Fatalf("expected OL at 4: %+v", parsed.blocks[4])
	}
	hasLink := false
	for _, sp := range parsed.blocks[4].spans {
		if sp.kind == mdSpanLink && sp.url == "https://grafana.local/d/1" {
			hasLink = true
		}
	}
	if !hasLink {
		t.Fatalf("missing safe link in OL item: %+v", parsed.blocks[4].spans)
	}
	// javascript: link must downgrade to plain text without dangling parenthesis
	for _, sp := range parsed.blocks[5].spans {
		if sp.kind == mdSpanLink {
			t.Fatalf("unsafe javascript: link should not be parsed as mdSpanLink: %+v", sp)
		}
		if sp.text == ")" {
			t.Fatalf("unexpected dangling closing paren in sanitized javascript link: %+v", parsed.blocks[5].spans)
		}
	}
	if parsed.blocks[6].kind != mdBlockCode || parsed.blocks[6].raw != "kubectl get pods" {
		t.Fatalf("block[6] = %+v, want code block", parsed.blocks[6])
	}
	if parsed.blocks[7].kind != mdBlockHR {
		t.Fatalf("block[7] = %+v, want HR", parsed.blocks[7])
	}
	if parsed.blocks[8].kind != mdBlockImage || parsed.blocks[8].url != "https://img.local/cpu.png" {
		t.Fatalf("block[8] = %+v, want safe mdBlockImage", parsed.blocks[8])
	}
}

func TestParseSafeMarkdownStandaloneImageAndCacheReuse(t *testing.T) {
	var cache markdownCache
	raw := "![预览](https://img.local/a.png)\n\n![坏图](file:///etc/passwd)"
	p1 := cache.get("msg-1", raw)
	p2 := cache.get("msg-1", raw)
	if p1 != p2 {
		t.Fatal("expected markdownCache to return the cached pointer on repeated lookup")
	}
	if len(p1.blocks) != 2 {
		t.Fatalf("blocks = %+v", p1.blocks)
	}
	if p1.blocks[0].kind != mdBlockImage || p1.blocks[0].url != "https://img.local/a.png" {
		t.Fatalf("block[0] = %+v, want safe mdBlockImage", p1.blocks[0])
	}
	if p1.blocks[1].kind == mdBlockImage {
		t.Fatalf("unsafe file:// image must not parse as mdBlockImage: %+v", p1.blocks[1])
	}
}

func TestParseSafeMarkdownImageCapAndUnsafeInlineImage(t *testing.T) {
	// More than maxMarkdownImagesPerMsg standalone images must downgrade extras to links.
	raw := ""
	for i := 0; i < maxMarkdownImagesPerMsg+3; i++ {
		raw += "![img](https://img.local/p.png)\n"
	}
	parsed := parseSafeMarkdown(raw)
	imgBlocks := 0
	for _, b := range parsed.blocks {
		if b.kind == mdBlockImage {
			imgBlocks++
		}
	}
	if imgBlocks != maxMarkdownImagesPerMsg {
		t.Fatalf("image blocks = %d, want cap %d", imgBlocks, maxMarkdownImagesPerMsg)
	}

	// Unsafe inline image must not leave a stray '!' prefix.
	inlines := parseMarkdownInlines("看图 ![xss](javascript:alert(1)) 结束")
	for _, sp := range inlines {
		if sp.kind == mdSpanLink {
			t.Fatalf("unsafe inline image became link: %+v", sp)
		}
		if sp.text == "!" || sp.text == "!xss" {
			t.Fatalf("stray bang left in sanitized inline image: %+v", inlines)
		}
	}
}
