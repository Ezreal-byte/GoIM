package desktop

import (
	"fmt"
	"testing"

	"github.com/vivaui/viva/app"

	"goim/internal/domain"
)

func largeContactState(t testing.TB) domain.State {
	s := domain.State{Self: domain.Peer{ID: "self", Name: "我", Online: true}, Settings: domain.DefaultSettings(t.TempDir()), Revision: 1}
	s.Settings.LastSection = "contacts"
	for i := range 700 {
		id := fmt.Sprintf("%032x", i+1)
		s.Peers = append(s.Peers, domain.Peer{ID: id, Name: fmt.Sprintf("同事%04d", 700-i), Online: true, Transport: domain.TransportNeiwangtong, ClientType: domain.ClientNeiwangtong})
	}
	return s
}

func TestLargeContactListReachesLastPeer(t *testing.T) {
	state := largeContactState(t)
	h := newShellTestHarnessAtSize(t, state, 1100, 720)
	h.wake()
	last := state.Peers[0].ID
	if _, ok := h.findHit(h.ui.peerRowIDs[last]); ok {
		t.Fatal("last row initially visible")
	}
	h.ui.contactWindow.list.ScrollToEnd()
	for range 3 {
		h.wake()
	}
	if _, ok := h.findHit(h.ui.peerRowIDs[last]); !ok {
		t.Fatal("last contact unreachable")
	}
	h.backend.mu.Lock()
	h.backend.state.Peers[0].Online = false
	h.backend.state.Revision++
	h.backend.mu.Unlock()
	h.wake()
	if h.ui.contacts[0].Online != 699 {
		t.Fatal("online count not updated")
	}
}

func BenchmarkLargeContactsPaint(b *testing.B) {
	backend := newShellTestBackend(largeContactState(b))
	shell := New(backend)
	defer shell.Close()
	driver, err := app.NewDriver(shell.Config(), nil)
	if err != nil {
		b.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Pump(); err != nil {
		b.Fatal(err)
	}
	if shell.section != sectionContacts {
		b.Fatal("contacts tab missing")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		shell.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			b.Fatal(err)
		}
	}
}
