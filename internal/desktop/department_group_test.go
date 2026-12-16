package desktop

import (
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

func TestAutoDepartmentGroupSettingToggleAndSearch(t *testing.T) {
	i18n.SetLanguage(i18n.Chinese)
	state := panelTestDefaultState(t)
	state.Settings.Language = i18n.Chinese
	h := panelTestNewHarnessBounds(t, panelModuleSettings, state, ui.Rect{Width: 1040, Height: 600})
	h.typeInto(h.panels.ids.settingsSearch, "部门")
	h.clickLabelRole(i18n.T("按部门自动分组"), gfx.RoleButton)
	h.click(h.panels.settingsExtra.autoDepartmentGroup)
	cmd := h.requireLastCommand()
	if cmd.Kind != domain.SetSetting || cmd.Setting != "auto_department_group" || cmd.Bool {
		t.Fatalf("unexpected disable command: %+v", cmd)
	}
	state.Settings.DisableAutoDepartmentGroup = true
	state.Revision++
	h.publish(state)
	h.click(h.panels.settingsExtra.autoDepartmentGroup)
	cmd = h.requireLastCommand()
	if cmd.Kind != domain.SetSetting || cmd.Setting != "auto_department_group" || !cmd.Bool {
		t.Fatalf("unexpected enable command: %+v", cmd)
	}
	h.requireLayout()
}
