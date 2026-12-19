package logs

import (
	"net"
	"net/netip"
	"regexp"
	"strings"

	domainrules "github.com/AimAI-Labs/mihosh/internal/domain/rules"
)

// ParsedLog 解析后的日志结构
type ParsedLog struct {
	Protocol    string // TCP, UDP
	SourceIP    string
	SourcePort  string
	DestHost    string // 域名或IP
	DestPort    string
	MatchRule   string   // 原始规则文本，如 DomainSuffix(google.com)
	RuleType    string   // 归一化规则类型，如 DOMAIN-SUFFIX / RULE-SET / MATCH
	RulePayload string   // 规则载荷，如 google.com
	ProxyChain  string   // 原始代理链文本
	Chains      []string // 解析后的策略链名称列表
	Raw         string
}

// logPattern matches Mihomo routing logs with IPv4 or bracketed IPv6 source/destination endpoints.
// Example:
//
//	[TCP] 172.18.0.6:39412 --> accounts.google.com:443 match DomainSuffix(google.com) using 节点选择 [新加坡 1]
//	[UDP] [::1]:54321 --> [2606:4700::1]:443 match RuleSet(proxy) using Proxy[HK-01]
var logPattern = regexp.MustCompile(`\[(\w+)\]\s+(\[[^\]]+\]|[^\s:]+):(\d+)\s+-->\s+(\[[^\]]+\]|[^\s:]+):(\d+)\s+match\s+(.+?)\s+using\s+(.+)`)

// ParseLogPayload 尽力解析日志 Payload（best-effort），支持 IPv4 与带方括号的 IPv6 地址。
func ParseLogPayload(payload string) *ParsedLog {
	matches := logPattern.FindStringSubmatch(payload)
	if matches == nil {
		return &ParsedLog{Raw: payload}
	}
	srcIP := strings.TrimPrefix(strings.TrimSuffix(matches[2], "]"), "[")
	dstHost := strings.TrimPrefix(strings.TrimSuffix(matches[4], "]"), "[")
	matchRule := strings.TrimSpace(matches[6])
	proxyChain := strings.TrimSpace(matches[7])
	ruleType, rulePayload := parseMatchRule(matchRule)
	return &ParsedLog{
		Protocol:    strings.ToUpper(matches[1]),
		SourceIP:    srcIP,
		SourcePort:  matches[3],
		DestHost:    dstHost,
		DestPort:    matches[5],
		MatchRule:   matchRule,
		RuleType:    ruleType,
		RulePayload: rulePayload,
		ProxyChain:  proxyChain,
		Chains:      parseProxyChain(proxyChain),
		Raw:         payload,
	}
}

// parseMatchRule parses Mihomo log rule notation such as "DomainSuffix(google.com)" or "Match()".
func parseMatchRule(raw string) (ruleType, payload string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}
	if open := strings.IndexByte(trimmed, '('); open > 0 && strings.HasSuffix(trimmed, ")") {
		typePart := strings.TrimSpace(trimmed[:open])
		payloadPart := strings.TrimSpace(trimmed[open+1 : len(trimmed)-1])
		return canonicalLogRuleType(typePart), payloadPart
	}
	if strings.EqualFold(trimmed, "match") {
		return "MATCH", ""
	}
	return canonicalLogRuleType(trimmed), ""
}

func canonicalLogRuleType(raw string) string {
	upper := strings.ToUpper(strings.TrimSpace(raw))
	if normalized, ok := domainrules.NormalizeType(upper); ok {
		return normalized
	}
	compact := strings.NewReplacer("-", "", "_", "", " ", "").Replace(upper)
	switch compact {
	case "DOMAINSUFFIX":
		return "DOMAIN-SUFFIX"
	case "DOMAINKEYWORD":
		return "DOMAIN-KEYWORD"
	case "DOMAINREGEX":
		return "DOMAIN-REGEX"
	case "IPCIDR":
		return "IP-CIDR"
	case "IPCIDR6":
		return "IP-CIDR6"
	case "SRCIPCIDR":
		return "SRC-IP-CIDR"
	case "DSTPORT":
		return "DST-PORT"
	case "SRCPORT":
		return "SRC-PORT"
	case "PROCESSNAME":
		return "PROCESS-NAME"
	case "RULESET":
		return "RULE-SET"
	case "GEOIP":
		return "GEOIP"
	case "GEOSITE":
		return "GEOSITE"
	case "MATCH":
		return "MATCH"
	default:
		return upper
	}
}

// parseProxyChain splits Mihomo log outbound chains like "节点选择 [新加坡 1]" or "Proxy[Relay[HK-01]]".
func parseProxyChain(raw string) []string {
	var out []string
	var buf strings.Builder
	flush := func() {
		name := strings.TrimSpace(buf.String())
		buf.Reset()
		if name != "" {
			out = append(out, name)
		}
	}
	for _, r := range raw {
		switch r {
		case '[', ']':
			flush()
		default:
			buf.WriteRune(r)
		}
	}
	flush()
	return out
}

// FormatEndpoint formats host/IP and port using RFC 3986 brackets for IPv6 addresses.
func FormatEndpoint(host, port string) string {
	h := strings.TrimSpace(host)
	p := strings.TrimSpace(port)
	if h == "" {
		return ""
	}
	if p == "" {
		return h
	}
	if addr, err := netip.ParseAddr(h); err == nil && addr.Is6() {
		return net.JoinHostPort(addr.String(), p)
	}
	return h + ":" + p
}
