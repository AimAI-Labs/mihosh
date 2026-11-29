package notice

import (
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const Height = 1
const historyLimit = 32

type HistoryEntry struct {
	Time    time.Time
	Message messages.NoticeMsg
}

// State owns the global notice and the lifetime of its details dialog.
type State struct {
	Message     messages.NoticeMsg
	ID          uint64
	DetailsOpen bool
	history     []HistoryEntry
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
	msg.Text = line(msg.Text, 513)
	msg.Detail = ""
	if msg.Text == "" || (len(s.history) != 0 && s.history[len(s.history)-1].Message == msg) {
		return
	}
	start := max(0, len(s.history)-historyLimit+1)
	next := make([]HistoryEntry, len(s.history)-start+1)
	copy(next, s.history[start:])
	next[len(next)-1] = HistoryEntry{Time: time.Now(), Message: msg}
	s.history = next
}

func (s State) HistoryLen() int { return len(s.history) }

// HistoryAt returns entries in reverse chronological order.
func (s State) HistoryAt(index int) HistoryEntry {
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
