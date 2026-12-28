package desktop

import (
	"hash/fnv"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
)

var groupMosaicTilePalette = [...]ui.Color{
	ui.RGB(37, 99, 235),  // blue
	ui.RGB(15, 118, 110), // teal
	ui.RGB(124, 58, 237), // violet
	ui.RGB(217, 119, 6),  // amber
	ui.RGB(2, 132, 199),  // sky
	ui.RGB(22, 163, 74),  // emerald
}

func mosaicColorForID(id string) ui.Color {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	return groupMosaicTilePalette[int(h.Sum32())%len(groupMosaicTilePalette)]
}

func mosaicInitial(name string) string {
	for _, r := range name {
		if r > ' ' {
			return string(r)
		}
	}
	return "?"
}

// collectGroupMosaicMembers picks up to 4 deterministic members (owner first,
// then active members in order) into caller stack storage for zero-alloc Paint.
func (u *UI) collectGroupMosaicMembers(group domain.Group, buf *[4]domain.Peer) []domain.Peer {
	n := 0
	add := func(id string) {
		if id == "" || n >= len(buf) {
			return
		}
		for i := 0; i < n; i++ {
			if buf[i].ID == id {
				return
			}
		}
		p := u.state.Peer(id)
		if p.ID == "" {
			p.ID = id
		}
		if p.ID == u.state.Self.ID {
			p = u.state.Self
		}
		buf[n] = p
		n++
	}
	if group.OwnerID != "" {
		add(group.OwnerID)
	}
	for _, id := range group.Members {
		add(id)
		if n >= len(buf) {
			break
		}
	}
	return buf[:n]
}

// drawGroupAvatar renders the custom group avatar when configured, or an
// automatic circular 2x2 mosaic of up to 4 members (matching Synergy IM) when
// no custom avatar is set.
func (u *UI) drawGroupAvatar(group domain.Group, size float32, online bool, showPresence bool, ring ui.Color) {
	if group.ID == "" || group.Avatar != "" {
		u.avatarWithPresence(group.Name, group.Avatar, size, online, showPresence, ring)
		return
	}
	var buf [4]domain.Peer
	members := u.collectGroupMosaicMembers(group, &buf)
	if len(members) <= 1 {
		u.avatarWithPresence(group.Name, group.Avatar, size, online, showPresence, ring)
		return
	}

	gap := float32(1.5)
	if size >= 46 {
		gap = 2
	}
	// Compute inscribed mini-circle diameter so every tile stays strictly inside
	// the outer circular frame with zero rectangular corner overhang.
	usable := max(8, size-3)
	var tile float32
	switch len(members) {
	case 2:
		tile = max(6, (usable-gap)/2)
	case 3:
		// 3 circles packed in a circle: d <= usable / (1 + 2/sqrt(3)) ≈ 0.464*usable
		tile = max(6, usable*0.44-gap*0.4)
	default:
		// 4 circles in 2x2 inside a circle: d <= (usable - sqrt(2)*gap) / (1 + sqrt(2))
		tile = max(6, (usable-1.414*gap)/2.414)
	}

	ui.Stack().Size(size, size).Shrink(0).Children(func() {
		ui.Stack().Size(size, size).Radius(size/2).
			Background(u.palette.mutedAvatar).Border(1, u.palette.border).
			Items(ui.Center).Justify(ui.Center).Children(func() {
			switch len(members) {
			case 2:
				ui.Row().Items(ui.Center).Justify(ui.Center).Gap(gap).Children(func() {
					u.drawMosaicTile(members[0], tile)
					u.drawMosaicTile(members[1], tile)
				})
			case 3:
				ui.Column().Items(ui.Center).Justify(ui.Center).Gap(gap).Children(func() {
					ui.Row().Justify(ui.Center).Items(ui.Center).Children(func() {
						u.drawMosaicTile(members[0], tile)
					})
					ui.Row().Justify(ui.Center).Items(ui.Center).Gap(gap).Children(func() {
						u.drawMosaicTile(members[1], tile)
						u.drawMosaicTile(members[2], tile)
					})
				})
			default:
				ui.Column().Items(ui.Center).Justify(ui.Center).Gap(gap).Children(func() {
					ui.Row().Justify(ui.Center).Items(ui.Center).Gap(gap).Children(func() {
						u.drawMosaicTile(members[0], tile)
						u.drawMosaicTile(members[1], tile)
					})
					ui.Row().Justify(ui.Center).Items(ui.Center).Gap(gap).Children(func() {
						u.drawMosaicTile(members[2], tile)
						u.drawMosaicTile(members[3], tile)
					})
				})
			}
		})
		if showPresence {
			dot := max(11, size*0.30)
			color := u.palette.secondaryText
			icon := presenceOffline
			if online {
				color = u.palette.success
				icon = profilePresences[0].icon
			}
			ui.Stack().Size(dot, dot).Absolute().Right(0).Bottom(0).Radius(dot / 2).
				Background(ring).Items(ui.Center).Justify(ui.Center).Children(func() {
				ui.Icon(icon).Size(dot-2, dot-2).Color(color)
			})
		}
	})
}

func (u *UI) drawMosaicTile(peer domain.Peer, d float32) {
	radius := d / 2
	ui.Stack().Size(d, d).Radius(radius).Background(mosaicColorForID(peer.ID)).Children(func() {
		if peer.Avatar != "" {
			if bm := u.avatarBitmap(peer.Avatar); bitmapReady(bm) {
				ui.Image(bm).Fill()
				return
			}
		}
		fontSize := max(float32(7), d*0.52)
		ui.Row().Fill().Center().Children(func() {
			ui.Text(mosaicInitial(peer.DisplayName())).FontSize(fontSize).Weight(gfx.WeightSemibold).Color(ui.RGB(255, 255, 255))
		})
	})
}
