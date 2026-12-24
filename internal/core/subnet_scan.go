package core

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"

	"goim/internal/domain"
	ipmsgproto "goim/internal/ipmsg"
	"goim/internal/neiwangtong"
)

const subnetScanPeriodicInterval = 5 * time.Minute

func (n *Node) triggerSubnetScanCommand() error {
	n.mu.Lock()
	cfg := n.data.State.Settings.SubnetScan
	invisible := n.data.State.Self.Presence == domain.PresenceInvisible
	n.mu.Unlock()
	if invisible {
		return errors.New("隐身状态下无法执行跨网段扫描")
	}
	if !cfg.Enabled {
		return errors.New("请先开启「跨网段 IP 扫描」并保存配置")
	}
	if len(cfg.Ranges) == 0 {
		return errors.New("请至少添加一个需要扫描的内网网段")
	}
	n.startSubnetScan(true)
	return nil
}

func (n *Node) tickSubnetScan(force bool) {
	n.mu.Lock()
	cfg := n.data.State.Settings.SubnetScan
	enabled := !n.closing && cfg.Enabled && len(cfg.Ranges) > 0 && n.data.State.Self.Presence != domain.PresenceInvisible
	if !enabled {
		cancel := n.subnetScanCancel
		n.subnetScanCancel = nil
		n.subnetScanSeq++
		wasScanning := n.subnetScanStatus.Scanning
		n.subnetScanStatus.Scanning = false
		n.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		if wasScanning {
			n.signal()
		}
		return
	}
	nextPeriodic := n.subnetScanNextPeriodic
	scanning := n.subnetScanStatus.Scanning
	n.mu.Unlock()

	if force {
		n.startSubnetScan(true)
		return
	}
	if cfg.PeriodicRefresh && !scanning && (nextPeriodic.IsZero() || !time.Now().Before(nextPeriodic)) {
		n.startSubnetScan(false)
	}
}

func (n *Node) stopSubnetScan() {
	n.mu.Lock()
	cancel := n.subnetScanCancel
	n.subnetScanCancel = nil
	n.subnetScanSeq++
	wasScanning := n.subnetScanStatus.Scanning
	n.subnetScanStatus.Scanning = false
	n.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if wasScanning {
		n.signal()
	}
}

func (n *Node) startSubnetScan(force bool) {
	n.mu.Lock()
	if n.closing || n.data.State.Self.Presence == domain.PresenceInvisible {
		n.mu.Unlock()
		return
	}
	cfg := n.data.State.Settings.SubnetScan
	if !cfg.Enabled || len(cfg.Ranges) == 0 {
		n.mu.Unlock()
		return
	}
	if n.subnetScanStatus.Scanning && !force {
		n.mu.Unlock()
		return
	}
	prevCancel := n.subnetScanCancel
	scanCtx, cancel := context.WithCancel(n.ctx)
	n.subnetScanSeq++
	seq := n.subnetScanSeq
	n.subnetScanCancel = cancel
	n.subnetScanNextPeriodic = time.Now().Add(subnetScanPeriodicInterval)
	n.mu.Unlock()

	if prevCancel != nil {
		prevCancel()
	}

	targets := n.subnetScanTargets(cfg)
	if len(targets) == 0 {
		n.mu.Lock()
		if n.subnetScanSeq == seq {
			n.subnetScanStatus = domain.SubnetScanStatus{
				Scanning:   false,
				TotalIPs:   0,
				ScannedIPs: 0,
				LastScanAt: time.Now(),
			}
			n.subnetScanCancel = nil
		}
		n.mu.Unlock()
		cancel()
		n.signal()
		return
	}

	n.mu.Lock()
	if n.subnetScanSeq != seq {
		n.mu.Unlock()
		cancel()
		return
	}
	n.subnetScanStatus = domain.SubnetScanStatus{
		Scanning:   true,
		TotalIPs:   len(targets),
		ScannedIPs: 0,
		LastScanAt: n.subnetScanStatus.LastScanAt,
	}
	n.mu.Unlock()
	n.signal()

	batchSize := cfg.EffectiveBatchSize()
	interval := time.Duration(cfg.EffectiveIntervalSeconds()) * time.Second

	n.async(func() {
		defer cancel()
		n.runSubnetScan(scanCtx, seq, targets, batchSize, interval)
	})
}

