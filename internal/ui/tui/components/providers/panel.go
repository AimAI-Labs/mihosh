package providers

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type State struct {
	Open     bool
	client   *service.Client
	kind     model.ProviderKind
	id       uint64
	busy     bool
	items    []model.Provider
	selected int
	focus    string
	loadErr  error
	results  map[string]string
}

func (s State) Show(client *service.Client, kind model.ProviderKind, name string) (State, tea.Cmd) {
	s.Open, s.client, s.kind, s.focus = true, client, kind, name
	return s.request("list", "")
}

func (s State) Reset() State { return State{id: s.id + 1} }

func (s State) request(action, name string) (State, tea.Cmd) {
	if s.busy {
		return s, nil
	}
	s.id++
	s.busy = true
	kind, id := s.kind, s.id
	return s, messages.CoreRequest(s.client, func(client *service.Client) tea.Msg {
		result := messages.ProviderResultMsg{Kind: kind, ID: id, Action: action, Name: name}
		if client == nil {
			result.ListErr = errors.New("controller unavailable")
			return result
		}
		switch action {
		case "update":
			result.ActionErr = client.RefreshProvider(kind, name)
		case "check":
			result.ActionErr = client.CheckProxyProvider(name)
		}
		if result.ActionErr == nil {
			result.Items, result.ListErr = client.GetProviders(kind)
		}
		return result
	})
}

func (s State) Complete(msg messages.ProviderResultMsg) State {
	if msg.Kind != s.kind || msg.ID != s.id {
		return s
	}
	s.busy = false
	result := ""
	switch msg.Action {
	case "update":
		result = "updated"
	case "check":
		result = "checked"
	}
	if msg.ActionErr != nil {
		result = msg.Action + "_failed"
	}
	if result != "" {
		results := make(map[string]string, len(s.results)+1)
		for name, state := range s.results {
			results[name] = state
		}
		results[msg.Name] = result
		s.results = results
	}
	if msg.ActionErr != nil {
		return s
	}
	s.loadErr = msg.ListErr
	if msg.ListErr == nil {
		preferred := s.focus
		if preferred == "" && s.hasSelection() {
			preferred = s.items[s.selected].Name
		}
		s.items = msg.Items
		s.selected = max(0, min(s.selected, len(s.items)-1))
		found := slices.IndexFunc(s.items, func(p model.Provider) bool { return p.Name == preferred })
		if found >= 0 {
			s.selected = found
		}
		if s.focus != "" && found < 0 {
			s.loadErr = errProviderMissing
		}
		s.focus = ""
		results := make(map[string]string)
		for _, p := range s.items {
			if result := s.results[p.Name]; result != "" {
				results[p.Name] = result
			}
		}
		s.results = results
	}
	return s
}

var errProviderMissing = errors.New("rule provider is no longer present")

func (s State) hasSelection() bool {
	return s.selected >= 0 && s.selected < len(s.items)
}

func (s State) refreshable() bool {
	return !s.busy && (s.client == nil || !s.client.ReadOnly()) && s.hasSelection() && !errors.Is(s.loadErr, service.ErrProvidersUnsupported) && s.items[s.selected].Refreshable()
}

func (s State) Input(msg tea.Msg) (State, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "esc", "p", "q":
			s.Open = false
		case "up", "k":
			s.selected = max(0, s.selected-1)
		case "down", "j":
			s.selected = max(0, min(len(s.items)-1, s.selected+1))
		case "r":
			return s.request("list", "")
		case "u":
			if s.refreshable() {
				return s.request("update", s.items[s.selected].Name)
			}
		case "h":
			if s.kind == model.ProxyProvider && s.refreshable() {
				return s.request("check", s.items[s.selected].Name)
			}
		}
	case messages.PageMouseScrollMsg:
		step := tea.KeyDown
		if msg.Up {
			step = tea.KeyUp
		}
		return s.Input(tea.KeyMsg{Type: step})
	case messages.PageMouseClickMsg:
		popup, window, listTop := s.layout(msg.Width, msg.Height)
		left, top, right, bottom := popup.Bounds()
		if msg.X < left || msg.X >= right || msg.Y < top || msg.Y >= bottom {
			s.Open = false
		} else if hit := window.Start + msg.Y - top - listTop; hit >= window.Start && hit < window.End {
			s.selected = hit
		}
	}
	return s, nil
}

