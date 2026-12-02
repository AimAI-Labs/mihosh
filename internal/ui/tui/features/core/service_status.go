package core

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var systemdStyle = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

type serviceStatusViewport struct {
	common.TextViewport
	top int
}

type serviceStatusSelection struct {
	text         string
	anchor, span [2]int
	dragging     bool
}

// Keep systemctl's rendition codes while dropping other terminal controls.
func cleanServiceStatus(output string) string {
	var text strings.Builder
	var state byte
	for len(output) > 0 {
		seq, width, n, next := ansi.DecodeSequence(output, state, nil)
		if n == 0 {
			break
		}
		r, size := utf8.DecodeRuneInString(seq)
		switch {
		case width > 0 || r >= 0xa0 && size > 1, seq == "\t", seq == "\n",
			strings.HasPrefix(seq, "\x1b[") && systemdStyle.MatchString(seq):
			text.WriteString(seq)
		}
		output, state = output[n:], next
	}
	return text.String()
}

func serviceStatusLines(output string, width int) []string {
	rows := strings.Split(wrap(strings.ReplaceAll(output, "\t", "    "), width), "\n")
	var style string
	for i, row := range rows {
		rows[i] = style + row
		for _, code := range systemdStyle.FindAllString(row, -1) {
			if code == ansi.ResetStyle || code == "\x1b[0m" {
				style = ""
			} else {
				style += code
			}
		}
		if style != "" {
			rows[i] += ansi.ResetStyle
		}
	}
	return rows
}

func (s State) serviceStatusOutput() string {
	if s.serviceLog.Unit == s.Status.ServiceUnit {
		return s.serviceLog.Output
	}
	return ""
}

func (s State) selectableServiceStatus(lines, visible []string, width, start, maxScroll int) common.TextViewport {
	plain := make([]string, len(lines))
	for i, line := range lines {
		plain[i] = ansi.Strip(line)
	}
	viewport := common.TextViewport{Text: strings.Join(plain, "\n"), Width: width, MaxScroll: maxScroll}
	var span [2]int
	if s.serviceSelection.text == viewport.Text {
		span = s.serviceSelection.span
	}
	offset := 0
	for _, line := range plain[:start] {
		offset += len(line) + 1
	}
	style := lipgloss.NewStyle().Reverse(true)
	for i, line := range plain[start : start+len(visible)] {
		row := common.TextRow{Text: line, Visible: line, Offset: offset}
		viewport.Rows = append(viewport.Rows, row)
		visible[i] = row.Highlight(visible[i], span, style)
		offset += len(line) + 1
	}
	return viewport
}

func (s State) dragServiceStatus(msg messages.PageMouseDragMsg) (State, tea.Cmd) {
	selection := &s.serviceSelection
	if !selection.dragging {
		return s, nil
	}
	if s.tab != 4 || s.doctor.open || s.Editing || s.editor.IsEditing() {
		s.serviceSelection = serviceStatusSelection{}
		return s, nil
	}
	if msg.Width > 0 && msg.Height > 0 {
		height := max(1, msg.Height-footerHeight)
		page := s.layout(msg.Width, height)
		viewport := page.serviceStatus
		if viewport.Text != selection.text {
			s.serviceSelection = serviceStatusSelection{}
			return s, nil
		}
		if msg.Y >= 0 && msg.Y < height {
			row := msg.Y + s.viewportOffset(page, height) - viewport.top
			if start, end, ok := viewport.CellAt(msg.X-2, row); ok {
				selection.span = [2]int{}
				if [2]int{start, end} != selection.anchor {
					selection.span = [2]int{min(start, selection.anchor[0]), max(end, selection.anchor[1])}
				}
			}
		}
	}
	if !msg.Release {
		return s, nil
	}
	selection.dragging = false
	text := selection.text[selection.span[0]:selection.span[1]]
	if strings.TrimSpace(text) == "" {
		s.serviceSelection = serviceStatusSelection{}
		return s, nil
	}
	return s, copyServiceStatus(text)
}

func copyServiceStatus(output string) tea.Cmd {
	return func() tea.Msg {
		if common.WriteClipboard(output) {
			return messages.NoticeMsg{Text: i18n.T("core.service.status_copied"), Level: messages.NoticeSuccess}
		}
		return messages.NoticeMsg{Text: i18n.T("core.service.status_copy_error"), Level: messages.NoticeWarning}
	}
}
