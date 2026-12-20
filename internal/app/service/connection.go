package service

import (
	"slices"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/domain/port"
)

// ConnectionService 连接监控服务
type ConnectionService struct {
	client port.ConnectionAPI
}

// NewConnectionService 创建连接服务
func NewConnectionService(client port.ConnectionAPI) *ConnectionService {
	return &ConnectionService{
		client: client,
	}
}

// GetConnections 获取连接信息
func (s *ConnectionService) GetConnections() (*model.ConnectionsResponse, error) {
	return s.client.GetConnections()
}

// CloseConnection 关闭指定连接
func (s *ConnectionService) CloseConnection(id string) error {
	return s.client.CloseConnection(id)
}

// CloseAllConnections 关闭所有连接
func (s *ConnectionService) CloseAllConnections() error {
	return s.client.CloseAllConnections()
}

// MatchConnectionsForDisconnect selects connection IDs to close according to
// auto_disconnect_on_switch ("none", "group", or "all").
func MatchConnectionsForDisconnect(conns []model.Connection, policy, groupName string) []string {
	switch policy {
	case "all":
		ids := make([]string, 0, len(conns))
		for _, c := range conns {
			if c.ID != "" {
				ids = append(ids, c.ID)
			}
		}
		return ids
	case "group":
		if groupName == "" {
			return nil
		}
		var ids []string
		for _, c := range conns {
			if c.ID != "" && slices.Contains(c.Chains, groupName) {
				ids = append(ids, c.ID)
			}
		}
		return ids
	default:
		return nil
	}
}

// CloseConnectionsForPolicy closes active connections matching policy ("all" or "group")
// and returns the count closed.
func CloseConnectionsForPolicy(client port.ConnectionAPI, policy, groupName string) int {
	if client == nil {
		return 0
	}
	switch policy {
	case "all":
		resp, err := client.GetConnections()
		count := 0
		if err == nil && resp != nil {
			count = len(resp.Connections)
		}
		if err := client.CloseAllConnections(); err != nil {
			return 0
		}
		return count
	case "group":
		resp, err := client.GetConnections()
		if err != nil || resp == nil {
			return 0
		}
		ids := MatchConnectionsForDisconnect(resp.Connections, "group", groupName)
		closed := 0
		for _, id := range ids {
			if client.CloseConnection(id) == nil {
				closed++
			}
		}
		return closed
	default:
		return 0
	}
}
