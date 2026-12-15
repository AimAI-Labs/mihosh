package rules

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRulesHitTrackingAndSorting(t *testing.T) {
	ruleList := []model.Rule{
		{Type: "Domain", Payload: "a.com", Proxy: "DIRECT"},
		{Type: "DomainSuffix", Payload: "github.com", Proxy: "Proxy"},
		{Type: "Match", Payload: "", Proxy: "Fallback"},
	}

	s := NewState(nil, nil, nil).ApplyRules(ruleList)
	s = s.RecordConnectionHits([]model.Connection{
		{ID: "c1", Rule: "DomainSuffix", RulePayload: "github.com"},
		{ID: "c2", Rule: "DomainSuffix", RulePayload: "github.com"},
		{ID: "c1", Rule: "DomainSuffix", RulePayload: "github.com"}, // duplicate ID ignored
		{ID: "c3", Rule: "Match", RulePayload: ""},
	})

	assert.Equal(t, 2, s.hitCounts[ruleHitKey("DomainSuffix", "github.com")])
	assert.Equal(t, 1, s.hitCounts[ruleHitKey("Match", "")])

	// Toggle 's' once -> hits desc: rule 1 (2 hits), rule 2 (1 hit), rule 0 (0 hits).
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	require.Equal(t, []int{1, 2, 0}, s.filteredRuleIndices)

	// Toggle 's' again -> hits only: rules 1, 2.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	require.Equal(t, []int{1, 2}, s.filteredRuleIndices)
}

func TestRulesMatchModalAndDisableNotice(t *testing.T) {
	ruleList := []model.Rule{
		{Type: "DomainSuffix", Payload: "github.com", Proxy: "Proxy"},
		{Type: "Match", Payload: "", Proxy: "Fallback"},
	}

	s := NewState(nil, nil, nil).ApplyRules(ruleList)

	// Simulate runtime disable toggle result for rule index 0.
	s, cmd := s.Update(ruleDisableToggledMsg{index: 0, disabled: true})
	require.NotNil(t, cmd)
	notice, ok := cmd().(messages.NoticeMsg)
	require.True(t, ok)
	assert.Equal(t, messages.NoticeInfo, notice.Level)
	assert.True(t, s.runtimeDisabled[0])

	// Open match modal with 'm' and match api.github.com (falls through disabled rule 0 to rule 1).
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
	require.True(t, s.matchModal.open)
	assert.True(t, s.InputCapture().Active)

	for _, r := range "api.github.com" {
		s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, s.matchModal.result)
	assert.True(t, s.matchModal.result.Matched)
	assert.Equal(t, 1, s.matchModal.result.Index)

	rendered := RenderRulesPage(s.ToPageState(90, 28))
	assert.Contains(t, rendered, "Fallback")

	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEsc})
	assert.False(t, s.matchModal.open)
}
