package rules

import (
	"net"
	"net/netip"
	"strconv"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
)

// MatchInput holds fields tested against Mihomo rules sequentially.
type MatchInput struct {
	Host    string
	IP      string
	Port    string
	Process string
}

// MatchResult describes which rule matched a simulated input and any dynamic rules skipped.
type MatchResult struct {
	Matched        bool
	Index          int
	Rule           model.Rule
	SkippedDynamic []string
}

// ParseMatchTarget turns user input such as "api.github.com:443", "1.1.1.1", or
// "process:curl" into a normalized MatchInput.
func ParseMatchTarget(raw string) MatchInput {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return MatchInput{}
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "process:") {
		return MatchInput{Process: strings.TrimSpace(trimmed[len("process:"):])}
	}
	if addr, err := netip.ParseAddr(trimmed); err == nil {
		return MatchInput{IP: addr.String()}
	}
	if ap, err := netip.ParseAddrPort(trimmed); err == nil {
		return MatchInput{IP: ap.Addr().String(), Port: strconv.Itoa(int(ap.Port()))}
	}
	if host, port, err := net.SplitHostPort(trimmed); err == nil && host != "" {
		return parseHostOrIP(host, port)
	}
	return parseHostOrIP(trimmed, "")
}

func parseHostOrIP(target, port string) MatchInput {
	if addr, err := netip.ParseAddr(target); err == nil {
		return MatchInput{IP: addr.String(), Port: port}
	}
	return MatchInput{Host: strings.TrimSuffix(strings.ToLower(target), "."), Port: port}
}

// MatchRules evaluates rules in order, skipping rules that are temporarily disabled.
// Dynamic rule types requiring GeoDB, RuleSet data, or boolean trees are recorded in SkippedDynamic.
func MatchRules(rules []model.Rule, disabled map[int]bool, input MatchInput) MatchResult {
	var skipped []string
	seenSkipped := make(map[string]struct{})
	recordSkipped := func(t string) {
		if _, ok := seenSkipped[t]; ok {
			return
		}
		seenSkipped[t] = struct{}{}
		skipped = append(skipped, t)
	}

	for i, rule := range rules {
		if rule.IsDisabled() || disabled[i] {
			continue
		}
		ruleType := canonicalMatchRuleType(rule.Type)
		payload := strings.TrimSpace(rule.Payload)

		switch ruleType {
		case "MATCH":
			return MatchResult{Matched: true, Index: i, Rule: rule, SkippedDynamic: skipped}
		case "DOMAIN":
			if input.Host != "" && strings.EqualFold(input.Host, payload) {
				return MatchResult{Matched: true, Index: i, Rule: rule, SkippedDynamic: skipped}
			}
		case "DOMAIN-SUFFIX":
			suffix := strings.TrimPrefix(strings.ToLower(payload), ".")
			host := strings.ToLower(input.Host)
			if host != "" && suffix != "" && (host == suffix || strings.HasSuffix(host, "."+suffix)) {
				return MatchResult{Matched: true, Index: i, Rule: rule, SkippedDynamic: skipped}
			}
		case "DOMAIN-KEYWORD":
			kw := strings.ToLower(payload)
			if input.Host != "" && kw != "" && strings.Contains(strings.ToLower(input.Host), kw) {
				return MatchResult{Matched: true, Index: i, Rule: rule, SkippedDynamic: skipped}
			}
		case "IP-CIDR", "IP-CIDR6":
			if input.IP != "" {
				if addr, err := netip.ParseAddr(input.IP); err == nil {
					if prefix, err := netip.ParsePrefix(payload); err == nil && prefix.Contains(addr) {
						return MatchResult{Matched: true, Index: i, Rule: rule, SkippedDynamic: skipped}
					}
				}
			}
		case "DST-PORT":
			if matchPortExpr(payload, input.Port) {
				return MatchResult{Matched: true, Index: i, Rule: rule, SkippedDynamic: skipped}
			}
		case "PROCESS-NAME":
			if input.Process != "" && strings.EqualFold(input.Process, payload) {
				return MatchResult{Matched: true, Index: i, Rule: rule, SkippedDynamic: skipped}
			}
		default:
			recordSkipped(ruleType)
		}
	}
	return MatchResult{Matched: false, Index: -1, SkippedDynamic: skipped}
}

func canonicalMatchRuleType(raw string) string {
	if mapped, ok := NormalizeType(raw); ok {
		return mapped
	}
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "PROCESSNAME", "PROCESS-NAME":
		return "PROCESS-NAME"
	case "DSTPORT", "DST-PORT":
		return "DST-PORT"
	default:
		return strings.ToUpper(strings.TrimSpace(raw))
	}
}

func matchPortExpr(expr, rawPort string) bool {
	if rawPort == "" {
		return false
	}
	p, err := strconv.Atoi(strings.TrimSpace(rawPort))
	if err != nil || p <= 0 || p > 65535 {
		return false
	}
	for _, part := range strings.Split(expr, "/") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if loStr, hiStr, ok := strings.Cut(part, "-"); ok {
			lo, err1 := strconv.Atoi(strings.TrimSpace(loStr))
			hi, err2 := strconv.Atoi(strings.TrimSpace(hiStr))
			if err1 == nil && err2 == nil && p >= lo && p <= hi {
				return true
			}
			continue
		}
		if exact, err := strconv.Atoi(part); err == nil && p == exact {
			return true
		}
	}
	return false
}
