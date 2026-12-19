package logs

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	domainrules "github.com/AimAI-Labs/mihosh/internal/domain/rules"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type quickRuleCandidate struct {
	Type      string
	Payload   string
	NoResolve bool
}

type quickRuleModal struct {
	open         bool
	candidates   []quickRuleCandidate
	candCursor   int
	policies     []string
	policyCursor int
	submitting   bool
}

func (m *quickRuleModal) close() { *m = quickRuleModal{} }

func (m quickRuleModal) selectedCandidate() (quickRuleCandidate, bool) {
	if len(m.candidates) == 0 || m.candCursor < 0 || m.candCursor >= len(m.candidates) {
		return quickRuleCandidate{}, false
	}
	return m.candidates[m.candCursor], true
}

func (m quickRuleModal) selectedPolicy() string {
	if len(m.policies) == 0 || m.policyCursor < 0 || m.policyCursor >= len(m.policies) {
		return "DIRECT"
	}
	return m.policies[m.policyCursor]
}

func (m quickRuleModal) previewLine() string {
	cand, ok := m.selectedCandidate()
	if !ok {
		return ""
	}
	return domainrules.BuildLine(cand.Type, cand.Payload, m.selectedPolicy(), cand.NoResolve)
}

func buildLogRuleCandidates(parsed *ParsedLog) []quickRuleCandidate {
	if parsed == nil || strings.TrimSpace(parsed.DestHost) == "" {
		return nil
	}
	target := strings.TrimSpace(parsed.DestHost)
	if addr, err := netip.ParseAddr(target); err == nil {
		if addr.Is4() {
			return []quickRuleCandidate{{Type: "IP-CIDR", Payload: addr.String() + "/32", NoResolve: true}}
		}
		return []quickRuleCandidate{{Type: "IP-CIDR6", Payload: addr.String() + "/128", NoResolve: true}}
	}
	cands := []quickRuleCandidate{{Type: "DOMAIN", Payload: target}}
	if suffix := extractLogDomainSuffix(target); suffix != "" {
		cands = append(cands, quickRuleCandidate{Type: "DOMAIN-SUFFIX", Payload: suffix})
	}
	return cands
}

func extractLogDomainSuffix(host string) string {
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	if host == "" {
		return ""
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return ""
	}
	parts := strings.Split(host, ".")
	if len(parts) < 2 {
		return ""
	}
	if len(parts) == 2 {
		return host
	}
	return parts[len(parts)-2] + "." + parts[len(parts)-1]
}

func buildLogRulePolicies(parsed *ParsedLog, groups []string) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	if parsed != nil {
		for _, name := range parsed.Chains {
			add(name)
		}
	}
	for _, g := range groups {
		add(g)
	}
	add("DIRECT")
	add("REJECT")
	return out
}

func (s State) openQuickRule(parsed *ParsedLog) (State, tea.Cmd) {
	if s.readOnly {
		return s, func() tea.Msg {
			return messages.NoticeMsg{Text: i18n.T("conns.quick_rule.readonly"), Level: messages.NoticeWarning}
		}
	}
	if s.remote {
		return s, func() tea.Msg {
			return messages.NoticeMsg{Text: i18n.T("conns.quick_rule.remote"), Level: messages.NoticeWarning}
		}
	}
	candidates := buildLogRuleCandidates(parsed)
	if len(candidates) == 0 {
		return s, func() tea.Msg {
			return messages.NoticeMsg{Text: i18n.T("logs.quick_rule.no_target"), Level: messages.NoticeWarning}
		}
	}
	s.quickRule = quickRuleModal{
		open:       true,
		candidates: candidates,
		policies:   buildLogRulePolicies(parsed, s.policyGroups),
	}
	return s, nil
}

func (s State) handleQuickRuleKey(msg tea.KeyMsg) (State, tea.Cmd) {
	switch {
	case key.Matches(msg, common.Keys.Escape), msg.String() == "q":
		s.quickRule.close()
		return s, nil
	case key.Matches(msg, common.Keys.Up), msg.String() == "k":
		if len(s.quickRule.candidates) > 0 {
			s.quickRule.candCursor = (s.quickRule.candCursor - 1 + len(s.quickRule.candidates)) % len(s.quickRule.candidates)
		}
		return s, nil
	case key.Matches(msg, common.Keys.Down), msg.String() == "j":
		if len(s.quickRule.candidates) > 0 {
			s.quickRule.candCursor = (s.quickRule.candCursor + 1) % len(s.quickRule.candidates)
		}
		return s, nil
	case key.Matches(msg, common.Keys.Left), msg.String() == "h":
		if len(s.quickRule.policies) > 0 {
			s.quickRule.policyCursor = (s.quickRule.policyCursor - 1 + len(s.quickRule.policies)) % len(s.quickRule.policies)
		}
		return s, nil
	case key.Matches(msg, common.Keys.Right), msg.String() == "l", msg.Type == tea.KeyTab:
		if len(s.quickRule.policies) > 0 {
			s.quickRule.policyCursor = (s.quickRule.policyCursor + 1) % len(s.quickRule.policies)
		}
		return s, nil
	case key.Matches(msg, common.Keys.Enter):
		if s.quickRule.submitting {
			return s, nil
		}
		line := s.quickRule.previewLine()
		if line == "" {
			return s, nil
		}
		s.quickRule.submitting = true
		return s, s.submitQuickRuleCmd(line)
	}
	return s, nil
}

