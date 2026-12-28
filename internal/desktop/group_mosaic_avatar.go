package desktop

import (
	"hash/fnv"
	"math"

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

type mosaicTile struct {
	avatar, initial string
	color           ui.Color
}

func (u *UI) refreshGroupVisuals() {
	if u.mosaics == nil {
		u.mosaics = make(map[string][]mosaicTile)
	}
	if u.announcementPreviews == nil {
		u.announcementPreviews = make(map[string]string)
	}
	clear(u.mosaics)
	clear(u.announcementPreviews)
	for _, entry := range u.state.GroupCollab {
		if entry.Announcement != nil {
			u.announcementPreviews[entry.GroupID] = compactSingleLine(entry.Announcement.Content)
		}
	}
	if len(u.state.Groups) == 0 {
		return
	}
	peers := make(map[string]int, len(u.state.Peers))
	for i := range u.state.Peers {
		peers[u.state.Peers[i].ID] = i
	}
	for _, g := range u.state.Groups {
		if g.Avatar != "" {
			continue
		}
		var buf [4]domain.Peer
		members := u.mosaicMembers(g, &buf, peers)
		if len(members) < 2 {
			continue
		}
		tiles := make([]mosaicTile, len(members))
		for i, p := range members {
			tiles[i] = mosaicTile{avatar: p.Avatar, initial: mosaicInitial(p.DisplayName()), color: mosaicColorForID(p.ID)}
		}
		u.mosaics[g.ID] = tiles
	}
}

func mosaicTileDiameter(size, gap float32, count int) float32 {
	usable := size - 3
	if count == 2 {
		return max(0, (usable-gap)/2)
	}
	// The bottom row of the three-member layout has the same diagonal
	// displacement as the corners of the four-member grid.
	return max(0, (usable-math.Sqrt2*gap)/(1+math.Sqrt2))
}

// collectGroupMosaicMembers returns up to four distinct members, owner first.
func (u *UI) collectGroupMosaicMembers(group domain.Group, buf *[4]domain.Peer) []domain.Peer {
	return u.mosaicMembers(group, buf, nil)
}

func (u *UI) mosaicMembers(group domain.Group, buf *[4]domain.Peer, peers map[string]int) []domain.Peer {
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
		var p domain.Peer
		if peers == nil {
			p = u.state.Peer(id)
		} else if idx, ok := peers[id]; ok {
			p = u.state.Peers[idx]
		}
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
	members := u.mosaics[group.ID]
	if len(members) <= 1 {
		u.avatarWithPresence(group.Name, group.Avatar, size, online, showPresence, ring)
		return
	}

	gap := float32(1.5)
	if size >= 46 {
		gap = 2
	}
	tile := mosaicTileDiameter(size, gap, len(members))
	ui.Stack().Size(size, size).Shrink(0).Children(func() {
		ui.Stack().Size(size, size).Radius(size/2).Clip().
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

func (u *UI) drawMosaicTile(peer mosaicTile, d float32) {
	radius := d / 2
	ui.Stack().Size(d, d).Radius(radius).Clip().Background(peer.color).Children(func() {
		if peer.avatar != "" {
			if bm := u.avatarBitmap(peer.avatar); bitmapReady(bm) {
				ui.Image(bm).Fill()
				return
			}
		}
		fontSize := max(float32(7), d*0.52)
		ui.Row().Fill().Center().Children(func() {
			ui.Text(peer.initial).FontSize(fontSize).Weight(gfx.WeightSemibold).Color(ui.RGB(255, 255, 255))
		})
	})
}
