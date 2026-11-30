package controllers

import (
	"errors"
	"slices"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type State struct {
	Open    bool
	Current service.SavedController
	Version string

	entries  []service.SavedController
	request  uint64
	busy     bool
	selected int
	message  string
	editor   *controllerEditor
}

type controllerEditor struct {
	originalName string
	fields       [3]textinput.Model
	focus        int
}

func (s State) Editing() bool { return s.Open && s.editor != nil }

func (s State) UpdateEditor(msg tea.Msg) (State, tea.Cmd) {
	if !s.Editing() || s.busy {
		return s, nil
	}
	next := *s.editor
	var cmd tea.Cmd
	next.fields[next.focus], cmd = next.fields[next.focus].Update(msg)
	s.editor = &next
	return s, cmd
}

func (s State) Show() (State, tea.Cmd) {
	s.Open, s.busy, s.message, s.editor = true, true, i18n.T("controllers.loading"), nil
	s.request++
	id := s.request
	return s, func() tea.Msg {
		entries, err := service.ListSavedControllers()
		return messages.ControllersListedMsg{ID: id, Entries: entries, Err: err}
	}
}

func (s State) Accepts(id uint64) bool { return s.Open && s.busy && s.request == id }

func (s State) Listed(msg messages.ControllersListedMsg) State {
	if !s.Accepts(msg.ID) {
		return s
	}
	s.busy = false
	s.message = ""
	if msg.Err != nil {
		if msg.Saved || msg.Deleted {
			s.message = msg.Err.Error()
		} else {
			s.message = i18n.T("controllers.read_failed")
		}
		return s
	}
	s.entries = msg.Entries
	if s.editor != nil {
		name := strings.TrimSpace(s.editor.fields[0].Value())
		s.selected = s.indexOf(name)
		s.editor = nil
		s.message = i18n.T("controllers.saved")
	} else if msg.Deleted {
		s.selected = max(0, min(s.selected, len(s.entries)))
		s.message = i18n.T("controllers.deleted")
	} else {
		s.selected = s.indexOf(s.Current.Name)
	}
	return s
}

func (s State) indexOf(name string) int {
	return 1 + slices.IndexFunc(s.entries, func(entry service.SavedController) bool { return strings.EqualFold(entry.Name, name) })
}

func (s State) Verified(msg messages.ControllerVerifiedMsg) State {
	if !s.Accepts(msg.ID) {
		return s
	}
	s.busy = false
	s.message = ""
	if msg.Entry.Name != "" && msg.Err != nil {
		s.message = i18n.T("controllers.unreachable")
		if errors.Is(msg.Err, service.ErrControllerAuth) {
			s.message = i18n.T("controllers.auth_failed")
		}
		return s
	}
	s.Current, s.Version = msg.Entry, msg.Version
	s.Open = false
	return s
}

func (s State) Label() string {
	if s.Current.Name != "" {
		return label(s.Current.Name)
	}
	return i18n.T("controllers.local")
}

func (s State) Key(msg tea.KeyMsg) (State, tea.Cmd) {
	if msg.String() == "esc" {
		if s.editor != nil && !s.busy {
			s.editor, s.message = nil, ""
		} else {
			s.Open, s.busy, s.editor = false, false, nil
			s.request++
		}
		return s, nil
	}
	if s.busy {
		return s, nil
	}
	if s.editor != nil {
		next := *s.editor
		s.editor = &next
		switch msg.String() {
		case "ctrl+s":
			return s.save()
		case "enter":
			if next.focus == len(next.fields)-1 {
				return s.save()
			}
			return s.focusField(next.focus + 1)
		case "tab", "down":
			return s.focusField((next.focus + 1) % len(next.fields))
		case "shift+tab", "up":
			return s.focusField((next.focus + len(next.fields) - 1) % len(next.fields))
		}
		var cmd tea.Cmd
		next.fields[next.focus], cmd = next.fields[next.focus].Update(msg)
		return s, cmd
	}
	switch msg.String() {
	case "alt+c", "q":
		s.Open, s.busy = false, false
		s.request++
	case "up", "k":
		s.selected = max(0, s.selected-1)
	case "down", "j":
		s.selected = min(len(s.entries), s.selected+1)
	case "n":
		return s.edit(service.SavedController{})
	case "e":
		if s.selected > 0 {
			return s.edit(s.entries[s.selected-1])
		}
	case "d":
		if s.selected > 0 {
			return s.removeSelected()
		}
	case "enter":
		return s.pick()
	}
	return s, nil
}

func (s State) edit(entry service.SavedController) (State, tea.Cmd) {
	s.editor = &controllerEditor{originalName: entry.Name}
	for i, value := range []string{entry.Name, entry.Address, entry.Secret} {
		field := textinput.New()
		field.Prompt = ""
		field.SetValue(value)
		if i == 2 {
			field.EchoMode = textinput.EchoPassword
		}
		s.editor.fields[i] = field
	}
	s.message = ""
	return s.focusField(0)
}

func (s State) focusField(index int) (State, tea.Cmd) {
	next := *s.editor
	next.fields[next.focus].Blur()
	next.focus = index
	cmd := next.fields[index].Focus()
	s.editor = &next
	return s, cmd
}

func (s State) save() (State, tea.Cmd) {
	originalName := s.editor.originalName
	fields := s.editor.fields
	entry := service.SavedController{Name: fields[0].Value(), Address: fields[1].Value(), Secret: fields[2].Value()}
	s.request++
	s.busy, s.message = true, i18n.T("controllers.loading")
	id := s.request
	return s, func() tea.Msg {
		entries, err := service.SaveControllerEntry(originalName, entry)
		return messages.ControllersListedMsg{ID: id, Entries: entries, Saved: true, Err: err}
	}
}

func (s State) removeSelected() (State, tea.Cmd) {
	entry := s.entries[s.selected-1]
	if s.Current.Name != "" && strings.EqualFold(entry.Name, s.Current.Name) {
		s.message = i18n.T("controllers.delete_active_blocked")
		return s, nil
	}
	s.request++
	s.busy, s.message = true, i18n.T("controllers.loading")
	id := s.request
	return s, func() tea.Msg {
		entries, err := service.DeleteController(entry.Name)
		return messages.ControllersListedMsg{ID: id, Entries: entries, Deleted: true, Err: err}
	}
}

func (s State) pick() (State, tea.Cmd) {
	entry := service.SavedController{}
	if s.selected > 0 {
		entry = s.entries[s.selected-1]
	}
	if entry == s.Current {
		s.Open = false
		return s, nil
	}
	s.request++
	s.busy, s.message = true, i18n.T("controllers.connecting")
	id := s.request
	return s, func() tea.Msg { return messages.ControllerPickedMsg{ID: id, Entry: entry} }
}

func (s State) Click(x, y, width, height int) (State, tea.Cmd) {
	if s.busy {
		return s, nil
	}
	popup, window := s.layout(width, height)
	left, top, right, bottom := popup.Bounds()
	if x < left || x >= right || y < top || y >= bottom {
		s.Open, s.busy, s.editor = false, false, nil
		s.request++
		return s, nil
	}
	row := y - top - 3
	if s.editor != nil {
		if row >= 0 && row < len(s.editor.fields) {
			return s.focusField(row)
		}
		if row == len(s.editor.fields) {
			return s.save()
		}
	} else if row >= 0 && window.Start+row < window.End {
		s.selected = window.Start + row
		return s.pick()
	} else if row == window.End-window.Start {
		return s.edit(service.SavedController{})
	}
	return s, nil
}

func (s State) Overlay(base string, width, height int) string {
	popup, _ := s.layout(width, height)
	return popup.Overlay(base, true)
}

func (s State) layout(width, height int) (dialog.Dialog, common.ListWindow) {
	inner := max(1, min(74, width-2))
	window := common.ResolveListWindow(len(s.entries)+1, s.selected, 0, max(1, height-6))
	t := theme.Current()
	focus := lipgloss.NewStyle().Foreground(theme.Resolve(t.Primary)).Bold(true)
	muted := lipgloss.NewStyle().Foreground(theme.Resolve(t.Muted))
	rows := []string{focus.Render(i18n.T("controllers.title")), label(s.message)}
	if s.editor != nil {
		for i, key := range []string{"name", "address", "secret"} {
			field := s.editor.fields[i]
			name := i18n.T("controllers." + key)
			field.Width = max(1, inner-lipgloss.Width(name)-5)
			marker := "  "
			if i == s.editor.focus {
				marker = "› "
			}
			rows = append(rows, marker+name+"  "+field.View())
		}
		rows = append(rows, muted.Render(i18n.T("controllers.save")))
	} else {
		for i := window.Start; i < window.End; i++ {
			entry := service.SavedController{}
			if i > 0 {
				entry = s.entries[i-1]
			}
			name := i18n.T("controllers.local")
			if entry.Name != "" {
				name = label(entry.Name) + " · " + label(entry.Address)
			}
			if entry == s.Current {
				name = "✓ " + name
			}
			if i == s.selected {
				name = focus.Render("› " + name)
			} else {
				name = "  " + name
			}
			rows = append(rows, name)
		}
		rows = append(rows, muted.Render(i18n.T("controllers.hints")))
	}
	for i := range rows {
		rows[i] = ansi.Truncate(rows[i], inner, "…")
	}
	popup := lipgloss.NewStyle().Width(inner).Border(theme.Frame()).BorderForeground(theme.Resolve(t.Primary)).
		Render(strings.Join(rows, "\n"))
	return dialog.New(popup, width, height).Clipped(), window
}

func label(text string) string { return strings.Join(strings.Fields(ansi.Strip(text)), " ") }