func (s State) Hints() []common.InlineHelpHint {
	hints := []common.InlineHelpHint{{Key: "↑↓", Desc: i18n.T("core.inline.select")}, {Key: "r", Desc: i18n.T("providers.reload")}}
	if s.refreshable() {
		hints = append(hints, common.InlineHelpHint{Key: "u", Desc: i18n.T("providers.update")})
		if s.kind == model.ProxyProvider {
			hints = append(hints, common.InlineHelpHint{Key: "h", Desc: i18n.T("providers.check")})
		}
	}
	return append(hints, common.InlineHelpHint{Key: "Esc", Desc: i18n.T("core.inline.cancel")})
}

func (s State) Overlay(base string, w, h int) string {
	popup, _, _ := s.layout(w, h)
	return popup.Overlay(base, true)
}

func (s State) layout(w, h int) (dialog.Dialog, common.ListWindow, int) {
	panelWidth := dialog.PanelWidth(w, 102)
	innerWidth := max(1, panelWidth-4)
	viewportHeight := max(1, h-1)
	t := theme.Current()

	status, statusColor := "", t.Muted
	switch {
	case s.busy:
		status, statusColor = i18n.T("providers.loading"), t.Info
	case errors.Is(s.loadErr, service.ErrProvidersUnsupported):
		status, statusColor = i18n.T("providers.unsupported"), t.Warning
	case errors.Is(s.loadErr, errProviderMissing):
		status, statusColor = i18n.T("providers.missing"), t.Warning
	case s.loadErr != nil:
		status, statusColor = i18n.T("providers.unreadable"), t.Danger
	case len(s.items) == 0:
		status, statusColor = i18n.T("providers.empty"), t.Warning
	}

	divider := common.DimStyle().Render(strings.Repeat("─", innerWidth))
	var rows []string
	if status != "" {
		rows = append(rows, lipgloss.NewStyle().Foreground(theme.Resolve(statusColor)).Render(status))
		if len(s.items) > 0 {
			rows = append(rows, divider)
		}
	}

	footerRows := 0
	if s.hasSelection() {
		footerRows = 2
	}
	listCap := max(1, viewportHeight-2-len(rows)-footerRows)
	window := common.ResolveListWindow(len(s.items), s.selected, 0, listCap)
	listTop := 1 + len(rows)

	selectedStyle := lipgloss.NewStyle().Foreground(theme.Resolve(t.Primary)).Background(theme.Resolve(t.Selected)).Bold(true)
	normalStyle := lipgloss.NewStyle().Foreground(theme.Resolve(t.Foreground))
	nameWidth := max(4, innerWidth/3)
	for i := window.Start; i < window.End; i++ {
		p := s.items[i]
		prefix := "  "
		if i == s.selected {
			prefix = "› "
		}
		name := common.PadString(ansi.Truncate(providerText(p.Name), nameWidth, "…"), nameWidth)
		line := fmt.Sprintf("%s%s  %s · %d", prefix, name, providerText(p.Vehicle), p.Count)
		if !p.UpdatedAt.IsZero() && innerWidth >= 56 {
			line += " · " + p.UpdatedAt.Local().Format("2006-01-02 15:04")
		}
		result := s.results[p.Name]
		if i == s.selected {
			if result != "" {
				line += " · " + i18n.T("providers."+result)
			}
			line = common.PadString(ansi.Truncate(line, innerWidth, "…"), innerWidth)
			rows = append(rows, selectedStyle.Render(line))
			continue
		}
		rendered := normalStyle.Render(line)
		if result != "" {
			rendered += " · " + renderProviderResult(result, t)
		}
		rows = append(rows, rendered)
	}
	if s.hasSelection() {
		p := s.items[s.selected]
		stamp := i18n.T("providers.unknown_time")
		if !p.UpdatedAt.IsZero() {
			stamp = p.UpdatedAt.Local().Format("2006-01-02 15:04")
		}
		footer := common.MutedStyle().Render(stamp)
		if result := s.results[p.Name]; result != "" {
			footer += common.MutedStyle().Render(" · ") + renderProviderResult(result, t)
		}
		rows = append(rows, divider, footer)
	}
	for i, row := range rows {
		rows[i] = ansi.Truncate(row, innerWidth, "…")
	}
	popup := dialog.Panel(i18n.T("providers."+string(s.kind)), strings.Join(rows, "\n"), panelWidth, w, viewportHeight)
	return popup, window, listTop
}

func renderProviderResult(result string, t theme.Theme) string {
	color := t.Success
	if strings.HasSuffix(result, "_failed") {
		color = t.Danger
	}
	return lipgloss.NewStyle().Foreground(theme.Resolve(color)).Bold(true).Render(i18n.T("providers." + result))
}

func providerText(s string) string { return strings.Join(strings.Fields(ansi.Strip(s)), " ") }
