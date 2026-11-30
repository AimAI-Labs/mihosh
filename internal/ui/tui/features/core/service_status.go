package core

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

var systemdStyle = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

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

func (s State) copyServiceStatus() tea.Cmd {
	output := ansi.Strip(s.serviceStatusOutput())
	return func() tea.Msg {
		if common.WriteClipboard(output) {
			return messages.NoticeMsg{Text: i18n.T("core.service.status_copied"), Level: messages.NoticeSuccess}
		}
		return messages.NoticeMsg{Text: i18n.T("core.service.status_copy_error"), Level: messages.NoticeWarning}
	}
}
