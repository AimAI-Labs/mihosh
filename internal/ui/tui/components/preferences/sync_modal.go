package preferences

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

type syncModalMode int

const (
	syncModeMenu syncModalMode = iota
	syncModeExportPath
	syncModeImportPath
	syncModePullRevision
	syncModePGConfig
	syncModeRestoreReport
)

const syncMenuItemCount = 6

// SyncModalState holds page-local state for Settings -> Backup & Cloud Sync modal.
type SyncModalState struct {
	Open         bool
	Mode         syncModalMode
	Cursor       int
	Busy         bool
	StatusText   string
	StatusErr    bool
	Report       []string
	ReportOffset int
	NoRedact     bool

	// Single-line path / revision input (export/import/pull)
	InputValue  string
	InputCursor int

	// PG config form (DSN + ProfileKey)
	PGField    int // 0 = DSN, 1 = ProfileKey
	DSNValue   string
	KeyValue   string
	FormCursor int
}

func (s State) syncService() *service.SyncService {
	if s.syncSvc != nil {
		return s.syncSvc
	}
	return service.NewSyncService()
}

// SetSyncService injects a custom SyncService (primarily for unit tests).
func (s State) SetSyncService(svc *service.SyncService) State {
	s.syncSvc = svc
	return s
}

// OpenSyncModal opens the Backup & Cloud Sync modal on the Mihosh settings tab.
func (s State) OpenSyncModal() State {
	if s.syncModal.Busy {
		s.syncModal.Open = true
		return s
	}
	s.syncModal = SyncModalState{
		Open: true,
		Mode: syncModeMenu,
	}
	return s
}

func (s State) handleSyncModalKey(msg tea.KeyMsg) (State, tea.Cmd) {
	if s.syncModal.Busy {
		if key.Matches(msg, common.Keys.Escape) {
			s.syncModal.Open = false
		}
		return s, nil
	}
	m := &s.syncModal

	switch m.Mode {
	case syncModeMenu:
		return s.handleSyncMenuKey(msg)
	case syncModeExportPath, syncModeImportPath:
		return s.handleSyncPathKey(msg)
	case syncModePullRevision:
		return s.handleSyncPullRevisionKey(msg)
	case syncModePGConfig:
		return s.handleSyncPGConfigKey(msg)
	case syncModeRestoreReport:
		switch {
		case key.Matches(msg, common.Keys.Escape, common.Keys.Enter), msg.String() == "q":
			m.Mode, m.Report, m.ReportOffset = syncModeMenu, nil, 0
		case key.Matches(msg, common.Keys.Up):
			return s.handleSyncModalScroll(true), nil
		case key.Matches(msg, common.Keys.Down):
			return s.handleSyncModalScroll(false), nil
		case key.Matches(msg, common.Keys.Home):
			m.ReportOffset = 0
		case key.Matches(msg, common.Keys.End):
			m.ReportOffset = max(0, len(m.Report)-1)
		}
	}
	return s, nil
}

func (s State) handleSyncMenuKey(msg tea.KeyMsg) (State, tea.Cmd) {
	m := &s.syncModal
	switch {
	case key.Matches(msg, common.Keys.Escape), msg.String() == "q":
		s.syncModal = SyncModalState{}
		return s, nil
	case key.Matches(msg, common.Keys.Up):
		if m.Cursor > 0 {
			m.Cursor--
		}
		return s, nil
	case key.Matches(msg, common.Keys.Down):
		if m.Cursor < syncMenuItemCount-1 {
			m.Cursor++
		}
		return s, nil
	case msg.String() == "r":
		m.NoRedact = !m.NoRedact
		return s, nil
	case key.Matches(msg, common.Keys.Enter):
		m.StatusText = ""
		m.StatusErr = false
		switch m.Cursor {
		case 0: // Export local archive
			defPath, _ := s.syncService().DefaultArchivePath()
			m.Mode = syncModeExportPath
			m.InputValue = defPath
			m.InputCursor = len([]rune(defPath))
			return s, nil
		case 1: // Import local archive
			m.Mode = syncModeImportPath
			m.InputValue = ""
			m.InputCursor = 0
			return s, nil
		case 2: // Cloud Push
			m.Busy = true
			m.StatusText = i18n.T("settings.sync.running_push")
			return s, runSyncPushCmd(s.syncService(), !m.NoRedact)
		case 3: // Cloud Pull (prompt optional revision)
			m.Mode = syncModePullRevision
			m.InputValue = ""
			m.InputCursor = 0
			return s, nil
		case 4: // PG Status
			m.Busy = true
			m.StatusText = i18n.T("settings.sync.running_status")
			return s, runSyncStatusCmd(s.syncService())
		case 5: // Configure PG DSN & Key
			m.Busy = true
			m.StatusText = ""
			svc := s.syncService()
			return s, func() tea.Msg {
				dsn, profileKey := svc.ResolveSettings("", "")
				return messages.SyncSettingsLoadedMsg{DSN: dsn, Key: profileKey}
			}
		}
	}
	return s, nil
}

