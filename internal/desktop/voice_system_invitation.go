package desktop

import (
	"context"

	"goim/internal/domain"
	"goim/internal/i18n"
)

type systemCallInvitation struct {
	callID, name, avatar, accept, decline, body string
	locked                                      bool
	cancel                                      context.CancelFunc
	failed                                      bool
}

func (r *desktopRuntime) cancelSystemInvitation() {
	if notice := r.systemInvitation; notice != nil {
		r.systemInvitation = nil
		notice.cancel()
	}
}

// Wayland owns popup placement and foreground activation. Give the compositor
// the call actions. Also keep them in GoIM when its notifications are silenced.
func (r *desktopRuntime) syncSystemInvitation(state domain.State, locked bool) bool {
	call := state.VoiceCall
	if !incomingVoiceInvitation(call) || !state.Settings.DesktopNotifications || !useSystemCallInvitation() || r.application == nil {
		r.cancelSystemInvitation()
		return false
	}
	r.ui.inlineVoiceID = call.ID
	name, path, body := invitationCaller(state, locked)
	accept := i18n.T("接听")
	if locked {
		accept = i18n.T("解锁后接听")
	}
	decline := i18n.T("拒绝")
	if n := r.systemInvitation; n != nil && n.callID == call.ID && n.name == name && n.avatar == path &&
		n.locked == locked && n.accept == accept && n.decline == decline {
		return !n.failed
	}
	r.cancelSystemInvitation()
	ctx, cancel := context.WithCancel(context.Background())
	n := &systemCallInvitation{callID: call.ID, name: name, avatar: path, locked: locked,
		accept: accept, decline: decline, body: body, cancel: cancel}
	r.systemInvitation = n
	go func() {
		action, err := waitSystemCallAction(ctx, n)
		if ctx.Err() != nil {
			return
		}
		r.application.Delivery().Post(func() {
			if r.systemInvitation != n {
				return
			}
			if err != nil {
				n.failed = true
				// A hidden main window may not receive OnWake. Continue on the
				// app loop so the fallback can still appear for this call.
				r.syncVoiceWindow(r.ui.state, r.ui.lockVisible())
				r.ui.invalidator.Invalidate()
				return
			}
			switch action {
			case "accept":
				if n.locked && r.ui.unlockForVoice != nil {
					r.ui.unlockForVoice()
					return
				}
				r.ui.respondToInvitation(n.callID, true)
			case "reject":
				r.ui.respondToInvitation(n.callID, false)
			}
		})
	}()
	return true
}
