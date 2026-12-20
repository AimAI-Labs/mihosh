package preferences

import (
	"fmt"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
)

func buildDeviceAliasModal(state PageState, width, height int) deviceAliasDialog {
	m := state.DeviceAliasModal
	const maxWidth = 72
	innerWidth := dialog.PanelWidth(width, maxWidth) - 4

	var entries []deviceAliasEntry
	if state.Config != nil {
		entries = sortedDeviceAliases(&serviceConfigAliasView{DeviceAliases: state.Config.DeviceAliases})
	}

	var sections []string
	var hints []common.InlineHelpHint
	if m.Mode == aliasModeForm {
		activeLabelStyle := lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoCyan())).Bold(true)
		mutedLabelStyle := common.MutedStyle()
		l0 := mutedLabelStyle.Render("  " + i18n.T("settings.alias.ip_label"))
		l1 := mutedLabelStyle.Render("  " + i18n.T("settings.alias.name_label"))
		if m.Field == 0 {
			l0 = activeLabelStyle.Render("▸ " + i18n.T("settings.alias.ip_label"))
		} else {
			l1 = activeLabelStyle.Render("▸ " + i18n.T("settings.alias.name_label"))
		}
		sections = append(sections,
			l0, renderModalInputLine(m.IPValue, m.FormCursor, innerWidth, m.Field == 0),
			l1, renderModalInputLine(m.AliasValue, m.FormCursor, innerWidth, m.Field == 1),
		)
		hints = []common.InlineHelpHint{
			{Key: "Tab", Desc: i18n.T("help.sub_add.field")},
			{Key: "Enter", Desc: i18n.T("core.inline.save"), Tone: common.InlineHelpTonePrimary},
			{Key: "Esc", Desc: i18n.T("settings.sync.back")},
		}
	} else {
		selectedStyle := lipgloss.NewStyle().
			Background(theme.Resolve(common.TokyoSelected())).
			Foreground(theme.Resolve(common.TokyoCyan())).
			Bold(true)
		normalStyle := lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoForeground()))
		if len(entries) == 0 {
			sections = append(sections, common.MutedStyle().Render(i18n.T("settings.alias.empty")))
		} else {
			for i, entry := range entries {
				prefix := "  "
				if i == m.Cursor {
					prefix = "▸ "
				}
				line := common.TruncateDisplay(fmt.Sprintf("%s%s -> %s", prefix, entry.IP, entry.Alias), innerWidth)
				if i == m.Cursor {
					sections = append(sections, selectedStyle.Render(common.PadString(line, innerWidth)))
				} else {
					sections = append(sections, normalStyle.Render(line))
				}
			}
		}
		hints = []common.InlineHelpHint{
			{Key: "n", Desc: i18n.T("settings.alias.add"), Tone: common.InlineHelpToneSuccess},
			{Key: "e", Desc: i18n.T("settings.alias.edit")},
			{Key: "d", Desc: i18n.T("settings.alias.delete"), Tone: common.InlineHelpToneDanger},
			{Key: "Esc", Desc: i18n.T("settings.sync.close")},
		}
	}

	if m.StatusText != "" {
		style := lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoGreen()))
		if m.StatusErr {
			style = common.ErrorStyle()
		}
		sections = append(sections, style.Render(common.TruncateDisplay(m.StatusText, innerWidth)))
	}

	return deviceAliasDialog{
		ModalLayout: dialog.Modal(dialog.ModalSpec{
			Title:       i18n.T("settings.alias.title"),
			Body:        sections,
			FooterHints: hints,
			MaxWidth:    maxWidth,
			Width:       width,
			Height:      height,
		}),
	}
}
