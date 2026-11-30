package rules

import (
	"slices"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
)

// ConnectionRule locates a current rule using the type, payload and outbound
// observed by Mihomo. Duplicate candidates cannot identify a specific row.
func ConnectionRule(conn model.Connection, current []model.Rule) (index int, reason string) {
	ruleType := canonicalConnectionRuleType(conn.Rule)
	payload := strings.TrimSpace(conn.RulePayload)
	if ruleType == "" || (ruleType != "MATCH" && payload == "") {
		return -1, "rule_missing"
	}
	if len(conn.Chains) == 0 {
		return -1, "chain_missing"
	}
	index = -1
	for i, rule := range current {
		if canonicalConnectionRuleType(rule.Type) != ruleType || (ruleType != "MATCH" && strings.TrimSpace(rule.Payload) != payload) {
			continue
		}
		if !slices.Contains(conn.Chains, rule.Proxy) {
			continue
		}
		if index >= 0 {
			return -1, "ambiguous"
		}
		index = i
	}
	if index < 0 {
		return -1, "rule_changed"
	}
	return index, ""
}

func ConnectionGroupCandidates(conn model.Connection, groups map[string]model.Group) []string {
	var choices []string
	for _, name := range conn.Chains {
		if _, found := groups[name]; found && !slices.Contains(choices, name) {
			choices = append(choices, name)
		}
	}
	return choices
}

var ruleTypeSeparators = strings.NewReplacer("-", "", "_", "", " ", "")

func canonicalConnectionRuleType(value string) string {
	return ruleTypeSeparators.Replace(strings.ToUpper(strings.TrimSpace(value)))
}
