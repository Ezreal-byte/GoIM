package desktop

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	vivaheadless "github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

// writePromoPoster renders a crisp corporate Q4 release & LAN throughput summary
// slide via Viva (for the inline chat attachment) and a clean geometric group
// emblem for the ops robot group.
func writePromoPoster(t *testing.T, path, avatarPath string) {
	t.Helper()
	const width, height = 720, 384
	session, err := vivaheadless.Open(app.Config{
		Width: width, Height: height, WindowMode: app.WindowFrameless,
		Paint: func(c *gfx.Canvas, size ui.Size) {
			canvas := ui.Rect{Width: size.Width, Height: size.Height}
			// Deep executive slate-navy backdrop.
			c.FillGradient(canvas, 0, 135, []gfx.GradientStop{
				gfx.Stop(0, ui.RGB(15, 23, 42)),
				gfx.Stop(0.55, ui.RGB(20, 33, 56)),
				gfx.Stop(1, ui.RGB(17, 24, 39)),
			})
			// Subtle blueprint grid lines.
			gridLine := ui.RGBA(148, 163, 184, 0.08)
			for x := float32(48); x < width; x += 48 {
				c.Fill(ui.Rect{X: x, Y: 0, Width: 1, Height: height}, gridLine)
			}
			for y := float32(48); y < height; y += 48 {
				c.Fill(ui.Rect{X: 0, Y: y, Width: width, Height: 1}, gridLine)
			}
			// Top accent bar.
			c.FillGradient(ui.Rect{X: 0, Y: 0, Width: width, Height: 4}, 0, 90, []gfx.GradientStop{
				gfx.Stop(0, ui.RGB(59, 130, 246)),
				gfx.Stop(0.55, ui.RGB(16, 185, 129)),
				gfx.Stop(1, ui.RGB(56, 189, 248)),
			})

			// Top-left header pill & executive title.
			c.RoundedBorder(ui.Rect{X: 40, Y: 34, Width: 204, Height: 26}, 13, 1, ui.RGBA(96, 165, 250, 0.35), ui.RGBA(59, 130, 246, 0.18))
			c.Label("GOIM ENTERPRISE  ·  2026 Q4", ui.Rect{X: 52, Y: 39, Width: 184, Height: 16},
				gfx.TextStyle{Size: 11.5, Weight: gfx.WeightSemibold, Color: ui.RGB(147, 197, 253)})

			c.Label("核心平台发布总览", ui.Rect{X: 40, Y: 74, Width: 380, Height: 48},
				gfx.TextStyle{Size: 34, Weight: gfx.WeightBold, Color: ui.RGB(248, 250, 252)})
			c.Label("局域网直连架构 · 跨网段互通 · 群机器人自动化通知", ui.Rect{X: 40, Y: 130, Width: 420, Height: 24},
				gfx.TextStyle{Size: 14.5, Color: ui.RGB(148, 163, 184)})

			// Top-right mini throughput bar chart panel.
			chartBox := ui.Rect{X: 468, Y: 34, Width: 212, Height: 122}
			c.RoundedBorder(chartBox, 12, 1, ui.RGBA(148, 163, 184, 0.22), ui.RGBA(30, 41, 59, 0.78))
			c.Label("内网峰值吞吐趋势", ui.Rect{X: 484, Y: 46, Width: 150, Height: 18},
				gfx.TextStyle{Size: 12, Weight: gfx.WeightMedium, Color: ui.RGB(203, 213, 225)})
			c.Rounded(ui.Rect{X: 622, Y: 46, Width: 44, Height: 18}, 9, ui.RGBA(16, 185, 129, 0.18))
			c.Label("+18%", ui.Rect{X: 628, Y: 48, Width: 34, Height: 14},
				gfx.TextStyle{Size: 10.5, Weight: gfx.WeightSemibold, Color: ui.RGB(52, 211, 153)})

			bars := []float32{32, 44, 38, 52, 60, 72}
			for i, bh := range bars {
				bx := float32(486 + i*30)
				by := float32(142) - bh
				col := ui.RGBA(96, 165, 250, 0.45)
				if i == len(bars)-1 {
					col = ui.RGB(52, 211, 153)
				} else if i == len(bars)-2 {
					col = ui.RGB(59, 130, 246)
				}
				c.Rounded(ui.Rect{X: bx, Y: by, Width: 18, Height: bh}, 4, col)
			}

			// Bottom row: three crisp executive KPI cards.
			kpis := []struct {
				accent ui.Color
				value  string
				label  string
				sub    string
			}{
				{ui.RGB(16, 185, 129), "99.98%", "局域网直连可用率", "mTLS 双向加密 · 零中心依赖"},
				{ui.RGB(59, 130, 246), "21 ms", "核心消息 P99 延迟", "覆盖跨网段单播与群组同步"},
				{ui.RGB(56, 189, 248), "4.2 GB", "大文件直传验收", "原版内网通 3.4 双向校验通过"},
			}
			for i, kpi := range kpis {
				cx := float32(40 + i*220)
				card := ui.Rect{X: cx, Y: 188, Width: 204, Height: 156}
				c.RoundedBorder(card, 14, 1, ui.RGBA(148, 163, 184, 0.22), ui.RGBA(30, 41, 59, 0.85))
				c.Rounded(ui.Rect{X: cx + 18, Y: 206, Width: 28, Height: 4}, 2, kpi.accent)
				c.Label(kpi.value, ui.Rect{X: cx + 18, Y: 222, Width: 170, Height: 42},
					gfx.TextStyle{Size: 30, Weight: gfx.WeightBold, Color: ui.RGB(248, 250, 252)})
				c.Label(kpi.label, ui.Rect{X: cx + 18, Y: 274, Width: 170, Height: 22},
					gfx.TextStyle{Size: 13.5, Weight: gfx.WeightSemibold, Color: ui.RGB(226, 232, 240)})
				c.Label(kpi.sub, ui.Rect{X: cx + 18, Y: 302, Width: 172, Height: 20},
					gfx.TextStyle{Size: 11, Color: ui.RGB(148, 163, 184)})
			}
		},
	}, nil, vivaheadless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	picture, err := session.Image()
	if err != nil {
		t.Fatal(err)
	}
	savePromoPNG(t, path, picture)

	// Render a dedicated minimalist executive emblem for the ops/robot group avatar.
	emblemSess, err := vivaheadless.Open(app.Config{
		Width: 160, Height: 160, WindowMode: app.WindowFrameless,
		Paint: func(c *gfx.Canvas, size ui.Size) {
			r := ui.Rect{Width: size.Width, Height: size.Height}
			c.FillGradient(r, 0, 135, []gfx.GradientStop{
				gfx.Stop(0, ui.RGB(29, 78, 216)),
				gfx.Stop(1, ui.RGB(15, 23, 42)),
			})
			c.RoundedBorder(ui.Rect{X: 28, Y: 28, Width: 104, Height: 104}, 52, 2.5, ui.RGBA(147, 197, 253, 0.35), ui.Color{})
			c.RoundedBorder(ui.Rect{X: 46, Y: 46, Width: 68, Height: 68}, 34, 2, ui.RGBA(56, 189, 248, 0.55), ui.Color{})
			c.Rounded(ui.Rect{X: 66, Y: 66, Width: 28, Height: 28}, 14, ui.RGB(52, 211, 153))
			c.Rounded(ui.Rect{X: 74, Y: 74, Width: 12, Height: 12}, 6, ui.RGB(255, 255, 255))
		},
	}, nil, vivaheadless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer emblemSess.Close()
	emblemImg, err := emblemSess.Image()
	if err != nil {
		t.Fatal(err)
	}
	savePromoPNG(t, avatarPath, emblemImg)
}

// writePromoAvatar copies one of the checked-in studio corporate business
// portraits from testdata/promo/ so promo screenshots stay realistic and
// consistent. For indices without a portrait, it returns "" so GoIM displays
// its native corporate initials avatar alongside real portraits.
func writePromoAvatar(t *testing.T, path string, index int) string {
	t.Helper()
	src := filepath.Join("testdata", "promo", fmt.Sprintf("avatar-%d.png", index))
	data, err := os.ReadFile(src)
	if err != nil {
		return ""
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// writePromoGrid renders a clean corporate LAN architecture diagram thumbnail
// for the chat files panel.
func writePromoGrid(t *testing.T, path string) {
	t.Helper()
	const w, h = 480, 320
	session, err := vivaheadless.Open(app.Config{
		Width: w, Height: h, WindowMode: app.WindowFrameless,
		Paint: func(c *gfx.Canvas, size ui.Size) {
			c.Fill(ui.Rect{Width: size.Width, Height: size.Height}, ui.RGB(248, 250, 252))
			c.RoundedBorder(ui.Rect{X: 20, Y: 20, Width: w - 40, Height: h - 40}, 14, 1.5, ui.RGB(226, 232, 240), ui.RGB(255, 255, 255))
			c.Label("LAN P2P ARCHITECTURE", ui.Rect{X: 40, Y: 36, Width: 260, Height: 20},
				gfx.TextStyle{Size: 12, Weight: gfx.WeightSemibold, Color: ui.RGB(37, 99, 235)})
			c.Label("跨网段直连与群机器人拓扑", ui.Rect{X: 40, Y: 60, Width: 300, Height: 26},
				gfx.TextStyle{Size: 18, Weight: gfx.WeightBold, Color: ui.RGB(15, 23, 42)})

			// Three connected node cards.
			nodes := []struct {
				x      float32
				title  string
				sub    string
				accent ui.Color
			}{
				{44, "办公网段 A", "GoIM mTLS", ui.RGB(37, 99, 235)},
				{184, "运维群主节点", "Webhook :47843", ui.RGB(16, 185, 129)},
				{324, "研发网段 B", "NWT / FeiQ", ui.RGB(14, 165, 233)},
			}
			c.Fill(ui.Rect{X: 150, Y: 168, Width: 180, Height: 2}, ui.RGB(148, 163, 184))
			for _, n := range nodes {
				box := ui.Rect{X: n.x, Y: 126, Width: 112, Height: 84}
				c.RoundedBorder(box, 10, 1.5, n.accent, ui.RGB(241, 245, 249))
				c.Rounded(ui.Rect{X: n.x + 12, Y: 138, Width: 22, Height: 4}, 2, n.accent)
				c.Label(n.title, ui.Rect{X: n.x + 12, Y: 150, Width: 92, Height: 20},
					gfx.TextStyle{Size: 12.5, Weight: gfx.WeightSemibold, Color: ui.RGB(15, 23, 42)})
				c.Label(n.sub, ui.Rect{X: n.x + 12, Y: 174, Width: 92, Height: 18},
					gfx.TextStyle{Size: 10.5, Color: ui.RGB(100, 116, 139)})
			}
			c.Rounded(ui.Rect{X: 44, Y: 236, Width: 392, Height: 38}, 8, ui.RGB(239, 246, 255))
			c.Label("SHA-256 端到端校验 · 零中心服务器 · 本地持久化发件箱", ui.Rect{X: 60, Y: 247, Width: 360, Height: 18},
				gfx.TextStyle{Size: 12, Weight: gfx.WeightMedium, Color: ui.RGB(30, 64, 175)})
		},
	}, nil, vivaheadless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	img, err := session.Image()
	if err != nil {
		t.Fatal(err)
	}
	savePromoPNG(t, path, img)
}

// buildPromoLinkThumb creates a crisp 112x112 BGRA bitmap for seeding the
// robot Link card thumbnail without performing any network request.
func buildPromoLinkThumb(t *testing.T) gfx.Bitmap {
	t.Helper()
	const s = 112
	session, err := vivaheadless.Open(app.Config{
		Width: s, Height: s, WindowMode: app.WindowFrameless,
		Paint: func(c *gfx.Canvas, size ui.Size) {
			r := ui.Rect{Width: size.Width, Height: size.Height}
			c.FillGradient(r, 0, 135, []gfx.GradientStop{
				gfx.Stop(0, ui.RGB(37, 99, 235)),
				gfx.Stop(1, ui.RGB(15, 118, 110)),
			})
			c.DrawPath(gfx.NewPath(s, s,
				gfx.MoveTo(18, 82),
				gfx.LineTo(40, 58),
				gfx.LineTo(58, 68),
				gfx.LineTo(92, 30),
			), r, gfx.PathStyle{Stroke: ui.RGB(255, 255, 255), StrokeWidth: 5})
			c.Rounded(ui.Rect{X: 86, Y: 24, Width: 12, Height: 12}, 6, ui.RGB(255, 255, 255))
		},
	}, nil, vivaheadless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	img, err := session.Image()
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	pix := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			off := (y*w + x) * 4
			a := uint32(c.A)
			pix[off+0] = uint8(uint32(c.B) * a / 255)
			pix[off+1] = uint8(uint32(c.G) * a / 255)
			pix[off+2] = uint8(uint32(c.R) * a / 255)
			pix[off+3] = c.A
		}
	}
	return gfx.Bitmap{ID: robotImageIDBase + 99, Width: w, Height: h, Stride: w * 4, Pix: pix}
}

func savePromoPNG(t *testing.T, path string, picture image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, picture); err != nil {
		t.Fatal(err)
	}
}
