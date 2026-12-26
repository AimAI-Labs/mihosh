package connections

import (
	"fmt"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type dnsTypeHit struct {
	x, y, width int
	index       int
}

type dnsPopupLayout struct {
	typeHits  []dnsTypeHit
	maxScroll int
}

func (d dnsQueryView) popup(width, height int) (dialog.Dialog, dnsPopupLayout) {
	panelWidth := dialog.PanelWidth(width, 96)
	innerWidth := panelWidth - 4
	viewportHeight := max(1, height-1)

	t := theme.Current()
	labelStyle := lipgloss.NewStyle().Foreground(theme.Resolve(t.Muted))
	primaryStyle := lipgloss.NewStyle().Foreground(theme.Resolve(t.Primary)).Bold(true)
	activePill := lipgloss.NewStyle().Background(theme.Resolve(t.Primary)).Foreground(theme.Resolve(t.Background)).Bold(true)
	inactivePill := lipgloss.NewStyle().Background(theme.Resolve(t.Selected)).Foreground(theme.Resolve(t.Foreground))
	warnBadge := lipgloss.NewStyle().Background(theme.Resolve(t.Warning)).Foreground(theme.Resolve(t.Background)).Bold(true)
	errStyle := lipgloss.NewStyle().Foreground(theme.Resolve(t.Danger))
	okStyle := lipgloss.NewStyle().Foreground(theme.Resolve(t.Success)).Bold(true)
	dimStyle := common.DimStyle()

	// Domain input row
	in := d.input.Snapshot()
	domainLabel := i18n.T("conns.dns.domain_label") + ": "
	if innerWidth < lipgloss.Width(domainLabel)+8 {
		domainLabel = ""
	}
	in.Width = max(1, innerWidth-lipgloss.Width(domainLabel)-lipgloss.Width(in.Prompt))
	body := []string{labelStyle.Render(domainLabel) + in.View()}

	// Record type selector pills (wrapped if narrow, sharing coordinates with mouse clicks)
	var typeHits []dnsTypeHit
	typePrefix := i18n.T("conns.dns.type_label") + ": "
	line := labelStyle.Render(typePrefix)
	x := lipgloss.Width(typePrefix)
	rowIdx := len(body)
	for i, rt := range model.DNSRecordTypes {
		pillText := " " + rt + " "
		pillW := lipgloss.Width(pillText)
		if x > 0 && x+1+pillW > innerWidth {
			body = append(body, line)
			rowIdx = len(body)
			line = ""
			x = 0
		}
		if x > 0 {
			line += " "
			x++
		}
		// Panel has 1 border + 1 left padding = 2 columns inset; 1 top border row.
		typeHits = append(typeHits, dnsTypeHit{x: 2 + x, y: 1 + rowIdx, width: pillW, index: i})
		if i == d.typeIdx {
			line += activePill.Render(pillText)
		} else {
			line += inactivePill.Render(pillText)
		}
		x += pillW
	}
	body = append(body, line)
	if viewportHeight < len(body)+4 || innerWidth < 8 {
		// Keep the selector and answers visible when the full set of pills wraps.
		prev := (d.typeIdx + len(model.DNSRecordTypes) - 1) % len(model.DNSRecordTypes)
		next := (d.typeIdx + 1) % len(model.DNSRecordTypes)
		active := ansi.Truncate(d.currentRecordType(), max(1, innerWidth-2), "…")
		typeRow := "‹" + active + "›"
		body = append(body[:1], inactivePill.Render("‹")+activePill.Render(active)+inactivePill.Render("›"))
		typeHits = []dnsTypeHit{{x: 2, y: 2, width: 1, index: prev}, {x: 1 + lipgloss.Width(typeRow), y: 2, width: 1, index: next}}
	}
	if viewportHeight >= len(body)+4 {
		body = append(body, dimStyle.Render(strings.Repeat("─", innerWidth)))
	}
	body = body[:min(len(body), max(1, viewportHeight-2))]

	// Result area
	var resultLines []string
	switch {
	case d.loading:
		resultLines = append(resultLines, primaryStyle.Render(i18n.Tf("conns.dns.querying", d.lastDomain, d.lastType)))
	case d.err != nil:
		resultLines = append(resultLines, strings.Split(ansi.Wrap(errStyle.Render(d.err.Error()), innerWidth, ""), "\n")...)
	case d.resp != nil:
		statusName := model.DNSStatusName(d.resp.Status)
		statusRendered := okStyle.Render(statusName)
		if d.resp.Status != 0 {
			statusRendered = errStyle.Render(statusName)
		}
		summary := labelStyle.Render(i18n.T("conns.dns.status")+": ") + statusRendered +
			dimStyle.Render(fmt.Sprintf("  (%s %s)", d.lastDomain, d.lastType))
		if d.resp.HasFakeIP() {
			summary += "  " + warnBadge.Render(" "+i18n.T("conns.dns.fakeip_hit")+" ")
		}
		resultLines = append(resultLines, strings.Split(ansi.Wrap(summary, innerWidth, ""), "\n")...)
		resultLines = append(resultLines, "")
		if len(d.resp.Answer) == 0 {
			resultLines = append(resultLines, dimStyle.Render(i18n.T("conns.dns.no_answers")))
		} else {
			resultLines = append(resultLines, dnsAnswerRows(d.resp.Answer, innerWidth, primaryStyle, warnBadge, errStyle)...)
		}
	default:
		resultLines = append(resultLines, dimStyle.Render(i18n.T("conns.dns.empty_hint")))
	}

	maxResultLines := max(0, viewportHeight-len(body)-2)
	maxScroll := max(0, len(resultLines)-maxResultLines)
	scroll := min(max(0, d.scroll), maxScroll)
	end := min(len(resultLines), scroll+maxResultLines)
	body = append(body, resultLines[scroll:end]...)

	return dialog.Panel(i18n.T("conns.dns.title"), strings.Join(body, "\n"), panelWidth, width, viewportHeight),
		dnsPopupLayout{typeHits: typeHits, maxScroll: maxScroll}
}

func dnsAnswerRows(answers []model.DNSAnswer, width int, headerStyle, fakeIPStyle, tagStyle lipgloss.Style) []string {
	nameLabel, typeLabel := i18n.T("conns.dns.col_name"), i18n.T("conns.dns.col_type")
	ttlLabel, dataLabel := i18n.T("conns.dns.col_ttl"), i18n.T("conns.dns.col_data")
	nameWidth, typeWidth, ttlWidth := lipgloss.Width(nameLabel), lipgloss.Width(typeLabel), lipgloss.Width(ttlLabel)
	for _, answer := range answers {
		nameWidth = max(nameWidth, lipgloss.Width(answer.Name))
		typeWidth = max(typeWidth, lipgloss.Width(model.DNSRecordTypeName(answer.Type)))
		ttlWidth = max(ttlWidth, lipgloss.Width(fmt.Sprintf("%ds", answer.TTL)))
	}
	nameWidth = min(nameWidth, width/3)
	prefixWidth := nameWidth + typeWidth + ttlWidth + 6
	compact := width-prefixWidth < 16
	prefix := func(name, recordType, ttl string) string {
		return common.PadString(ansi.Truncate(name, nameWidth, "…"), nameWidth) + "  " +
			common.PadString(recordType, typeWidth) + "  " + common.PadString(ttl, ttlWidth) + "  "
	}
	var rows []string
	if !compact {
		rows = append(rows, headerStyle.Render(prefix(nameLabel, typeLabel, ttlLabel)+dataLabel))
	}
	for _, answer := range answers {
		recordType := model.DNSRecordTypeName(answer.Type)
		ttl := fmt.Sprintf("%ds", answer.TTL)
		data := answer.Data
		switch tag := model.ClassifyDNSIP(data); tag {
		case "fake-ip":
			data += " " + fakeIPStyle.Render(" Fake-IP ")
		case "":
		default:
			data += " " + tagStyle.Render("["+tag+"]")
		}
		left := prefix(answer.Name, recordType, ttl)
		if compact {
			rows = append(rows, strings.Split(ansi.Wrap(answer.Name, width, ""), "\n")...)
			rows = append(rows, ansi.Truncate("  "+recordType+"  "+ttl, width, "…"))
			left = "  "
		}
		indent := lipgloss.Width(left)
		for _, value := range strings.Split(ansi.Wrap(data, max(1, width-indent), ""), "\n") {
			rows = append(rows, left+value)
			left = strings.Repeat(" ", indent)
		}
	}
	return rows
}

func (s State) clickDNS(pageX, pageY, pageWidth, pageHeight int) (State, tea.Cmd) {
	popup, layout := s.dns.popup(pageWidth, pageHeight)
	left, top, right, bottom := popup.Bounds()
	if pageX < left || pageX >= right || pageY < top || pageY >= bottom {
		s.closeDNSQuery()
		return s, nil
	}
	localX, localY := pageX-left, pageY-top
	for _, hit := range layout.typeHits {
		if localY == hit.y && pageY < bottom-1 && pageX < right-1 && localX >= hit.x && localX < hit.x+hit.width {
			s.dns.typeIdx = hit.index
			if strings.TrimSpace(s.dns.input.Value()) != "" {
				return s.submitDNSQuery()
			}
			return s, nil
		}
	}
	return s, nil
}