func (s State) OpenSyncSettings(msg messages.SyncSettingsLoadedMsg) State {
	m := &s.syncModal
	m.Busy = false
	if m.Open {
		m.Mode, m.PGField = syncModePGConfig, 0
		m.DSNValue, m.KeyValue = msg.DSN, msg.Key
		m.FormCursor = utf8.RuneCountInString(msg.DSN)
	}
	return s
}

func (s State) handleSyncPathKey(msg tea.KeyMsg) (State, tea.Cmd) {
	m := &s.syncModal
	switch {
	case key.Matches(msg, common.Keys.Escape):
		m.Mode = syncModeMenu
		return s, nil
	case key.Matches(msg, common.Keys.Enter):
		p := strings.TrimSpace(m.InputValue)
		if m.Mode == syncModeImportPath && p == "" {
			m.StatusText = i18n.T("settings.sync.path_required")
			m.StatusErr = true
			return s, nil
		}
		m.Busy = true
		m.StatusErr = false
		if m.Mode == syncModeExportPath {
			m.StatusText = i18n.T("settings.sync.running_export")
			return s, runSyncExportCmd(s.syncService(), p, !m.NoRedact)
		}
		m.StatusText = i18n.T("settings.sync.running_import")
		return s, runSyncImportCmd(s.syncService(), p)
	default:
		editTextInput(&m.InputValue, &m.InputCursor, msg)
		return s, nil
	}
}

func (s State) handleSyncPullRevisionKey(msg tea.KeyMsg) (State, tea.Cmd) {
	m := &s.syncModal
	switch {
	case key.Matches(msg, common.Keys.Escape):
		m.Mode = syncModeMenu
		return s, nil
	case key.Matches(msg, common.Keys.Enter):
		raw := strings.TrimSpace(m.InputValue)
		var rev int64
		if raw != "" {
			parsed, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || parsed < 0 {
				m.StatusText = i18n.T("cli.sync.pull.err_revision")
				m.StatusErr = true
				return s, nil
			}
			rev = parsed
		}
		m.Busy = true
		m.StatusErr = false
		m.StatusText = i18n.T("settings.sync.running_pull")
		return s, runSyncPullCmd(s.syncService(), rev)
	default:
		editTextInput(&m.InputValue, &m.InputCursor, msg)
		return s, nil
	}
}

func (s State) handleSyncPGConfigKey(msg tea.KeyMsg) (State, tea.Cmd) {
	m := &s.syncModal
	switch {
	case key.Matches(msg, common.Keys.Escape):
		m.Mode = syncModeMenu
		m.DSNValue = ""
		return s, nil
	case msg.String() == "tab", msg.String() == "shift+tab", msg.Type == tea.KeyUp, msg.Type == tea.KeyDown:
		if m.PGField == 0 {
			m.PGField = 1
			m.FormCursor = len([]rune(m.KeyValue))
		} else {
			m.PGField = 0
			m.FormCursor = len([]rune(m.DSNValue))
		}
		return s, nil
	case key.Matches(msg, common.Keys.Enter):
		m.Busy = true
		m.StatusText = ""
		m.StatusErr = false
		svc, dsn, profileKey := s.syncService(), m.DSNValue, m.KeyValue
		return s, func() tea.Msg {
			if err := svc.SaveSettings(dsn, profileKey); err != nil {
				return messages.SyncDoneMsg{Action: "configure", Err: err}
			}
			return syncDoneWithConfig("configure", i18n.T("settings.sync.saved_pg"), false)
		}
	default:
		if m.PGField == 0 {
			editTextInput(&m.DSNValue, &m.FormCursor, msg)
		} else {
			editTextInput(&m.KeyValue, &m.FormCursor, msg)
		}
		return s, nil
	}
}

