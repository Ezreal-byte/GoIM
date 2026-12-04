package ipmsg

import (
	"errors"
	"net"
	"net/netip"
)

// ErrNativePreferred reports an established native Neiwangtong connection.
var ErrNativePreferred = errors.New("IPMSG peer already connected through native Neiwangtong")

// SetNativePeers takes only addresses with a completed native handshake. It
// withdraws our legacy login from Neiwangtong, without retiring old transfers
// or suppressing a different IPMSG client sharing the same IP address.
func (s *Service) SetNativePeers(addresses []netip.Addr) {
	s.presenceMu.Lock()
	defer s.presenceMu.Unlock()
	next := make(map[netip.Addr]bool, len(addresses))
	for _, address := range addresses {
		if address = address.Unmap(); address.Is4() && !address.IsUnspecified() && !address.IsMulticast() {
			next[address] = true
		}
	}
	s.mu.Lock()
	same := len(next) == len(s.nativePeers)
	for address := range next {
		same = same && s.nativePeers[address]
	}
	if same {
		s.mu.Unlock()
		return
	}
	hadNative := len(s.nativePeers) != 0
	s.nativePeers = next
	var withdraw []string
	for id, peer := range s.peers {
		if peer.peer.Online && peer.peer.Neiwangtong && next[peer.addr.AddrPort().Addr().Unmap()] {
			withdraw = append(withdraw, id)
		}
	}
	s.mu.Unlock()
	for _, id := range withdraw {
		_ = s.sendPacket(s.peer(id), s.presencePacket(s.profile.Load(), commandExit))
	}
	if hadNative && len(next) == 0 {
		s.announcePresence(commandEntry)
	}
}

func (s *Service) prefersNative(address netip.Addr) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nativePeers[address.Unmap()]
}

func (s *Service) hasNativePeers() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.nativePeers) != 0
}

// BR_ENTRY/BR_ABSENCE broadcasts cannot exclude one receiver. Once a native
// peer is connected, broadcast only GETINFO (which does not log us in), then
// exchange presence directly with ordinary IPMSG clients answering SENDINFO.
func (s *Service) discoveryPacket(profile *localProfile, command uint32) []byte {
	if command != commandExit && s.hasNativePeers() {
		return packetString(s.nextPacket(), s.wireUser(true), s.cfg.Host, commandGetInfo, "")
	}
	return s.presencePacket(profile, command)
}

func (s *Service) handleInfo(message packet, from *net.UDPAddr) {
	s.presenceMu.Lock()
	defer s.presenceMu.Unlock()
	profile := s.profile.Load()
	if profile.hidden {
		return
	}
	address := from.AddrPort()
	address = netip.AddrPortFrom(address.Addr().Unmap(), address.Port())
	peer := Peer{ID: peerID(message.Host, message.Sender), Host: message.Host,
		Name: message.Sender, Address: address.String(), Online: true, Neiwangtong: message.isNeiwangtong()}
	if peer.Neiwangtong && s.prefersNative(address.Addr()) {
		_, _ = s.udp.WriteToUDPAddrPort(s.presencePacket(profile, commandExit), address)
		s.notifyProbes(address, peer)
		return
	}
	if message.baseCommand() == commandGetInfo {
		_, _ = s.udp.WriteToUDPAddrPort(packetString(s.nextPacket(), s.wireUser(true), s.cfg.Host,
			commandSendInfo, "GoIM "+s.cfg.Version+goIMDiscoveryMarker), address)
		return
	}
	s.mu.Lock()
	known := s.peers[peer.ID]
	probing := len(s.probes[address]) != 0
	online := known != nil && known.peer.Online && known.addr.Port == from.Port && known.addr.IP.Equal(from.IP)
	s.mu.Unlock()
	if probing || !online && s.broadcast.Load() {
		_, _ = s.udp.WriteToUDPAddrPort(s.presencePacket(profile, commandEntry), address)
	}
}

func (s *Service) notifyProbes(address netip.AddrPort, peer Peer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, done := range s.probes[address] {
		done <- peer
	}
	delete(s.probes, address)
}
