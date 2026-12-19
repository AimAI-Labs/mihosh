package logs

import (
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
)

func (s State) exportFilteredLogsCmd() tea.Cmd {
	allLogs := s.Logs()
	entries := make([]model.LogEntry, 0, len(s.filteredLogIndices))
	for _, idx := range s.filteredLogIndices {
		if idx >= 0 && idx < len(allLogs) {
			entries = append(entries, allLogs[idx])
		}
	}
	return func() tea.Msg {
		if len(entries) == 0 {
			return messages.NoticeMsg{Text: i18n.T("logs.export.empty"), Level: messages.NoticeInfo}
		}
		path, err := service.ExportLogs(entries, time.Now())
		if err != nil {
			return messages.NoticeMsg{Text: i18n.Tf("logs.export.failed", err.Error()), Level: messages.NoticeError}
		}
		return messages.NoticeMsg{Text: i18n.Tf("logs.export.success", len(entries), path), Level: messages.NoticeSuccess}
	}
}

// ExportLogsToDir delegates to service.ExportLogsToDir so TUI stays decoupled from infrastructure.
func ExportLogsToDir(dir string, entries []model.LogEntry, now time.Time) (string, error) {
	return service.ExportLogsToDir(dir, entries, now)
}