func editTextInput(val *string, cursor *int, msg tea.KeyMsg) {
	runes := []rune(*val)
	if *cursor < 0 {
		*cursor = 0
	}
	if *cursor > len(runes) {
		*cursor = len(runes)
	}
	switch {
	case msg.String() == "left":
		if *cursor > 0 {
			*cursor--
		}
	case msg.String() == "right":
		if *cursor < len(runes) {
			*cursor++
		}
	case key.Matches(msg, common.Keys.Home):
		*cursor = 0
	case key.Matches(msg, common.Keys.End):
		*cursor = len(runes)
	case key.Matches(msg, common.Keys.Backspace):
		if *cursor > 0 {
			*val = string(append(runes[:*cursor-1], runes[*cursor:]...))
			*cursor--
		}
	case key.Matches(msg, common.Keys.Delete):
		if *cursor < len(runes) {
			*val = string(append(runes[:*cursor], runes[*cursor+1:]...))
		}
	default:
		if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
			var in []rune
			if msg.Type == tea.KeySpace {
				in = []rune{' '}
			} else if len(msg.Runes) > 0 {
				in = msg.Runes
			} else {
				in = []rune(msg.String())
			}
			next := make([]rune, 0, len(runes)+len(in))
			next = append(next, runes[:*cursor]...)
			next = append(next, in...)
			next = append(next, runes[*cursor:]...)
			*val = string(next)
			*cursor += len(in)
		}
	}
}

func (s State) handleSyncModalScroll(up bool) State {
	if s.syncModal.Busy {
		return s
	}
	if s.syncModal.Mode == syncModeRestoreReport {
		delta := 1
		if up {
			delta = -1
		}
		s.syncModal.ReportOffset = max(0, min(len(s.syncModal.Report)-1, s.syncModal.ReportOffset+delta))
		return s
	}
	if s.syncModal.Mode != syncModeMenu {
		return s
	}
	if up && s.syncModal.Cursor > 0 {
		s.syncModal.Cursor--
	} else if !up && s.syncModal.Cursor < syncMenuItemCount-1 {
		s.syncModal.Cursor++
	}
	return s
}

func (s State) handleSyncModalClick(pageX, pageY, pageWidth, pageHeight int) (State, tea.Cmd) {
	modal := buildSyncModal(s.ToPageState(s.Config), pageWidth, pageHeight)
	if modal.ClickOutside(pageX, pageY) {
		if s.syncModal.Busy {
			return s, nil
		}
		s.syncModal = SyncModalState{}
		return s, nil
	}
	if key, ok := modal.HitHint(pageX, pageY); ok {
		return s.handleSyncModalKey(key)
	}
	x, y, inside := modal.Dialog.ContentCoords(pageX, pageY)
	if !inside || x < 0 || x >= modal.InnerWidth || s.syncModal.Busy {
		return s, nil
	}
	row := y - modal.bodyTop
	m := &s.syncModal
	switch m.Mode {
	case syncModeMenu:
		if row >= 0 && row < modal.menuCount {
			m.Cursor = modal.menuStart + row
			return s.handleSyncModalKey(tea.KeyMsg{Type: tea.KeyEnter})
		}
	case syncModeExportPath, syncModeImportPath, syncModePullRevision:
		if row == 1 {
			m.InputCursor = modalInputCursor(m.InputValue, x-1, m.InputCursor, modal.InnerWidth)
		}
	case syncModePGConfig:
		if row >= 0 && row < 4 {
			field := row / 2
			value := maskedSyncDSN(m.DSNValue)
			if field == 1 {
				value = m.KeyValue
			}
			cursor := -1
			if field == m.PGField {
				cursor = m.FormCursor
			}
			m.PGField, m.FormCursor = field, len([]rune(value))
			if row%2 == 1 {
				m.FormCursor = modalInputCursor(value, x-1, cursor, modal.InnerWidth)
			}
		}
	}
	return s, nil
}

func maskedSyncDSN(value string) string {
	return strings.Repeat("*", utf8.RuneCountInString(value))
}

func modalInputCursor(value string, column, current, width int) int {
	runes := []rune(value)
	start := 0
	if current >= 0 {
		current = min(current, len(runes))
		start = modalInputStart(runes, current, modalInputWidth(width))
	}
	for i := start; i < len(runes); i++ {
		if i == current {
			column--
		}
		column -= common.DisplayWidth(string(runes[i]))
		if column < 0 {
			return i
		}
	}
	return len(runes)
}

