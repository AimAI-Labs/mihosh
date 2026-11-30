package rules

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/stretchr/testify/require"
)

func TestConnectionMatchesCurrentRuleByRecordedOutbound(t *testing.T) {
	current := []model.Rule{
		{Type: "DOMAIN-SUFFIX", Payload: "example.test", Proxy: "DIRECT"},
		{Type: "DomainSuffix", Payload: "example.test", Proxy: "Changed"},
		{Type: "Match", Proxy: "Proxy"},
		{Type: "RuleSet", Payload: "work-set", Proxy: "Proxy"},
	}
	for _, tc := range []struct {
		name   string
		conn   model.Connection
		index  int
		reason string
	}{
		{"direct", model.Connection{Rule: "DomainSuffix", RulePayload: "example.test", Chains: []string{"DIRECT"}}, 0, ""},
		{"match", model.Connection{Rule: "MATCH", Chains: []string{"node", "nested", "Proxy"}}, 2, ""},
		{"provider", model.Connection{Rule: "RULE-SET", RulePayload: "work-set", Chains: []string{"node", "Proxy"}}, 3, ""},
		{"changed", model.Connection{Rule: "DomainSuffix", RulePayload: "example.test", Chains: []string{"Retired"}}, -1, "rule_changed"},
		{"missing", model.Connection{Rule: "DOMAIN-SUFFIX", Chains: []string{"DIRECT"}}, -1, "rule_missing"},
		{"chain missing", model.Connection{Rule: "MATCH"}, -1, "chain_missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			index, reason := ConnectionRule(tc.conn, current)
			require.Equal(t, tc.index, index)
			require.Equal(t, tc.reason, reason)
		})
	}
	index, reason := ConnectionRule(model.Connection{Rule: "Match", Chains: []string{"Proxy"}}, []model.Rule{current[2], current[2]})
	require.Equal(t, -1, index)
	require.Equal(t, "ambiguous", reason)
}
