package core

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"goim/internal/domain"
)

func TestReceiveMessageUsesLocalReceiveTimeIgnoringPeerClockSkew(t *testing.T) {
	a, b := testNode(t, "A"), testNode(t, "B")
	connectNodes(t, a, b)
	conv := direct(t, b, a)
	peerA := a.Snapshot().Self.ID

	if err := b.sendText(conv, "B1"); err != nil {
		t.Fatal(err)
	}

	beforeFuture := time.Now()
	futureMsg := domain.Message{
		ID:             newID(),
		ConversationID: conv,
		SenderID:       peerA,
		Kind:           "text",
		Text:           "A1-future-clock",
		CreatedAt:      time.Now().Add(5 * time.Minute),
	}
	if err := b.receiveMessage(peerA, envelope{Type: "message", Message: futureMsg}); err != nil {
		t.Fatal(err)
	}
	afterFuture := time.Now()

	if err := b.sendText(conv, "B2"); err != nil {
		t.Fatal(err)
	}

	beforePast := time.Now()
	pastMsg := domain.Message{
		ID:             newID(),
		ConversationID: conv,
		SenderID:       peerA,
		Kind:           "text",
		Text:           "A2-past-clock",
		CreatedAt:      time.Now().Add(-5 * time.Minute),
	}
	if err := b.receiveMessage(peerA, envelope{Type: "message", Message: pastMsg}); err != nil {
		t.Fatal(err)
	}
	afterPast := time.Now()

	snap := b.Snapshot()
	msgs := snap.ChatMessages(conv)
	if len(msgs) != 4 {
		t.Fatalf("got %d messages, want 4", len(msgs))
	}
	wantTexts := []string{"B1", "A1-future-clock", "B2", "A2-past-clock"}
	for i, want := range wantTexts {
		if msgs[i].Text != want {
			t.Fatalf("msgs[%d].Text = %q, want %q", i, msgs[i].Text, want)
		}
	}
	if msgs[1].CreatedAt.Before(beforeFuture.Add(-time.Second)) || msgs[1].CreatedAt.After(afterFuture.Add(time.Second)) {
		t.Fatalf("future-skewed message kept remote timestamp: %v (local window %v..%v)", msgs[1].CreatedAt, beforeFuture, afterFuture)
	}
	if msgs[3].CreatedAt.Before(beforePast.Add(-time.Second)) || msgs[3].CreatedAt.After(afterPast.Add(time.Second)) {
		t.Fatalf("past-skewed message kept remote timestamp: %v (local window %v..%v)", msgs[3].CreatedAt, beforePast, afterPast)
	}
	if msgs[2].CreatedAt.Before(msgs[1].CreatedAt) {
		t.Fatalf("reply B2 (%v) ordered before received A1 (%v)", msgs[2].CreatedAt, msgs[1].CreatedAt)
	}
	convState := snap.Conversation(conv)
	if convState.UpdatedAt.Before(beforePast.Add(-time.Second)) || convState.UpdatedAt.After(afterPast.Add(time.Second)) {
		t.Fatalf("conversation UpdatedAt = %v, want local receive window %v..%v", convState.UpdatedAt, beforePast, afterPast)
	}
}

