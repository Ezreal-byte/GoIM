package core

import "net/netip"

// Called after native liveness or adapter changes. Keep the update ordered
// with the route snapshot; the legacy setter never calls back into Node.
func (n *Node) syncLegacyNativePeers() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.legacy == nil {
		return
	}
	var addresses []netip.Addr
	if n.neiwangtong != nil {
		for endpoint, peer := range n.compatPeers {
			if endpoint.transport != transportNWT || !peer.Online {
				continue
			}
			if address, err := netip.ParseAddrPort(peer.Address); err == nil {
				addresses = append(addresses, address.Addr())
			}
		}
	}
	n.legacy.SetNativePeers(addresses)
}
