package connections

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestDNSDialogKeepsCompactSelectorAndResultScrollable(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	const width, height = 18, 8
	s := State{dns: dnsQueryView{open: true, width: width, height: height, input: newDNSInput(), resp: &model.DNSQueryResponse{
		Answer: []model.DNSAnswer{{Name: "example.test.", Type: 1, TTL: 30, Data: "203.0.113.42"}},
	}}}
	popup, layout := s.dns.popup(width, height)
	left, top, right, bottom := popup.Bounds()
	lines := strings.Split(ansi.Strip(popup.View()), "\n")
	require.Contains(t, lines[top], i18n.T("conns.dns.title"))
	require.Equal(t, theme.Frame().BottomRight, ansi.Cut(lines[bottom-1], right-1, right))
	require.Len(t, layout.typeHits, 2)
	next := layout.typeHits[1]
	s, cmd := s.clickDNS(left+next.x, top+next.y, width, height)
	require.Nil(t, cmd)
	require.Equal(t, "AAAA", s.dns.currentRecordType())

	require.Positive(t, layout.maxScroll)
	for range layout.maxScroll + 2 {
		s, _ = s.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	require.Equal(t, layout.maxScroll, s.dns.scroll)
	s, _ = s.HandleMouseScroll(true, left, top, width, height)
	require.Equal(t, layout.maxScroll-1, s.dns.scroll)
}

func TestDNSQueryModalPrefillsSelectedHostQueriesAndDetectsFakeIP(t *testing.T) {
	i18n.Init()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dns/query" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"Status": 0,
			"Answer": [
				{"name": "api.example.com.", "type": 1, "TTL": 30, "data": "198.18.0.42"}
			]
		}`))
	}))
	defer srv.Close()

	client := api.NewClient(config.MihomoEndpoint{ExternalController: strings.TrimPrefix(srv.URL, "http://")}, 5000)
	s := NewState("", nil, client, 5000, nil)
	s.connViewMode = ConnViewActive
	s.Connections = &model.ConnectionsResponse{
		Connections: []model.Connection{
			{ID: "c1", Metadata: model.Metadata{Host: "api.example.com", Network: "tcp"}},
		},
	}

	// Press 'D' to open DNS query modal; selected host is prefilled.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("D")})
	if !s.dns.open || !s.InputCapture().Active || !s.InputCapture().Help {
		t.Fatal("expected DNS modal open and capturing input")
	}
	if s.dns.input.Value() != "api.example.com" {
		t.Fatalf("expected prefilled domain api.example.com, got %q", s.dns.input.Value())
	}

	// Tab switches record type A -> AAAA, Shift+Tab back to A.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyTab})
	if s.dns.currentRecordType() != "AAAA" {
		t.Fatalf("expected AAAA after Tab, got %s", s.dns.currentRecordType())
	}
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if s.dns.currentRecordType() != "A" {
		t.Fatalf("expected A after Shift+Tab, got %s", s.dns.currentRecordType())
	}

	// Enter submits query against mock /dns/query controller.
	s, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !s.dns.loading || cmd == nil {
		t.Fatal("expected Enter to trigger DNS query command")
	}
	rawMsg := cmd()
	if httpMsg, ok := rawMsg.(messages.CoreHTTPMsg); ok {
		rawMsg = httpMsg.Payload
	}
	s, _ = s.Update(rawMsg)
	if s.dns.loading || s.dns.err != nil || s.dns.resp == nil || !s.dns.resp.HasFakeIP() {
		t.Fatalf("expected Fake-IP DNS response, got loading=%t err=%v resp=%+v", s.dns.loading, s.dns.err, s.dns.resp)
	}

	rendered := ansi.Strip(RenderConnectionsPage(s.ToPageState(nil, 100, 28)))
	if !strings.Contains(rendered, "198.18.0.42") || !strings.Contains(rendered, "Fake-IP") {
		t.Fatalf("expected Fake-IP answer in rendered DNS modal:\n%s", rendered)
	}

	// Esc closes the modal cleanly.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if s.dns.open || s.InputCapture().Active {
		t.Fatal("expected Esc to close DNS modal")
	}
}

func TestDNSAnswerColumnsAlignAndLongDataWraps(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	ipv6 := "2001:db8:ffff:ffff:ffff:ffff:ffff:ffff"
	answers := []model.DNSAnswer{
		{Name: "节点.example.", Type: 1, TTL: 30, Data: "198.18.0.42"},
		{Name: "other.example.", Type: 28, TTL: 120000, Data: ipv6},
	}
	style := lipgloss.NewStyle()
	for _, language := range []string{"en-US", "zh-CN"} {
		i18n.SetLanguageOverride(language)
		rows := dnsAnswerRows(answers, 88, style, style, style)
		dataX := lipgloss.Width(rows[0][:strings.Index(rows[0], i18n.T("conns.dns.col_data"))])
		for i, answer := range answers {
			row := rows[i+1]
			at := strings.Index(row, answer.Data)
			if at < 0 || lipgloss.Width(row[:at]) != dataX {
				t.Fatalf("%s: answer is not aligned with DATA: %q", language, rows)
			}
		}
		rows = dnsAnswerRows(answers, 25, style, style, style)
		for _, row := range rows {
			if lipgloss.Width(row) > 25 {
				t.Fatalf("%s: narrow result overflowed: %q", language, row)
			}
		}
		show := strings.Join(strings.Fields(strings.Join(rows, "\n")), "")
		if !strings.Contains(show, ipv6) || !strings.Contains(show, "Fake-IP") {
			t.Fatalf("%s: narrow result lost data or classification: %q", language, rows)
		}
	}
}
