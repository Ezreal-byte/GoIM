package desktop

import (
	"math"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/i18n"
)

type builtinAnimalAvatar struct {
	id    string
	label string
	bgTop [3]uint8
	bgBot [3]uint8
	draw  func(c *animalCanvas)
}

var builtinAnimalAvatars = [24]builtinAnimalAvatar{
	{id: "cat", label: "橘猫", bgTop: rgb3(255, 241, 214), bgBot: rgb3(253, 218, 166), draw: drawAnimalCat},
	{id: "shiba", label: "柴犬", bgTop: rgb3(254, 243, 199), bgBot: rgb3(252, 219, 148), draw: drawAnimalShiba},
	{id: "panda", label: "熊猫", bgTop: rgb3(224, 242, 233), bgBot: rgb3(187, 228, 208), draw: drawAnimalPanda},
	{id: "rabbit", label: "小兔", bgTop: rgb3(252, 231, 243), bgBot: rgb3(249, 198, 224), draw: drawAnimalRabbit},
	{id: "bear", label: "棕熊", bgTop: rgb3(243, 232, 218), bgBot: rgb3(226, 204, 178), draw: drawAnimalBear},
	{id: "fox", label: "狐狸", bgTop: rgb3(255, 233, 214), bgBot: rgb3(253, 203, 162), draw: drawAnimalFox},
	{id: "koala", label: "考拉", bgTop: rgb3(224, 242, 254), bgBot: rgb3(186, 226, 251), draw: drawAnimalKoala},
	{id: "penguin", label: "企鹅", bgTop: rgb3(219, 234, 254), bgBot: rgb3(178, 212, 254), draw: drawAnimalPenguin},
	{id: "tiger", label: "老虎", bgTop: rgb3(254, 236, 204), bgBot: rgb3(252, 211, 145), draw: drawAnimalTiger},
	{id: "pig", label: "小猪", bgTop: rgb3(255, 228, 234), bgBot: rgb3(252, 198, 211), draw: drawAnimalPig},
	{id: "lion", label: "狮子", bgTop: rgb3(254, 245, 212), bgBot: rgb3(250, 223, 152), draw: drawAnimalLion},
	{id: "cow", label: "奶牛", bgTop: rgb3(236, 247, 226), bgBot: rgb3(208, 234, 186), draw: drawAnimalCow},
	{id: "monkey", label: "小猴", bgTop: rgb3(252, 239, 210), bgBot: rgb3(245, 214, 159), draw: drawAnimalMonkey},
	{id: "frog", label: "青蛙", bgTop: rgb3(220, 252, 231), bgBot: rgb3(174, 240, 198), draw: drawAnimalFrog},
	{id: "chick", label: "小鸡", bgTop: rgb3(230, 246, 255), bgBot: rgb3(194, 230, 252), draw: drawAnimalChick},
	{id: "owl", label: "猫头鹰", bgTop: rgb3(237, 233, 254), bgBot: rgb3(211, 202, 250), draw: drawAnimalOwl},
	{id: "husky", label: "哈士奇", bgTop: rgb3(226, 238, 252), bgBot: rgb3(193, 216, 246), draw: drawAnimalHusky},
	{id: "deer", label: "小鹿", bgTop: rgb3(232, 245, 228), bgBot: rgb3(200, 228, 192), draw: drawAnimalDeer},
	{id: "sheep", label: "小羊", bgTop: rgb3(226, 244, 252), bgBot: rgb3(194, 226, 246), draw: drawAnimalSheep},
	{id: "hamster", label: "仓鼠", bgTop: rgb3(254, 240, 222), bgBot: rgb3(250, 215, 178), draw: drawAnimalHamster},
	{id: "raccoon", label: "浣熊", bgTop: rgb3(229, 237, 244), bgBot: rgb3(198, 213, 226), draw: drawAnimalRaccoon},
	{id: "elephant", label: "小象", bgTop: rgb3(224, 236, 250), bgBot: rgb3(190, 213, 242), draw: drawAnimalElephant},
	{id: "dino", label: "恐龙", bgTop: rgb3(226, 248, 232), bgBot: rgb3(186, 235, 200), draw: drawAnimalDino},
	{id: "unicorn", label: "独角兽", bgTop: rgb3(243, 232, 255), bgBot: rgb3(222, 200, 252), draw: drawAnimalUnicorn},
}

func rgb3(r, g, b uint8) [3]uint8 { return [3]uint8{r, g, b} }

type animalCanvas struct {
	size int
	pix  []byte // BGRA
}

func newAnimalCanvas(size int, top, bot [3]uint8) *animalCanvas {
	pix := make([]byte, size*size*4)
	inv := 1.0 / float64(max(1, size-1))
	for y := 0; y < size; y++ {
		t := float64(y) * inv
		r := uint8(float64(top[0])*(1-t) + float64(bot[0])*t + 0.5)
		g := uint8(float64(top[1])*(1-t) + float64(bot[1])*t + 0.5)
		b := uint8(float64(top[2])*(1-t) + float64(bot[2])*t + 0.5)
		row := y * size * 4
		for x := 0; x < size; x++ {
			off := row + x*4
			pix[off], pix[off+1], pix[off+2], pix[off+3] = b, g, r, 255
		}
	}
	return &animalCanvas{size: size, pix: pix}
}

func (c *animalCanvas) blend(x, y int, col [3]uint8, alpha float64) {
	if alpha <= 0 || x < 0 || y < 0 || x >= c.size || y >= c.size {
		return
	}
	if alpha > 1 {
		alpha = 1
	}
	off := (y*c.size + x) * 4
	inv := 1 - alpha
	c.pix[off] = uint8(float64(c.pix[off])*inv + float64(col[2])*alpha + 0.5)
	c.pix[off+1] = uint8(float64(c.pix[off+1])*inv + float64(col[1])*alpha + 0.5)
	c.pix[off+2] = uint8(float64(c.pix[off+2])*inv + float64(col[0])*alpha + 0.5)
	c.pix[off+3] = 255
}