func TestReceiveOfferUsesLocalReceiveTimeIgnoringPeerClockSkew(t *testing.T) {
	a, b := testNode(t, "A"), testNode(t, "B")
	connectNodes(t, a, b)
	conv := direct(t, b, a)
	peerA := a.Snapshot().Self.ID

	sum := sha256.Sum256([]byte("payload"))
	hash := hex.EncodeToString(sum[:])

	beforeFile := time.Now()
	skewedFile := domain.File{
		ID:             newID(),
		Name:           "report.pdf",
		Size:           7,
		Hash:           hash,
		MIME:           "application/pdf",
		SenderID:       peerA,
		ConversationID: conv,
		CreatedAt:      time.Now().Add(10 * time.Minute),
	}
	if err := b.receiveOffer(peerA, envelope{Type: "file_offer", TransferID: newID(), File: skewedFile}); err != nil {
		t.Fatal(err)
	}
	afterFile := time.Now()

	snap := b.Snapshot()
	msgs := snap.ChatMessages(conv)
	if len(msgs) != 1 {
		t.Fatalf("got %d messages, want 1", len(msgs))
	}
	if msgs[0].CreatedAt.Before(beforeFile.Add(-time.Second)) || msgs[0].CreatedAt.After(afterFile.Add(time.Second)) {
		t.Fatalf("file message CreatedAt = %v, want local window %v..%v", msgs[0].CreatedAt, beforeFile, afterFile)
	}
	storedFile := snap.File(skewedFile.ID)
	if storedFile.CreatedAt.Before(beforeFile.Add(-time.Second)) || storedFile.CreatedAt.After(afterFile.Add(time.Second)) {
		t.Fatalf("stored file CreatedAt = %v, want local window %v..%v", storedFile.CreatedAt, beforeFile, afterFile)
	}
	convState := snap.Conversation(conv)
	if convState.UpdatedAt.Before(beforeFile.Add(-time.Second)) || convState.UpdatedAt.After(afterFile.Add(time.Second)) {
		t.Fatalf("conversation UpdatedAt = %v, want local window %v..%v", convState.UpdatedAt, beforeFile, afterFile)
	}

	// Shared catalog file downloaded later should keep its catalog CreatedAt on the file
	// while stamping the new chat message and conversation UpdatedAt with local receive time.
	oldShareTime := time.Now().Add(-7 * 24 * time.Hour).Round(time.Second)
	sharedFile := domain.File{
		ID:             newID(),
		Name:           "shared.zip",
		Size:           7,
		Hash:           hash,
		MIME:           "application/zip",
		SenderID:       peerA,
		ConversationID: conv,
		Shared:         true,
		CreatedAt:      oldShareTime,
	}
	beforeShared := time.Now()
	if err := b.receiveOffer(peerA, envelope{Type: "file_offer", TransferID: newID(), File: sharedFile}); err != nil {
		t.Fatal(err)
	}
	afterShared := time.Now()

	snap = b.Snapshot()
	msgs = snap.ChatMessages(conv)
	if len(msgs) != 2 {
		t.Fatalf("got %d messages, want 2", len(msgs))
	}
	if msgs[1].CreatedAt.Before(beforeShared.Add(-time.Second)) || msgs[1].CreatedAt.After(afterShared.Add(time.Second)) {
		t.Fatalf("shared file message CreatedAt = %v, want local window %v..%v", msgs[1].CreatedAt, beforeShared, afterShared)
	}
	if got := snap.File(sharedFile.ID).CreatedAt; !got.Equal(oldShareTime) {
		t.Fatalf("shared catalog file CreatedAt = %v, want %v", got, oldShareTime)
	}
	if got := snap.Conversation(conv).UpdatedAt; got.Before(beforeShared.Add(-time.Second)) || got.After(afterShared.Add(time.Second)) {
		t.Fatalf("conversation UpdatedAt after shared file = %v, want local window %v..%v", got, beforeShared, afterShared)
	}
}

func TestRefreshMessagePreviewUsesLatestAppendedMessage(t *testing.T) {
	now := time.Now()
	convID := "direct:a:b"
	state := domain.State{
		Self: domain.Peer{ID: "b"},
		Conversations: []domain.Conversation{{
			ID:     convID,
			Kind:   "direct",
			PeerID: "a",
		}},
		Messages: []domain.Message{
			{ID: "m1", ConversationID: convID, SenderID: "a", Kind: "text", Text: "older-with-future-clock", CreatedAt: now.Add(5 * time.Minute)},
			{ID: "m2", ConversationID: convID, SenderID: "b", Kind: "text", Text: "actual-latest", CreatedAt: now},
			{ID: "m3", ConversationID: convID, SenderID: "b", Kind: "text", Text: "deleted-tail", CreatedAt: now.Add(time.Second), Deleted: true},
		},
	}

	refreshMessagePreview(&state, convID)

	if state.Conversations[0].Preview != "actual-latest" {
		t.Fatalf("Preview = %q, want %q", state.Conversations[0].Preview, "actual-latest")
	}
	if !state.Conversations[0].UpdatedAt.Equal(now) {
		t.Fatalf("UpdatedAt = %v, want %v", state.Conversations[0].UpdatedAt, now)
	}
}

