package desktop

import (
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
)

func TestSettingsGeneralAutoAcceptGroupInvitesToggle(t *testing.T) {
	h := panelTestNewHarnessBounds(t, panelModuleSettings, panelTestDefaultState(t), ui.Rect{Width: 1040, Height: 700})
	h.typeInto(h.panels.ids.settingsSearch, "自动入群")
	h.clickLabelRole("自动同意群聊邀请", gfx.RoleButton)
	if err := h.driver.Advance(100 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	h.clickLabelRole("自动同意群聊邀请", gfx.RoleSwitch)
	command := h.requireLastCommand()
	if command.Kind != domain.SetSetting || command.Setting != "auto_accept_group_invites" || !command.Bool {
		t.Fatalf("toggling auto-accept group invites submitted %+v", command)
	}
}