func (c *animalCanvas) circle(cx, cy, r float64, col [3]uint8) {
	c.ellipse(cx, cy, r, r, 0, col, 1)
}

func (c *animalCanvas) circleA(cx, cy, r float64, col [3]uint8, alpha float64) {
	c.ellipse(cx, cy, r, r, 0, col, alpha)
}

func (c *animalCanvas) ellipse(cx, cy, rx, ry, angleDeg float64, col [3]uint8, alpha float64) {
	if rx <= 0 || ry <= 0 || alpha <= 0 {
		return
	}
	s := float64(c.size)
	px, py := cx*s, cy*s
	prx, pry := rx*s, ry*s
	rad := angleDeg * math.Pi / 180
	cs, sn := math.Cos(rad), math.Sin(rad)
	bound := math.Max(prx, pry) + 2
	x0 := max(0, int(math.Floor(px-bound)))
	x1 := min(c.size-1, int(math.Ceil(px+bound)))
	y0 := max(0, int(math.Floor(py-bound)))
	y1 := min(c.size-1, int(math.Ceil(py+bound)))
	edge := 1.25 / math.Min(prx, pry)
	for y := y0; y <= y1; y++ {
		dy := float64(y) + 0.5 - py
		for x := x0; x <= x1; x++ {
			dx := float64(x) + 0.5 - px
			lx := dx*cs + dy*sn
			ly := -dx*sn + dy*cs
			d := math.Hypot(lx/prx, ly/pry)
			cov := clamp01((1 - d) / edge)
			if cov > 0 {
				c.blend(x, y, col, cov*alpha)
			}
		}
	}
}

func (c *animalCanvas) capsule(x1, y1, x2, y2, r float64, col [3]uint8) {
	c.capsuleA(x1, y1, x2, y2, r, col, 1)
}

func (c *animalCanvas) capsuleA(x1, y1, x2, y2, r float64, col [3]uint8, alpha float64) {
	s := float64(c.size)
	ax, ay, bx, by, pr := x1*s, y1*s, x2*s, y2*s, r*s
	minX := max(0, int(math.Floor(math.Min(ax, bx)-pr-2)))
	maxX := min(c.size-1, int(math.Ceil(math.Max(ax, bx)+pr+2)))
	minY := max(0, int(math.Floor(math.Min(ay, by)-pr-2)))
	maxY := min(c.size-1, int(math.Ceil(math.Max(ay, by)+pr+2)))
	abx, aby := bx-ax, by-ay
	ab2 := abx*abx + aby*aby
	for y := minY; y <= maxY; y++ {
		py := float64(y) + 0.5
		for x := minX; x <= maxX; x++ {
			px := float64(x) + 0.5
			var t float64
			if ab2 > 0 {
				t = clamp01(((px-ax)*abx + (py-ay)*aby) / ab2)
			}
			dist := math.Hypot(px-(ax+t*abx), py-(ay+t*aby))
			cov := clamp01(pr + 0.65 - dist)
			if cov > 0 {
				c.blend(x, y, col, cov*alpha)
			}
		}
	}
}

func (c *animalCanvas) roundedTri(ax, ay, bx, by, cx, cy, corner float64, col [3]uint8) {
	s := float64(c.size)
	p := [3][2]float64{{ax * s, ay * s}, {bx * s, by * s}, {cx * s, cy * s}}
	pr := corner * s
	minX := max(0, int(math.Floor(math.Min(p[0][0], math.Min(p[1][0], p[2][0]))-pr-2)))
	maxX := min(c.size-1, int(math.Ceil(math.Max(p[0][0], math.Max(p[1][0], p[2][0]))+pr+2)))
	minY := max(0, int(math.Floor(math.Min(p[0][1], math.Min(p[1][1], p[2][1]))-pr-2)))
	maxY := min(c.size-1, int(math.Ceil(math.Max(p[0][1], math.Max(p[1][1], p[2][1]))+pr+2)))
	// Ensure consistent winding for inside test.
	cross := (p[1][0]-p[0][0])*(p[2][1]-p[0][1]) - (p[1][1]-p[0][1])*(p[2][0]-p[0][0])
	if cross < 0 {
		p[1], p[2] = p[2], p[1]
	}
	for y := minY; y <= maxY; y++ {
		py := float64(y) + 0.5
		for x := minX; x <= maxX; x++ {
			px := float64(x) + 0.5
			inside := true
			minDist := math.MaxFloat64
			for i := 0; i < 3; i++ {
				j := (i + 1) % 3
				ex, ey := p[j][0]-p[i][0], p[j][1]-p[i][1]
				if ex*(py-p[i][1])-ey*(px-p[i][0]) < 0 {
					inside = false
				}
				l2 := ex*ex + ey*ey
				var t float64
				if l2 > 0 {
					t = clamp01(((px-p[i][0])*ex + (py-p[i][1])*ey) / l2)
				}
				d := math.Hypot(px-(p[i][0]+t*ex), py-(p[i][1]+t*ey))
				if d < minDist {
					minDist = d
				}
			}
			sd := minDist
			if inside {
				sd = -minDist
			}
			cov := clamp01(pr + 0.65 - sd)
			if cov > 0 {
				c.blend(x, y, col, cov)
			}
		}
	}
}

