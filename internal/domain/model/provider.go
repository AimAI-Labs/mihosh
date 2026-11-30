package model

import (
	"strings"
	"time"
)

type ProviderKind string

const (
	ProxyProvider ProviderKind = "proxies"
	RuleProvider  ProviderKind = "rules"
)

// Provider describes resources returned by the current Mihomo controller.
type Provider struct {
	Name      string
	Vehicle   string
	Count     int
	UpdatedAt time.Time
}

func (p Provider) Refreshable() bool {
	return strings.EqualFold(p.Vehicle, "http") || strings.EqualFold(p.Vehicle, "file")
}
