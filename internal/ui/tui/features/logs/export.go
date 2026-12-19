package logs

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/fsutil"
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
		root, err := config.GetConfigDir()
		if err != nil {
			return messages.NoticeMsg{Text: i18n.Tf("logs.export.failed", err.Error()), Level: messages.NoticeError}
		}
		path, err := ExportLogsToDir(filepath.Join(root, "exports"), entries, time.Now())
		if err != nil {
			return messages.NoticeMsg{Text: i18n.Tf("logs.export.failed", err.Error()), Level: messages.NoticeError}
		}
		return messages.NoticeMsg{Text: i18n.Tf("logs.export.success", len(entries), path), Level: messages.NoticeSuccess}
	}
}

// ExportLogsToDir writes filtered log entries atomically with owner-only permissions (0600).
// Log entries contain runtime routing events only and never include controller secrets.
func ExportLogsToDir(dir string, entries []model.LogEntry, now time.Time) (string, error) {
	var b strings.Builder
	for _, entry := range entries {
		ts := entry.Timestamp.Format(time.RFC3339)
		level := strings.ToUpper(strings.TrimSpace(entry.Type))
		if level == "" {
			level = "INFO"
		}
		payload := strings.ReplaceAll(entry.Payload, "\r\n", "\n")
		payload = strings.ReplaceAll(payload, "\n", "\\n")
		fmt.Fprintf(&b, "%s [%s] %s\n", ts, level, payload)
	}
	name := fmt.Sprintf("mihosh-logs-%s.log", now.Format("20060102-150405"))
	path := filepath.Join(dir, name)
	if err := fsutil.WriteFileAtomic(path, []byte(b.String()), fsutil.WriteOptions{
		Perm:      0600,
		DirPerm:   0700,
		EnsureDir: true,
	}); err != nil {
		return "", err
	}
	return path, nil
}
