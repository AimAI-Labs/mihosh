package sub

import (
	"slices"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func deleteTargetIndex(subs []service.Profile, uid string) int {
	return slices.IndexFunc(subs, func(p service.Profile) bool { return p.UID == uid })
}

func (s State) openDeleteConfirm() State {
	if !s.deleting && s.selected >= 0 && s.selected < len(s.filteredIdx) {
		s.deleteUID = s.subs[s.filteredIdx[s.selected]].UID
	}
	return s
}

func (s State) confirmDelete() (State, tea.Cmd) {
	uid := s.deleteUID
	s.deleteUID, s.deleting = "", true
	return s, deleteSubCmd(s.svc, uid)
}

func (s State) handleDeleteKey(msg tea.KeyMsg) (State, tea.Cmd) {
	switch msg.String() {
	case "enter", "y":
		return s.confirmDelete()
	case "esc", "n":
		s.deleteUID = ""
	}
	return s, nil
}

const deleteModalMaxWidth = 58

func deleteConfirmHints() []common.InlineHelpHint {
	return []common.InlineHelpHint{
		{Key: "Enter/y", Desc: i18n.T("help.sub_delete.confirm"), Tone: common.InlineHelpToneDanger},
		{Key: "Esc/n", Desc: i18n.T("help.sub_delete.cancel"), Tone: common.InlineHelpToneWarning},
	}
}

func (s State) clickDeleteConfirm(x, y, width, height int) (State, tea.Cmd) {
	lay := s.ToPageState(width, height).deleteLayout()
	if lay.ClickOutside(x, y) {
		s.deleteUID = ""
		return s, nil
	}
	if confirm, cancel := lay.HitButton(x, y); confirm {
		return s.confirmDelete()
	} else if cancel {
		s.deleteUID = ""
		return s, nil
	}
	if keyMsg, ok := lay.HitHint(x, y); ok {
		return s.handleDeleteKey(keyMsg)
	}
	return s, nil
}

func (s PageState) deleteLayout() dialog.ModalLayout {
	panelW := dialog.PanelWidth(s.Width, deleteModalMaxWidth)
	innerW := max(1, panelW-4)
	t := theme.Current()
	confirmStyle := lipgloss.NewStyle().
		Foreground(theme.Resolve(t.Background)).
		Background(theme.Resolve(t.Danger)).
		Bold(true)

	var body []string
	if index := deleteTargetIndex(s.Subs, s.DeleteUID); index >= 0 {
		name := strings.Join(strings.Fields(ansi.Strip(s.Subs[index].Name)), " ")
		if s.DeleteUID == s.ActiveUID {
			target := common.WarningStyle().Bold(true).Render("("+i18n.T("sub.delete_active")+")") +
				" " + common.TokyoTextStyle().Bold(true).Render(name)
			body = append(body, ansi.Truncate(target, innerW, "…"))
			for _, line := range strings.Split(ansi.Wrap(i18n.T("sub.delete_warn_active"), innerW, ""), "\n") {
				body = append(body, common.WarningStyle().Render(line))
			}
		} else {
			body = append(body, common.TokyoTextStyle().Bold(true).Render(ansi.Truncate(name, innerW, "…")))
		}
	}
	for _, line := range strings.Split(ansi.Wrap(i18n.T("sub.delete_confirm_hint"), innerW, ""), "\n") {
		body = append(body, common.TokyoMutedStyle().Render(line))
	}
	return dialog.Modal(dialog.ModalSpec{
		Title:         i18n.T("sub.delete_title"),
		Body:          body,
		ShowButtons:   true,
		ConfirmStyle:  confirmStyle,
		FooterHints:   deleteConfirmHints(),
		MaxWidth:      deleteModalMaxWidth,
		Width:         s.Width,
		Height:        s.Height,
		ReserveBottom: 1,
		BorderColor:   common.Danger(),
		TitleColor:    common.Danger(),
	})
}
