package rules

import (
	"fmt"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	domainrules "github.com/AimAI-Labs/mihosh/internal/domain/rules"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type ruleMatchModal struct {
	open   bool
	input  textinput.Model
	result *domainrules.MatchResult
}

func newRuleMatchModal() ruleMatchModal {
	ti := textinput.New()
	ti.Placeholder = "api.github.com:443 / 1.1.1.1 / process:curl"
	ti.CharLimit = 256
	ti.Width = 48
	ti.Focus()
	return ruleMatchModal{open: true, input: ti}
}

func (s State) handleRuleMatchModalKey(msg tea.KeyMsg) (State, tea.Cmd) {
	switch {
	case key.Matches(msg, common.Keys.Escape):
		s.matchModal = ruleMatchModal{}
		return s, nil
	case key.Matches(msg, common.Keys.Enter):
		res := domainrules.MatchRules(s.rules, s.runtimeDisabled, domainrules.ParseMatchTarget(s.matchModal.input.Value()))
		s.matchModal.result = &res
		return s, nil
	}
	var cmd tea.Cmd
	s.matchModal.input, cmd = s.matchModal.input.Update(msg)
	return s, cmd
}

func renderRuleMatchDialog(m ruleMatchModal, width, height int) dialog.Dialog {
	panelW := dialog.PanelWidth(width, 68)
	innerW := max(24, panelW-4)

	labelStyle := lipgloss.NewStyle().Foreground(common.TokyoCyan()).Bold(true)
	mutedStyle := lipgloss.NewStyle().Foreground(common.TokyoMuted())
	okStyle := lipgloss.NewStyle().Foreground(common.TokyoGreen()).Bold(true)
	warnStyle := lipgloss.NewStyle().Foreground(common.TokyoYellow())

	var lines []string
	lines = append(lines, common.TruncateDisplay(labelStyle.Render(i18n.T("rules.match.target_label")+": ")+m.input.View(), innerW))
	lines = append(lines, mutedStyle.Render(common.TruncateDisplay(i18n.T("rules.match.input_hint"), innerW)))
	lines = append(lines, "")

	if m.result != nil {
		if m.result.Matched {
			r := m.result.Rule
			lines = append(lines, okStyle.Render(common.TruncateDisplay(
				i18n.Tf("rules.match.matched", m.result.Index+1, r.Type, r.Payload, r.Proxy),
				innerW,
			)))
		} else {
			lines = append(lines, warnStyle.Render(common.TruncateDisplay(i18n.T("rules.match.no_match"), innerW)))
		}
		if len(m.result.SkippedDynamic) > 0 {
			lines = append(lines, warnStyle.Render(common.TruncateDisplay(
				i18n.Tf("rules.match.dynamic_caveat", strings.Join(m.result.SkippedDynamic, ", ")),
				innerW,
			)))
		}
	}

	lines = append(lines, "")
	lines = append(lines, mutedStyle.Render(common.TruncateDisplay(i18n.T("rules.match.footer"), innerW)))
	return dialog.Panel(i18n.T("rules.match.title"), strings.Join(lines, "\n"), panelW, width, height)
}

func ruleHitKey(ruleType, payload string) string {
	return normalizeRuleType(ruleType) + "|" + strings.TrimSpace(payload)
}

func formatRuleHitBadge(hits int, disabled bool) string {
	switch {
	case disabled && hits > 0:
		return fmt.Sprintf("[OFF ×%d]", hits)
	case disabled:
		return "[OFF]"
	case hits > 0:
		return fmt.Sprintf("×%d", hits)
	default:
		return ""
	}
}

func (s *State) recordSingleRuleHit(ruleType, payload string) {
	if s.hitCounts == nil {
		s.hitCounts = make(map[string]int)
	}
	s.hitCounts[ruleHitKey(ruleType, payload)]++
}

func (s State) ruleMatchesByID(conn model.Connection) bool {
	if conn.ID == "" {
		return true
	}
	_, seen := s.seenConnSet[conn.ID]
	return !seen
}
