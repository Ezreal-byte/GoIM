package core

import (
	"net"
	"sync"
	"time"

	"goim/internal/netdiag"
)

func (n *Node) NetworkDiagnostics() netdiag.Report { return n.diag.Report() }

func (n *Node) lockObserved() {
	started := time.Now()
	n.mu.Lock()
	n.diag.Peak(netdiag.LockMS, time.Since(started).Milliseconds())
}

func (n *Node) saveObservedLocked() error {
	started := time.Now()
	err := saveStore(n.db, &n.data)
	n.diag.Count(netdiag.Saves)
	if err != nil {
		n.diag.Count(netdiag.SaveErrors)
	}
	n.diag.Peak(netdiag.SaveMS, time.Since(started).Milliseconds())
	return err
}

func (n *Node) sampleNetwork() {
	if n.diag == nil {
		return
	}
	var goim, nwt, ipmsg int64
	n.lockObserved()
	for i := range n.data.State.Peers {
		p := &n.data.State.Peers[i]
		if !p.VisibleOnline() || !p.ListedContact() || n.data.ContactVisibility[p.ID] != "" || p.ID == n.data.State.Self.ID {
			continue
		}
		switch p.Transport {
		case transportNWT:
			nwt++
		case legacyIPMSG:
			ipmsg++
		default:
			goim++
		}
	}
	n.mu.Unlock()
	n.diag.Sample(goim, nwt, ipmsg)
}

type interfaceAddresses struct {
	mu        sync.Mutex
	name      string
	until     time.Time
	addresses []net.Addr
}

// The system may enumerate every adapter for each lookup on Windows.
// Cache immutable results briefly, never across a selection change.
func (n *Node) selectedAddresses(name string) []net.Addr {
	c := &n.interfaceCache
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if c.name == name && now.Before(c.until) {
		return c.addresses
	}
	c.name, c.addresses = name, nil
	if iface, err := net.InterfaceByName(name); err == nil {
		c.addresses, _ = iface.Addrs()
	}
	c.until = now.Add(5 * time.Second)
	if len(c.addresses) == 0 {
		c.until = now.Add(time.Second)
	}
	n.diag.Peak(netdiag.AdapterMS, time.Since(now).Milliseconds())
	return c.addresses
}

func (n *Node) invalidateNetworkCaches() {
	n.diag.Count(netdiag.NetworkChange)
	n.interfaceCache.mu.Lock()
	n.interfaceCache.until = time.Time{}
	n.interfaceCache.mu.Unlock()
	n.mu.Lock()
	n.routeGeneration++
	n.routeSources = nil
	service := n.neiwangtong
	n.mu.Unlock()
	if service != nil {
		service.InvalidateBroadcastRoutes()
	}
}
