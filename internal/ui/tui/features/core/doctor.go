package core

import (
	"context"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type doctorState struct {
	open, running bool
	generation    uint64
	report        service.DoctorReport
	cancel        context.CancelFunc
	offset        int
	copyMessage   string
	targetCfg     *service.Config
	endpoint      service.MihomoEndpoint
	remote        bool
}

func (d *doctorState) close() {
	if d.cancel != nil {
		d.cancel()
	}
	*d = doctorState{generation: d.generation}
}

func (s State) DoctorOpen() bool { return s.doctor.open }

func (s State) openDoctor() (State, tea.Cmd) {
	if s.svc == nil || s.doctor.open {
		return s, nil
	}
	s.doctor.open = true
	s.doctor.remote = false
	s.doctor.targetCfg = nil
	s.doctor.endpoint = service.MihomoEndpoint{}
	return s.runDoctor(false)
}

func (s State) openDoctorFor(cfg *service.Config, endpoint service.MihomoEndpoint, remote bool) (State, tea.Cmd) {
	if s.svc == nil {
		return s, nil
	}
	if s.doctor.open && s.doctor.remote == remote && s.doctor.endpoint == endpoint {
		return s, nil
	}
	s.doctor.close()
	s.doctor.open = true
	s.doctor.targetCfg = cfg
	s.doctor.endpoint = endpoint
	s.doctor.remote = remote
	return s.runDoctor(false)
}

func (s State) runDoctor(probe bool) (State, tea.Cmd) {
	if s.doctor.running {
		return s, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.doctor.generation++
	s.doctor.running, s.doctor.cancel = true, cancel
	s.doctor.copyMessage = ""
	svc, generation := s.svc, s.doctor.generation
	remote, cfg, endpoint := s.doctor.remote, s.doctor.targetCfg, s.doctor.endpoint
	return s, func() tea.Msg {
		var report service.DoctorReport
		if remote {
			report = svc.DiagnoseEndpoint(ctx, cfg, endpoint, true, probe)
		} else {
			report = svc.Diagnose(ctx, probe)
		}
		return messages.CoreDoctorResultMsg{Generation: generation, Report: report}
	}
}

func (s State) doctorKey(key string) (State, tea.Cmd) {
	switch key {
	case "esc", "q":
		s.doctor.close()
	case "up", "k":
		s = s.scrollDoctor(-1)
	case "down", "j":
		s = s.scrollDoctor(1)
	case "pgup":
		s = s.scrollDoctor(-max(1, s.viewHeight/2))
	case "pgdown":
		s = s.scrollDoctor(max(1, s.viewHeight/2))
	case "enter":
		return s.runDoctor(true)
	case "c":
		if len(s.doctor.report.Checks) == 0 || !common.ClipboardAvailable() {
			return s, nil
		}
		report, generation := doctorReportText(s.doctor.report), s.doctor.generation
		return s, func() tea.Msg {
			return messages.CoreDoctorCopiedMsg{Generation: generation, Success: common.WriteClipboard(report)}
		}
	}
	return s, nil
}

func (s State) scrollDoctor(delta int) State {
	_, _, visible, _, lines := s.doctor.metrics(s.viewWidth, s.viewHeight)
	s.doctor.offset = min(max(0, s.doctor.offset+delta), max(0, len(lines)-visible))
	return s
}

func (s State) clickDoctor(msg messages.PageMouseClickMsg) (State, tea.Cmd) {
	popup, actionRow := s.doctor.layout(msg.Width, msg.Height)
	left, top, right, bottom := popup.Bounds()
	if msg.X < left || msg.X >= right || msg.Y < top || msg.Y >= bottom {
		return s.doctorKey("esc")
	}
	switch msg.Y - top - actionRow {
	case 0:
		return s.doctorKey("enter")
	case 1:
		return s.doctorKey("c")
	case 2:
		return s.doctorKey("esc")
	}
	return s, nil
}

func (d doctorState) metrics(width, height int) (panelW, innerW, visible int, probeLines, lines []string) {
	panelW = dialog.PanelWidth(width, 92)
	innerW = max(1, panelW-4)
	probeLines = strings.Split(ansi.Wrap(service.DoctorProbeURL, innerW, ""), "\n")
	if len(d.report.Checks) == 0 {
		lines = []string{i18n.T("doctor.running")}
	} else {
		lines = doctorTableRows(d.report, innerW)
	}
	viewportHeight := max(1, height-1)
	// Fixed rows: 2 borders + probe lines + 2 dividers + 3 action lines.
	visible = max(1, viewportHeight-len(probeLines)-7)
	return panelW, innerW, visible, probeLines, lines
}

func (d doctorState) layout(width, height int) (dialog.Dialog, int) {
	viewportHeight := max(1, height-1)
	panelW, innerW, visible, probeLines, lines := d.metrics(width, height)
	span := min(len(lines), visible)
	start := min(max(0, d.offset), len(lines)-span)

	t := theme.Current()
	probeStyle := lipgloss.NewStyle().Foreground(theme.Resolve(t.Info))
	divider := common.DimStyle().Render(strings.Repeat("─", innerW))
	actions := lipgloss.NewStyle().Foreground(theme.Resolve(t.Info))

	rows := make([]string, 0, len(probeLines)+span+6)
	for _, line := range probeLines {
		rows = append(rows, probeStyle.Render(line))
	}
	rows = append(rows, divider)
	rows = append(rows, lines[start:start+span]...)
	rows = append(rows, divider)

	actionRow := 1 + len(rows)
	probe := i18n.T("doctor.probe")
	if d.running {
		probe = i18n.T("doctor.running")
	}
	copyLabel := i18n.T("doctor.copy")
	if !common.ClipboardAvailable() {
		copyLabel = i18n.T("doctor.clipboard_unavailable")
	}
	if d.copyMessage != "" {
		copyLabel = i18n.T(d.copyMessage)
	}
	rows = append(rows,
		actions.Render("Enter · "+probe),
		actions.Render("C · "+copyLabel),
		actions.Render("Esc · "+i18n.T("core.inline.cancel")),
	)
	for i, line := range rows {
		rows[i] = ansi.Truncate(line, innerW, "…")
	}
	return dialog.Panel(i18n.T("core.action.doctor"), strings.Join(rows, "\n"), panelW, width, viewportHeight), actionRow
}

func doctorStatusStyle(status service.DoctorStatus, t theme.Theme) (string, lipgloss.Style) {
	label := i18n.T("doctor.status." + string(status))
	switch status {
	case service.DoctorStatusOK:
		return "✓ " + label, lipgloss.NewStyle().Foreground(theme.Resolve(t.Success)).Bold(true)
	case service.DoctorStatusWarn:
		return "! " + label, lipgloss.NewStyle().Foreground(theme.Resolve(t.Warning)).Bold(true)
	case service.DoctorStatusFail:
		return "✗ " + label, lipgloss.NewStyle().Foreground(theme.Resolve(t.Danger)).Bold(true)
	default:
		return label, common.MutedStyle()
	}
}

func doctorTableRows(report service.DoctorReport, width int) []string {
	t := theme.Current()
	headerStyle := lipgloss.NewStyle().Foreground(theme.Resolve(t.Primary)).Bold(true)
	mutedStyle := common.MutedStyle()

	colCheck := i18n.T("doctor.col_check")
	colStatus := i18n.T("doctor.col_status")
	colDetail := i18n.T("doctor.col_detail")

	nameW := common.DisplayWidth(colCheck)
	statusW := common.DisplayWidth(colStatus)
	for _, check := range report.Checks {
		nameW = max(nameW, common.DisplayWidth(i18n.T("doctor.check."+check.Name)))
		statusText, _ := doctorStatusStyle(check.Status, t)
		statusW = max(statusW, common.DisplayWidth(statusText))
	}
	nameW = min(nameW, max(8, width/3))
	prefixW := nameW + 2 + statusW + 2
	detailW := width - prefixW

	if detailW < 14 {
		compactNameW := max(1, width-statusW-2)
		var rows []string
		for _, check := range report.Checks {
			label := i18n.T("doctor.check." + check.Name)
			statusText, statusStyle := doctorStatusStyle(check.Status, t)
			head := common.PadString(ansi.Truncate(label, compactNameW, "…"), compactNameW) + "  " + statusStyle.Render(statusText)
			rows = append(rows, head)
			for _, line := range strings.Split(ansi.Wrap(check.Message, max(1, width-2), ""), "\n") {
				rows = append(rows, "  "+line)
			}
			if check.Hint != "" {
				for _, line := range strings.Split(ansi.Wrap("↳ "+check.Hint, max(1, width-2), ""), "\n") {
					rows = append(rows, "  "+mutedStyle.Render(line))
				}
			}
		}
		return rows
	}

	rows := []string{
		headerStyle.Render(
			common.PadString(ansi.Truncate(colCheck, nameW, "…"), nameW) + "  " +
				common.PadString(colStatus, statusW) + "  " +
				ansi.Truncate(colDetail, detailW, "…"),
		),
		common.DimStyle().Render(strings.Repeat("─", width)),
	}
	contIndent := strings.Repeat(" ", prefixW)
	for _, check := range report.Checks {
		label := i18n.T("doctor.check." + check.Name)
		statusText, statusStyle := doctorStatusStyle(check.Status, t)
		nameCell := common.PadString(ansi.Truncate(label, nameW, "…"), nameW)
		statusCell := statusStyle.Render(statusText) + strings.Repeat(" ", max(0, statusW-common.DisplayWidth(statusText)))
		msgLines := strings.Split(ansi.Wrap(check.Message, detailW, ""), "\n")
		for i, line := range msgLines {
			if i == 0 {
				rows = append(rows, nameCell+"  "+statusCell+"  "+line)
			} else {
				rows = append(rows, contIndent+line)
			}
		}
		if check.Hint != "" {
			for _, line := range strings.Split(ansi.Wrap("↳ "+check.Hint, detailW, ""), "\n") {
				rows = append(rows, contIndent+mutedStyle.Render(line))
			}
		}
	}
	return rows
}

func doctorReportText(report service.DoctorReport) string {
	nameW, statusW := 0, 0
	for _, check := range report.Checks {
		nameW = max(nameW, common.DisplayWidth(i18n.T("doctor.check."+check.Name)))
		statusW = max(statusW, common.DisplayWidth(i18n.T("doctor.status."+string(check.Status))))
	}
	indent := strings.Repeat(" ", nameW+2+statusW+2)
	var lines []string
	for _, check := range report.Checks {
		// Target fields can refer to private paths or credentials. Diagnostic
		// messages are selected by the service without copying raw responses.
		label := i18n.T("doctor.check." + check.Name)
		status := i18n.T("doctor.status." + string(check.Status))
		lines = append(lines, common.PadString(label, nameW)+"  "+common.PadString(status, statusW)+"  "+check.Message)
		if check.Hint != "" {
			lines = append(lines, indent+"↳ "+check.Hint)
		}
	}
	return strings.Join(lines, "\n")
}
