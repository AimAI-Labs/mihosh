package tui

import (
	"fmt"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
)

type detailTransfer struct {
	host, id string
	up, down int64
}

type detailConnectionCache struct {
	snapshot  *model.ConnectionsResponse
	metric    string
	transfers []detailTransfer
	up, down  int64
	protocols string
	outbounds []countPair
	sources   []countPair
}

func (m Model) detailConnectionStats(metric string) *detailConnectionCache {
	snapshot := m.connsState.Connections
	cache := m.statusMenu.connectionCache
	if cache == nil {
		cache = &detailConnectionCache{}
	} else if cache.snapshot == snapshot && cache.metric == metric {
		return cache
	}
	*cache = detailConnectionCache{snapshot: snapshot, metric: metric}
	conns := connList(snapshot)
	if metric == "connections" {
		cache.countConnections(conns)
		return cache
	}

	for i := range conns {
		c := &conns[i]
		up, down := c.Upload, c.Download
		if metric == "speed" {
			up, down = c.UploadSpeed, c.DownloadSpeed
			if up <= 0 && down <= 0 {
				continue
			}
		} else {
			cache.up += up
			cache.down += down
		}
		candidate := detailTransfer{host: connDisplayHost(*c), id: c.ID, up: up, down: down}
		cache.transfers = keepTopThree(cache.transfers, candidate, func(a, b detailTransfer) bool {
			if a.up+a.down != b.up+b.down {
				return a.up+a.down > b.up+b.down
			}
			if a.host != b.host {
				return a.host < b.host
			}
			return a.id < b.id
		})
	}
	return cache
}

func (c *detailConnectionCache) countConnections(conns []model.Connection) {
	var tcp, udp, other int
	outbounds := make(map[string]int)
	sources := make(map[string]int)
	for i := range conns {
		conn := &conns[i]
		network := conn.Metadata.Network
		switch {
		case strings.EqualFold(network, "tcp"):
			tcp++
		case strings.EqualFold(network, "udp"):
			udp++
		default:
			other++
		}
		outbound := "DIRECT"
		if len(conn.Chains) > 0 && conn.Chains[0] != "" {
			outbound = conn.Chains[0]
		}
		outbounds[outbound]++
		sources[connDisplayHost(*conn)]++
	}
	c.protocols = fmt.Sprintf("TCP %d · UDP %d", tcp, udp)
	if other > 0 {
		c.protocols += fmt.Sprintf(" · Other %d", other)
	}
	c.outbounds = topCounts(outbounds)
	c.sources = topCounts(sources)
}

func keepTopThree[T any](top []T, item T, before func(T, T) bool) []T {
	i := len(top)
	for i > 0 && before(item, top[i-1]) {
		i--
	}
	if i == 3 {
		return top
	}
	if len(top) < 3 {
		top = append(top, item)
	}
	copy(top[i+1:], top[i:])
	top[i] = item
	return top
}
