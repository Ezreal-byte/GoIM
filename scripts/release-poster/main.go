package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

type PosterSpec struct {
	Version     string        `json:"version"`
	Badge       string        `json:"badge"`
	DateISO     string        `json:"date_iso"`
	DateDisplay string        `json:"date_display"`
	Tagline     string        `json:"tagline"`
	ReleaseURL  string        `json:"release_url"`
	FooterHint  string        `json:"footer_hint"`
	Primary     PrimarySpec   `json:"primary"`
	Little      []LittleItem  `json:"little"`
	Upgrades    []RowItem     `json:"upgrades"`
	Fixes       []RowItem     `json:"fixes"`
}

type PrimarySpec struct {
	TitleHTML string       `json:"title_html"`
	Columns   []ColumnItem `json:"columns"`
	Aside     string       `json:"aside"`
}

type ColumnItem struct {
	From     string `json:"from"`
	To       string `json:"to"`
	BodyHTML string `json:"body_html"`
}

type LittleItem struct {
	IconSVG  string `json:"icon_svg"`
	Title    string `json:"title"`
	BodyHTML string `json:"body_html"`
}

type RowItem struct {
	Label    string `json:"label"`
	DescHTML string `json:"desc_html"`
}

func main() {
	var (
		specPath     = flag.String("spec", "scripts/release-poster/0.3.5.json", "path to release poster JSON spec")
		templatePath = flag.String("template", "scripts/release-poster/template.html", "path to reusable HTML template")
		outHTML      = flag.String("out-html", "", "output HTML file path")
		outPNG       = flag.String("out-png", "", "output PNG screenshot file path")
		scale        = flag.Float64("scale", 1, "device scale factor for headless browser screenshot (1=1080px, 2=2160px)")
		browserBin   = flag.String("browser", "", "explicit Chrome/Edge executable path (auto-detected when empty)")
	)
	flag.Parse()

	rawSpec, err := os.ReadFile(*specPath)
	if err != nil {
		fatalf("read spec: %v", err)
	}
	var spec PosterSpec
	if err := json.Unmarshal(rawSpec, &spec); err != nil {
		fatalf("parse spec: %v", err)
	}
	if spec.Badge == "" {
		spec.Badge = "正式发布"
	}
	if spec.Tagline == "" {
		spec.Tagline = "局域网即时通讯与文件传输"
	}
	if spec.ReleaseURL == "" {
		spec.ReleaseURL = "https://github.com/Ezreal-byte/GoIM/releases/tag/v" + spec.Version
	}
	if spec.FooterHint == "" {
		spec.FooterHint = "打开「设置 → 更新与关于」即可检查更新"
	}

	if *outHTML == "" {
		*outHTML = filepath.Join("artifacts", fmt.Sprintf("goim-%s-release-notes.html", spec.Version))
	}
	if *outPNG == "" {
		*outPNG = filepath.Join("artifacts", fmt.Sprintf("goim-%s-release-poster.png", spec.Version))
	}

	tmplRaw, err := os.ReadFile(*templatePath)
	if err != nil {
		fatalf("read template: %v", err)
	}

	qrSVG, err := buildQRSVG(spec.ReleaseURL)
	if err != nil {
		fatalf("build QR: %v", err)
	}

	replacements := []string{
		"{{VERSION}}", html.EscapeString(spec.Version),
		"{{BADGE}}", html.EscapeString(spec.Badge),
		"{{DATE_ISO}}", html.EscapeString(spec.DateISO),
		"{{DATE_DISPLAY}}", html.EscapeString(spec.DateDisplay),
		"{{TAGLINE}}", html.EscapeString(spec.Tagline),
		"{{RELEASE_URL}}", html.EscapeString(spec.ReleaseURL),
		"{{FOOTER_HINT}}", html.EscapeString(spec.FooterHint),
		"{{PRIMARY_HTML}}", renderPrimary(spec.Primary),
		"{{LITTLE_HTML}}", renderLittle(spec.Little),
		"{{UPGRADES_HTML}}", renderRows(spec.Upgrades),
		"{{FIXES_HTML}}", renderRows(spec.Fixes),
		"{{QR_SVG}}", qrSVG,
	}
	rendered := strings.NewReplacer(replacements...).Replace(string(tmplRaw))

	absHTML, err := filepath.Abs(*outHTML)
	if err != nil {
		fatalf("abs out-html: %v", err)
	}
	absPNG, err := filepath.Abs(*outPNG)
	if err != nil {
		fatalf("abs out-png: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(absHTML), 0o755); err != nil {
		fatalf("mkdir html dir: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(absPNG), 0o755); err != nil {
		fatalf("mkdir png dir: %v", err)
	}
	if err := os.WriteFile(absHTML, []byte(rendered), 0o644); err != nil {
		fatalf("write html: %v", err)
	}
	fmt.Printf("Wrote HTML: %s\n", absHTML)

	bin := *browserBin
	if bin == "" {
		bin = detectBrowser()
	}
	if bin == "" {
		fatalf("no Chrome or Edge executable found; pass -browser")
	}

	height, err := measureArticleHeight(bin, absHTML)
	if err != nil {
		fatalf("measure poster height: %v", err)
	}
	fmt.Printf("Measured poster height: %dpx (browser: %s)\n", height, bin)

	if err := captureScreenshot(bin, absHTML, absPNG, 1080, height, *scale); err != nil {
		fatalf("capture screenshot: %v", err)
	}
	fmt.Printf("Wrote PNG:  %s\n", absPNG)
}

func renderPrimary(p PrimarySpec) string {
	var b strings.Builder
	b.WriteString(`<div class="primary">`)
	b.WriteString("\n        <h3>" + p.TitleHTML + "</h3>\n")
	if len(p.Columns) > 0 {
		b.WriteString(`        <div class="two">`)
		for _, col := range p.Columns {
			b.WriteString("\n          <div>\n")
			if col.To != "" {
				b.WriteString(fmt.Sprintf(`            <div class="direction">%s <svg viewBox="0 0 32 32"><path d="M3 16H28m-9-9 9 9-9 9"/></svg> %s</div>`, html.EscapeString(col.From), html.EscapeString(col.To)))
			} else if col.From != "" {
				b.WriteString(fmt.Sprintf(`            <div class="direction">%s</div>`, html.EscapeString(col.From)))
			}
			b.WriteString("\n            <p>" + col.BodyHTML + "</p>\n          </div>")
		}
		b.WriteString("\n        </div>\n")
	}
	if strings.TrimSpace(p.Aside) != "" {
		b.WriteString(`        <aside><svg viewBox="0 0 26 26"><circle cx="13" cy="13" r="10.5"/><path d="M13 12v6m0-10v.5"/></svg>` + html.EscapeString(p.Aside) + "</aside>\n")
	}
	b.WriteString("      </div>")
	return b.String()
}

func renderLittle(items []LittleItem) string {
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<div class="two little">`)
	for _, it := range items {
		b.WriteString("\n        <div>\n")
		b.WriteString("          <h3>" + it.IconSVG + html.EscapeString(it.Title) + "</h3>\n")
		b.WriteString("          <p>" + it.BodyHTML + "</p>\n")
		b.WriteString("        </div>")
	}
	b.WriteString("\n      </div>")
	return b.String()
}

func renderRows(rows []RowItem) string {
	var b strings.Builder
	for i, r := range rows {
		if i > 0 {
			b.WriteString("\n      ")
		}
		b.WriteString("<dt>" + html.EscapeString(r.Label) + "</dt><dd>" + r.DescHTML + "</dd>")
	}
	return b.String()
}

func buildQRSVG(targetURL string) (string, error) {
	qr, err := qrcode.New(targetURL, qrcode.Medium)
	if err != nil {
		return "", err
	}
	bm := qr.Bitmap()
	size := len(bm)
	var d strings.Builder
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if bm[y][x] {
				fmt.Fprintf(&d, "M%d %dh1v1h-1z", x, y)
			}
		}
	}
	return fmt.Sprintf(`<svg viewBox="0 0 %d %d" shape-rendering="crispEdges"><path fill="white" d="M0 0H%dV%dH0Z"/><path fill="#070c1c" d="%s"/></svg>`,
		size, size, size, size, d.String()), nil
}

func fileURL(absPath string) string {
	slashed := filepath.ToSlash(absPath)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := url.URL{Scheme: "file", Path: slashed}
	return u.String()
}

func detectBrowser() string {
	var candidates []string
	if runtime.GOOS == "windows" {
		candidates = []string{
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
			`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
		}
	} else if runtime.GOOS == "darwin" {
		candidates = []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		}
	} else {
		candidates = []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge"}
	}
	for _, c := range candidates {
		if filepath.IsAbs(c) {
			if _, err := os.Stat(c); err == nil {
				return c
			}
		} else if p, err := exec.LookPath(c); err == nil {
			return p
		}
	}
	return ""
}

