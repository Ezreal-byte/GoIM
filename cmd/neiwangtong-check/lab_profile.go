package main

import (
	"context"
	"fmt"
	"net/netip"
	"path/filepath"
	"time"

	"goim/internal/core"
	"goim/internal/domain"
)

func verifyProfiles(ctx context.Context, opt options) report {
	r := report{Mode: "sandbox", Target: opt.target.String()}
	const name = "GoIM QA profile"
	lab := newLabChecks(opt, name, "profile")
	data := filepath.Join(opt.labDir, "goim-profile")
	settings := core.Options{DataDir: data, Name: name, Listen: ":0", DisableIPMSG: true}
	node, err := core.New(settings)
	if !r.run("starts_goim", func() (string, error) { return "started the production GoIM backend", err }) {
		return r
	}
	defer func() { _ = node.Close() }()
	var peerID string
	if !r.run("discovers_original", func() (string, error) {
		_, err := waitCoreState(ctx, node, opt.timeout, func(s domain.State) bool {
			for _, peer := range s.Peers {
				addr, _ := netip.ParseAddrPort(peer.Address)
				if peer.Online && addr.Addr() == opt.target.Addr() && peer.Version == opt.expectedVersion && peer.Name == opt.expectedName {
					peerID, r.ReferenceVersion = peer.ID, peer.Version
					return true
				}
			}
			return false
		})
		return "discovered the stock client without a manual connection", err
	}) {
		return r
	}
	expected := domain.ProfileDetails{
		Company: "测试单位 & 研发", Department: "研发/测试", Phone: "010-12345678",
		Mobile: "13800138000", Email: "qa+profile@example.com",
	}
	drive := func(gender string) error {
		phase, cancel := context.WithTimeout(ctx, opt.timeout)
		defer cancel()
		return lab.drive(phase, "stock-profile", gender)
	}
	check := func(details domain.ProfileDetails, sign string) error {
		_, err := waitCoreState(ctx, node, 6*time.Second, func(s domain.State) bool {
			peer := s.Peer(peerID)
			return peer.Online && peer.Name == opt.expectedName && peer.Details == details && peer.Signature == sign
		})
		if err != nil {
			peer := node.Snapshot().Peer(peerID)
			return fmt.Errorf("profile mismatch: online=%t, name=%q, got %+v, signature %q; want %+v, signature %q: %w", peer.Online, peer.Name, peer.Details, peer.Signature, details, sign, err)
		}
		return nil
	}
	for i, gender := range []string{"female", "male", "female"} {
		expected.Gender = gender
		if !r.run(fmt.Sprintf("stock_profile_%d_%s", i+1, gender), func() (string, error) {
			if err := drive(gender); err != nil {
				return "", err
			}
			return "matched gender, company, nested department, phone, mobile, email and escaped signature", check(expected, "资料核验 & <签名>")
		}) {
			return r
		}
	}
	if !r.run("profile_after_reconnect", func() (string, error) {
		if err := node.Close(); err != nil {
			return "", err
		}
		restarted, err := core.New(settings)
		if err != nil {
			return "", err
		}
		node = restarted
		return "reconnected with the same identity and matched the original handshake profile", check(expected, "资料核验 & <签名>")
	}) {
		return r
	}
	r.Passed = true
	return r
}