type logQuickRuleSubmittedMsg struct {
	result messages.RuleEditAppliedMsg
}

func (s State) submitQuickRuleCmd(ruleLine string) tea.Cmd {
	configSvc := s.configSvc
	if configSvc == nil {
		configSvc = service.NewConfigService()
	}
	coreSvc := s.coreSvc
	client := s.client
	return func() tea.Msg {
		res := configSvc.ApplyRuleEdit(context.Background(), coreSvc, client, domainrules.Edit{
			Rule:  ruleLine,
			Index: 1,
		})
		err := res.Err
		switch {
		case errors.Is(err, service.ErrRuleEditTarget):
			err = errors.New(i18n.T("rules.write.not_found"))
		case errors.Is(err, service.ErrRemoteRuleEditRequiresSubscription):
			err = errors.New(i18n.T("rules.write.remote_needs_subscription"))
		case err != nil && res.Restored:
			err = fmt.Errorf("%s (%w)", i18n.T("settings.toast.mihomo_override_restored"), err)
		}
		return logQuickRuleSubmittedMsg{
			result: messages.RuleEditAppliedMsg{
				NoticeKey:       "conns.quick_rule.added",
				Applied:         res.Applied,
				Remote:          res.Remote,
				NeedsRestart:    res.NeedsRestart,
				Restarted:       res.Restarted,
				EndpointChanged: res.EndpointChanged,
				Err:             err,
			},
		}
	}
}

type quickRuleLayout struct {
	modal     dialog.ModalLayout
	candStart int
	candCount int
	policyRow int
}

func layoutQuickRuleDialog(m quickRuleModal, width, height int) quickRuleLayout {
	panelW := dialog.PanelWidth(width, 66)
	innerW := max(20, panelW-4)

	muted := common.TokyoMutedStyle()
	labelStyle := common.TokyoCyanStyle()
	selectedStyle := common.TokyoGreenStyle()
	normalStyle := common.TokyoTextStyle()
	previewStyle := lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoYellow()))

	lines := []string{labelStyle.Render(i18n.T("conns.quick_rule.match_label"))}
	candStart := len(lines)
	for i, cand := range m.candidates {
		marker := "( )"
		style := normalStyle
		if i == m.candCursor {
			marker = "(•)"
			style = selectedStyle
		}
		text := fmt.Sprintf("%s %s, %s", marker, cand.Type, cand.Payload)
		if cand.NoResolve {
			text += ", no-resolve"
		}
		lines = append(lines, style.Render(common.TruncateDisplay(text, innerW)))
	}

	lines = append(lines, "")
	policyRow := len(lines)
	policy := m.selectedPolicy()
	policyLine := fmt.Sprintf("%s  < %s >", labelStyle.Render(i18n.T("conns.quick_rule.policy_label")), selectedStyle.Render(policy))
	lines = append(lines, common.TruncateDisplay(policyLine, innerW))

	if preview := m.previewLine(); preview != "" {
		lines = append(lines, muted.Render(i18n.T("conns.quick_rule.preview_label"))+" "+previewStyle.Render(common.TruncateDisplay(preview, max(8, innerW-10))))
	}

	hints := []common.InlineHelpHint{
		{Key: "↑↓", Desc: i18n.T("core.inline.select")},
		{Key: "←→", Desc: i18n.T("conns.quick_rule.hint_policy"), Action: "l", Tone: common.InlineHelpToneInfo},
		{Key: "Enter", Desc: i18n.T("conns.quick_rule.hint_apply"), Tone: common.InlineHelpTonePrimary},
		{Key: "Esc", Desc: i18n.T("core.dialog.cancel"), Tone: common.InlineHelpToneWarning},
	}

	modal := dialog.Modal(dialog.ModalSpec{
		Title:         i18n.T("conns.quick_rule.title"),
		Body:          lines,
		ShowButtons:   true,
		FooterHints:   hints,
		MaxWidth:      66,
		Width:         width,
		Height:        height,
		ReserveBottom: 1,
	})
	return quickRuleLayout{
		modal:     modal,
		candStart: candStart,
		candCount: len(m.candidates),
		policyRow: policyRow,
	}
}

func (s State) clickQuickRule(x, y, width, height int) (State, tea.Cmd) {
	if s.quickRule.submitting {
		return s, nil
	}
	lay := layoutQuickRuleDialog(s.quickRule, width, height)
	if lay.modal.ClickOutside(x, y) {
		s.quickRule.close()
		return s, nil
	}
	if confirm, cancel := lay.modal.HitButton(x, y); confirm {
		return s.handleQuickRuleKey(tea.KeyMsg{Type: tea.KeyEnter})
	} else if cancel {
		s.quickRule.close()
		return s, nil
	}
	if keyMsg, ok := lay.modal.HitHint(x, y); ok {
		return s.handleQuickRuleKey(keyMsg)
	}
	if row, ok := lay.modal.BodyRowAt(x, y); ok {
		switch {
		case row >= lay.candStart && row < lay.candStart+lay.candCount:
			s.quickRule.candCursor = row - lay.candStart
		case row == lay.policyRow && len(s.quickRule.policies) > 0:
			s.quickRule.policyCursor = (s.quickRule.policyCursor + 1) % len(s.quickRule.policies)
		}
	}
	return s, nil
}
