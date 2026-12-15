package connections

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildQuickRuleCandidates(t *testing.T) {
	conn := model.Connection{
		ID: "conn-1",
		Metadata: model.Metadata{
			Host:          "api.github.com",
			DestinationIP: "140.82.114.6",
			Process:       "curl",
		},
		Chains: []string{"HK-Edge", "Proxy"},
	}

	got := BuildQuickRuleCandidates(conn)
	require.Equal(t, []QuickRuleCandidate{
		{Type: "DOMAIN", Payload: "api.github.com"},
		{Type: "DOMAIN-SUFFIX", Payload: "github.com"},
		{Type: "IP-CIDR", Payload: "140.82.114.6/32", NoResolve: true},
		{Type: "PROCESS-NAME", Payload: "curl"},
	}, got)

	ip6Conn := model.Connection{
		Metadata: model.Metadata{
			DestinationIP: "2001:4860:4860::8888",
		},
	}
	gotV6 := BuildQuickRuleCandidates(ip6Conn)
	require.Equal(t, []QuickRuleCandidate{
		{Type: "IP-CIDR6", Payload: "2001:4860:4860::8888/128", NoResolve: true},
	}, gotV6)
}

func TestQuickRuleModalNavigationAndGuard(t *testing.T) {
	conn := model.Connection{
		ID: "conn-1",
		Metadata: model.Metadata{
			Host:          "api.github.com",
			DestinationIP: "140.82.114.6",
			Process:       "curl",
		},
		Chains: []string{"HK-Edge", "Proxy"},
	}

	// Read-only mode blocks quick rule modal and emits a warning notice.
	s := NewState("", nil, nil, 5000, nil).SetPolicyGroups([]string{"Stream", "DIRECT"})
	s.readOnly = true
	next, cmd := s.openQuickRule(&conn, true)
	assert.False(t, next.quickRule.open)
	require.NotNil(t, cmd)
	msg, ok := cmd().(messages.NoticeMsg)
	require.True(t, ok)
	assert.Equal(t, messages.NoticeWarning, msg.Level)

	// Remote mode blocks quick rule modal as well.
	s.readOnly = false
	s.remote = true
	next, cmd = s.openQuickRule(&conn, true)
	assert.False(t, next.quickRule.open)
	require.NotNil(t, cmd)
	msg, ok = cmd().(messages.NoticeMsg)
	require.True(t, ok)
	assert.Equal(t, messages.NoticeWarning, msg.Level)

	// Normal mode opens modal, cycles candidates/policies, and toggles close-after.
	s.remote = false
	s, cmd = s.openQuickRule(&conn, true)
	assert.Nil(t, cmd)
	require.True(t, s.quickRule.open)
	assert.True(t, s.quickRule.closeAfterApply)
	assert.Equal(t, "DOMAIN,api.github.com,Proxy", s.quickRule.previewLine())

	s, _ = s.handleQuickRuleKey(tea.KeyMsg{Type: tea.KeyDown})
	assert.Equal(t, "DOMAIN-SUFFIX,github.com,Proxy", s.quickRule.previewLine())

	s, _ = s.handleQuickRuleKey(tea.KeyMsg{Type: tea.KeyRight})
	assert.Equal(t, "DOMAIN-SUFFIX,github.com,HK-Edge", s.quickRule.previewLine())

	s, _ = s.handleQuickRuleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	assert.False(t, s.quickRule.closeAfterApply)

	s, _ = s.handleQuickRuleKey(tea.KeyMsg{Type: tea.KeyEsc})
	assert.False(t, s.quickRule.open)
}
