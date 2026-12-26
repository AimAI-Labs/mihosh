package rules

import (
	"fmt"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	domainrules "github.com/AimAI-Labs/mihosh/internal/domain/rules"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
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
	input  common.TextInput
	result *domainrules.MatchResult
}

func newRuleMatchModal() ruleMatchModal {
	ti := textinput.New()
	ti.Placeholder = "api.github.com:443 / 1.1.1.1 / process:curl"
	ti.CharLimit = 256
	ti.Width = 48
	ti.Focus()
	return ruleMatchModal{open: true, input: common.TextInput{Model: &ti}}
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

func layoutRuleMatchDialog(m ruleMatchModal, width, height int) dialog.ModalLayout {
	panelW := dialog.PanelWidth(width, 68)
	innerW := max(24, panelW-4)

	mutedStyle := common.TokyoMutedStyle()
	okStyle := lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoGreen())).Bold(true)
	warnStyle := lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoYellow()))

	lines := []string{
		dialog.FormatInputRow(i18n.T("rules.match.target_label"), m.input.Snapshot(), innerW, true),
		mutedStyle.Render(common.TruncateDisplay(i18n.T("rules.match.input_hint"), innerW)),
	}

	if m.result != nil {
		lines = append(lines, "")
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

	hints := []common.InlineHelpHint{
		{Key: "Enter", Desc: i18n.T("rules.match.hint_test"), Tone: common.InlineHelpTonePrimary},
		{Key: "Esc", Desc: i18n.T("core.dialog.cancel"), Tone: common.InlineHelpToneWarning},
	}

	return dialog.Modal(dialog.ModalSpec{
		Title:         i18n.T("rules.match.title"),
		Body:          lines,
		ShowButtons:   true,
		FooterHints:   hints,
		MaxWidth:      68,
		Width:         width,
		Height:        height,
		ReserveBottom: 1,
	})
}

func renderRuleMatchDialog(m ruleMatchModal, width, height int) dialog.Dialog {
	return layoutRuleMatchDialog(m, width, height).Dialog
}

func (s State) clickRuleMatchModal(x, y, width, height int) (State, tea.Cmd) {
	lay := layoutRuleMatchDialog(s.matchModal, width, height)
	if lay.ClickOutside(x, y) {
		s.matchModal = ruleMatchModal{}
		return s, nil
	}
	if confirm, cancel := lay.HitButton(x, y); confirm {
		return s.handleRuleMatchModalKey(tea.KeyMsg{Type: tea.KeyEnter})
	} else if cancel {
		s.matchModal = ruleMatchModal{}
		return s, nil
	}
	if keyMsg, ok := lay.HitHint(x, y); ok {
		return s.handleRuleMatchModalKey(keyMsg)
	}
	return s, nil
}

func ruleHitKey(ruleType, payload string) string {
	var buf [128]byte
	return string(appendRuleHitKey(buf[:0], ruleType, payload))
}

func appendRuleHitKey(dst []byte, ruleType, payload string) []byte {
	dst = append(dst, normalizeRuleType(ruleType)...)
	dst = append(dst, '|')
	return append(dst, strings.TrimSpace(payload)...)
}

// 查询时临时拼接键，避免为每条未命中的规则分配字符串。
func ruleHits(counts map[string]int, rule model.Rule) int {
	if len(counts) == 0 {
		return 0
	}
	var buf [128]byte
	return counts[string(appendRuleHitKey(buf[:0], rule.Type, rule.Payload))]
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
