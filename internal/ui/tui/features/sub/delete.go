package sub

import (
	"maps"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type deleteMenu struct {
	open         bool
	focus, first int
	checked      map[string]bool
}

type deleteMenuLayout struct {
	popup  dialog.Dialog
	window common.ListWindow
}

func (s State) openDeleteMenu() State {
	if s.deleting || s.selected < 0 || s.selected >= len(s.filteredIdx) {
		return s
	}
	uid := s.subs[s.filteredIdx[s.selected]].UID
	s.delete = deleteMenu{open: true, focus: s.selected, checked: map[string]bool{uid: true}}
	return s
}

func (s State) handleDeleteKey(msg tea.KeyMsg) (State, tea.Cmd) {
	switch msg.String() {
	case "up", "k", "down", "j":
		menu := s.ToPageState(s.pageWidth, s.pageHeight).deleteLayout()
		delta := 1
		if msg.String() == "up" || msg.String() == "k" {
			delta = -1
		}
		s.moveDeleteFocus(menu.window, delta)
	case " ":
		s.toggleDeleteRow(min(s.delete.focus, len(s.filteredIdx)-1))
	case "esc", "n":
		s.delete = deleteMenu{}
	case "enter", "y":
		var uids []string
		for _, index := range s.filteredIdx {
			uid := s.subs[index].UID
			if s.delete.checked[uid] {
				uids = append(uids, uid)
			}
		}
		if len(uids) > 0 {
			s.delete = deleteMenu{}
			s.deleting = true
			return s, deleteSubsCmd(s.svc, uids)
		}
	}
	return s, nil
}

func (s *State) moveDeleteFocus(window common.ListWindow, delta int) {
	s.delete.first = window.Start
	s.delete.focus = max(0, min(window.Selected+delta, len(s.filteredIdx)-1))
}

func (s *State) toggleDeleteRow(index int) {
	uid := s.subs[s.filteredIdx[index]].UID
	checked := maps.Clone(s.delete.checked)
	if checked[uid] {
		delete(checked, uid)
	} else {
		checked[uid] = true
	}
	s.delete.focus, s.delete.checked = index, checked
}

func (s State) clickDeleteMenu(x, y int) State {
	menu := s.ToPageState(s.pageWidth, s.pageHeight).deleteLayout()
	left, top, right, bottom := menu.popup.Bounds()
	if x < left || x >= right || y < top || y >= bottom {
		s.delete = deleteMenu{}
		return s
	}
	index := menu.window.Start + y - top - 1
	if x >= left+2 && x < right-2 && y < bottom-1 && index >= menu.window.Start && index < menu.window.End {
		s.delete.first = menu.window.Start
		s.toggleDeleteRow(index)
	}
	return s
}

func (s PageState) deleteLayout() deleteMenuLayout {
	width := dialog.PanelWidth(s.Width, 58)
	inner := width - 4
	height := max(1, s.Height-1)
	budget := max(1, height-2)
	var warnings []string
	if s.Delete.checked[s.ActiveUID] && budget > 1 {
		lines := strings.Split(ansi.Wrap(i18n.T("sub.delete_warn_active"), inner, ""), "\n")
		for _, line := range lines[:min(len(lines), budget-1)] {
			warnings = append(warnings, common.TokyoTextStyle().Foreground(common.Warning()).Render(line))
		}
	}
	prompt := strings.Split(ansi.Wrap(i18n.T("sub.delete_confirm_hint"), inner, ""), "\n")
	if len(prompt)+1 < budget-len(warnings) {
		warnings = append(warnings, common.TokyoMutedStyle().Render(strings.Repeat("─", inner)))
		for _, line := range prompt {
			warnings = append(warnings, common.TokyoMutedStyle().Render(line))
		}
	}

	capacity := budget - len(warnings)
	first := min(s.Delete.first, max(0, len(s.FilteredIdx)-capacity))
	window := common.ResolveListWindow(len(s.FilteredIdx), s.Delete.focus, first, capacity)
	var rows []string
	for index := window.Start; index < window.End; index++ {
		p := s.Subs[s.FilteredIdx[index]]
		style, cursor, check := common.TokyoTextStyle(), "  ", "[ ] "
		if index == window.Selected {
			style, cursor = common.HighlightStyle(), "› "
		}
		if s.Delete.checked[p.UID] {
			check = "[x] "
		}
		label := cursor + check
		if p.UID == s.ActiveUID {
			label += "(" + i18n.T("sub.delete_active") + ") "
		}
		label += strings.Join(strings.Fields(ansi.Strip(p.Name)), " ")
		rows = append(rows, style.Render(common.PadString(ansi.Truncate(label, inner, "…"), inner)))
	}
	rows = append(rows, warnings...)
	popup := dialog.PanelWithColors(i18n.T("sub.delete_title"), strings.Join(rows, "\n"),
		width, s.Width, height, common.Danger(), common.Danger())
	return deleteMenuLayout{popup: popup, window: window}
}
