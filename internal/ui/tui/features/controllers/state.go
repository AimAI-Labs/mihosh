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
	originalName   string
	fields         [3]textinput.Model
	runtimeControl bool
	focus          int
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
	if s.Current.Name != "" && s.editor == nil {
		if idx := slices.IndexFunc(s.entries, func(entry service.SavedController) bool {
			return strings.EqualFold(entry.Name, s.Current.Name)
		}); idx >= 0 {
			s.Current.Access = s.entries[idx].Access
		}
	}
	if s.editor != nil {
		name := strings.TrimSpace(s.editor.fields[0].Value())
		s.selected = s.indexOf(name)
		if s.selected > 0 && s.Current.Name != "" && strings.EqualFold(s.editor.originalName, s.Current.Name) {
			s.Current.Name = s.entries[s.selected-1].Name
			s.Current.Access = s.entries[s.selected-1].Access
		}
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
		if s.editor != nil {
			if s.busy {
				return s, nil
			}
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
		totalFields := len(next.fields) + 1
		switch msg.String() {
		case "ctrl+s":
			return s.save()
		case "enter":
			if next.focus == totalFields-1 {
				return s.save()
			}
			return s.focusField(next.focus + 1)
		case "tab", "down":
			return s.focusField((next.focus + 1) % totalFields)
		case "shift+tab", "up":
			return s.focusField((next.focus + totalFields - 1) % totalFields)
		}
		if next.focus == len(next.fields) {
			switch msg.String() {
			case " ", "left", "right", "h", "l":
				next.runtimeControl = !next.runtimeControl
			}
			return s, nil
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
	case "w":
		if s.selected > 0 {
			return s.toggleSelectedAccess()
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
	s.editor = &controllerEditor{
		originalName:   entry.Name,
		runtimeControl: entry.AllowsRuntimeControl(),
	}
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
	if next.focus < len(next.fields) {
		next.fields[next.focus].Blur()
	}
	next.focus = index
	var cmd tea.Cmd
	if index < len(next.fields) {
		cmd = next.fields[index].Focus()
	}
	s.editor = &next
	return s, cmd
}

func (s State) save() (State, tea.Cmd) {
	originalName := s.editor.originalName
	fields := s.editor.fields
	access := ""
	if s.editor.runtimeControl {
		access = string(service.ControllerAccessRuntimeControl)
	}
	entry := service.SavedController{Name: fields[0].Value(), Address: fields[1].Value(), Secret: fields[2].Value(), Access: access}
	s.request++
	s.busy, s.message = true, i18n.T("controllers.loading")
	id := s.request
	return s, func() tea.Msg {
		entries, err := service.SaveControllerEntry(originalName, entry)
		return messages.ControllersListedMsg{ID: id, Entries: entries, Saved: true, Err: err}
	}
}

func (s State) toggleSelectedAccess() (State, tea.Cmd) {
	entry := s.entries[s.selected-1]
	if entry.AllowsRuntimeControl() {
		entry.Access = ""
	} else {
		entry.Access = string(service.ControllerAccessRuntimeControl)
	}
	s.request++
	s.busy, s.message = true, i18n.T("controllers.loading")
	id := s.request
	return s, func() tea.Msg {
		entries, err := service.SaveControllerEntry(entry.Name, entry)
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

type controllersLayout struct {
	popup     dialog.Dialog
	window    common.ListWindow
	listTop   int
	footerRow int
}

func (s State) Click(x, y, width, height int) (State, tea.Cmd) {
	if s.busy {
		return s, nil
	}
	lay := s.layout(width, height)
	left, top, right, bottom := lay.popup.Bounds()
	if x < left || x >= right || y < top || y >= bottom {
		s.Open, s.busy, s.editor = false, false, nil
		s.request++
		return s, nil
	}
	relY := y - top
	row := relY - lay.listTop
	if s.editor != nil {
		if row >= 0 && row < len(s.editor.fields) {
			return s.focusField(row)
		}
		if row == len(s.editor.fields) {
			next := *s.editor
			next.runtimeControl = !next.runtimeControl
			s.editor = &next
			return s.focusField(row)
		}
		if relY == lay.footerRow {
			return s.save()
		}
	} else if row >= 0 && lay.window.Start+row < lay.window.End {
		s.selected = lay.window.Start + row
		return s.pick()
	} else if relY == lay.footerRow {
		return s.edit(service.SavedController{})
	}
	return s, nil
}

func (s State) Overlay(base string, width, height int) string {
	return s.layout(width, height).popup.Overlay(base, true)
}

func (s State) layout(width, height int) controllersLayout {
	panelWidth := dialog.PanelWidth(width, 78)
	inner := max(1, panelWidth-4)
	t := theme.Current()
	selectedStyle := lipgloss.NewStyle().Foreground(theme.Resolve(t.Primary)).Background(theme.Resolve(t.Selected)).Bold(true)
	muted := lipgloss.NewStyle().Foreground(theme.Resolve(t.Muted))
	activeCheck := lipgloss.NewStyle().Foreground(theme.Resolve(t.Success)).Bold(true).Render("✓ ")
	divider := common.DimStyle().Render(strings.Repeat("─", inner))
	addDivider := height >= 9

	var rows []string
	if msg := label(s.message); msg != "" {
		msgStyle := muted
		if s.busy {
			msgStyle = lipgloss.NewStyle().Foreground(theme.Resolve(t.Info))
		}
		rows = append(rows, msgStyle.Render(msg))
		if addDivider {
			rows = append(rows, divider)
		}
	}
	listTop := 1 + len(rows)

	var window common.ListWindow
	var footerRow int
	if s.editor != nil {
		keys := []string{"name", "address", "secret", "access"}
		labelW := 0
		for _, key := range keys {
			labelW = max(labelW, common.DisplayWidth(i18n.T("controllers."+key)))
		}
		labelW = min(labelW, max(4, inner/3))
		for i, key := range keys {
			name := i18n.T("controllers." + key)
			marker := "  "
			if i == s.editor.focus {
				marker = "› "
			}
			padded := common.PadString(ansi.Truncate(name, labelW, "…"), labelW)
			if i == len(s.editor.fields) {
				accessLabel := i18n.T("controllers.access_ro")
				if s.editor.runtimeControl {
					accessLabel = i18n.T("controllers.access_rw")
				}
				rows = append(rows, marker+padded+"  "+accessLabel)
				continue
			}
			field := s.editor.fields[i]
			field.Width = max(1, inner-labelW-5)
			rows = append(rows, marker+padded+"  "+field.View())
		}
		if addDivider {
			rows = append(rows, divider)
		}
		footerRow = 1 + len(rows)
		rows = append(rows, muted.Render(i18n.T("controllers.save")))
	} else {
		footerRows := 1
		if addDivider {
			footerRows++
		}
		listCap := max(1, height-2-len(rows)-footerRows)
		window = common.ResolveListWindow(len(s.entries)+1, s.selected, 0, listCap)
		for i := window.Start; i < window.End; i++ {
			entry := service.SavedController{}
			if i > 0 {
				entry = s.entries[i-1]
			}
			name := i18n.T("controllers.local")
			if entry.Name != "" {
				badge := i18n.T("controllers.readonly_badge")
				if entry.AllowsRuntimeControl() {
					badge = i18n.T("controllers.rw_badge")
				}
				name = label(entry.Name) + " [" + badge + "] · " + label(entry.Address)
			}
			isCurrent := entry == s.Current
			if i == s.selected {
				if isCurrent {
					name = "✓ " + name
				}
				line := common.PadString(ansi.Truncate("› "+name, inner, "…"), inner)
				rows = append(rows, selectedStyle.Render(line))
			} else if isCurrent {
				rows = append(rows, "  "+activeCheck+name)
			} else {
				rows = append(rows, "  "+name)
			}
		}
		if addDivider {
			rows = append(rows, divider)
		}
		footerRow = 1 + len(rows)
		rows = append(rows, muted.Render(i18n.T("controllers.hints")))
	}
	for i := range rows {
		rows[i] = ansi.Truncate(rows[i], inner, "…")
	}
	popup := dialog.Panel(i18n.T("controllers.title"), strings.Join(rows, "\n"), panelWidth, width, height)
	return controllersLayout{popup: popup, window: window, listTop: listTop, footerRow: footerRow}
}

func label(text string) string { return strings.Join(strings.Fields(ansi.Strip(text)), " ") }
