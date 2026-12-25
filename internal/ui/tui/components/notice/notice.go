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
const historyDetailBytes = 8192

var historyURL = regexp.MustCompile(`[[:alpha:]][[:alnum:]+.-]*://[^\s"'<>]+`)
var historyCredential = regexp.MustCompile(`(?i)(\b(?:authorization|password|passwd|secret|token|api[_-]?key)\s*[:=]\s*)(?:bearer\s+)?("[^"]*"|'[^']*'|[^\s,;]+)`)

// DetailItem holds content and view state for the notice detail modal.
type DetailItem struct {
	Time        time.Time
	Level       messages.NoticeLevel
	Summary     string
	Body        string
	FromHistory bool
	Scroll      int
	Copied      bool
}

// CopyText returns the plain text written to the clipboard from the detail modal.
func (d DetailItem) CopyText() string {
	if d.Summary != "" && d.Body != "" && d.Summary != d.Body && !strings.Contains(d.Body, d.Summary) {
		return d.Summary + "\n\n" + d.Body
	}
	if d.Body != "" {
		return d.Body
	}
	return d.Summary
}

type historyRecord struct {
	entry  service.NoticeHistoryEntry
	detail string // session-only full detail; never persisted to disk
}

// State owns the global notice and the lifetime of its details dialog.
type State struct {
	Message     messages.NoticeMsg
	PublishedAt time.Time
	ID          uint64
	DetailsOpen bool
	Detail      DetailItem
	history     []historyRecord
	store       *service.NoticeHistory
}

func (s *State) OpenHistory() (func() error, error) {
	store, history, err := service.OpenNoticeHistory()
	if err != nil {
		return nil, err
	}
	s.store = store
	s.history = make([]historyRecord, len(history))
	for i, entry := range history {
		s.history[i] = historyRecord{entry: entry}
	}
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
	s.PublishedAt = time.Now()
	if !s.Detail.FromHistory {
		s.DetailsOpen = false
		s.Detail = DetailItem{}
	}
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
	text = truncateUTF8Bytes(text, historyTextBytes)

	sessionDetail := strings.TrimSpace(ansi.Strip(msg.Detail))
	if sessionDetail == "" {
		sessionDetail = strings.TrimSpace(ansi.Strip(msg.Text))
	}
	sessionDetail = strings.ReplaceAll(sessionDetail, "\r\n", "\n")
	sessionDetail = strings.ReplaceAll(sessionDetail, "\r", "\n")
	sessionDetail = truncateUTF8Bytes(sessionDetail, historyDetailBytes)
	if sessionDetail == text {
		sessionDetail = ""
	}

	start := max(0, len(s.history)-service.NoticeHistoryLimit+1)
	next := make([]historyRecord, len(s.history)-start+1)
	copy(next, s.history[start:])
	entry := service.NoticeHistoryEntry{Time: time.Now(), Text: text, Level: uint8(msg.Level)}
	next[len(next)-1] = historyRecord{entry: entry, detail: sessionDetail}
	s.history = next
	if s.store != nil {
		s.store.Append(entry)
	}
}

func truncateUTF8Bytes(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	end := max(0, maxBytes-len("…"))
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + "…"
}

func (s State) HistoryLen() int { return len(s.history) }

// HistoryAt returns entries in reverse chronological order.
func (s State) HistoryAt(index int) service.NoticeHistoryEntry {
	return s.history[len(s.history)-1-index].entry
}

// HistoryDetailAt returns detail modal content for a history entry in reverse chronological order.
func (s State) HistoryDetailAt(index int) (DetailItem, bool) {
	if index < 0 || index >= len(s.history) {
		return DetailItem{}, false
	}
	rec := s.history[len(s.history)-1-index]
	summary := rec.entry.Text
	body := rec.detail
	if body == "" {
		body = summary
		summary = ""
	} else if summary == body || summary == i18n.T("status.err.history_summary") {
		summary = ""
	}
	return DetailItem{
		Time:        rec.entry.Time,
		Level:       messages.NoticeLevel(rec.entry.Level),
		Summary:     summary,
		Body:        body,
		FromHistory: true,
	}, true
}

func detailFromNotice(msg messages.NoticeMsg, at time.Time, fromHistory bool) DetailItem {
	summary := strings.TrimSpace(ansi.Strip(msg.Text))
	body := strings.TrimSpace(ansi.Strip(msg.Detail))
	if body == "" {
		body = summary
		summary = ""
	} else if summary == body {
		summary = ""
	}
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	return DetailItem{
		Time:        at,
		Level:       msg.Level,
		Summary:     summary,
		Body:        body,
		FromHistory: fromHistory,
	}
}

func (s *State) Clear() {
	s.Message = messages.NoticeMsg{}
	s.PublishedAt = time.Time{}
	if !s.Detail.FromHistory {
		s.DetailsOpen = false
		s.Detail = DetailItem{}
	}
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
		if s.DetailsOpen && !s.Detail.FromHistory {
			return
		}
		s.Clear()
	}
}

func (s *State) OpenDetails(x, width int) {
	if strings.TrimSpace(s.Message.Text) != "" && HitText(s.Message.Text, x, width) {
		s.Detail = detailFromNotice(s.Message, s.PublishedAt, false)
		s.DetailsOpen = true
	}
}

func (s *State) OpenTransientDetails(msg messages.NoticeMsg, x, width int) bool {
	if strings.TrimSpace(msg.Text) != "" && HitText(msg.Text, x, width) {
		s.Detail = detailFromNotice(msg, time.Now(), true)
		s.DetailsOpen = true
		return true
	}
	return false
}

func (s *State) OpenHistoryDetails(index int) bool {
	item, ok := s.HistoryDetailAt(index)
	if !ok {
		return false
	}
	s.Detail = item
	s.DetailsOpen = true
	return true
}

func (s *State) CloseDetails() {
	if !s.DetailsOpen {
		return
	}
	fromHistory := s.Detail.FromHistory
	s.DetailsOpen = false
	s.Detail = DetailItem{}
	if !fromHistory {
		s.Message = messages.NoticeMsg{}
		s.PublishedAt = time.Time{}
	}
}

func (s *State) ScrollDetails(delta, maxScroll int) {
	s.Detail.Scroll = max(0, min(s.Detail.Scroll+delta, max(0, maxScroll)))
}

func (s *State) MarkDetailCopied() {
	s.Detail.Copied = true
}

func HitText(text string, x, width int) bool {
	return x >= 1 && x < 1+lipgloss.Width(line(text, width))
}

func line(text string, width int) string {
	return ansi.Truncate(strings.Join(strings.Fields(ansi.Strip(text)), " "), max(0, width-1), "…")
}

// LevelColor returns the semantic foreground color for a notice level.
func LevelColor(level messages.NoticeLevel) lipgloss.Color {
	palette := theme.Current()
	switch level {
	case messages.NoticeSuccess:
		return palette.Success
	case messages.NoticeWarning:
		return palette.Warning
	case messages.NoticeError:
		return palette.Danger
	default:
		return palette.Info
	}
}

func Render(msg messages.NoticeMsg, width int) string {
	return " " + lipgloss.NewStyle().Foreground(theme.Resolve(LevelColor(msg.Level))).Render(line(msg.Text, width))
}
