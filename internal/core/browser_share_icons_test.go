package core

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"goim/internal/fileicon"
)

func TestBrowserShareUsesBundledTypeIcons(t *testing.T) {
	sheet := webFileItem("成员清单.ODS", "", 16, time.Time{}, "/download")
	pdf := webFileItem("guide", "application/pdf", 16, time.Time{}, "/download")
	unknown := webFileItem("blob.unknown", "", 1, time.Time{}, "/blob")
	source := webFileItem("server.go", "", 32, time.Time{}, "/source")
	manifest := webFileItem("package.json", "", 64, time.Time{}, "/manifest")
	word := webFileItem("方案说明.docx", "", 2048, time.Time{}, "/word")
	kotlin := webFileItem("Main.kt", "", 512, time.Time{}, "/kt")
	cad := webFileItem("机械图纸.dwg", "", 4096, time.Time{}, "/cad")
	for _, page := range []sharePageData{
		{Title: "project", Ready: true, Items: []sharePageItem{sheet, sheet, pdf, source, manifest, word, kotlin, cad, unknown}},
		{Title: "directory", Folder: true, Ready: true, Items: []sharePageItem{sheet, pdf, source, manifest, word, kotlin, cad, unknown}},
		{Device: "device", Catalog: []deviceShareEntry{{sharePageItem: sheet}, {sharePageItem: pdf}, {sharePageItem: source}, {sharePageItem: manifest}, {sharePageItem: word}, {sharePageItem: kotlin}, {sharePageItem: cad}, {sharePageItem: unknown}}},
	} {
		var body bytes.Buffer
		if err := sharePage.Execute(&body, page); err != nil {
			t.Fatal(err)
		}
		html := body.String()
		for _, kind := range []string{"pdf", "table", "go", "nodejs", "word", "kotlin", "cad", "file"} {
			if !strings.Contains(html, "file-type type-"+kind) ||
				strings.Count(html, base64.StdEncoding.EncodeToString(fileicon.SVG(kind))) != 1 {
				t.Fatalf("missing or repeated %s icon", kind)
			}
		}
		if page.Folder || page.Device != "" {
			for _, token := range []string{
				`id="share-search"`,
				`data-sort="name"`,
				`data-sort="type"`,
				`data-sort="size"`,
				`data-name="方案说明.docx"`,
				`data-size="2048"`,
				`data-type="DOCX"`,
				`id="share-sort-select"`,
			} {
				if !strings.Contains(html, token) {
					t.Fatalf("share page missing expected search/sort markup %q", token)
				}
			}
		}
		if strings.Contains(html, "ZgotmplZ") {
			t.Fatal("browser rejected an icon style or URL")
		}
	}
}

func TestIssue88DumpSharePageForScreenshot(t *testing.T) {
	dir := os.Getenv("GOIM_ISSUE88_HTML_DUMP")
	if dir == "" {
		t.Skip("set GOIM_ISSUE88_HTML_DUMP to export rendered share page for headless Chrome QA")
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	items := []sharePageItem{
		{Name: "历史归档", Folder: true, Style: "folder", URL: "#folder-1", SelectID: "1"},
		webFileItem("产品设计方案.docx", "", 2_450_000, time.Now(), "#f2"),
		webFileItem("Q4财务汇总.xlsx", "", 512_000, time.Now(), "#f3"),
		webFileItem("架构评审演示.pptx", "", 8_900_000, time.Now(), "#f4"),
		webFileItem("GoIM-Android-v0.4.1.apk", "", 34_200_000, time.Now(), "#f5"),
		webFileItem("GoIM-macOS-arm64.dmg", "", 41_800_000, time.Now(), "#f6"),
		webFileItem("结构件图纸.dwg", "", 15_600_000, time.Now(), "#f7"),
		webFileItem("MainActivity.kt", "", 18_400, time.Now(), "#f8"),
		webFileItem("home_page.dart", "", 12_300, time.Now(), "#f9"),
		webFileItem("品牌标识.svg", "", 42_100, time.Now(), "#f10"),
		webFileItem("Inter-Regular.woff2", "", 310_000, time.Now(), "#f11"),
		webFileItem("开发指南.epub", "", 4_800_000, time.Now(), "#f12"),
		webFileItem("sync_service.proto", "", 9_600, time.Now(), "#f13"),
		webFileItem("ubuntu-24.04-live.iso", "", 2_680_000_000, time.Now(), "#f14"),
		webFileItem("接口说明.pdf", "", 1_250_000, time.Now(), "#f15"),
	}
	for i := range items {
		if items[i].SelectID == "" {
			items[i].SelectID = string(rune('a' + i))
		}
	}
	page := sharePageData{
		Title:       "研发资料共享",
		Path:        "/s/demo",
		Current:     "研发资料共享",
		Count:       "1 个文件夹 · 14 个文件",
		Folder:      true,
		Ready:       true,
		DirectoryID: 0,
		Items:       items,
	}
	var body bytes.Buffer
	if err := sharePage.Execute(&body, page); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), body.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "share-select.js"), []byte(shareSelectScript), 0o600); err != nil {
		t.Fatal(err)
	}
}
