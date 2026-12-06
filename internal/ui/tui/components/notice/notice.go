package notice

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const Height = 1
const historyTextBytes = 1024

var historyURL = regexp.MustCompile(`[[:alpha:]][[:alnum:]+.-]*://[^\s"'<>]+`)
var historyCredential = regexp.MustCompile(`(?i)(\b(?:authorization|password|passwd|secret|token|api[_-]?key)\s*[:=]\s*)(?:bearer\s+)?("[^"]*"|'[^']*'|[^\s,;]+)`)

// State owns the global notice and the lifetime of its details dialog.
type State struct {
	Message     messages.NoticeMsg
	ID          uint64
	DetailsOpen bool
	history     []service.NoticeHistoryEntry
	store       *service.NoticeHistory
}

func (s *State) OpenHistory() (func() error, error) {
	store, history, err := service.OpenNoticeHistory()
	if err != nil {
		return nil, err
	}
	s.store = store
	s.history = history
	return store.Close, nil
}

func (s *State) Publish(msg messages.NoticeMsg) {
	s.Record(msg)
	if msg.Level == messages.NoticeError && msg.Detail == "" {
		msg.Detail = msg.Text
	}
	if strings.TrimSpace(msg.Text) == "" || s.Message == msg || (s.Message.Text != "" && s.Message.Level > msg.Level) {
		return
	}
	s.ID++
	s.Message = msg
	s.DetailsOpen = false
}

// Record saves a display summary, including notices suppressed by priority.
func (s *State) Record(msg messages.NoticeMsg) {
	text := strings.Join(strings.Fields(ansi.Strip(msg.Text)), " ")
	if text == "" {
		return
	}
	if msg.Level == messages.NoticeError {
		// Error text can contain an arbitrary response body.
		text = i18n.T("status.err.history_summary")
	}
	text = historyURL.ReplaceAllString(text, "[URL]")
	text = historyCredential.ReplaceAllString(text, "${1}[redacted]")
	text = ansi.Truncate(text, 512, "…")
	if len(text) > historyTextBytes {
		end := historyTextBytes - len("…")
		for !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end] + "…"
	}
	start := max(0, len(s.history)-service.NoticeHistoryLimit+1)
	next := make([]service.NoticeHistoryEntry, len(s.history)-start+1)
	copy(next, s.history[start:])
	entry := service.NoticeHistoryEntry{Time: time.Now(), Text: text, Level: uint8(msg.Level)}
	next[len(next)-1] = entry
	s.history = next
	if s.store != nil {
		s.store.Append(entry)
	}
}

func (s State) HistoryLen() int { return len(s.history) }

// HistoryAt returns entries in reverse chronological order.
func (s State) HistoryAt(index int) service.NoticeHistoryEntry {
	return s.history[len(s.history)-1-index]
}

func (s *State) Clear() {
	s.Message = messages.NoticeMsg{}
	s.DetailsOpen = false
}

func (s State) ExpiryCmd() tea.Cmd {
	if s.Message.Text == "" || s.Message.Level == messages.NoticeError {
		return nil
	}
	duration := 3 * time.Second
	if s.Message.Level == messages.NoticeWarning {
		duration = 5 * time.Second
	}
	id := s.ID
	return tea.Tick(duration, func(time.Time) tea.Msg {
		return messages.NoticeExpiredMsg{ID: id}
	})
}

func (s *State) Expire(id uint64) {
	if s.ID == id && s.Message.Level != messages.NoticeError {
		s.Clear()
	}
}

func (s *State) OpenDetails(x, width int) {
	if s.Message.Detail != "" && HitText(s.Message.Text, x, width) {
		s.DetailsOpen = true
	}
}

func HitText(text string, x, width int) bool {
	return x >= 1 && x < 1+lipgloss.Width(line(text, width))
}

func line(text string, width int) string {
	return ansi.Truncate(strings.Join(strings.Fields(ansi.Strip(text)), " "), max(0, width-1), "…")
}

func Render(msg messages.NoticeMsg, width int) string {
	palette := theme.Current()
	color := palette.Info
	switch msg.Level {
	case messages.NoticeSuccess:
		color = palette.Success
	case messages.NoticeWarning:
		color = palette.Warning
	case messages.NoticeError:
		color = palette.Danger
	}
	return " " + lipgloss.NewStyle().Foreground(theme.Resolve(color)).Render(line(msg.Text, width))
}
