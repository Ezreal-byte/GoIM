package desktop

import (
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

func (u *UI) presentConnectionFeedback() {
	feedback := u.state.ConnectionFeedback
	if feedback.Sequence == 0 || feedback.Sequence == u.connectionSequence {
		return
	}
	u.connectionSequence = feedback.Sequence
	u.connectPending = feedback.Pending
	if feedback.Pending || u.detachedWindow {
		return
	}
	if feedback.Problem != "" {
		u.showToast(i18n.T("连接失败"), i18n.Message(feedback.Problem), components.ToastError)
		return
	}
	if strings.TrimSpace(u.connectField.Text()) == feedback.Address {
		u.connectOpen = false
	}
	u.showToast(i18n.T("连接成功"), feedback.Address, components.ToastSuccess)
}

// connectionFeedbackText shows only that a connection is in progress. A failed
// attempt is reported once as a toast, so the dialog does not repeat it in red.
func connectionFeedbackText(state domain.State) {
	if state.ConnectionFeedback.Pending {
		ui.Text(i18n.T("正在连接，请稍候…")).Muted()
	}
}
