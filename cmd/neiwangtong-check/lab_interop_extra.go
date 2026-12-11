package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"goim/internal/neiwangtong"
)

type labGroupQueryReply struct {
	peer  string
	reply neiwangtong.GroupQueryReply
}

func (l *labChecks) checkReverseImage(ctx context.Context, r *report, service *neiwangtong.Service, peer string) bool {
	return r.run("reverse_1019_inline_png_from_firewalled_reference", func() (string, error) {
		detail, err := l.receiveImage(ctx, service, peer, "png")
		if err != nil {
			return "", err
		}
		return "direct TCP 9013 blocked; fetched via 1019 reverse callback: " + detail, nil
	})
}

func (l *labChecks) checkNudgeAndReceipts(ctx context.Context, r *report, service *neiwangtong.Service, reference neiwangtong.Peer) bool {
	capOK := r.run("reference_advertises_nudge_capability", func() (string, error) {
		if !reference.NudgeSupported {
			return "", errors.New("stock 3.4.3055 peer did not advertise NudgeSupported")
		}
		return "FEATURE/MAJOR=3 and FEATURE/MSG present", nil
	})
	nudgeOK := r.run("flash_screen_1007_to_reference", func() (string, error) {
		if err := service.SendFlashScreen(reference.ID); err != nil {
			return "", err
		}
		return "ENet reliably delivered 1007 X_SEND_FLASH_SCREEN", nil
	})
	receiptOK := r.run("read_receipt_1006_and_type8_to_reference", func() (string, error) {
		if err := service.SendReadReceipt(reference.ID, 7001, false, ""); err != nil {
			return "", fmt.Errorf("1006 X_SEND_RECEIPT: %w", err)
		}
		if err := service.SendReadReceipt(reference.ID, 7002, true, "已阅读消息：沙箱回执验证"); err != nil {
			return "", fmt.Errorf("1004 JSON type=8 receipt: %w", err)
		}
		// Verify stock 3.4.3055 session stays healthy and replies after receiving 1007 + 1006 + type="8".
		followUp := "抖动回执后确认-" + l.runID
		if err := l.drive(ctx, "reply", followUp); err != nil {
			return "", err
		}
		got, err := wait(ctx, l.opt.timeout, l.messages, func(m labMessage) bool {
			return m.peer == reference.ID && m.body == followUp
		})
		if err != nil {
			return "", fmt.Errorf("reference did not reply after 1007/1006/type=8: %w", err)
		}
		return fmt.Sprintf("stock remained healthy after 1007+1006+type=8 (%d bytes reply)", len(got.body)), nil
	})
	return capOK && nudgeOK && receiptOK
}

func (l *labChecks) checkGroupSync(ctx context.Context, r *report, service *neiwangtong.Service, peer string) bool {
	rosterCtx, cancel := context.WithTimeout(ctx, l.opt.timeout)
	defer cancel()
	driveErr := l.drive(rosterCtx, "probe-group")
	event, err := wait(rosterCtx, 4*time.Second, l.rosters, func(e labRoster) bool {
		return e.peer == peer && e.roster.OwnerID == peer &&
			slices.ContainsFunc(e.roster.Members, func(m neiwangtong.GroupMember) bool { return m.ID == l.runID+"0000000000000000" })
	})
	if err != nil {
		return r.run("native_group_roster_for_sync", func() (string, error) { return "", errors.Join(driveErr, err) })
	}
	room := event.roster

	infoOK := r.run("group_query_3004_3005_info", func() (string, error) {
		if err := service.SendGroupQuery(peer, neiwangtong.CmdGroupReqInfo, room.ID); err != nil {
			return "", err
		}
		reply, err := wait(ctx, 6*time.Second, l.groupQueryReplies, func(got labGroupQueryReply) bool {
			return got.peer == peer && got.reply.Kind == neiwangtong.CmdGroupReqInfoRsp && got.reply.GroupID == room.ID
		})
		if err != nil {
			return "", err
		}
		if reply.reply.Ret != neiwangtong.GroupQueryOK || reply.reply.Info == nil || reply.reply.Info.Name != room.Name {
			return "", fmt.Errorf("unexpected 3005 reply: %+v", reply.reply)
		}
		return fmt.Sprintf("3005 RET=20 matched group %q", reply.reply.Info.Name), nil
	})

	userOK := r.run("group_query_3006_3007_roster", func() (string, error) {
		if err := service.SendGroupQuery(peer, neiwangtong.CmdGroupReqUser, room.ID); err != nil {
			return "", err
		}
		reply, err := wait(ctx, 6*time.Second, l.groupQueryReplies, func(got labGroupQueryReply) bool {
			return got.peer == peer && got.reply.Kind == neiwangtong.CmdGroupReqUserRsp && got.reply.GroupID == room.ID
		})
		if err != nil {
			return "", err
		}
		if reply.reply.Ret != neiwangtong.GroupQueryOK || reply.reply.Roster == nil || len(reply.reply.Roster.Members) < 2 {
			return "", fmt.Errorf("unexpected 3007 reply: %+v", reply.reply)
		}
		return fmt.Sprintf("3007 RET=20 synced %d members", len(reply.reply.Roster.Members)), nil
	})

	kickOK := r.run("group_query_3006_3007_after_kick", func() (string, error) {
		if err := l.driveFor(ctx, "group-kick-goim", room.Name); err != nil {
			return "", err
		}
		if _, err := wait(ctx, 6*time.Second, l.departures, func(d labDeparture) bool {
			return d.peer == peer && d.room == room.ID && d.kind == neiwangtong.CmdGroupKick
		}); err != nil {
			return "", err
		}
		time.Sleep(300 * time.Millisecond)
		if err := service.SendGroupQuery(peer, neiwangtong.CmdGroupReqUser, room.ID); err != nil {
			return "", err
		}
		reply, err := wait(ctx, 6*time.Second, l.groupQueryReplies, func(got labGroupQueryReply) bool {
			return got.peer == peer && got.reply.Kind == neiwangtong.CmdGroupReqUserRsp && got.reply.GroupID == room.ID
		})
		if err != nil {
			return "", err
		}
		if reply.reply.Ret != neiwangtong.GroupQueryNotMember {
			return "", fmt.Errorf("expected 3007 RET=12 after kick, got RET=%d", reply.reply.Ret)
		}
		return "3007 RET=12 confirmed removal from group", nil
	})
	return infoOK && userOK && kickOK
}