func (n *Node) subnetScanTargets(cfg domain.SubnetScanConfig) []netip.Addr {
	all := cfg.ExpandIPs()
	if len(all) == 0 {
		return nil
	}
	skip := make(map[netip.Addr]bool)
	// Skip own non-loopback interface IPv4 addresses (keep loopback usable for tests when explicitly listed).
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			if addrs, err := iface.Addrs(); err == nil {
				for _, a := range addrs {
					if ipNet, ok := a.(*net.IPNet); ok {
						if ip4 := ipNet.IP.To4(); ip4 != nil {
							if addr, ok := netip.AddrFromSlice(ip4); ok {
								skip[addr] = true
							}
						}
					}
				}
			}
		}
	}
	// Skip peers that are already online across GoIM / Neiwangtong / IPMSG.
	n.mu.Lock()
	for _, p := range n.data.State.Peers {
		if !p.Online || p.Address == "" {
			continue
		}
		if host, _, err := net.SplitHostPort(p.Address); err == nil {
			if addr, err := netip.ParseAddr(host); err == nil {
				addr = addr.Unmap()
				if !addr.IsLoopback() {
					skip[addr] = true
				}
			}
		}
	}
	n.mu.Unlock()

	targets := make([]netip.Addr, 0, len(all))
	for _, ip := range all {
		if skip[ip] {
			continue
		}
		targets = append(targets, ip)
	}
	return targets
}

func (n *Node) runSubnetScan(ctx context.Context, seq uint64, targets []netip.Addr, batchSize int, interval time.Duration) {
	s := n.snapshot(false)
	announcementBytes := n.signedAnnouncement(s)

	n.mu.Lock()
	scanPort := n.subnetScanPort
	if scanPort <= 0 {
		scanPort = discoveryPort
	}
	nwt := n.neiwangtong
	legacy := n.legacy
	nwtPort := n.data.State.Settings.Neiwangtong.Port
	if nwtPort < 1 || nwtPort > 65535 {
		nwtPort = domain.NeiwangtongDiscoveryPort
	}
	ipmsgPort := n.data.State.Settings.IPMSG.Port
	if ipmsgPort < 1 || ipmsgPort > 65535 {
		ipmsgPort = domain.IPMSGPort
	}
	n.mu.Unlock()

	var localUDPAddr *net.UDPAddr
	if iface := n.selectedInterface(); iface != nil {
		if addrs, err := iface.Addrs(); err == nil {
			for _, a := range addrs {
				if ipNet, ok := a.(*net.IPNet); ok {
					if ip4 := ipNet.IP.To4(); ip4 != nil {
						localUDPAddr = &net.UDPAddr{IP: ip4}
						break
					}
				}
			}
		}
	}
	udpConn, _ := net.ListenUDP("udp4", localUDPAddr)
	if udpConn != nil {
		defer udpConn.Close()
	}

	probeOne := func(ip netip.Addr, nwtSvc *neiwangtong.Service, ipmsgSvc *ipmsgproto.Service) {
		if udpConn != nil && len(announcementBytes) > 0 {
			dst := netip.AddrPortFrom(ip, uint16(scanPort))
			_, _ = udpConn.WriteToUDPAddrPort(announcementBytes, dst)
		}
		if nwtSvc != nil {
			nwtSvc.ProbeDiscovery(netip.AddrPortFrom(ip, uint16(nwtPort)))
		}
		if ipmsgSvc != nil {
			dst := netip.AddrPortFrom(ip, uint16(ipmsgPort))
			ipmsgSvc.ProbeUnicast(dst, true)
			ipmsgSvc.ProbeUnicast(dst, false)
		}
	}

	scanned := 0
	for start := 0; start < len(targets); start += batchSize {
		if ctx.Err() != nil {
			break
		}
		end := min(len(targets), start+batchSize)
		for _, ip := range targets[start:end] {
			if ctx.Err() != nil {
				break
			}
			probeOne(ip, nwt, legacy)
			scanned++
		}
		n.mu.Lock()
		if n.subnetScanSeq == seq {
			n.subnetScanStatus.ScannedIPs = scanned
		}
		n.mu.Unlock()
		n.signal()

		if end < len(targets) {
			timer := time.NewTimer(interval)
			select {
			case <-ctx.Done():
				timer.Stop()
			case <-timer.C:
			}
		}
	}

	n.mu.Lock()
	if n.subnetScanSeq == seq {
		n.subnetScanStatus.Scanning = false
		n.subnetScanStatus.ScannedIPs = scanned
		if ctx.Err() == nil {
			n.subnetScanStatus.LastScanAt = time.Now()
			n.subnetScanStatus.LastError = ""
		}
		n.subnetScanCancel = nil
		n.subnetScanNextPeriodic = time.Now().Add(subnetScanPeriodicInterval)
	}
	n.mu.Unlock()
	n.signal()
}
