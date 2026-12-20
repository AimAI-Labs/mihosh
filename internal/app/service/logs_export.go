package service

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/fsutil"
)

// ExportLogs exports log entries atomically to <configDir>/exports/mihosh-logs-<ts>.log (0600).
func ExportLogs(entries []model.LogEntry, now time.Time) (string, error) {
	root, err := config.GetConfigDir()
	if err != nil {
		return "", err
	}
	return ExportLogsToDir(filepath.Join(root, "exports"), entries, now)
}

// ExportLogsToDir writes filtered log entries atomically with owner-only permissions (0600).
// Log entries contain runtime routing events only and never include controller secrets.
func ExportLogsToDir(dir string, entries []model.LogEntry, now time.Time) (string, error) {
	name := fmt.Sprintf("mihosh-logs-%s.log", now.Format("20060102-150405"))
	return ExportLogsToFile(filepath.Join(dir, name), entries)
}

// ExportLogsToFile writes log entries atomically to an explicit file path with 0600 permissions.
func ExportLogsToFile(path string, entries []model.LogEntry) (string, error) {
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
	if err := fsutil.WriteFileAtomic(path, []byte(b.String()), fsutil.WriteOptions{
		Perm:      0600,
		DirPerm:   0700,
		EnsureDir: true,
	}); err != nil {
		return "", err
	}
	return path, nil
}
