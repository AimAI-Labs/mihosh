package connections

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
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

// QuickRuleCandidate represents one rule pattern derived from a connection's metadata.
type QuickRuleCandidate struct {
	Type      string
	Payload   string
	NoResolve bool
}

type quickRuleModal struct {
	open            bool
	connID          string
	canClose        bool
	closeAfterApply bool
	candidates      []QuickRuleCandidate
	candCursor      int
	policies        []string
	policyCursor    int
	submitting      bool
}

type quickRuleSubmittedMsg struct {
	result      messages.RuleEditAppliedMsg
	closeConnID string
}

// BuildQuickRuleCandidates extracts candidate match rules (DOMAIN, DOMAIN-SUFFIX,
// IP-CIDR/IP-CIDR6, PROCESS-NAME) from a connection snapshot in priority order.
func BuildQuickRuleCandidates(conn model.Connection) []QuickRuleCandidate {
	var out []QuickRuleCandidate
	host := strings.TrimSpace(conn.Metadata.Host)
	if host != "" {
		out = append(out, QuickRuleCandidate{
			Type:    "DOMAIN",
			Payload: host,
		})
		if suffix := extractDomainSuffix(host); suffix != "" {
			out = append(out, QuickRuleCandidate{
				Type:    "DOMAIN-SUFFIX",
				Payload: suffix,
			})
		}
	}
	if dstIP := strings.TrimSpace(conn.Metadata.DestinationIP); dstIP != "" {
		if addr, err := netip.ParseAddr(dstIP); err == nil {
			if addr.Is4() {
				out = append(out, QuickRuleCandidate{
					Type:      "IP-CIDR",
					Payload:   addr.String() + "/32",
					NoResolve: true,
				})
			} else {
				out = append(out, QuickRuleCandidate{
					Type:      "IP-CIDR6",
					Payload:   addr.String() + "/128",
					NoResolve: true,
				})
			}
		}
	}
	if proc := strings.TrimSpace(conn.Metadata.Process); proc != "" {
		out = append(out, QuickRuleCandidate{
			Type:    "PROCESS-NAME",
			Payload: proc,
		})
	}
	return out
}

func extractDomainSuffix(host string) string {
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

func buildQuickRulePolicies(conn model.Connection, groups []string) []string {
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
	for i := len(conn.Chains) - 1; i >= 0; i-- {
		add(conn.Chains[i])
	}
	for _, g := range groups {
		add(g)
	}
	add("DIRECT")
	add("REJECT")
	return out
}

func (m *quickRuleModal) close() {
	*m = quickRuleModal{}
}

func (m quickRuleModal) selectedCandidate() (QuickRuleCandidate, bool) {
	if len(m.candidates) == 0 || m.candCursor < 0 || m.candCursor >= len(m.candidates) {
		return QuickRuleCandidate{}, false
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

func (s State) openQuickRule(conn *model.Connection, allowClose bool) (State, tea.Cmd) {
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
	if conn == nil {
		return s, func() tea.Msg {
			return messages.NoticeMsg{Text: i18n.T("conns.quick_rule.no_conn"), Level: messages.NoticeInfo}
		}
	}
	candidates := BuildQuickRuleCandidates(*conn)
	if len(candidates) == 0 {
		return s, func() tea.Msg {
			return messages.NoticeMsg{Text: i18n.T("conns.quick_rule.no_candidates"), Level: messages.NoticeWarning}
		}
	}
	connID := ""
	if allowClose && conn.ID != "" {
		connID = conn.ID
	}
	s.quickRule = quickRuleModal{
		open:            true,
		connID:          connID,
		canClose:        connID != "",
		closeAfterApply: connID != "",
		candidates:      candidates,
		policies:        buildQuickRulePolicies(*conn, s.policyGroups),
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
	case msg.String() == " ", msg.String() == "c":
		if s.quickRule.canClose {
			s.quickRule.closeAfterApply = !s.quickRule.closeAfterApply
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
		closeID := ""
		if s.quickRule.closeAfterApply {
			closeID = s.quickRule.connID
		}
		return s, s.submitQuickRuleCmd(line, closeID)
	}
	return s, nil
}

func (s State) submitQuickRuleCmd(ruleLine, closeConnID string) tea.Cmd {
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
		return quickRuleSubmittedMsg{
			closeConnID: closeConnID,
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
	closeRow  int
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

	closeRow := -1
	if m.canClose {
		box := "[ ]"
		if m.closeAfterApply {
			box = "[x]"
		}
		closeRow = len(lines)
		lines = append(lines, normalStyle.Render(box+" "+i18n.T("conns.quick_rule.close_conn")))
	}

	hints := []common.InlineHelpHint{
		{Key: "↑↓", Desc: i18n.T("core.inline.select")},
		{Key: "←→", Desc: i18n.T("conns.quick_rule.hint_policy"), Action: "l", Tone: common.InlineHelpToneInfo},
	}
	if m.canClose {
		hints = append(hints, common.InlineHelpHint{Key: "Space", Desc: i18n.T("conns.quick_rule.hint_close_conn"), Action: "space", Tone: common.InlineHelpToneInfo})
	}
	hints = append(hints,
		common.InlineHelpHint{Key: "Enter", Desc: i18n.T("conns.quick_rule.hint_apply"), Tone: common.InlineHelpTonePrimary},
		common.InlineHelpHint{Key: "Esc", Desc: i18n.T("core.dialog.cancel"), Tone: common.InlineHelpToneWarning},
	)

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
		closeRow:  closeRow,
	}
}

func renderQuickRuleDialog(m quickRuleModal, width, height int) dialog.Dialog {
	return layoutQuickRuleDialog(m, width, height).modal.Dialog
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
		case lay.closeRow >= 0 && row == lay.closeRow && s.quickRule.canClose:
			s.quickRule.closeAfterApply = !s.quickRule.closeAfterApply
		}
	}
	return s, nil
}