func TestLiveTwoNodeTLSSkewedClockSimulationAndRestart(t *testing.T) {
	a, b := testNode(t, "A"), testNode(t, "B")
	connectNodes(t, a, b)
	conv := direct(t, b, a)
	peerA := a.Snapshot().Self.ID
	peerB := b.Snapshot().Self.ID
	dirB := b.dir

	const skew = 49 * time.Second
	startLocal := time.Now()

	sendFromSkewedA := func(text string) {
		t.Helper()
		wantCount := len(b.Snapshot().ChatMessages(conv)) + 1
		env := envelope{
			ID:      newID(),
			Version: protocolVersion,
			Type:    "message",
			Message: domain.Message{
				ID:             newID(),
				ConversationID: conv,
				SenderID:       peerA,
				Kind:           "text",
				Text:           text,
				CreatedAt:      time.Now().Add(skew),
				Status:         "pending",
			},
		}
		if err := a.send(peerB, env); err != nil {
			t.Fatalf("A send %q over TLS failed: %v", text, err)
		}
		eventually(t, "B receives "+text, func() bool {
			return len(b.Snapshot().ChatMessages(conv)) >= wantCount
		})
	}
	sendFromB := func(text string) {
		t.Helper()
		if err := b.sendText(conv, text); err != nil {
			t.Fatalf("B send %q failed: %v", text, err)
		}
	}

	// Replay the exact interleaved conversation from the user's video plus a file offer.
	sendFromB("测试一下-B")
	sendFromSkewedA("测试一下-A")
	sendFromB("测试222")
	sendFromSkewedA("cesium")
	sendFromB("111")
	sendFromB("11")

	sum := sha256.Sum256([]byte("design-spec"))
	wantCount := len(b.Snapshot().ChatMessages(conv)) + 1
	if err := a.send(peerB, envelope{
		ID:         newID(),
		Version:    protocolVersion,
		Type:       "file_offer",
		TransferID: newID(),
		File: domain.File{
			ID:             newID(),
			Name:           "设计方案.pdf",
			Size:           11,
			Hash:           hex.EncodeToString(sum[:]),
			MIME:           "application/pdf",
			SenderID:       peerA,
			ConversationID: conv,
			CreatedAt:      time.Now().Add(skew),
		},
	}); err != nil {
		t.Fatalf("A send file_offer over TLS failed: %v", err)
	}
	eventually(t, "B receives file offer", func() bool {
		return len(b.Snapshot().ChatMessages(conv)) >= wantCount
	})

	sendFromSkewedA("123123-A")
	sendFromB("123123-B")
	sendFromSkewedA("bbbbbb")
	sendFromB("aaa")

	endLocal := time.Now()
	wantTexts := []string{
		"测试一下-B",
		"测试一下-A",
		"测试222",
		"cesium",
		"111",
		"11",
		"设计方案.pdf",
		"123123-A",
		"123123-B",
		"bbbbbb",
		"aaa",
	}

	verifyOrder := func(phase string, snap domain.State) {
		t.Helper()
		msgs := snap.ChatMessages(conv)
		if len(msgs) != len(wantTexts) {
			t.Fatalf("%s: got %d messages, want %d", phase, len(msgs), len(wantTexts))
		}
		for i, want := range wantTexts {
			if msgs[i].Text != want {
				t.Fatalf("%s: msgs[%d].Text = %q, want %q", phase, i, msgs[i].Text, want)
			}
			if msgs[i].CreatedAt.Before(startLocal.Add(-time.Second)) || msgs[i].CreatedAt.After(endLocal.Add(time.Second)) {
				t.Fatalf("%s: msgs[%d] (%q) CreatedAt = %v outside local clock window [%v, %v]",
					phase, i, msgs[i].Text, msgs[i].CreatedAt, startLocal, endLocal)
			}
			if i > 0 && msgs[i].CreatedAt.Before(msgs[i-1].CreatedAt) {
				t.Fatalf("%s: msgs[%d].CreatedAt (%v) < msgs[%d].CreatedAt (%v)",
					phase, i, msgs[i].CreatedAt, i-1, msgs[i-1].CreatedAt)
			}
		}
	}

	verifyOrder("live TLS session", b.Snapshot())

	// Persist and restart Node B from BoltDB to confirm order survives reload.
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	bReloaded := testNodeAt(t, "B", dirB)
	verifyOrder("after BoltDB restart", bReloaded.Snapshot())
}
