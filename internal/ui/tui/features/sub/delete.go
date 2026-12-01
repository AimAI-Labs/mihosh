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

func (s State) clickDeleteConfirm(x, y int) (State, tea.Cmd) {
	menu := s.ToPageState(s.pageWidth, s.pageHeight).deleteLayout()
	left, top, right, bottom := menu.popup.Bounds()
	switch {
	case x < left || x >= right || y < top || y >= bottom:
		s.deleteUID = ""
	case menu.confirm.Contains(x-left-2, y-top-menu.buttonY):
		return s.confirmDelete()
	case menu.cancel.Contains(x-left-2, y-top-menu.buttonY):
		s.deleteUID = ""
	}
	return s, nil
}

type deleteConfirmLayout struct {
	popup           dialog.Dialog
	buttonY         int
	confirm, cancel dialog.ButtonHit
}

func (s PageState) deleteLayout() deleteConfirmLayout {
	width := dialog.PanelWidth(s.Width, 58)
	inner := width - 4
	height := max(1, s.Height-1)
	t := theme.Current()
	confirmStyle := lipgloss.NewStyle().Foreground(theme.Resolve(t.Background)).Background(theme.Resolve(t.Danger)).Bold(true)
	buttons, confirm, cancel := dialog.ChoiceButtons(inner, confirmStyle)
	budget := max(0, height-2-len(buttons))

	var rows []string
	if index := deleteTargetIndex(s.Subs, s.DeleteUID); index >= 0 {
		name := strings.Join(strings.Fields(ansi.Strip(s.Subs[index].Name)), " ")
		active := s.DeleteUID == s.ActiveUID
		if active {
			name = "(" + i18n.T("sub.delete_active") + ") " + name
		}
		rows = append(rows, common.TokyoTextStyle().Bold(true).Render(ansi.Truncate(name, inner, "…")))
		if active {
			for _, line := range strings.Split(ansi.Wrap(i18n.T("sub.delete_warn_active"), inner, ""), "\n") {
				rows = append(rows, common.WarningStyle().Render(line))
			}
		}
	}
	for _, line := range strings.Split(ansi.Wrap(i18n.T("sub.delete_confirm_hint"), inner, ""), "\n") {
		rows = append(rows, common.TokyoMutedStyle().Render(line))
	}
	if len(rows) < budget {
		rows = append(rows, common.TokyoMutedStyle().Render(strings.Repeat("─", inner)))
	}
	rows = rows[:min(len(rows), budget)]
	buttonY := len(rows) + 1
	rows = append(rows, buttons...)
	popup := dialog.PanelWithColors(i18n.T("sub.delete_title"), strings.Join(rows, "\n"),
		width, s.Width, height, common.Danger(), common.Danger())
	return deleteConfirmLayout{popup: popup, buttonY: buttonY, confirm: confirm, cancel: cancel}
}
