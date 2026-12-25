package core

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"goim/internal/domain"
)

func TestObserve800CompatibilityPeersBurstCoalescesAndStaysFast(t *testing.T) {
	dir := t.TempDir()
	n, err := New(Options{DataDir: dir, Name: "压测本机", Listen: "127.0.0.1:0", DisableDiscovery: true, DisableCompatibility: true})
	if err != nil {
		t.Fatal(err)
	}

	// Count coalesced UI wake signals while 800 peers arrive back-to-back.
	signals := 0
	drainDone := make(chan struct{})
	stopDrain := make(chan struct{})
	go func() {
		defer close(drainDone)
		for {
			select {
			case <-n.Updates():
				signals++
			case <-stopDrain:
				return
			}
		}
	}()

	const totalPeers = 800
	start := time.Now()
	for i := range totalPeers {
		transport := transportNWT
		client := domain.ClientNeiwangtong
		id := fmt.Sprintf("%032x", i+1)
		port := 9012
		if i%2 == 1 {
			transport = legacyIPMSG
			client = domain.ClientFeiQ
			id = fmt.Sprintf("feiq-peer-%04d", i)
			port = 2425
		}
		n.observeCompatibilityPeer(domain.Peer{
			ID:         id,
			Name:       fmt.Sprintf("同事%04d", i),
			Address:    fmt.Sprintf("10.20.%d.%d:%d", i/200+1, i%200+1, port),
			Online:     true,
			Presence:   domain.PresenceOnline,
			Transport:  transport,
			ClientType: client,
			Details:    domain.ProfileDetails{Department: fmt.Sprintf("部门%d", i%8)},
		})
	}
	burstElapsed := time.Since(start)
	// Before coalescing + debounced persistence, 800 peers ran 800 BoltDB fsyncs
	// (~10-20s on Windows). In-memory batching must stay well under 2 seconds.
	if burstElapsed > 2*time.Second {
		t.Fatalf("800 compatibility peer arrivals took %v, expected < 2s (would stall UDP readers)", burstElapsed)
	}

	// Verify all 800 peers are immediately visible and Snapshot() stays fast.
	snapStart := time.Now()
	snap := n.Snapshot()
	snapElapsed := time.Since(snapStart)
	online := 0
	for _, p := range snap.Peers {
		if p.Online {
			online++
		}
	}
	if online != totalPeers {
		t.Fatalf("online peers = %d, want %d", online, totalPeers)
	}
	if snapElapsed > 100*time.Millisecond {
		t.Fatalf("Snapshot() with %d peers took %v, expected < 100ms", totalPeers, snapElapsed)
	}

	// Wait past one coalesce window so the trailing signal flushes.
	time.Sleep(compatSignalCoalesce + 60*time.Millisecond)
	close(stopDrain)
	<-drainDone
	if signals == 0 || signals > 25 {
		t.Fatalf("expected coalesced UI signals in [1, 25] for %d burst peers, got %d", totalPeers, signals)
	}

	// Closing must flush all 800 peers durably to BoltDB.
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(Options{DataDir: dir, Name: "压测本机", Listen: "127.0.0.1:0", DisableDiscovery: true, DisableCompatibility: true})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if got := len(reopened.Snapshot().Peers); got != totalPeers {
		t.Fatalf("persisted peers after reopen = %d, want %d", got, totalPeers)
	}
}

