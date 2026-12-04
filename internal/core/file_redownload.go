package core

import (
	"errors"
	"time"

	"goim/internal/domain"
)

func (n *Node) redownloadFile(previous domain.Transfer) error {
	var denied error
	err := n.durable(func(p *persisted) []pending {
		s := &p.State
		i := transferIndex(s, previous.ID)
		if i < 0 {
			denied = errors.New("找不到传输任务")
			return nil
		}
		t := &s.Transfers[i]
		if t.RedownloadPending {
			return nil
		}
		if !t.CanRedownload(s.File(t.FileID)) || p.fileMessageRecalled(*t) || !conversationAllows(s, t.ConversationID, t.PeerID) {
			denied = errors.New("此文件无法重新下载，请让对方重新发送")
			return nil
		}
		for _, other := range s.Transfers {
			if other.FileID == t.FileID && other.PeerID == t.PeerID && other.Direction == "receive" &&
				(other.RedownloadPending || !terminalTransfer(other.Status) && other.Status != "failed") {
				denied = errors.New("此文件已有接收任务")
				return nil
			}
		}
		// Keep the completed record and its local path. The sender authorizes a
		// fresh transfer, which reserves a new destination before downloading.
		t.RedownloadPending = true
		return []pending{{PeerID: t.PeerID, Envelope: envelope{Type: "file_retry", TransferID: t.ID, File: domain.File{ID: t.FileID}}}}
	})
	return errors.Join(err, denied)
}

func (n *Node) stopFileDownload(fileID string) error {
	var denied error
	err := n.durable(func(p *persisted) []pending {
		s := &p.State
		f := s.File(fileID)
		if f.ID == "" || f.SenderID != s.Self.ID || f.Shared || f.InlineImage || f.Folder {
			denied = errors.New("此文件无法停止提供下载")
			return nil
		}
		var out []pending
		for i := range s.Transfers {
			t := &s.Transfers[i]
			if t.FileID != fileID || t.Direction != "send" || t.LegacyTransport != "" || t.FromShare || t.PrintJobID != "" || t.Revoked {
				continue
			}
			t.Revoked, t.Speed, t.UpdatedAt = true, 0, time.Now()
			if t.Status != "completed" {
				t.Status, t.Error = "cancelled", "发送方已停止提供下载"
			}
			if stop := n.transfers[t.ID]; stop != nil {
				stop()
			}
			for id, delivery := range p.Outbox {
				if delivery.PeerID == t.PeerID && delivery.Envelope.Type == "file_offer" && delivery.Envelope.TransferID == t.ID {
					delete(p.Outbox, id)
				}
			}
			out = append(out, pending{PeerID: t.PeerID, Envelope: envelope{Type: "file_status", TransferID: t.ID,
				Status: "cancelled", Revoked: true, Error: "发送方已停止提供下载"}})
		}
		return out
	})
	return errors.Join(err, denied)
}
