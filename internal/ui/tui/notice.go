package tui

import (
	"errors"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
)

func (m *Model) OpenNoticeHistory() (func() error, error) {
	return m.notice.OpenHistory()
}

func (m *Model) publishNotice(text string, level messages.NoticeLevel) {
	m.notice.Publish(messages.NoticeMsg{Text: text, Level: level})
}

func (m *Model) publishError(err error) {
	if err != nil {
		m.notice.Publish(errorNotice(err))
	}
}

func errorNotice(err error) messages.NoticeMsg {
	detail := err.Error()
	text := detail
	switch {
	case strings.Contains(detail, "context dead"):
		text = i18n.T("status.err.timeout_node")
	case strings.Contains(detail, "connection refused"):
		text = i18n.T("status.err.refused")
	case strings.Contains(detail, "timeout"):
		text = i18n.T("status.err.timeout")
	}
	return messages.NoticeMsg{Text: text, Level: messages.NoticeError, Detail: detail}
}

func (m *Model) clearErrorNotice() {
	if m.notice.Message.Level == messages.NoticeError {
		m.notice.Clear()
	}
}

func (m Model) visibleNotice() messages.NoticeMsg {
	if m.notice.Message.Text != "" {
		return m.notice.Message
	}
	if !m.nodesState.Testing {
		if m.currentPage == layout.PageNodes {
			if notice := m.nodesState.TestResultsNotice(); notice.Text != "" {
				return notice
			}
		}
		return m.streamNotice()
	}
	return m.nodeTestingNotice()
}

func (m Model) streamNotice() messages.NoticeMsg {
	stream := service.WSTraffic
	switch m.currentPage {
	case layout.PageConnections:
		if m.wsFailures[service.WSConnections] != nil {
			stream = service.WSConnections
		}
	case layout.PageLogs:
		if !m.usesProcessLogs() && m.wsFailures[service.WSLogs] != nil {
			stream = service.WSLogs
		}
	}
	if stream == service.WSTraffic && m.wsFailures[stream] == nil {
		stream = service.WSMemory
	}
	err := m.wsFailures[stream]
	if err == nil {
		return messages.NoticeMsg{}
	}
	name := [...]string{"ws.memory", "ws.traffic", "ws.connections", "ws.logs"}[stream]
	message := "ws.disconnected"
	switch {
	case errors.Is(err, service.ErrResponseTooLarge):
		message = "ws.response_too_large"
	case errors.Is(err, service.ErrStreamStalled):
		message = "ws.stalled"
	}
	return messages.NoticeMsg{Text: i18n.Tf(message, i18n.T(name)), Level: messages.NoticeWarning}
}

func (m Model) nodeTestingNotice() messages.NoticeMsg {
	text := i18n.T("status.testing")
	if target := strings.TrimSpace(m.nodesState.TestingTarget); target != "" {
		text += ": " + target
	}
	return messages.NoticeMsg{Text: text, Level: messages.NoticeInfo}
}
