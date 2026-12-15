package model

// RuleExtra holds runtime extension metadata returned by newer Mihomo kernels.
type RuleExtra struct {
	Disabled bool `json:"disabled,omitempty"`
}

// Rule 规则信息
type Rule struct {
	Type      string     `json:"type"`       // 规则类型 (DOMAIN, DOMAIN-SUFFIX, IP-CIDR, etc.)
	Payload   string     `json:"payload"`    // 规则内容
	Proxy     string     `json:"proxy"`      // 目标代理
	Size      int        `json:"size"`       // 规则集大小（仅 RULE-SET 类型）
	NoResolve bool       `json:"no_resolve"` // 是否跳过 DNS 解析（仅 IP 类规则）
	Extra     *RuleExtra `json:"extra,omitempty"`
}

// IsDisabled reports whether the kernel marked this rule temporarily disabled.
func (r Rule) IsDisabled() bool {
	return r.Extra != nil && r.Extra.Disabled
}

// RulesResponse 规则列表响应
type RulesResponse struct {
	Rules []Rule `json:"rules"`
}
