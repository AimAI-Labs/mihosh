package profile

import (
	"math"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	// SubscriptionExpiringSoonWindow defines when an active subscription enters expiring-soon state.
	SubscriptionExpiringSoonWindow = 72 * time.Hour
	// SubscriptionQuotaLowThreshold defines the usage ratio [0..1] triggering low-quota warning.
	SubscriptionQuotaLowThreshold = 0.90
)

// SubscriptionDiffSummary captures node/group count deltas across a subscription update.
type SubscriptionDiffSummary struct {
	AddedNodes    int  `mapstructure:"added_nodes" yaml:"added_nodes,omitempty" json:"added_nodes"`
	RemovedNodes  int  `mapstructure:"removed_nodes" yaml:"removed_nodes,omitempty" json:"removed_nodes"`
	TotalNodes    int  `mapstructure:"total_nodes" yaml:"total_nodes,omitempty" json:"total_nodes"`
	AddedGroups   int  `mapstructure:"added_groups" yaml:"added_groups,omitempty" json:"added_groups"`
	RemovedGroups int  `mapstructure:"removed_groups" yaml:"removed_groups,omitempty" json:"removed_groups"`
	Changed       bool `mapstructure:"changed" yaml:"changed,omitempty" json:"changed"`
}

// HasDelta reports whether any nodes or proxy groups were added or removed.
func (d *SubscriptionDiffSummary) HasDelta() bool {
	if d == nil {
		return false
	}
	return d.AddedNodes > 0 || d.RemovedNodes > 0 || d.AddedGroups > 0 || d.RemovedGroups > 0
}

// SubscriptionHealth summarizes quota and expiration health signals for a subscription.
type SubscriptionHealth struct {
	Expired        bool    `json:"expired,omitempty"`
	ExpiringSoon   bool    `json:"expiring_soon,omitempty"`
	DaysLeft       int     `json:"days_left,omitempty"`
	QuotaExhausted bool    `json:"quota_exhausted,omitempty"`
	QuotaLow       bool    `json:"quota_low,omitempty"`
	UsedPercent    float64 `json:"used_percent,omitempty"`
}

// HasAlert reports whether any health warning or critical condition is active.
func (h *SubscriptionHealth) HasAlert() bool {
	if h == nil {
		return false
	}
	return h.Expired || h.ExpiringSoon || h.QuotaExhausted || h.QuotaLow
}

// SummarizeSubscriptionDiff compares proxies and proxy-groups between oldRaw and newRaw YAML payloads.
func SummarizeSubscriptionDiff(oldRaw, newRaw []byte) *SubscriptionDiffSummary {
	newNodes, newGroups, ok := extractSubscriptionNames(newRaw)
	if !ok {
		return nil
	}
	oldNodes, oldGroups, hasOld := extractSubscriptionNames(oldRaw)
	if !hasOld {
		oldNodes = map[string]struct{}{}
		oldGroups = map[string]struct{}{}
	}
	addedNodes, removedNodes := countSetDiff(oldNodes, newNodes)
	addedGroups, removedGroups := countSetDiff(oldGroups, newGroups)
	return &SubscriptionDiffSummary{
		AddedNodes:    addedNodes,
		RemovedNodes:  removedNodes,
		TotalNodes:    len(newNodes),
		AddedGroups:   addedGroups,
		RemovedGroups: removedGroups,
		Changed:       addedNodes > 0 || removedNodes > 0 || addedGroups > 0 || removedGroups > 0,
	}
}

// EvaluateSubscriptionHealth evaluates quota exhaustion/low-remaining and expiration/expiring-soon alerts.
func EvaluateSubscriptionHealth(usage *SubscriptionUsage, now time.Time) *SubscriptionHealth {
	if usage == nil {
		return nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	health := &SubscriptionHealth{}
	if usage.TotalBytes > 0 {
		ratio := max(0, float64(usage.UsedBytes)/float64(usage.TotalBytes))
		health.UsedPercent = math.Round(min(100, ratio*100)*10) / 10
		if usage.UsedBytes >= usage.TotalBytes {
			health.QuotaExhausted = true
		} else if ratio >= SubscriptionQuotaLowThreshold {
			health.QuotaLow = true
		}
	}
	if usage.ExpiresAt > 0 {
		expires := time.Unix(usage.ExpiresAt, 0)
		remaining := expires.Sub(now)
		if remaining <= 0 {
			health.Expired = true
		} else if remaining <= SubscriptionExpiringSoonWindow {
			health.ExpiringSoon = true
			health.DaysLeft = max(1, int(math.Ceil(remaining.Hours()/24)))
		} else {
			health.DaysLeft = int(math.Ceil(remaining.Hours() / 24))
		}
	}
	return health
}

func extractSubscriptionNames(raw []byte) (nodes, groups map[string]struct{}, ok bool) {
	if len(raw) == 0 {
		return nil, nil, false
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, nil, false
	}
	root := topLevelMapping(&doc)
	if root == nil {
		return nil, nil, false
	}
	nodes = namedSequenceSet(findMappingValue(root, "proxies"))
	groups = namedSequenceSet(findMappingValue(root, "proxy-groups"))
	return nodes, groups, true
}

func namedSequenceSet(seq *yaml.Node) map[string]struct{} {
	out := make(map[string]struct{})
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return out
	}
	for _, item := range seq.Content {
		if item.Kind != yaml.MappingNode {
			continue
		}
		nameNode := findMappingValue(item, "name")
		if nameNode != nil && nameNode.Kind == yaml.ScalarNode {
			if name := strings.TrimSpace(nameNode.Value); name != "" {
				out[name] = struct{}{}
			}
		}
	}
	return out
}

func countSetDiff(oldSet, newSet map[string]struct{}) (added, removed int) {
	for k := range newSet {
		if _, exists := oldSet[k]; !exists {
			added++
		}
	}
	for k := range oldSet {
		if _, exists := newSet[k]; !exists {
			removed++
		}
	}
	return added, removed
}
