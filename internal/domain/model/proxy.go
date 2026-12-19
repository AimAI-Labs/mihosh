package model

// Proxy 代理信息
type Proxy struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	UDP      bool     `json:"udp"`
	TFO      bool     `json:"tfo,omitempty"`
	MPTCP    bool     `json:"mptcp,omitempty"`
	XUDP     bool     `json:"xudp,omitempty"`
	Fixed    string   `json:"fixed,omitempty"`
	History  []Delay  `json:"history"`
	All      []string `json:"all,omitempty"`
	Now      string   `json:"now,omitempty"`
	Provider string   `json:"provider-name,omitempty"`
}

// Delay 延迟信息
type Delay struct {
	Time  string `json:"time"`
	Delay int    `json:"delay"`
	Error string `json:"error,omitempty"`
}

// ProxiesResponse 代理列表响应
type ProxiesResponse struct {
	Proxies map[string]Proxy `json:"proxies"`
}

// DelayTestResponse 延迟测试响应
type DelayTestResponse struct {
	Delay int    `json:"delay"`
	Error string `json:"error,omitempty"`
}

// SelectProxyRequest 选择代理请求
type SelectProxyRequest struct {
	Name string `json:"name"`
}
