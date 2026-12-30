package core

import "net/netip"

// Called after native liveness or adapter changes. Keep the update ordered
// with the route snapshot; the legacy setter never calls back into Node.
func (n *Node) syncLegacyNativePeers() {
	n.legacySyncMu.Lock()
	defer n.legacySyncMu.Unlock()
	n.mu.Lock()
	legacy := n.legacy
	if legacy == nil {
		n.mu.Unlock()
		return
	}
	var addresses []netip.Addr
	if n.neiwangtong != nil {
		for endpoint, peer := range n.compatPeers {
			if endpoint.transport != transportNWT || !peer.Online {
				continue
			}
			if goIMPeerForNativeID(&n.data.State, endpoint.id) != "" {
				continue
			}
			if address, err := netip.ParseAddrPort(peer.Address); err == nil {
				addresses = append(addresses, address.Addr())
			}
		}
	}
	n.mu.Unlock()
	legacy.SetNativePeers(addresses)
}