func (c *animalCanvas) arc(cx, cy, r, startDeg, endDeg, stroke float64, col [3]uint8) {
	steps := max(8, int(math.Abs(endDeg-startDeg)/6))
	for i := 0; i < steps; i++ {
		a0 := (startDeg + (endDeg-startDeg)*float64(i)/float64(steps)) * math.Pi / 180
		a1 := (startDeg + (endDeg-startDeg)*float64(i+1)/float64(steps)) * math.Pi / 180
		c.capsule(cx+r*math.Cos(a0), cy+r*math.Sin(a0), cx+r*math.Cos(a1), cy+r*math.Sin(a1), stroke, col)
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// Common cute facial helpers.
var (
	inkDark   = rgb3(44, 38, 42)
	whitePure = rgb3(255, 255, 255)
	blushPink = rgb3(248, 152, 168)
	nosePink  = rgb3(236, 126, 146)
	creamSoft = rgb3(255, 247, 236)
)

func (c *animalCanvas) cuteEyes(y, spread, r float64) {
	for _, sign := range []float64{-1, 1} {
		ex := 0.5 + sign*spread
		c.circle(ex, y, r, inkDark)
		c.circle(ex-r*0.30, y-r*0.30, r*0.34, whitePure)
		c.circle(ex+r*0.26, y+r*0.24, r*0.16, whitePure)
	}
}

func (c *animalCanvas) blush(y, spread, rx, ry float64) {
	c.ellipse(0.5-spread, y, rx, ry, 0, blushPink, 0.55)
	c.ellipse(0.5+spread, y, rx, ry, 0, blushPink, 0.55)
}

func (c *animalCanvas) catMouth(y float64, col [3]uint8) {
	c.arc(0.455, y, 0.045, 20, 155, 0.011, col)
	c.arc(0.545, y, 0.045, 25, 160, 0.011, col)
}

func (c *animalCanvas) simpleSmile(y, r float64, col [3]uint8) {
	c.arc(0.5, y-r*0.35, r, 32, 148, 0.012, col)
}

func drawAnimalCat(c *animalCanvas) {
	fur := rgb3(244, 162, 89)
	stripe := rgb3(212, 118, 46)
	inner := rgb3(251, 189, 198)
	c.roundedTri(0.24, 0.22, 0.22, 0.48, 0.43, 0.36, 0.03, fur)
	c.roundedTri(0.76, 0.22, 0.78, 0.48, 0.57, 0.36, 0.03, fur)
	c.roundedTri(0.265, 0.27, 0.26, 0.43, 0.39, 0.36, 0.018, inner)
	c.roundedTri(0.735, 0.27, 0.74, 0.43, 0.61, 0.36, 0.018, inner)
	c.ellipse(0.5, 0.57, 0.31, 0.27, 0, fur, 1)
	c.ellipse(0.5, 0.65, 0.16, 0.11, 0, creamSoft, 0.92)
	// Forehead tabby marks
	c.capsule(0.5, 0.33, 0.5, 0.41, 0.016, stripe)
	c.capsule(0.43, 0.35, 0.45, 0.41, 0.013, stripe)
	c.capsule(0.57, 0.35, 0.55, 0.41, 0.013, stripe)
	c.cuteEyes(0.54, 0.125, 0.038)
	c.blush(0.61, 0.19, 0.048, 0.028)
	c.roundedTri(0.47, 0.60, 0.53, 0.60, 0.50, 0.635, 0.01, nosePink)
	c.catMouth(0.655, inkDark)
	// Whiskers
	for _, s := range []float64{-1, 1} {
		c.capsule(0.5+s*0.18, 0.61, 0.5+s*0.33, 0.59, 0.008, stripe)
		c.capsule(0.5+s*0.18, 0.65, 0.5+s*0.33, 0.67, 0.008, stripe)
	}
}

func drawAnimalShiba(c *animalCanvas) {
	fur := rgb3(226, 152, 74)
	earIn := rgb3(250, 224, 198)
	c.roundedTri(0.24, 0.21, 0.23, 0.46, 0.42, 0.35, 0.028, fur)
	c.roundedTri(0.76, 0.21, 0.77, 0.46, 0.58, 0.35, 0.028, fur)
	c.roundedTri(0.265, 0.26, 0.26, 0.42, 0.38, 0.35, 0.016, earIn)
	c.roundedTri(0.735, 0.26, 0.74, 0.42, 0.62, 0.35, 0.016, earIn)
	c.ellipse(0.5, 0.57, 0.31, 0.26, 0, fur, 1)
	// Cream cheeks and muzzle
	c.ellipse(0.40, 0.65, 0.18, 0.14, 10, creamSoft, 1)
	c.ellipse(0.60, 0.65, 0.18, 0.14, -10, creamSoft, 1)
	c.ellipse(0.50, 0.66, 0.20, 0.14, 0, creamSoft, 1)
	// Iconic Shiba eyebrow dots
	c.ellipse(0.40, 0.46, 0.036, 0.024, -15, creamSoft, 1)
	c.ellipse(0.60, 0.46, 0.036, 0.024, 15, creamSoft, 1)
	c.cuteEyes(0.54, 0.125, 0.036)
	c.blush(0.62, 0.20, 0.046, 0.028)
	c.ellipse(0.50, 0.61, 0.045, 0.032, 0, inkDark, 1)
	c.ellipse(0.50, 0.695, 0.034, 0.042, 0, nosePink, 1)
	c.catMouth(0.665, inkDark)
}

func drawAnimalPanda(c *animalCanvas) {
	dark := rgb3(42, 46, 54)
	c.circle(0.25, 0.30, 0.105, dark)
	c.circle(0.75, 0.30, 0.105, dark)
	c.ellipse(0.5, 0.56, 0.31, 0.27, 0, whitePure, 1)
	c.ellipse(0.365, 0.54, 0.092, 0.072, -24, dark, 1)
	c.ellipse(0.635, 0.54, 0.092, 0.072, 24, dark, 1)
	c.circle(0.375, 0.535, 0.030, whitePure)
	c.circle(0.625, 0.535, 0.030, whitePure)
	c.circle(0.378, 0.535, 0.017, inkDark)
	c.circle(0.622, 0.535, 0.017, inkDark)
	c.circle(0.369, 0.526, 0.008, whitePure)
	c.circle(0.613, 0.526, 0.008, whitePure)
	c.blush(0.63, 0.20, 0.048, 0.028)
	c.ellipse(0.50, 0.615, 0.046, 0.030, 0, dark, 1)
	c.catMouth(0.67, dark)
}

func drawAnimalRabbit(c *animalCanvas) {
	fur := rgb3(252, 249, 251)
	inner := rgb3(249, 180, 198)
	c.ellipse(0.36, 0.27, 0.078, 0.19, -10, fur, 1)
	c.ellipse(0.64, 0.27, 0.078, 0.19, 10, fur, 1)
	c.ellipse(0.36, 0.28, 0.042, 0.135, -10, inner, 1)
	c.ellipse(0.64, 0.28, 0.042, 0.135, 10, inner, 1)
	c.ellipse(0.5, 0.61, 0.30, 0.25, 0, fur, 1)
	c.cuteEyes(0.58, 0.118, 0.036)
	c.blush(0.65, 0.19, 0.052, 0.030)
	c.roundedTri(0.472, 0.635, 0.528, 0.635, 0.50, 0.665, 0.01, nosePink)
	c.catMouth(0.69, inkDark)
}

func drawAnimalBear(c *animalCanvas) {
	fur := rgb3(158, 106, 68)
	inner := rgb3(212, 166, 128)
	muzzle := rgb3(238, 210, 180)
	c.circle(0.25, 0.31, 0.105, fur)
	c.circle(0.75, 0.31, 0.105, fur)
	c.circle(0.25, 0.31, 0.056, inner)
	c.circle(0.75, 0.31, 0.056, inner)
	c.ellipse(0.5, 0.57, 0.31, 0.275, 0, fur, 1)
	c.ellipse(0.5, 0.65, 0.155, 0.115, 0, muzzle, 1)
	c.cuteEyes(0.53, 0.125, 0.035)
	c.blush(0.61, 0.20, 0.046, 0.026)
	c.ellipse(0.5, 0.605, 0.048, 0.034, 0, inkDark, 1)
	c.capsule(0.5, 0.635, 0.5, 0.675, 0.01, inkDark)
	c.simpleSmile(0.68, 0.075, inkDark)
}

func drawAnimalFox(c *animalCanvas) {
	fur := rgb3(234, 112, 46)
	tip := rgb3(58, 42, 38)
	c.roundedTri(0.21, 0.18, 0.22, 0.49, 0.44, 0.36, 0.026, fur)
	c.roundedTri(0.79, 0.18, 0.78, 0.49, 0.56, 0.36, 0.026, fur)
	c.roundedTri(0.22, 0.19, 0.22, 0.31, 0.32, 0.25, 0.015, tip)
	c.roundedTri(0.78, 0.19, 0.78, 0.31, 0.68, 0.25, 0.015, tip)
	c.roundedTri(0.255, 0.28, 0.26, 0.44, 0.39, 0.37, 0.015, creamSoft)
	c.roundedTri(0.745, 0.28, 0.74, 0.44, 0.61, 0.37, 0.015, creamSoft)
	c.ellipse(0.5, 0.57, 0.32, 0.25, 0, fur, 1)
	c.ellipse(0.36, 0.66, 0.18, 0.13, 18, creamSoft, 1)
	c.ellipse(0.64, 0.66, 0.18, 0.13, -18, creamSoft, 1)
	c.roundedTri(0.32, 0.66, 0.68, 0.66, 0.50, 0.83, 0.04, creamSoft)
	c.cuteEyes(0.55, 0.125, 0.036)
	c.blush(0.63, 0.20, 0.042, 0.024)
	c.ellipse(0.50, 0.66, 0.046, 0.032, 0, tip, 1)
	c.catMouth(0.71, tip)
}

func drawAnimalKoala(c *animalCanvas) {
	fur := rgb3(148, 159, 174)
	inner := rgb3(226, 232, 240)
	nose := rgb3(62, 68, 82)
	c.circle(0.21, 0.44, 0.145, fur)
	c.circle(0.79, 0.44, 0.145, fur)
	c.circle(0.22, 0.45, 0.088, inner)
	c.circle(0.78, 0.45, 0.088, inner)
	c.ellipse(0.5, 0.56, 0.285, 0.26, 0, fur, 1)
	c.cuteEyes(0.54, 0.135, 0.034)
	c.blush(0.62, 0.19, 0.045, 0.026)
	c.ellipse(0.50, 0.59, 0.056, 0.082, 0, nose, 1)
	c.circle(0.482, 0.558, 0.015, rgb3(110, 118, 134))
	c.simpleSmile(0.705, 0.055, nose)
}

func drawAnimalPenguin(c *animalCanvas) {
	navy := rgb3(44, 62, 88)
	beak := rgb3(245, 166, 35)
	c.ellipse(0.5, 0.55, 0.31, 0.30, 0, navy, 1)
	c.ellipse(0.40, 0.58, 0.15, 0.18, 0, whitePure, 1)
	c.ellipse(0.60, 0.58, 0.15, 0.18, 0, whitePure, 1)
	c.ellipse(0.50, 0.65, 0.23, 0.18, 0, whitePure, 1)
	c.cuteEyes(0.53, 0.125, 0.037)
	c.blush(0.61, 0.195, 0.048, 0.028)
	c.roundedTri(0.435, 0.595, 0.565, 0.595, 0.50, 0.675, 0.016, beak)
}

func drawAnimalTiger(c *animalCanvas) {
	fur := rgb3(242, 152, 48)
	stripe := rgb3(58, 42, 34)
	c.circle(0.25, 0.30, 0.098, fur)
	c.circle(0.75, 0.30, 0.098, fur)
	c.circle(0.25, 0.30, 0.054, creamSoft)
	c.circle(0.75, 0.30, 0.054, creamSoft)
	c.ellipse(0.5, 0.57, 0.315, 0.27, 0, fur, 1)
	c.ellipse(0.5, 0.66, 0.18, 0.125, 0, creamSoft, 1)
	// Forehead king stripes + side cheek stripes
	c.capsule(0.50, 0.32, 0.50, 0.44, 0.014, stripe)
	c.capsule(0.42, 0.35, 0.58, 0.35, 0.013, stripe)
	c.capsule(0.44, 0.40, 0.56, 0.40, 0.012, stripe)
	for _, s := range []float64{-1, 1} {
		c.capsule(0.5+s*0.29, 0.53, 0.5+s*0.21, 0.55, 0.013, stripe)
		c.capsule(0.5+s*0.28, 0.61, 0.5+s*0.20, 0.62, 0.013, stripe)
	}
	c.cuteEyes(0.54, 0.125, 0.036)
	c.blush(0.62, 0.19, 0.044, 0.025)
	c.roundedTri(0.46, 0.605, 0.54, 0.605, 0.50, 0.648, 0.012, nosePink)
	c.catMouth(0.675, stripe)
}

func drawAnimalPig(c *animalCanvas) {
	fur := rgb3(249, 184, 198)
	snout := rgb3(242, 138, 162)
	hole := rgb3(156, 62, 86)
	c.roundedTri(0.22, 0.27, 0.22, 0.48, 0.42, 0.36, 0.032, fur)
	c.roundedTri(0.78, 0.27, 0.78, 0.48, 0.58, 0.36, 0.032, fur)
	c.roundedTri(0.255, 0.31, 0.26, 0.44, 0.38, 0.37, 0.018, snout)
	c.roundedTri(0.745, 0.31, 0.74, 0.44, 0.62, 0.37, 0.018, snout)
	c.ellipse(0.5, 0.57, 0.315, 0.27, 0, fur, 1)
	c.cuteEyes(0.51, 0.135, 0.036)
	c.blush(0.61, 0.215, 0.048, 0.028)
	c.ellipse(0.50, 0.625, 0.125, 0.088, 0, snout, 1)
	c.ellipse(0.455, 0.625, 0.022, 0.034, 0, hole, 1)
	c.ellipse(0.545, 0.625, 0.022, 0.034, 0, hole, 1)
	c.simpleSmile(0.74, 0.055, hole)
}

func drawAnimalLion(c *animalCanvas) {
	mane := rgb3(196, 108, 38)
	face := rgb3(245, 192, 102)
	for i := 0; i < 12; i++ {
		ang := float64(i) * (2 * math.Pi / 12)
		c.circle(0.5+0.275*math.Cos(ang), 0.55+0.275*math.Sin(ang), 0.108, mane)
	}
	c.circle(0.5, 0.55, 0.29, mane)
	c.circle(0.30, 0.35, 0.075, face)
	c.circle(0.70, 0.35, 0.075, face)
	c.ellipse(0.5, 0.56, 0.245, 0.225, 0, face, 1)
	c.ellipse(0.5, 0.635, 0.125, 0.09, 0, creamSoft, 1)
	c.cuteEyes(0.525, 0.105, 0.032)
	c.blush(0.60, 0.165, 0.038, 0.022)
	c.roundedTri(0.465, 0.59, 0.535, 0.59, 0.50, 0.63, 0.01, rgb3(120, 62, 34))
	c.catMouth(0.655, rgb3(120, 62, 34))
}

func drawAnimalCow(c *animalCanvas) {
	spot := rgb3(52, 54, 62)
	horn := rgb3(236, 206, 148)
	snout := rgb3(248, 196, 204)
	c.ellipse(0.33, 0.27, 0.036, 0.082, -24, horn, 1)
	c.ellipse(0.67, 0.27, 0.036, 0.082, 24, horn, 1)
	c.ellipse(0.21, 0.42, 0.10, 0.052, -16, whitePure, 1)
	c.ellipse(0.79, 0.42, 0.10, 0.052, 16, whitePure, 1)
	c.ellipse(0.5, 0.56, 0.295, 0.265, 0, whitePure, 1)
	c.ellipse(0.35, 0.45, 0.115, 0.095, -20, spot, 1)
	c.circle(0.67, 0.40, 0.068, spot)
	c.cuteEyes(0.51, 0.125, 0.034)
	c.ellipse(0.50, 0.675, 0.22, 0.125, 0, snout, 1)
	c.ellipse(0.43, 0.66, 0.022, 0.016, -20, rgb3(166, 92, 108), 1)
	c.ellipse(0.57, 0.66, 0.022, 0.016, 20, rgb3(166, 92, 108), 1)
	c.simpleSmile(0.725, 0.065, rgb3(166, 92, 108))
}

func drawAnimalMonkey(c *animalCanvas) {
	fur := rgb3(142, 88, 52)
	skin := rgb3(246, 206, 168)
	c.circle(0.19, 0.52, 0.102, fur)
	c.circle(0.81, 0.52, 0.102, fur)
	c.circle(0.195, 0.52, 0.062, skin)
	c.circle(0.805, 0.52, 0.062, skin)
	c.ellipse(0.5, 0.55, 0.295, 0.275, 0, fur, 1)
	// Heart-like light face mask
	c.circle(0.40, 0.52, 0.135, skin)
	c.circle(0.60, 0.52, 0.135, skin)
	c.ellipse(0.50, 0.64, 0.225, 0.155, 0, skin, 1)
	c.cuteEyes(0.51, 0.112, 0.034)
	c.blush(0.60, 0.185, 0.044, 0.026)
	c.circle(0.478, 0.605, 0.012, fur)
	c.circle(0.522, 0.605, 0.012, fur)
	c.simpleSmile(0.675, 0.095, fur)
}

func drawAnimalFrog(c *animalCanvas) {
	green := rgb3(104, 196, 102)
	belly := rgb3(212, 245, 196)
	c.circle(0.32, 0.35, 0.112, green)
	c.circle(0.68, 0.35, 0.112, green)
	c.ellipse(0.5, 0.60, 0.33, 0.235, 0, green, 1)
	c.ellipse(0.5, 0.70, 0.21, 0.105, 0, belly, 0.9)
	c.circle(0.32, 0.35, 0.072, whitePure)
	c.circle(0.68, 0.35, 0.072, whitePure)
	c.circle(0.325, 0.355, 0.040, inkDark)
	c.circle(0.675, 0.355, 0.040, inkDark)
	c.circle(0.312, 0.342, 0.015, whitePure)
	c.circle(0.662, 0.342, 0.015, whitePure)
	c.blush(0.61, 0.22, 0.052, 0.030)
	c.arc(0.5, 0.54, 0.145, 36, 144, 0.013, rgb3(44, 102, 52))
}

func drawAnimalChick(c *animalCanvas) {
	yellow := rgb3(253, 220, 88)
	beak := rgb3(245, 144, 38)
	// Cute top tuft
	c.ellipse(0.48, 0.23, 0.042, 0.08, -22, yellow, 1)
	c.ellipse(0.54, 0.24, 0.038, 0.072, 20, yellow, 1)
	c.ellipse(0.5, 0.57, 0.305, 0.285, 0, yellow, 1)
	c.cuteEyes(0.535, 0.125, 0.038)
	c.blush(0.615, 0.195, 0.050, 0.030)
	c.roundedTri(0.45, 0.60, 0.55, 0.60, 0.50, 0.665, 0.014, beak)
}

func drawAnimalOwl(c *animalCanvas) {
	body := rgb3(122, 98, 158)
	ring := rgb3(244, 238, 252)
	beak := rgb3(244, 174, 52)
	c.roundedTri(0.24, 0.24, 0.26, 0.45, 0.44, 0.35, 0.022, body)
	c.roundedTri(0.76, 0.24, 0.74, 0.45, 0.56, 0.35, 0.022, body)
	c.ellipse(0.5, 0.57, 0.31, 0.275, 0, body, 1)
	c.circle(0.375, 0.53, 0.118, ring)
	c.circle(0.625, 0.53, 0.118, ring)
	c.circle(0.375, 0.53, 0.068, rgb3(250, 204, 80))
	c.circle(0.625, 0.53, 0.068, rgb3(250, 204, 80))
	c.cuteEyes(0.53, 0.125, 0.042)
	c.roundedTri(0.46, 0.60, 0.54, 0.60, 0.50, 0.675, 0.012, beak)
}

func drawAnimalHusky(c *animalCanvas) {
	gray := rgb3(86, 102, 122)
	ice := rgb3(74, 168, 236)
	c.roundedTri(0.25, 0.20, 0.24, 0.46, 0.42, 0.34, 0.024, gray)
	c.roundedTri(0.75, 0.20, 0.76, 0.46, 0.58, 0.34, 0.024, gray)
	c.roundedTri(0.275, 0.26, 0.27, 0.42, 0.39, 0.35, 0.014, rgb3(226, 232, 240))
	c.roundedTri(0.725, 0.26, 0.73, 0.42, 0.61, 0.35, 0.014, rgb3(226, 232, 240))
	c.ellipse(0.5, 0.57, 0.31, 0.27, 0, gray, 1)
	// Husky white face mask + classic forehead flame
	c.circle(0.385, 0.575, 0.145, whitePure)
	c.circle(0.615, 0.575, 0.145, whitePure)
	c.ellipse(0.50, 0.67, 0.22, 0.155, 0, whitePure, 1)
	c.roundedTri(0.45, 0.47, 0.55, 0.47, 0.50, 0.34, 0.014, whitePure)
	for _, s := range []float64{-1, 1} {
		ex := 0.5 + s*0.122
		c.circle(ex, 0.54, 0.042, ice)
		c.circle(ex, 0.54, 0.024, inkDark)
		c.circle(ex-0.012, 0.528, 0.011, whitePure)
	}
	c.ellipse(0.50, 0.625, 0.048, 0.034, 0, inkDark, 1)
	c.catMouth(0.68, inkDark)
}

func drawAnimalDeer(c *animalCanvas) {
	fur := rgb3(198, 138, 86)
	antler := rgb3(122, 78, 46)
	// Antlers
	for _, s := range []float64{-1, 1} {
		c.capsule(0.5+s*0.11, 0.34, 0.5+s*0.18, 0.17, 0.018, antler)
		c.capsule(0.5+s*0.14, 0.26, 0.5+s*0.09, 0.21, 0.015, antler)
		c.capsule(0.5+s*0.16, 0.22, 0.5+s*0.24, 0.21, 0.015, antler)
	}
	c.ellipse(0.22, 0.44, 0.095, 0.052, -24, fur, 1)
	c.ellipse(0.78, 0.44, 0.095, 0.052, 24, fur, 1)
	c.ellipse(0.5, 0.58, 0.275, 0.265, 0, fur, 1)
	c.ellipse(0.5, 0.67, 0.145, 0.115, 0, creamSoft, 1)
	// Fawn spots on forehead
	c.circle(0.42, 0.41, 0.018, creamSoft)
	c.circle(0.50, 0.38, 0.022, creamSoft)
	c.circle(0.58, 0.41, 0.018, creamSoft)
	c.cuteEyes(0.545, 0.115, 0.035)
	c.blush(0.625, 0.18, 0.044, 0.024)
	c.ellipse(0.50, 0.625, 0.042, 0.030, 0, inkDark, 1)
	c.catMouth(0.675, inkDark)
}

func drawAnimalSheep(c *animalCanvas) {
	wool := rgb3(250, 248, 244)
	face := rgb3(244, 214, 188)
	c.ellipse(0.20, 0.52, 0.09, 0.055, -28, face, 1)
	c.ellipse(0.80, 0.52, 0.09, 0.055, 28, face, 1)
	// Fluffy wool ring
	for i := 0; i < 10; i++ {
		ang := float64(i) * (2 * math.Pi / 10)
		c.circle(0.5+0.25*math.Cos(ang), 0.54+0.24*math.Sin(ang), 0.115, wool)
	}
	c.ellipse(0.5, 0.59, 0.23, 0.20, 0, face, 1)
	// Top wool cloud bangs
	c.circle(0.39, 0.39, 0.095, wool)
	c.circle(0.50, 0.36, 0.105, wool)
	c.circle(0.61, 0.39, 0.095, wool)
	c.cuteEyes(0.56, 0.102, 0.032)
	c.blush(0.63, 0.165, 0.040, 0.024)
	c.roundedTri(0.475, 0.615, 0.525, 0.615, 0.50, 0.648, 0.01, nosePink)
	c.catMouth(0.67, inkDark)
}

func drawAnimalHamster(c *animalCanvas) {
	fur := rgb3(236, 174, 102)
	c.circle(0.27, 0.32, 0.088, fur)
	c.circle(0.73, 0.32, 0.088, fur)
	c.circle(0.27, 0.32, 0.050, rgb3(250, 198, 206))
	c.circle(0.73, 0.32, 0.050, rgb3(250, 198, 206))
	c.ellipse(0.5, 0.57, 0.325, 0.275, 0, fur, 1)
	// Plump chubby hamster cheeks
	c.circle(0.34, 0.65, 0.145, creamSoft)
	c.circle(0.66, 0.65, 0.145, creamSoft)
	c.ellipse(0.50, 0.67, 0.22, 0.14, 0, creamSoft, 1)
	c.cuteEyes(0.52, 0.128, 0.038)
	c.blush(0.62, 0.215, 0.052, 0.032)
	c.ellipse(0.50, 0.59, 0.034, 0.024, 0, nosePink, 1)
	c.catMouth(0.645, inkDark)
}

func drawAnimalRaccoon(c *animalCanvas) {
	fur := rgb3(132, 140, 152)
	mask := rgb3(56, 60, 68)
	c.roundedTri(0.23, 0.22, 0.23, 0.46, 0.42, 0.35, 0.026, fur)
	c.roundedTri(0.77, 0.22, 0.77, 0.46, 0.58, 0.35, 0.026, fur)
	c.roundedTri(0.26, 0.27, 0.26, 0.42, 0.38, 0.35, 0.014, whitePure)
	c.roundedTri(0.74, 0.27, 0.74, 0.42, 0.62, 0.35, 0.014, whitePure)
	c.ellipse(0.5, 0.57, 0.32, 0.26, 0, fur, 1)
	c.ellipse(0.5, 0.66, 0.23, 0.14, 0, whitePure, 1)
	// Iconic bandit mask
	c.ellipse(0.365, 0.55, 0.115, 0.074, -14, mask, 1)
	c.ellipse(0.635, 0.55, 0.115, 0.074, 14, mask, 1)
	c.capsule(0.50, 0.34, 0.50, 0.56, 0.020, mask)
	c.circle(0.375, 0.545, 0.030, whitePure)
	c.circle(0.625, 0.545, 0.030, whitePure)
	c.circle(0.378, 0.545, 0.018, inkDark)
	c.circle(0.622, 0.545, 0.018, inkDark)
	c.circle(0.370, 0.536, 0.008, whitePure)
	c.circle(0.614, 0.536, 0.008, whitePure)
	c.ellipse(0.50, 0.635, 0.044, 0.030, 0, mask, 1)
	c.catMouth(0.69, mask)
}

func drawAnimalElephant(c *animalCanvas) {
	gray := rgb3(154, 172, 194)
	inner := rgb3(228, 204, 214)
	c.ellipse(0.19, 0.52, 0.165, 0.21, -12, gray, 1)
	c.ellipse(0.81, 0.52, 0.165, 0.21, 12, gray, 1)
	c.ellipse(0.20, 0.53, 0.105, 0.14, -12, inner, 1)
	c.ellipse(0.80, 0.53, 0.105, 0.14, 12, inner, 1)
	c.ellipse(0.5, 0.53, 0.255, 0.25, 0, gray, 1)
	c.cuteEyes(0.49, 0.11, 0.034)
	c.blush(0.57, 0.165, 0.042, 0.025)
	// Cute curving trunk
	c.capsule(0.50, 0.58, 0.50, 0.72, 0.052, gray)
	c.capsule(0.50, 0.72, 0.58, 0.77, 0.044, gray)
	c.capsule(0.58, 0.77, 0.63, 0.73, 0.036, gray)
}

func drawAnimalDino(c *animalCanvas) {
	green := rgb3(102, 194, 134)
	spike := rgb3(244, 162, 72)
	belly := rgb3(198, 240, 206)
	// Cute top spikes
	c.roundedTri(0.37, 0.34, 0.44, 0.21, 0.49, 0.32, 0.016, spike)
	c.roundedTri(0.48, 0.31, 0.56, 0.20, 0.60, 0.33, 0.016, spike)
	c.roundedTri(0.59, 0.34, 0.68, 0.26, 0.69, 0.39, 0.016, spike)
	c.ellipse(0.5, 0.58, 0.305, 0.265, 0, green, 1)
	c.ellipse(0.5, 0.70, 0.20, 0.105, 0, belly, 0.9)
	c.cuteEyes(0.53, 0.125, 0.038)
	c.blush(0.615, 0.195, 0.046, 0.026)
	c.circle(0.465, 0.59, 0.012, rgb3(48, 118, 72))
	c.circle(0.535, 0.59, 0.012, rgb3(48, 118, 72))
	c.simpleSmile(0.67, 0.095, rgb3(48, 118, 72))
}

func drawAnimalUnicorn(c *animalCanvas) {
	fur := rgb3(252, 250, 255)
	horn := rgb3(248, 198, 72)
	mane1 := rgb3(244, 142, 192)
	mane2 := rgb3(168, 132, 246)
	// Ears
	c.roundedTri(0.26, 0.27, 0.27, 0.47, 0.42, 0.38, 0.022, fur)
	c.roundedTri(0.74, 0.27, 0.73, 0.47, 0.58, 0.38, 0.022, fur)
	c.roundedTri(0.285, 0.32, 0.295, 0.44, 0.39, 0.39, 0.012, mane1)
	c.roundedTri(0.715, 0.32, 0.705, 0.44, 0.61, 0.39, 0.012, mane1)
	// Golden horn
	c.roundedTri(0.445, 0.36, 0.555, 0.36, 0.50, 0.14, 0.016, horn)
	// Head
	c.ellipse(0.5, 0.60, 0.285, 0.255, 0, fur, 1)
	// Pastel bangs
	c.ellipse(0.42, 0.41, 0.095, 0.068, -22, mane1, 1)
	c.ellipse(0.57, 0.41, 0.095, 0.068, 22, mane2, 1)
	c.cuteEyes(0.57, 0.118, 0.036)
	c.blush(0.645, 0.185, 0.046, 0.026)
	c.ellipse(0.50, 0.685, 0.165, 0.095, 0, rgb3(252, 226, 238), 1)
	c.circle(0.458, 0.675, 0.013, rgb3(196, 112, 148))
	c.circle(0.542, 0.675, 0.013, rgb3(196, 112, 148))
	c.simpleSmile(0.735, 0.065, rgb3(196, 112, 148))
}

func renderBuiltinAnimalBitmap(preset builtinAnimalAvatar, size int) gfx.Bitmap {
	c := newAnimalCanvas(size, preset.bgTop, preset.bgBot)
	preset.draw(c)
	return gfx.Bitmap{
		Pix:    c.pix,
		Width:  size,
		Height: size,
		Stride: size * 4,
	}
}

func (u *UI) ensureBuiltinAvatarThumbs() {
	if u.builtinAvatarReady {
		return
	}
	for i, preset := range builtinAnimalAvatars {
		square := renderBuiltinAnimalBitmap(preset, 96)
		round, ok := circularBitmap(square)
		if !ok {
			round = square
		}
		u.nextImageID++
		round.ID, round.Version = u.nextImageID, 1
		u.builtinAvatarThumbs[i] = round
	}
	u.builtinAvatarReady = true
}

func (u *UI) selectBuiltinProfileAvatar(index int) {
	if index < 0 || index >= len(builtinAnimalAvatars) {
		return
	}
	preset := builtinAnimalAvatars[index]
	preview := renderBuiltinAnimalBitmap(preset, 256)
	round, ok := circularBitmap(preview)
	if !ok {
		return
	}
	u.nextImageID++
	preview.ID, preview.Version = u.nextImageID, 1
	u.nextImageID++
	round.ID, round.Version = u.nextImageID, 1
	u.profile.avatar = "builtin:" + preset.id
	u.profile.builtinID = preset.id
	u.profile.avatarPreview = preview
	u.profile.avatarPreviewRound = round
	u.profile.avatarPreviewGIF = animatedBitmap{}
	u.profile.avatarCrop = nil
	u.profile.err = ""
	u.profile.builtinOpen = false
}

func (u *UI) drawProfileBuiltinAvatarPicker(canvas *gfx.Canvas, viewport ui.Rect) {
	u.ensureBuiltinAvatarThumbs()
	const cols = 6
	rowHeight := max(float32(78), 64+u.theme.Metrics.ScaledText(16))
	bodyHeight := rowHeight*4 + 3*8 + 8
	dialog := components.BeginDialog(canvas, u.theme, viewport, components.DialogOptions{
		Layer:          78,
		Scope:          u.ids.profileBuiltinScope,
		DismissID:      u.ids.profileBuiltinDismiss,
		CloseID:        u.ids.profileBuiltinClose,
		InitialFocusID: u.ids.profileBuiltinTiles[0],
		ContentSize:    ui.Size{Width: 560},
		FitBody:        true,
		BodyHeight:     bodyHeight,
		ButtonSize:     dialogActionButtonSize,
	})
	layout := dialog.Begin(i18n.T("选择内置头像"), i18n.T("挑选一只小动物头像，点击即可预览并在保存个人资料后生效。"))
	picked := -1
	u.dialogPage.Draw(canvas, layout.Body, func() {
		ui.Column().Fill().Gap(8).Children(func() {
			for row := 0; row < len(builtinAnimalAvatars); row += cols {
				end := min(row+cols, len(builtinAnimalAvatars))
				ui.Row().FillWidth().Height(rowHeight).Gap(8).Children(func() {
					for i := row; i < end; i++ {
						preset := builtinAnimalAvatars[i]
						active := u.profile.builtinID == preset.id && u.profile.avatar == "builtin:"+preset.id
						bg := u.palette.fileCard
						border := u.palette.border
						if active {
							bg = u.palette.selected
							border = u.theme.Primary
						}
						label := i18n.T(preset.label)
						tile := ui.Column().Grow(1).Basis(0).MinWidth(0).FillHeight().PadSides(6, 4, 6, 4).Radius(10).
							Items(ui.Center).Justify(ui.Center).Gap(4).
							Background(bg).Border(1, border).
							Hover(ui.Look{}.Background(u.palette.hover)).
							HitWith(u.ids.profileBuiltinTiles[i], label, gfx.HitOptions{Role: gfx.RoleButton, Selected: active, Hint: label}).
							Children(func() {
								ui.Stack().Size(48, 48).Radius(24).Clip().Children(func() {
									if bitmapReady(u.builtinAvatarThumbs[i]) {
										ui.Image(u.builtinAvatarThumbs[i]).Fill()
									}
								})
								ui.Text(label).FillWidth().TextCenter().FontSize(min(textSize(10.5), 14)).Weight(gfx.WeightMedium).Color(u.theme.Foreground).Ellipsis()
							})
						if tile.Clicked() {
							picked = i
						}
					}
				})
			}
		})
	})
	paintDialogActions(canvas, u.theme, layout.Footer,
		components.ButtonAction{ID: u.ids.profileBuiltinCancel, Label: i18n.T("取消"), Outline: true},
	)
	dialog.End()
	switch {
	case picked >= 0:
		u.selectBuiltinProfileAvatar(picked)
	case canvas.Clicked(u.ids.profileBuiltinDismiss), canvas.Clicked(u.ids.profileBuiltinClose),
		canvas.Clicked(u.ids.profileBuiltinCancel):
		u.profile.builtinOpen = false
	}
}
