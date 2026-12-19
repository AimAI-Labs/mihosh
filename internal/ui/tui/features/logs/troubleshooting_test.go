package logs

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseLogPayloadIPv4IPv6AndChains(t *testing.T) {
	v4 := ParseLogPayload("[TCP] 172.18.0.6:39412 --> accounts.google.com:443 match DomainSuffix(google.com) using 节点选择 [新加坡 1]")
	assert.Equal(t, "TCP", v4.Protocol)
	assert.Equal(t, "172.18.0.6", v4.SourceIP)
	assert.Equal(t, "39412", v4.SourcePort)
	assert.Equal(t, "accounts.google.com", v4.DestHost)
	assert.Equal(t, "443", v4.DestPort)
	assert.Equal(t, "DOMAIN-SUFFIX", v4.RuleType)
	assert.Equal(t, "google.com", v4.RulePayload)
	assert.Equal(t, []string{"节点选择", "新加坡 1"}, v4.Chains)

	v6 := ParseLogPayload("[UDP] [::1]:54321 --> [2606:4700::1]:443 match RuleSet(proxy) using Proxy[Relay[HK-01]]")
	assert.Equal(t, "UDP", v6.Protocol)
	assert.Equal(t, "::1", v6.SourceIP)
	assert.Equal(t, "54321", v6.SourcePort)
	assert.Equal(t, "2606:4700::1", v6.DestHost)
	assert.Equal(t, "443", v6.DestPort)
	assert.Equal(t, "RULE-SET", v6.RuleType)
	assert.Equal(t, "proxy", v6.RulePayload)
	assert.Equal(t, []string{"Proxy", "Relay", "HK-01"}, v6.Chains)
	assert.Equal(t, "[2606:4700::1]:443", FormatEndpoint(v6.DestHost, v6.DestPort))

	matchLog := ParseLogPayload("[TCP] 127.0.0.1:12345 --> example.org:80 match Match() using DIRECT")
	assert.Equal(t, "MATCH", matchLog.RuleType)
	assert.Empty(t, matchLog.RulePayload)
	assert.Equal(t, []string{"DIRECT"}, matchLog.Chains)

	raw := ParseLogPayload("started mixed inbound on :7890")
	assert.Empty(t, raw.Protocol)
	assert.Empty(t, raw.DestHost)
	assert.Equal(t, "started mixed inbound on :7890", raw.Raw)
}

func TestLogsQuickRuleAndGuards(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	defer i18n.SetLanguageOverride("auto")

	s := NewState(nil).SetPolicyGroups([]string{"Proxy"})
	s = s.AppendLog("info", "[TCP] 127.0.0.1:5000 --> api.github.com:443 match DomainSuffix(github.com) using Proxy[HK-01]")

	// Open quick rule directly from log list.
	s, cmd := s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	assert.Nil(t, cmd)
	require.True(t, s.quickRule.open)
	assert.True(t, s.InputCapture().Modal)
	assert.Equal(t, "DOMAIN,api.github.com,Proxy", s.quickRule.previewLine())

	// Switch to DOMAIN-SUFFIX.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyDown})
	assert.Equal(t, "DOMAIN-SUFFIX,github.com,Proxy", s.quickRule.previewLine())

	// Esc closes quick rule modal.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEsc})
	assert.False(t, s.quickRule.open)

	// Read-only guard blocks opening quick rule and returns warning notice.
	s.readOnly = true
	s, cmd = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	assert.False(t, s.quickRule.open)
	require.NotNil(t, cmd)
	notice, ok := cmd().(messages.NoticeMsg)
	require.True(t, ok)
	assert.Equal(t, messages.NoticeWarning, notice.Level)
}

func TestLogsRouteJumpAndDetailModal(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	defer i18n.SetLanguageOverride("auto")

	s := NewState(nil)
	s = s.AppendLog("info", "[TCP] [::1]:5000 --> api.openai.com:443 match RuleSet(ai) using AI[US-01]")

	// Enter opens detail modal containing parsed fields.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	require.True(t, s.detailMode)
	view := RenderLogsPage(s.ToPageState(90, 28))
	assert.Contains(t, view, "api.openai.com:443")
	assert.Contains(t, view, "RuleSet(ai)")

	// 'r' and 'g' emit route commands from detail modal.
	var cmd tea.Cmd
	s, cmd = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	require.NotNil(t, cmd)
	assert.True(t, s.routePending)
	s.routePending = false

	s, cmd = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	require.NotNil(t, cmd)
	assert.True(t, s.routePending)
	s.routePending = false

	// Clicking outside closes detail modal.
	s, _ = s.HandleMouseLeft(0, 0, 90, 28)
	assert.False(t, s.detailMode)
}

func TestExportLogsToDir(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 19, 21, 50, 0, 0, time.UTC)
	entries := []model.LogEntry{
		{Timestamp: now, Type: "warning", Payload: "line1\nline2"},
		{Timestamp: now, Type: "info", Payload: "[TCP] 127.0.0.1:1 --> example.com:443 match Match() using DIRECT"},
	}

	path, err := ExportLogsToDir(dir, entries, now)
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(path, "mihosh-logs-20261219-215000.log"))

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0600), info.Mode().Perm())

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	text := string(data)
	assert.Contains(t, text, "[WARNING] line1\\nline2")
	assert.Contains(t, text, "[INFO] [TCP] 127.0.0.1:1 --> example.com:443")
}
