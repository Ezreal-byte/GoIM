package desktop

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/video"
)

// Each visible preview owns a paused Viva player. Keep a small fixed budget,
// and close players as soon as their views leave the current frame. Decoded
// pixel dimensions outlive the player slot in a bounded cache so offscreen
// eviction cannot snap a non-16:9 video back to 320x180 and cause viewport
// boundary oscillation.
const (
	videoPreviewLimit         = 8
	videoPreviewSizeLimit     = 512
	videoPreviewDefaultWidth  = 320
	videoPreviewDefaultHeight = 180
)

type videoPreviewRequest struct{ key, path string }
type videoPreview struct {
	videoPreviewRequest
	player *video.Player
}
type videoPreviewSize struct {
	width, height int
	lastUsed      uint64
}
type videoPreviewCache struct {
	want           [videoPreviewLimit]videoPreviewRequest
	count          int
	entries        [videoPreviewLimit]videoPreview
	sizes          map[string]videoPreviewSize
	sizeSeq        uint64
	open           func(string) (*video.Player, error)
	queued, closed bool
}

func (c *videoPreviewCache) begin() { c.count = 0 }
func (c *videoPreviewCache) request(key, path string) *video.Player {
	if c.closed || path == "" {
		return nil
	}
	for i := 0; i < c.count; i++ {
		if c.want[i].key == key {
			return c.find(key, path)
		}
	}
	if c.count == len(c.want) {
		return nil
	}
	c.want[c.count] = videoPreviewRequest{key: key, path: path}
	c.count++
	return c.find(key, path)
}
func (c *videoPreviewCache) find(key, path string) *video.Player {
	for i := range c.entries {
		e := &c.entries[i]
		if e.key == key && e.path == path {
			return e.player
		}
	}
	return nil
}
func (c *videoPreviewCache) rememberSize(path string, w, h int) {
	if c.closed || path == "" || w <= 0 || h <= 0 {
		return
	}
	if c.sizes == nil {
		c.sizes = make(map[string]videoPreviewSize)
	}
	if _, exists := c.sizes[path]; !exists && len(c.sizes) >= videoPreviewSizeLimit {
		var victim string
		var oldest uint64
		first := true
		for p, entry := range c.sizes {
			if first || entry.lastUsed < oldest {
				victim = p
				oldest = entry.lastUsed
				first = false
			}
		}
		if victim != "" {
			delete(c.sizes, victim)
		}
	}
	c.sizeSeq++
	c.sizes[path] = videoPreviewSize{width: w, height: h, lastUsed: c.sizeSeq}
}
func (c *videoPreviewCache) rememberPlayerSize(path string, p *video.Player) (int, int, bool) {
	if p == nil {
		return 0, 0, false
	}
	pw, ph := p.Size()
	if pw <= 0 || ph <= 0 {
		return 0, 0, false
	}
	c.rememberSize(path, pw, ph)
	return pw, ph, true
}
func (c *videoPreviewCache) size(key, path string) (int, int) {
	if pw, ph, ok := c.rememberPlayerSize(path, c.find(key, path)); ok {
		return pw, ph
	}
	if path != "" {
		if cached, ok := c.sizes[path]; ok && cached.width > 0 && cached.height > 0 {
			return cached.width, cached.height
		}
	}
	return videoPreviewDefaultWidth, videoPreviewDefaultHeight
}
func (c *videoPreviewCache) desired(request videoPreviewRequest) bool {
	for i := 0; i < c.count; i++ {
		if c.want[i] == request {
			return true
		}
	}
	return false
}
func (c *videoPreviewCache) dirty() bool {
	n := 0
	for _, e := range c.entries {
		if e.key != "" {
			if !c.desired(e.videoPreviewRequest) {
				return true
			}
			n++
		}
	}
	return n != c.count
}
func (c *videoPreviewCache) close() {
	c.closed = true
	for i := range c.entries {
		if c.entries[i].player != nil {
			_ = c.entries[i].player.Close()
		}
		c.entries[i] = videoPreview{}
	}
	c.sizes = nil
	c.sizeSeq = 0
}
func (u *UI) finishVideoPreviews() {
	c := &u.videoPreviews
	if c.closed || c.queued || !c.dirty() {
		return
	}
	c.queued = true
	if !u.postUI(func() {
		c.queued = false
		if c.closed {
			return
		}
		for i := range c.entries {
			e := &c.entries[i]
			if e.key != "" && !c.desired(e.videoPreviewRequest) {
				if e.player != nil {
					c.rememberPlayerSize(e.path, e.player)
					_ = e.player.Close()
				}
				*e = videoPreview{}
			}
		}
		for i := 0; i < c.count; i++ {
			request := c.want[i]
			exists := false
			for _, e := range c.entries {
				if e.videoPreviewRequest == request {
					exists = true
					break
				}
			}
			if exists {
				continue
			}
			for j := range c.entries {
				if c.entries[j].key != "" {
					continue
				}
				openFn := c.open
				if openFn == nil {
					openFn = video.Open
				}
				p, err := openFn(request.path)
				if err == nil && p != nil {
					p.SetMuted(true)
					p.Fit(video.Cover)
					c.rememberPlayerSize(request.path, p)
				}
				c.entries[j] = videoPreview{videoPreviewRequest: request, player: p}
				break
			}
		}
		u.invalidator.Invalidate()
	}) {
		c.queued = false
	}
}

func (u *UI) drawVideoPreview(target gfx.ID, key, path string, width, height float32) {
	p := u.videoPreviews.find(key, path)
	ui.Key(key)
	ui.Stack().Size(width, height).Radius(6).Clip().Background(u.palette.mutedAvatar).Draw(func(d *ui.DrawContext) {
		// Layout declares the whole history. Only the previews intersecting
		// its actual scroll clips may consume a decoder slot.
		for _, clip := range d.Canvas.Clips() {
			b := clip.Bounds
			if d.Rect.Right() <= b.X || d.Rect.X >= b.Right() || d.Rect.Bottom() <= b.Y || d.Rect.Y >= b.Bottom() {
				return
			}
		}
		u.videoPreviews.request(key, path)
	}).Children(func() {
		if p != nil {
			video.View("", p).Fill().LabelFor(target)
			if dur := p.Duration(); dur > 0 && width >= 88 {
				ui.Row().Absolute().Left(5).Bottom(4).PadSides(1, 5, 1, 5).Radius(4).
					Background(ui.RGBA(0, 0, 0, .60)).Items(ui.Center).Children(func() {
					ui.Text(formatVideoDuration(dur)).FontSize(11).Color(ui.RGB(255, 255, 255))
				})
			}
		} else {
			ui.Row().Fill().Items(ui.Center).Justify(ui.Center).Children(func() { ui.Icon(Play).Size(20, 20).Color(u.palette.secondaryText) })
		}
		ui.Stack().Size(20, 20).Absolute().Right(3).Bottom(3).Radius(10).
			Background(ui.RGBA(0, 0, 0, .55)).Items(ui.Center).Justify(ui.Center).Children(func() { ui.Icon(Play).Size(12, 12).Color(ui.RGB(255, 255, 255)) })
	})
}
