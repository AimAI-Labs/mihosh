package trace

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	domainrules "github.com/AimAI-Labs/mihosh/internal/domain/rules"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTraceModalLifecycleAndActions(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	defer i18n.SetLanguageOverride("auto")

	s := NewState(nil, "", 2000)
	s, _ = s.Show("")
	require.True(t, s.Open)
	assert.True(t, s.editing)

	// Narrow and wide render safely without panic.
	assert.Contains(t, s.Overlay("", 60, 20), "Route X-Ray Trace")
	assert.Contains(t, s.Overlay("", 110, 32), "Route X-Ray Trace")

	// Inject a trace result and check jump/quick-rule actions.
	s.editing = false
	s.input.SetValue("api.github.com")
	s.report = &service.TraceReport{
		Target: "api.github.com",
		Host:   "api.github.com",
		IP:     "140.82.121.6",
		DNS: &model.DNSQueryResponse{
			Status: 0,
			Answer: []model.DNSAnswer{{Name: "api.github.com.", Type: 1, TTL: 60, Data: "140.82.121.6"}},
		},
		Match: domainrules.MatchResult{
			Matched:        true,
			Index:          1,
			Rule:           model.Rule{Type: "DOMAIN-SUFFIX", Payload: "github.com", Proxy: "Auto"},
			SkippedDynamic: []string{"RULE-SET"},
		},
		Chain: []service.TraceHop{
			{Name: "Auto", Type: "URLTest", Now: "HK-01", Fixed: "HK-01"},
			{Name: "HK-01", Type: "Shadowsocks"},
		},
		LeafNode:    "HK-01",
		LeafLatency: &service.TraceLatencySummary{Latest: 42, Min: 40, Avg: 41, Max: 44, Samples: 3},
	}

	view := s.Overlay("", 100, 30)
	assert.Contains(t, view, "api.github.com")
	assert.Contains(t, view, "RULE-SET")
	assert.Contains(t, view, "FIXED=HK-01")
	assert.Contains(t, view, "42ms")

	// 'g' emits JumpGroupMsg and closes modal.
	next, cmd := s.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	assert.False(t, next.Open)
	require.NotNil(t, cmd)
	jump, ok := cmd().(JumpGroupMsg)
	require.True(t, ok)
	assert.Equal(t, "Auto", jump.Group)

	// 'a' emits QuickRuleMsg and closes modal.
	next, cmd = s.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	assert.False(t, next.Open)
	require.NotNil(t, cmd)
	qr, ok := cmd().(QuickRuleMsg)
	require.True(t, ok)
	assert.Equal(t, "api.github.com", qr.Target)

	// Esc closes cleanly.
	next, _ = s.Key(tea.KeyMsg{Type: tea.KeyEsc})
	assert.False(t, next.Open)
}
