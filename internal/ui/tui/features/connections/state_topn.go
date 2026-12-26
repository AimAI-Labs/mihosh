package connections

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections/components"
)

type topNCache struct {
	items    []components.TopNItem
	connGen  uint64
	dim      components.TopNDimension
	lastCalc time.Time
	within   time.Duration
}

// ResolveDeviceLabel formats a LAN source IP with its configured alias when present.
func ResolveDeviceLabel(sourceIP string, aliases map[string]string) string {
	ip := strings.TrimSpace(sourceIP)
	if ip == "" {
		return ""
	}
	if alias := strings.TrimSpace(aliases[ip]); alias != "" {
		return alias + " (" + ip + ")"
	}
	return ip
}

// SetDeviceAliases updates the LAN source IP alias table and invalidates TopN aggregation cache.
func (s State) SetDeviceAliases(aliases map[string]string) State {
	if maps.Equal(s.deviceAliases, aliases) {
		return s
	}
	s.deviceAliases = maps.Clone(aliases)
	if s.topNCache != nil {
		s.topNCache.items = nil
		s.topNCache.lastCalc = time.Time{}
	}
	return s
}

// CycleTopNDim switches the TopN aggregation dimension by delta and clears cached results.
func (s State) CycleTopNDim(delta int) State {
	n := int(components.TopNDimCount)
	next := ((int(s.topNDim)+delta)%n + n) % n
	s.topNDim = components.TopNDimension(next)
	s.topNModalPanel.Reset()
	if s.topNCache != nil {
		s.topNCache.items = nil
		s.topNCache.lastCalc = time.Time{}
	}
	return s
}

// CalculateTopN 计算 Top N 吞吐量 (使用缓存)
func (s State) CalculateTopN(n int, within time.Duration) []components.TopNItem {
	var fullItems []components.TopNItem

	if s.topNCache != nil {
		now := time.Now()
		if s.topNCache.connGen == s.connGen && s.topNCache.dim == s.topNDim && s.topNCache.within == within && s.topNCache.items != nil && now.Sub(s.topNCache.lastCalc) < time.Second {
			fullItems = s.topNCache.items
		} else {
			fullItems = s.calculateTopNUncached(0, within)
			s.topNCache.items = fullItems
			s.topNCache.connGen = s.connGen
			s.topNCache.dim = s.topNDim
			s.topNCache.lastCalc = now
			s.topNCache.within = within
		}
	} else {
		fullItems = s.calculateTopNUncached(0, within)
	}

	if n > 0 && len(fullItems) > n {
		return fullItems[:n]
	}
	return fullItems
}

type topNAgg struct {
	bytes int64
	conns int
}

func (s *State) topNKey(conn *model.Connection) string {
	switch s.topNDim {
	case components.TopNByDevice:
		if label := ResolveDeviceLabel(conn.Metadata.SourceIP, s.deviceAliases); label != "" {
			return label
		}
		return conn.Metadata.Process
	case components.TopNByDomain:
		if conn.Metadata.Host != "" {
			return conn.Metadata.Host
		}
		if conn.Metadata.SniffHost != "" {
			return conn.Metadata.SniffHost
		}
		return conn.Metadata.DestinationIP
	case components.TopNByExitNode:
		if len(conn.Chains) > 0 && strings.TrimSpace(conn.Chains[0]) != "" {
			return conn.Chains[0]
		}
		return "DIRECT"
	default:
		name := conn.Metadata.Process
		if name == "" {
			name = conn.Metadata.Host
		}
		if name == "" {
			name = conn.Metadata.DestinationIP
		}
		return name
	}
}

// calculateTopNUncached 按流量从高到低汇总，流量相同时按名称排序
func (s State) calculateTopNUncached(n int, within time.Duration) []components.TopNItem {
	stats := make(map[string]topNAgg)
	now := time.Now()

	accumulate := func(conn *model.Connection) {
		key := s.topNKey(conn)
		if key == "" {
			return
		}
		entry := stats[key]
		entry.bytes += conn.Download + conn.Upload
		entry.conns++
		stats[key] = entry
	}

	// 汇总活跃连接
	if s.Connections != nil {
		for i := range s.Connections.Connections {
			accumulate(&s.Connections.Connections[i])
		}
	}

	// 汇总历史连接
	for i := 0; i < s.closedCount; i++ {
		idx := (s.closedHead - 1 - i + common.ClosedConnCap) % common.ClosedConnCap
		closedTime := s.closedTimes[idx]
		if now.Sub(closedTime) <= within {
			accumulate(&s.closedConns[idx])
		}
	}

	items := make([]components.TopNItem, 0, len(stats))
	for k, v := range stats {
		if k != "" && v.bytes > 0 {
			items = append(items, components.TopNItem{Name: k, TotalBytes: v.bytes, ConnCount: v.conns})
		}
	}

	slices.SortFunc(items, func(a, b components.TopNItem) int {
		if a.TotalBytes != b.TotalBytes {
			return cmp.Compare(b.TotalBytes, a.TotalBytes)
		}
		return strings.Compare(a.Name, b.Name)
	})

	if n > 0 && len(items) > n {
		items = items[:n]
	}
	return items
}

// TopNModalMode 返回是否处于 TopN 弹窗模式
func (s State) TopNModalMode() bool { return s.topNModalMode }

func (s *State) closeTopNModal() {
	s.topNModalMode = false
	s.topNModalPanel.Reset()
}
