package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"goim/internal/domain"
)

func TestReceiveFolderPolicySanitizationAndResolution(t *testing.T) {
	base := t.TempDir()
	now := time.Date(2026, 12, 26, 15, 30, 0, 0, time.Local)

	s := domain.State{
		Peers: []domain.Peer{
			{ID: "p-remark", Name: "Alice", Remark: "财务/老张:*?"},
			{ID: "p-name", Name: "Bob"},
			{ID: "p-reserved", Name: "CON"},
			{ID: "p-dots", Name: "..."},
		},
	}

	// Default (flat).
	if got := receiveBaseDir(s, base, "p-remark", now); got != base {
		t.Fatalf("default policy = %q, want %q", got, base)
	}

	// By date (YYYY-MM-DD).
	s.Settings.ReceiveFolderPolicy = domain.ReceiveFolderDate
	wantDate := filepath.Join(base, "2026-12-26")
	if got := receiveBaseDir(s, base, "p-remark", now); got != wantDate {
		t.Fatalf("date policy = %q, want %q", got, wantDate)
	}

	// By sender: remark takes precedence and illegal path chars are sanitized.
	s.Settings.ReceiveFolderPolicy = domain.ReceiveFolderSender
	wantRemark := filepath.Join(base, "财务_老张___")
	if got := receiveBaseDir(s, base, "p-remark", now); got != wantRemark {
		t.Fatalf("sender remark policy = %q, want %q", got, wantRemark)
	}
	if got := receiveBaseDir(s, base, "p-name", now); got != filepath.Join(base, "Bob") {
		t.Fatalf("sender name policy = %q, want Bob subdir", got)
	}
	if got := receiveBaseDir(s, base, "p-reserved", now); got != filepath.Join(base, "_CON") {
		t.Fatalf("windows reserved name = %q, want _CON", got)
	}
	if got := receiveBaseDir(s, base, "p-dots", now); got != filepath.Join(base, "未知联系人") {
		t.Fatalf("dots name = %q, want 未知联系人", got)
	}
	if got := sanitizeReceiveFolderSegment("Alice. ."); got != "Alice" {
		t.Fatalf("alternating dot/space name = %q, want Alice", got)
	}
	if got := sanitizeReceiveFolderSegment("NUL. ."); got != "_NUL" {
		t.Fatalf("reserved dot/space name = %q, want _NUL", got)
	}
	if got := receiveBaseDir(s, base, "missing", now); got != filepath.Join(base, "未知联系人") {
		t.Fatalf("missing peer = %q, want 未知联系人", got)
	}
}

func TestReceiveFolderPolicyEndToEndTransfer(t *testing.T) {
	sender := testNode(t, "Alice")
	receiver := testNode(t, "Bob")
	connectNodes(t, sender, receiver)
	convID := direct(t, sender, receiver)

	senderID := sender.Snapshot().Self.ID
	if err := receiver.execute(domain.Command{Kind: domain.SetContactRemark, PeerID: senderID, Name: "研发小张"}); err != nil {
		t.Fatal(err)
	}

	srcDir := t.TempDir()
	f1 := filepath.Join(srcDir, "report.txt")
	if err := os.WriteFile(f1, []byte("by-sender-payload"), 0600); err != nil {
		t.Fatal(err)
	}
	f2 := filepath.Join(srcDir, "daily.txt")
	if err := os.WriteFile(f2, []byte("by-date-payload"), 0600); err != nil {
		t.Fatal(err)
	}

	acceptByName := func(name string) {
		t.Helper()
		var tid string
		eventually(t, "receiver gets offer "+name, func() bool {
			for _, tr := range receiver.Snapshot().Transfers {
				if tr.Direction == "receive" && tr.Name == name && tr.Status == "offered" {
					tid = tr.ID
					return true
				}
			}
			return false
		})
		if err := receiver.execute(domain.Command{Kind: domain.AcceptTransfer, TransferID: tid}); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Set receiver policy to "sender" (remark folder) and send file 1.
	if err := receiver.execute(domain.Command{Kind: domain.SetSetting, Setting: "receive_folder_policy", Value: domain.ReceiveFolderSender}); err != nil {
		t.Fatal(err)
	}
	if err := sender.execute(domain.Command{Kind: domain.SendFiles, ConversationID: convID, Paths: []string{f1}}); err != nil {
		t.Fatal(err)
	}
	acceptByName("report.txt")
	wantSenderPath := filepath.Join(receiver.Snapshot().Settings.DownloadDir, "研发小张", "report.txt")
	eventually(t, "file saved under sender remark subdir", func() bool {
		b, err := os.ReadFile(wantSenderPath)
		return err == nil && string(b) == "by-sender-payload"
	})

	// 2. Switch receiver policy to "date" (YYYY-MM-DD) and send file 2.
	if err := receiver.execute(domain.Command{Kind: domain.SetSetting, Setting: "receive_folder_policy", Value: domain.ReceiveFolderDate}); err != nil {
		t.Fatal(err)
	}
	if err := sender.execute(domain.Command{Kind: domain.SendFiles, ConversationID: convID, Paths: []string{f2}}); err != nil {
		t.Fatal(err)
	}
	acceptByName("daily.txt")
	wantDatePath := filepath.Join(receiver.Snapshot().Settings.DownloadDir, time.Now().Local().Format("2006-01-02"), "daily.txt")
	eventually(t, "file saved under date subdir", func() bool {
		b, err := os.ReadFile(wantDatePath)
		return err == nil && string(b) == "by-date-payload"
	})

	// Invalid policy must be rejected.
	if err := receiver.execute(domain.Command{Kind: domain.SetSetting, Setting: "receive_folder_policy", Value: "invalid"}); err == nil {
		t.Fatal("expected error for invalid receive_folder_policy")
	}
}
