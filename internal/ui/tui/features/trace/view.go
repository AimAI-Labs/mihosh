package trace

import (
	"fmt"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
)

// Overlay renders the trace modal centered on top of base.
func (s State) Overlay(base string, width, height int) string {
	return layoutTraceModal(s, width, height).Dialog.Overlay(base, true)
}

func layoutTraceModal(s State, width, height int) dialog.ModalLayout {
	panelW := dialog.PanelWidth(width, 82)
	innerW := max(20, panelW-4)

	labelStyle := common.TokyoCyanStyle()
	valStyle := common.TokyoTextStyle()
	mutedStyle := common.TokyoMutedStyle()
	warnStyle := lipgloss.NewStyle().Foreground(theme.Resolve(common.Warning()))
	errStyle := common.TokyoRedStyle()
	okStyle := lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoGreen()))

	input := s.input.Snapshot()
	input.Width = max(12, innerW-4)
	portIn := s.portInput.Snapshot()
	portIn.Width = 6
	procIn := s.processInput.Snapshot()
	procIn.Width = max(8, min(20, innerW/3))
	typeVal := "[" + s.currentRecordType() + "]"
	if s.editing && s.editField == traceFieldType {
		typeVal = okStyle.Render(typeVal)
	} else {
		typeVal = valStyle.Render(typeVal)
	}
	metaLine := fmt.Sprintf("%s %s  %s %s  %s %s",
		labelStyle.Render(i18n.T("trace.type_label")), typeVal,
		labelStyle.Render(i18n.T("trace.port_label")), portIn.View(),
		labelStyle.Render(i18n.T("trace.process_label")), procIn.View(),
	)
	lines := []string{
		labelStyle.Render(i18n.T("trace.target_label")),
		input.View(),
		common.TruncateDisplay(metaLine, innerW),
		"",
	}

	switch {
	case s.busy:
		key := "trace.loading"
		if s.probing {
			key = "trace.probing"
		}
		lines = append(lines, mutedStyle.Render(i18n.T(key)))
	case s.errText != "":
		lines = append(lines, errStyle.Render(common.TruncateDisplay(s.errText, innerW)))
	case s.report == nil:
		lines = append(lines, mutedStyle.Render(i18n.T("trace.empty_hint")))
	default:
		r := s.report
		// DNS
		lines = append(lines, labelStyle.Render("DNS"))
		switch {
		case r.DNSErr != "":
			lines = append(lines, "  "+errStyle.Render(common.TruncateDisplay(r.DNSErr, innerW-2)))
		case r.DNS == nil:
			lines = append(lines, "  "+mutedStyle.Render(i18n.T("trace.dns_skipped")))
		case len(r.DNS.Answer) == 0:
			lines = append(lines, "  "+mutedStyle.Render(model.DNSStatusName(r.DNS.Status)))
		default:
			for _, ans := range r.DNS.Answer {
				tag := ""
				if cls := model.ClassifyDNSIP(ans.Data); cls != "" {
					tag = " " + warnStyle.Render("["+cls+"]")
				}
				entry := fmt.Sprintf("  %s %s (TTL %ds)%s", model.DNSRecordTypeName(ans.Type), ans.Data, ans.TTL, tag)
				lines = append(lines, common.TruncateDisplay(entry, innerW))
			}
		}

		// Rule Match
		lines = append(lines, "", labelStyle.Render(i18n.T("trace.rule_label")))
		switch {
		case r.RulesErr != "":
			lines = append(lines, "  "+errStyle.Render(common.TruncateDisplay(r.RulesErr, innerW-2)))
		case r.Match.Matched:
			text := fmt.Sprintf("  #%d %s,%s → %s", r.Match.Index+1, r.Match.Rule.Type, r.Match.Rule.Payload, r.Match.Rule.Proxy)
			lines = append(lines, common.TruncateDisplay(okStyle.Render(text), innerW))
		default:
			lines = append(lines, "  "+mutedStyle.Render(i18n.T("trace.rule_none")))
		}
		if len(r.Match.SkippedDynamic) > 0 {
			warn := i18n.Tf("trace.dynamic_warning", strings.Join(r.Match.SkippedDynamic, ", "))
			lines = append(lines, common.TruncateDisplay("  "+warnStyle.Render(warn), innerW))
		}

		// Policy Chain
		lines = append(lines, "", labelStyle.Render(i18n.T("trace.chain_label")))
		if len(r.Chain) == 0 {
			lines = append(lines, "  "+mutedStyle.Render(i18n.T("trace.chain_unavailable")))
		} else {
			for i, hop := range r.Chain {
				prefix := "  "
				if i > 0 {
					prefix = "  → "
				}
				detail := hop.Type
				if hop.Fixed != "" {
					detail += " [" + i18n.T("nodes.fixed_badge") + "=" + hop.Fixed + "]"
				}
				if hop.Dialer != "" {
					detail += " dialer=" + hop.Dialer
				}
				line := prefix + valStyle.Render(hop.Name) + " " + mutedStyle.Render("("+detail+")")
				lines = append(lines, common.TruncateDisplay(line, innerW))
			}
		}
		if len(r.DialerChain) > 1 {
			lines = append(lines, common.TruncateDisplay("  "+mutedStyle.Render("dialer: "+strings.Join(r.DialerChain, " → ")), innerW))
		}
		if r.LeafLatency != nil && r.LeafLatency.Samples > 0 {
			lat := i18n.Tf("trace.latency_summary", r.LeafLatency.Latest, r.LeafLatency.Min, r.LeafLatency.Avg, r.LeafLatency.Max)
			lines = append(lines, common.TruncateDisplay("  "+valStyle.Render(lat), innerW))
		}

		// Active Probe
		if r.Probe != nil {
			lines = append(lines, "", labelStyle.Render(i18n.T("trace.probe_label")))
			if r.Probe.Err != "" {
				lines = append(lines, common.TruncateDisplay("  "+errStyle.Render(r.Probe.Err), innerW))
			} else {
				status := fmt.Sprintf("  HTTP %d · %s · %dms", r.Probe.StatusCode, r.Probe.TLSVersion, r.Probe.DurationMs)
				lines = append(lines, common.TruncateDisplay(okStyle.Render(status), innerW))
				if r.Probe.ExitIP != "" {
					exitLine := fmt.Sprintf("  %s · %s %s %s", r.Probe.ExitIP, r.Probe.Country, r.Probe.City, r.Probe.Org)
					lines = append(lines, common.TruncateDisplay(mutedStyle.Render(strings.TrimSpace(exitLine)), innerW))
				}
			}
		}
	}

	maxBodyH := max(6, height-9)
	total := len(lines)
	scroll := s.scroll
	if scroll > total-maxBodyH {
		scroll = total - maxBodyH
	}
	if scroll < 0 {
		scroll = 0
	}
	end := min(total, scroll+maxBodyH)
	visible := lines[scroll:end]

	var hints []common.InlineHelpHint
	if s.editing {
		hints = []common.InlineHelpHint{
			{Key: "Tab", Desc: i18n.T("help.sub_add.field")},
			{Key: "Enter", Desc: i18n.T("trace.hint_run"), Tone: common.InlineHelpTonePrimary},
			{Key: "Esc", Desc: i18n.T("core.dialog.cancel"), Tone: common.InlineHelpToneWarning},
		}
	} else {
		hints = []common.InlineHelpHint{
			{Key: "/", Desc: i18n.T("trace.hint_edit")},
			{Key: "t", Desc: i18n.T("trace.hint_type")},
			{Key: "p", Desc: i18n.T("trace.hint_probe"), Tone: common.InlineHelpToneInfo},
		}
		if s.matchedGroup() != "" {
			hints = append(hints, common.InlineHelpHint{Key: "g", Desc: i18n.T("logs.hint_jump_group"), Tone: common.InlineHelpToneInfo})
		}
		if !s.readOnly && s.firstFixedGroup() != "" {
			hints = append(hints, common.InlineHelpHint{Key: "u", Desc: i18n.T("help.nodes.hint_unfix"), Tone: common.InlineHelpToneWarning})
		}
		if !s.readOnly && !s.remote && strings.TrimSpace(s.input.Value()) != "" {
			hints = append(hints, common.InlineHelpHint{Key: "a", Desc: i18n.T("logs.hint_quick_rule"), Tone: common.InlineHelpToneSuccess})
		}
		hints = append(hints, common.InlineHelpHint{Key: "Esc", Desc: i18n.T("nodes.inspector.hint_close"), Tone: common.InlineHelpToneWarning})
	}

	return dialog.Modal(dialog.ModalSpec{
		Title:         i18n.T("trace.title"),
		Body:          visible,
		FooterHints:   hints,
		MaxWidth:      82,
		Width:         width,
		Height:        height,
		ReserveBottom: 1,
	})
}
