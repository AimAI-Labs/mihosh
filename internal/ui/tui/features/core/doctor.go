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
	return s, func() tea.Msg {
		return messages.CoreDoctorResultMsg{Generation: generation, Report: svc.Diagnose(ctx, probe)}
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
	width := doctorWidth(s.viewWidth)
	visible := doctorVisibleRows(s.viewHeight)
	lines := strings.Split(ansi.Wrap(doctorReportText(s.doctor.report), width, ""), "\n")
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

func doctorWidth(width int) int { return max(1, min(78, width-2)) }

func doctorVisibleRows(height int) int { return max(0, height-12) }

func (d doctorState) layout(width, height int) (dialog.Dialog, int) {
	inner := doctorWidth(width)
	body := doctorReportText(d.report)
	if len(d.report.Checks) == 0 {
		body = i18n.T("doctor.running")
	}
	lines := strings.Split(ansi.Wrap(body, inner, ""), "\n")
	span := min(len(lines), doctorVisibleRows(height))
	start := min(d.offset, len(lines)-span)

	t := theme.Current()
	title := lipgloss.NewStyle().Bold(true).Foreground(theme.Resolve(t.Primary)).Render(i18n.T("core.action.doctor"))
	actions := lipgloss.NewStyle().Foreground(theme.Resolve(t.Info))
	rows := []string{title}
	rows = append(rows, strings.Split(ansi.Wrap(service.DoctorProbeURL, inner, ""), "\n")...)
	rows = append(rows, lines[start:start+span]...)
	actionRow := len(rows) + 1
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
	rows = append(rows, actions.Render("Enter · "+probe), actions.Render("C · "+copyLabel), actions.Render("Esc · "+i18n.T("core.inline.cancel")))
	for i, line := range rows {
		rows[i] = ansi.Truncate(line, inner, "…")
	}
	box := lipgloss.NewStyle().Border(theme.Frame()).BorderForeground(theme.Resolve(t.Primary)).
		Width(inner).Render(strings.Join(rows, "\n"))
	return dialog.New(box, width, max(1, height-1)).Clipped(), actionRow
}

func doctorReportText(report service.DoctorReport) string {
	var lines []string
	for _, check := range report.Checks {
		// Target fields can refer to private paths or credentials. Diagnostic
		// messages are selected by the service without copying raw responses.
		label := i18n.T("doctor.check." + check.Name)
		lines = append(lines, label+" · "+i18n.T("doctor.status."+string(check.Status))+" · "+check.Message)
		if check.Hint != "" {
			lines = append(lines, "  "+check.Hint)
		}
	}
	return strings.Join(lines, "\n")
}