func TestCloneSnapshotStateDeepClonesAndClearsTransientFields(t *testing.T) {
	now := time.Now()
	orig := domain.State{
		Self: domain.Peer{
			ID:                     "self",
			Name:                   "我",
			PublicKey:              []byte{1, 2, 3},
			Remark:                 "transient-remark",
			ContactHidden:          true,
			RemoteDesktopSupported: true,
			UpdateMirror:           &domain.PeerUpdateMirror{LatestVersion: "0.3.6"},
			LastSeen:               now,
		},
		Peers: []domain.Peer{{
			ID:        "p1",
			Name:      "同事",
			PublicKey: []byte{4, 5, 6},
			Remark:    "transient",
			LastSeen:  now,
		}},
		ContactGroups: []string{"研发"},
		Conversations: []domain.Conversation{{
			ID:         "c1",
			DraftParts: []domain.ChatDraftPart{{Text: "draft"}},
			UpdatedAt:  now,
		}},
		Messages: []domain.Message{{
			ID:        "m1",
			Voice:     &domain.VoiceRecord{Connected: true, DurationSeconds: 12},
			Quote:     &domain.MessageQuote{MessageID: "m0", Text: "hi"},
			CreatedAt: now,
		}},
		Groups: []domain.Group{{
			ID:        "g1",
			Members:   []string{"self", "p1"},
			Avatar:    "transient-avatar",
			Ownership: []domain.Ownership{{FromID: "self", ToID: "p1", ToKey: []byte{9}, Signature: []byte{8}}},
		}},
		Files: []domain.File{{
			ID:             "f1",
			ShareURL:       "http://transient",
			ShareProtected: true,
			ShareQR:        []byte{7},
			CreatedAt:      now,
		}},
		Transfers: []domain.Transfer{{
			ID:             "t1",
			LocalSendItems: []domain.LocalSendTransferItem{{ID: "i1", Name: "a.txt"}},
			UpdatedAt:      now,
		}},
		Printers: []domain.PrinterShare{{
			ID:           "pr1",
			AuthSalt:     []byte{10},
			Capabilities: domain.PrintCapabilities{Papers: []string{"A4"}},
			CreatedAt:    now,
		}},
		Settings: domain.Settings{
			ColorScheme:    "invalid-scheme",
			LocalSend:      domain.LocalSendConfig{Enabled: true, PIN: "secret-pin"},
			PinnedPrinters: []string{"pr1"},
			RecentEmoji:    []string{"😀"},
			Shortcuts:      []domain.Shortcut{{Action: "x", Keys: "Ctrl+X"}},
			SubnetScan:     domain.SubnetScanConfig{Ranges: []domain.SubnetScanRange{{Start: "10.0.0.1", End: "10.0.0.2"}}},
		},
		LocalIP:            "10.0.0.1",
		DNSDiscoveryStatus: "transient",
	}

	cloned := cloneSnapshotState(orig)
	if cloned.Settings.ColorScheme != "classic" {
		t.Fatalf("ColorScheme = %q, want classic", cloned.Settings.ColorScheme)
	}
	if cloned.Settings.LocalSend.PIN != "" || cloned.LocalIP != "" || cloned.DNSDiscoveryStatus != "" {
		t.Fatalf("transient state fields were not cleared: pin=%q ip=%q dns=%q",
			cloned.Settings.LocalSend.PIN, cloned.LocalIP, cloned.DNSDiscoveryStatus)
	}
	if cloned.Self.Remark != "" || cloned.Self.ContactHidden || cloned.Self.RemoteDesktopSupported || cloned.Self.UpdateMirror != nil {
		t.Fatalf("transient Self fields were not cleared: %+v", cloned.Self)
	}
	if cloned.Groups[0].Avatar != "" || cloned.Files[0].ShareURL != "" || cloned.Files[0].ShareQR != nil {
		t.Fatalf("transient Group/File fields were not cleared")
	}

	// Mutating cloned slices/pointers must not alias the original state.
	cloned.Peers[0].PublicKey[0] = 99
	cloned.Conversations[0].DraftParts[0].Text = "changed"
	cloned.Messages[0].Quote.Text = "changed"
	cloned.Groups[0].Members[0] = "changed"
	cloned.Groups[0].Ownership[0].ToKey[0] = 99
	cloned.Printers[0].Capabilities.Papers[0] = "Letter"
	cloned.Settings.SubnetScan.Ranges[0].Start = "192.168.1.1"
	if orig.Peers[0].PublicKey[0] != 4 || orig.Conversations[0].DraftParts[0].Text != "draft" ||
		orig.Messages[0].Quote.Text != "hi" || orig.Groups[0].Members[0] != "self" ||
		orig.Groups[0].Ownership[0].ToKey[0] != 9 || orig.Printers[0].Capabilities.Papers[0] != "A4" ||
		orig.Settings.SubnetScan.Ranges[0].Start != "10.0.0.1" {
		t.Fatal("cloneSnapshotState aliased mutable slices or pointers")
	}
	if !reflect.DeepEqual(orig.ContactGroups, cloned.ContactGroups) {
		t.Fatalf("ContactGroups mismatch: %v vs %v", orig.ContactGroups, cloned.ContactGroups)
	}
}

func TestCompatSaveDebounceEnforcesMaxDelayCeiling(t *testing.T) {
	dir := t.TempDir()
	n, err := New(Options{DataDir: dir, Name: "防抖上限测试", Listen: "127.0.0.1:0", DisableDiscovery: true, DisableCompatibility: true})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()

	// Simulate an already-dirty batch that is only 80ms away from compatSaveMaxDelay.
	// Resetting the debounce timer must clamp to the remaining 80ms instead of
	// extending by a full compatSaveDebounce (2.5s).
	n.mu.Lock()
	n.compatDirty = true
	n.compatDirtySince = time.Now().Add(-(compatSaveMaxDelay - 80*time.Millisecond))
	n.compatSaveTimer = time.AfterFunc(time.Hour, func() { n.async(n.flushCompatSave) })
	n.scheduleCompatFlushLocked()
	n.mu.Unlock()

	deadline := time.Now().Add(800 * time.Millisecond)
	for time.Now().Before(deadline) {
		n.mu.Lock()
		dirty := n.compatDirty
		n.mu.Unlock()
		if !dirty {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("debounced compatibility save exceeded compatSaveMaxDelay ceiling")
}
