package notice

import (
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestNoticeUsesOnlyTheThemeForeground(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	palette := theme.Current()
	colors := []lipgloss.Color{palette.Info, palette.Success, palette.Warning, palette.Danger}
	for level, color := range colors {
		msg := messages.NoticeMsg{Text: "已保存", Level: messages.NoticeLevel(level)}
		want := " " + lipgloss.NewStyle().Foreground(theme.Resolve(color)).Render(msg.Text)
		if got := Render(msg, 20); got != want {
			t.Fatalf("level %d got %q, want %q", level, got, want)
		}
	}
	long := messages.NoticeMsg{Text: "很长的提醒\n还有一行", Level: messages.NoticeWarning}
	row := ansi.Strip(Render(long, 8))
	if strings.ContainsRune(row, '\n') || lipgloss.Width(row) > 8 || !strings.HasSuffix(row, "…") {
		t.Fatalf("notice does not fit in a single narrow row: %q", row)
	}
}

func TestNoticePriorityAndExpiry(t *testing.T) {
	var s State
	info := messages.NoticeMsg{Text: "sync"}
	warning := messages.NoticeMsg{Text: "restart required", Level: messages.NoticeWarning}
	s.Publish(info)
	old := s.ID
	s.Publish(warning)
	current := s.ID
	s.Publish(warning)
	s.Publish(info)
	s.Expire(old)
	if s.ID != current || s.Message != warning {
		t.Fatalf("a duplicate, lower priority or stale timer replaced %v", warning)
	}
	s.Expire(current)
	if s.Message.Text != "" {
		t.Fatal("the current timer did not clear the warning")
	}
	s.Publish(messages.NoticeMsg{Text: "failed", Level: messages.NoticeError})
	s.OpenDetails(25, 40)
	if s.DetailsOpen {
		t.Fatal("click outside the notice opened its details")
	}
	s.OpenDetails(1, 40)
	s.Expire(s.ID)
	if !s.DetailsOpen || s.ExpiryCmd() != nil || s.Message.Detail != "failed" {
		t.Fatal("error details must remain accessible until dismissed")
	}
}

func TestNoticeNonErrorDetailsAndHistoryIsolation(t *testing.T) {
	i18n.Init()
	var s State
	for _, level := range []messages.NoticeLevel{messages.NoticeInfo, messages.NoticeSuccess, messages.NoticeWarning} {
		s.Publish(messages.NoticeMsg{Text: "configuration notice without explicit detail", Level: level})
		s.OpenDetails(1, 20)
		if !s.DetailsOpen || s.Detail.Body != "configuration notice without explicit detail" || s.Detail.Level != level || s.Detail.FromHistory {
			t.Fatalf("level %d did not populate live details: %+v", level, s.Detail)
		}
		s.Expire(s.ID)
		if !s.DetailsOpen || s.Message.Text == "" {
			t.Fatalf("level %d expired while its detail dialog was open", level)
		}
		s.CloseDetails()
		if s.DetailsOpen || s.Message.Text != "" {
			t.Fatalf("level %d CloseDetails did not clear live notice", level)
		}
	}

	rawCred := "Fetch https://user:pass@example.com/sub?token=abc failed token=secret-value"
	s.Publish(messages.NoticeMsg{Text: rawCred, Level: messages.NoticeWarning})
	if strings.Contains(s.HistoryAt(0).Text, "example.com") || strings.Contains(s.HistoryAt(0).Text, "secret-value") {
		t.Fatalf("history entry leaked URL or credential: %q", s.HistoryAt(0).Text)
	}
	credDetail, ok := s.HistoryDetailAt(0)
	if !ok || !credDetail.FromHistory || credDetail.Body != rawCred || credDetail.Summary != s.HistoryAt(0).Text {
		t.Fatalf("unexpected history detail for warning: %+v ok=%v", credDetail, ok)
	}

	const rawErr = "启动内核 · cannot bind proxy port 7890: address already in use"
	s.Publish(messages.NoticeMsg{Text: rawErr, Level: messages.NoticeError})
	if s.HistoryAt(0).Text != i18n.T("status.err.history_summary") {
		t.Fatalf("error history summary was not sanitized: %q", s.HistoryAt(0).Text)
	}
	errDetail, ok := s.HistoryDetailAt(0)
	if !ok || errDetail.Summary != "" || errDetail.Body != rawErr {
		t.Fatalf("unexpected history detail for error: %+v ok=%v", errDetail, ok)
	}

	if !s.OpenHistoryDetails(0) {
		t.Fatal("failed to open history detail")
	}
	s.Publish(messages.NoticeMsg{Text: "background info", Level: messages.NoticeInfo})
	s.Publish(messages.NoticeMsg{Text: "replacement error", Level: messages.NoticeError})
	if !s.DetailsOpen || !s.Detail.FromHistory || s.Detail.Body != rawErr {
		t.Fatalf("live notice replaced open history detail: %+v", s.Detail)
	}
	s.CloseDetails()
	if s.DetailsOpen || s.Message.Text != "replacement error" {
		t.Fatalf("closing history detail cleared unrelated live notice: open=%v msg=%+v", s.DetailsOpen, s.Message)
	}

	transient := messages.NoticeMsg{Text: "stream disconnected", Level: messages.NoticeWarning}
	if !s.OpenTransientDetails(transient, 1, 40) || !s.DetailsOpen || !s.Detail.FromHistory || s.Detail.Body != "stream disconnected" {
		t.Fatalf("transient notice did not open detached detail: %+v", s.Detail)
	}
	s.CloseDetails()
	if s.DetailsOpen || s.Message.Text != "replacement error" {
		t.Fatalf("closing transient detail altered live notice: open=%v msg=%+v", s.DetailsOpen, s.Message)
	}
}
