package rules

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseMatchTarget(t *testing.T) {
	assert.Equal(t, MatchInput{Host: "api.github.com", Port: "443"}, ParseMatchTarget("API.GITHUB.COM:443"))
	assert.Equal(t, MatchInput{IP: "1.1.1.1"}, ParseMatchTarget("1.1.1.1"))
	assert.Equal(t, MatchInput{IP: "2001:4860:4860::8888", Port: "443"}, ParseMatchTarget("[2001:4860:4860::8888]:443"))
	assert.Equal(t, MatchInput{Process: "curl"}, ParseMatchTarget("process:curl"))
}

func TestMatchRulesSequentialDisabledAndDynamicCaveat(t *testing.T) {
	ruleList := []model.Rule{
		{Type: "Domain", Payload: "blocked.example.com", Proxy: "REJECT"},
		{Type: "RuleSet", Payload: "private", Proxy: "DIRECT"},
		{Type: "DomainSuffix", Payload: "github.com", Proxy: "Proxy"},
		{Type: "IPCIDR", Payload: "10.0.0.0/8", Proxy: "DIRECT"},
		{Type: "DST-PORT", Payload: "8000-9000", Proxy: "Game"},
		{Type: "PROCESS-NAME", Payload: "curl", Proxy: "Test"},
		{Type: "Match", Payload: "", Proxy: "Fallback"},
	}

	// Rule 0 disabled in map skips straight to Rule 2 (noting RuleSet 1 skipped).
	res := MatchRules(ruleList, map[int]bool{0: true}, ParseMatchTarget("blocked.example.com"))
	assert.True(t, res.Matched)
	assert.Equal(t, 6, res.Index)
	assert.Equal(t, "Fallback", res.Rule.Proxy)
	assert.Equal(t, []string{"RULE-SET"}, res.SkippedDynamic)

	// DomainSuffix matches subdomain.
	res = MatchRules(ruleList, nil, ParseMatchTarget("api.github.com"))
	require.True(t, res.Matched)
	assert.Equal(t, 2, res.Index)
	assert.Equal(t, "Proxy", res.Rule.Proxy)

	// IP-CIDR matches.
	res = MatchRules(ruleList, nil, ParseMatchTarget("10.2.3.4"))
	require.True(t, res.Matched)
	assert.Equal(t, 3, res.Index)
	assert.Equal(t, "DIRECT", res.Rule.Proxy)

	// Port range & Process match.
	res = MatchRules(ruleList, nil, MatchInput{Port: "8443"})
	assert.Equal(t, 4, res.Index)
	res = MatchRules(ruleList, nil, MatchInput{Process: "curl"})
	assert.Equal(t, 5, res.Index)
}
