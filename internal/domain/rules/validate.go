package rules

import (
	"errors"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

var (
	customRuleTypeRe = regexp.MustCompile(`^[A-Z][A-Z0-9-]*$`)
	geoipCodeRe      = regexp.MustCompile(`^[A-Z]{2}$`)
	geositeNameRe    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
	portRangeRe      = regexp.MustCompile(`^(\d+)(?:[-/](\d+))?$`)
)

// ValidateType reports whether ruleType matches Mihomo's uppercase rule type identifier format.
func ValidateType(ruleType string) bool {
	return customRuleTypeRe.MatchString(strings.ToUpper(strings.TrimSpace(ruleType)))
}

// ValidateFields validates rule type, payload, proxy policy, and optional no-resolve flag.
// On failure, it returns the matching i18n key (e.g. "rules.add_err_ip") and a descriptive error.
func ValidateFields(ruleType, payload, proxy string, noResolve bool) (string, error) {
	ruleType = strings.ToUpper(strings.TrimSpace(ruleType))
	payload = strings.TrimSpace(payload)
	proxy = strings.TrimSpace(proxy)

	if ruleType == "" || !ValidateType(ruleType) {
		return "rules.add_err_type", errors.New("invalid rule type")
	}
	if ruleType != "MATCH" && payload == "" {
		return "rules.add_err_payload", errors.New("rule payload cannot be empty")
	}
	if strings.Contains(payload, ",") {
		return "rules.add_err_comma", errors.New("rule payload cannot contain commas")
	}
	if IsIPRuleType(ruleType) {
		if _, err := netip.ParsePrefix(payload); err != nil {
			return "rules.add_err_ip", errors.New("invalid IP or CIDR prefix")
		}
	}
	if ruleType == "DST-PORT" || ruleType == "SRC-PORT" {
		matches := portRangeRe.FindStringSubmatch(payload)
		if len(matches) == 0 {
			return "rules.add_err_port", errors.New("invalid port or port range")
		}
		p1, _ := strconv.Atoi(matches[1])
		if p1 < 0 || p1 > 65535 {
			return "rules.add_err_port", errors.New("port must be between 0 and 65535")
		}
		if matches[2] != "" {
			p2, _ := strconv.Atoi(matches[2])
			if p2 < 0 || p2 > 65535 {
				return "rules.add_err_port", errors.New("port must be between 0 and 65535")
			}
		}
	}
	if strings.HasPrefix(ruleType, "DOMAIN") && strings.ContainsAny(payload, " \t") {
		return "rules.add_err_domain", errors.New("domain payload cannot contain whitespace")
	}
	if ruleType == "GEOIP" && !geoipCodeRe.MatchString(strings.ToUpper(payload)) {
		return "rules.add_err_geoip", errors.New("GEOIP payload must be a 2-letter ISO country code")
	}
	if ruleType == "GEOSITE" && !geositeNameRe.MatchString(payload) {
		return "rules.add_err_geosite", errors.New("invalid GEOSITE name")
	}
	if (ruleType == "PROCESS-NAME" || ruleType == "PROCESS-PATH") && strings.ContainsAny(payload, " \t") {
		return "rules.add_err_process", errors.New("process payload cannot contain whitespace")
	}
	if proxy == "" {
		return "rules.add_err_proxy", errors.New("rule proxy policy cannot be empty")
	}
	return "", nil
}