func measureArticleHeight(bin, absHTML string) (int, error) {
	probeDir, err := os.MkdirTemp("", "goim-poster-probe-*")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(probeDir)
	raw, err := os.ReadFile(absHTML)
	if err != nil {
		return 0, err
	}
	inject := `<script>window.addEventListener("load",()=>{document.documentElement.dataset.posterHeight=String(Math.ceil(document.querySelector("article").getBoundingClientRect().height));});</script></body>`
	probePath := filepath.Join(probeDir, "probe.html")
	if err := os.WriteFile(probePath, []byte(strings.Replace(string(raw), "</body>", inject, 1)), 0o644); err != nil {
		return 0, err
	}
	cmd := exec.Command(bin,
		"--headless=new",
		"--disable-gpu",
		"--no-sandbox",
		"--window-size=1080,3200",
		"--virtual-time-budget=2000",
		"--dump-dom",
		fileURL(probePath),
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("%v: %s", err, string(out))
	}
	re := regexp.MustCompile(`data-poster-height="([0-9]+)"`)
	m := re.FindSubmatch(out)
	if len(m) < 2 {
		return 2160, nil
	}
	h, err := strconv.Atoi(string(m[1]))
	if err != nil || h < 800 {
		return 2160, nil
	}
	return h, nil
}

func captureScreenshot(bin, absHTML, absPNG string, width, height int, scale float64) error {
	if scale <= 0 {
		scale = 1
	}
	winW := int(math.Round(float64(width)))
	winH := int(math.Round(float64(height)))
	cmd := exec.Command(bin,
		"--headless=new",
		"--disable-gpu",
		"--no-sandbox",
		"--hide-scrollbars",
		fmt.Sprintf("--force-device-scale-factor=%.2f", scale),
		fmt.Sprintf("--window-size=%d,%d", winW, winH),
		"--virtual-time-budget=2000",
		"--screenshot="+absPNG,
		fileURL(absHTML),
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, string(out))
	}
	return nil
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