// CompleteSync applies the async completion of a backup/sync action.
func (s State) CompleteSync(msg messages.SyncDoneMsg) State {
	if msg.Config != nil {
		s.Config = msg.Config
	}
	s.syncModal.Busy = false
	if !s.syncModal.Open {
		s.syncModal = SyncModalState{}
		return s
	}
	if msg.Action != "configure" || msg.Err == nil {
		s.syncModal.Mode = syncModeMenu
		s.syncModal.DSNValue = ""
	}
	if msg.Err != nil {
		s.syncModal.StatusText = msg.Err.Error()
		s.syncModal.StatusErr = true
	} else {
		s.syncModal.StatusText = msg.Summary
		s.syncModal.StatusErr = false
		if len(msg.RestoreDetails) > 0 {
			s.syncModal.Mode = syncModeRestoreReport
			s.syncModal.Report, s.syncModal.ReportOffset = msg.RestoreDetails, 0
		}
	}
	return s
}

func syncDoneWithConfig(action, summary string, restored bool) messages.SyncDoneMsg {
	cfg, _ := service.Load()
	done := messages.SyncDoneMsg{Action: action, Summary: summary, Config: cfg}
	if restored {
		if chains, err := service.ReadChainEdits(); err == nil {
			done.Chains = &chains
		}
	}
	return done
}

func runSyncExportCmd(svc *service.SyncService, targetPath string, redact bool) tea.Cmd {
	return func() tea.Msg {
		res, err := svc.ExportArchive(targetPath, redact)
		if err != nil {
			return messages.SyncDoneMsg{Action: "export", Err: err}
		}
		summary := i18n.Tf("settings.sync.export_done", res.Path, res.SubsCount, res.RedactedCount)
		return messages.SyncDoneMsg{Action: "export", Summary: summary}
	}
}

func runSyncImportCmd(svc *service.SyncService, sourcePath string) tea.Cmd {
	return func() tea.Msg {
		res, err := svc.ImportArchive(sourcePath)
		if err != nil {
			return messages.SyncDoneMsg{Action: "import", Err: err}
		}
		summary := i18n.Tf("settings.sync.import_done", res.SubsCount, res.PreservedSecrets)
		done := syncDoneWithConfig("import", summary, true)
		done.RestoreDetails = res.DetailLines()
		return done
	}
}

func runSyncPushCmd(svc *service.SyncService, redact bool) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res, err := svc.Push(ctx, "", "", redact)
		if err != nil {
			return messages.SyncDoneMsg{Action: "push", Err: err}
		}
		summary := i18n.Tf("settings.sync.push_done", res.ProfileKey, res.SubsCount, res.RedactedCount)
		return syncDoneWithConfig("push", summary, false)
	}
}

func runSyncPullCmd(svc *service.SyncService, revision int64) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res, err := svc.PullRevision(ctx, "", "", revision)
		if err != nil {
			return messages.SyncDoneMsg{Action: "pull", Err: err}
		}
		summary := i18n.Tf("settings.sync.pull_done", res.ProfileKey, res.SubsCount, res.PreservedSecrets)
		done := syncDoneWithConfig("pull", summary, true)
		done.RestoreDetails = res.DetailLines()
		return done
	}
}

func runSyncStatusCmd(svc *service.SyncService) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res, err := svc.Status(ctx, "", "")
		if err != nil {
			return messages.SyncDoneMsg{Action: "status", Err: err}
		}
		var summary string
		if res.State == "remote_empty" {
			summary = i18n.Tf("settings.sync.status_empty", res.ProfileKey)
		} else {
			summary = fmt.Sprintf("%s: %s (%s @ %s)",
				res.ProfileKey, res.State, res.RemoteDevice, res.RemoteUpdated.Local().Format("2006-01-02 15:04"))
		}
		return messages.SyncDoneMsg{Action: "status", Summary: summary}
	}
}

func formatSyncSummaryLine(cfg *service.Config, maxW int) string {
	dsn := ""
	key := "default"
	last := ""
	if cfg != nil {
		dsn = service.RedactDSN(cfg.Sync.DSN)
		if strings.TrimSpace(cfg.Sync.ProfileKey) != "" {
			key = cfg.Sync.ProfileKey
		}
		last = cfg.Sync.LastSyncAt
	}
	if dsn == "" {
		dsn = i18n.T("settings.sync.pg_unconfigured")
	}
	line := i18n.Tf("settings.sync.pg_summary", key, dsn)
	if last != "" {
		line += " · " + last
	}
	return common.TruncateDisplay(line, maxW)
}
