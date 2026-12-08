package desktop

import (
	"testing"
	"time"

	"goim/internal/domain"
)

func TestPreparingFileDisplaysProgressAndCancelInChatAndDetail(t *testing.T) {
	state := shellTestState(t)
	now := time.Now()
	convID := state.Conversations[0].ID
	peerID := state.Conversations[0].PeerID
	state.Files = []domain.File{{
		ID:             "file-big",
		Name:           "镜像包.iso",
		Size:           1000 << 20,
		SenderID:       state.Self.ID,
		ConversationID: convID,
		CreatedAt:      now,
	}}
	state.Messages = []domain.Message{{
		ID:             "file-big",
		ConversationID: convID,
		SenderID:       state.Self.ID,
		Kind:           "file",
		FileID:         "file-big",
		Text:           "镜像包.iso",
		CreatedAt:      now,
		Status:         "pending",
	}}
	state.Transfers = []domain.Transfer{{
		ID:             "tr-big",
		FileID:         "file-big",
		ConversationID: convID,
		PeerID:         peerID,
		Direction:      "send",
		Status:         "preparing",
		Name:           "镜像包.iso",
		Size:           1000 << 20,
		Done:           400 << 20,
		Speed:          200 << 20,
		UpdatedAt:      now,
	}}

	h := newShellTestHarness(t, state)
	if !h.hasText("正在校验文件 · 40%") {
		t.Fatal("chat file card did not show preparing verification progress")
	}
	if !hasActiveTransfers(state.Transfers) {
		t.Fatal("preparing transfer was not counted as active")
	}

	h.clickID(h.ui.fileButtonIDs["file-big"])
	if !h.hasText("正在校验文件 · 40%") || !h.hasHit(h.ui.fileCancelIDs["tr-big"]) {
		t.Fatal("file detail drawer did not show preparing status and cancel action")
	}
	h.clickID(h.ui.fileCancelIDs["tr-big"])
	cmd, ok := findShellCommand(h.backend.commandLog(), domain.CancelTransfer)
	if !ok || cmd.TransferID != "tr-big" {
		t.Fatalf("clicking cancel did not submit CancelTransfer: %+v", h.backend.commandLog())
	}
}

func TestGroupPreparingFileMergesSingleProgressRow(t *testing.T) {
	state := shellTestState(t)
	now := time.Now()
	state.Peers = append(state.Peers, domain.Peer{ID: "peer-c", Name: "Carol", Online: true})
	state.Groups = []domain.Group{{
		ID:      "grp-1",
		Name:    "研发群",
		OwnerID: state.Self.ID,
		Members: []string{state.Self.ID, state.Peers[0].ID, "peer-c"},
	}}
	convID := "group:grp-1"
	state.Conversations = []domain.Conversation{{
		ID:        convID,
		Title:     "研发群",
		Kind:      "group",
		GroupID:   "grp-1",
		Opened:    true,
		UpdatedAt: now,
	}}
	state.Files = []domain.File{{
		ID:             "grp-big",
		Name:           "安装包.zip",
		Size:           500 << 20,
		SenderID:       state.Self.ID,
		ConversationID: convID,
		CreatedAt:      now,
	}}
	state.Messages = []domain.Message{{
		ID:             "grp-big",
		ConversationID: convID,
		SenderID:       state.Self.ID,
		Kind:           "file",
		FileID:         "grp-big",
		Text:           "安装包.zip",
		CreatedAt:      now,
		Status:         "pending",
	}}
	state.Transfers = []domain.Transfer{
		{
			ID: "tr-1", FileID: "grp-big", ConversationID: convID, PeerID: state.Peers[0].ID,
			Direction: "send", Status: "preparing", Name: "安装包.zip",
			Size: 500 << 20, Done: 300 << 20, UpdatedAt: now,
		},
		{
			ID: "tr-2", FileID: "grp-big", ConversationID: convID, PeerID: "peer-c",
			Direction: "send", Status: "preparing", Name: "安装包.zip",
			Size: 500 << 20, Done: 300 << 20, UpdatedAt: now,
		},
	}

	h := newShellTestHarness(t, state)
	if !h.hasText("正在校验文件 · 60%") {
		t.Fatal("group file card did not show merged preparing progress")
	}
	if h.hasText("发送给 Carol · 正在校验文件") {
		t.Fatal("group preparing file duplicated per-peer rows instead of merging")
	}
}

func TestPreparingTransferAppearsActiveInTransferPanelAndShowsFailureInChat(t *testing.T) {
	panelState := panelTestDefaultState(t)
	panelState.Transfers = []domain.Transfer{{
		ID:        "prep-1",
		Name:      "素材.tar",
		Direction: "send",
		Status:    "preparing",
		Size:      1000,
		Done:      500,
		Speed:     1024,
	}}
	ph := panelTestNewHarness(t, panelModuleTransfers, panelState)
	if panelActiveTransferCount(panelState) != 1 {
		t.Fatal("transfer panel did not count preparing transfer as active")
	}
	if !ph.hasText("正在校验文件") || !ph.hasText("50%") {
		t.Fatal("transfer panel did not show preparing label and percent")
	}
	if len(ph.panels.transferPending) != 1 || !ph.panels.transferPending[0].cancel {
		t.Fatalf("preparing transfer not listed as cancellable pending item: %+v", ph.panels.transferPending)
	}

	state := shellTestState(t)
	now := time.Now()
	convID := state.Conversations[0].ID
	state.Files = []domain.File{{
		ID:             "file-fail",
		Name:           "损坏文件.bin",
		Size:           100 << 20,
		SenderID:       state.Self.ID,
		ConversationID: convID,
		CreatedAt:      now,
	}}
	state.Messages = []domain.Message{{
		ID:             "file-fail",
		ConversationID: convID,
		SenderID:       state.Self.ID,
		Kind:           "file",
		FileID:         "file-fail",
		Text:           "损坏文件.bin",
		CreatedAt:      now,
		Status:         "failed",
	}}
	state.Transfers = []domain.Transfer{{
		ID:             "tr-fail",
		FileID:         "file-fail",
		ConversationID: convID,
		PeerID:         state.Conversations[0].PeerID,
		Direction:      "send",
		Status:         "failed",
		Name:           "损坏文件.bin",
		Size:           100 << 20,
		Error:          "源文件已变化，请重新发送",
		UpdatedAt:      now,
	}}
	h := newShellTestHarness(t, state)
	if !h.hasText("失败 · 源文件已变化，请重新发送") {
		t.Fatal("failed preparing file card did not show failure reason in chat")
	}
}
