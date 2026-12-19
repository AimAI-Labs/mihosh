package nodes

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	tea "github.com/charmbracelet/bubbletea"
)

func ReadSnapshot(client *service.Client, withMode bool) messages.NodeSnapshotMsg {
	if client == nil {
		return messages.NodeSnapshotMsg{Err: errors.New("client is nil")}
	}
	var snapshot messages.NodeSnapshotMsg
	proxies, proxyErr := client.GetProxies()
	snapshot.Err = proxyErr
	if proxyErr == nil {
		snapshot.HasProxies = true
		snapshot.Result.Proxies = proxies
		snapshot.Result.Groups, snapshot.Result.OrderedNames = model.ProxySnapshot(proxies).Groups()
	}
	if withMode {
		mode := readMode(client)
		snapshot.HasMode = mode.HasMode
		snapshot.Result.Mode = mode.Result.Mode
		snapshot.Err = errors.Join(proxyErr, mode.Err)
	}
	return snapshot
}

func readMode(client *service.Client) messages.NodeSnapshotMsg {
	config, err := client.GetConfigs()
	if err != nil {
		return messages.NodeSnapshotMsg{Err: err}
	}
	return messages.NodeSnapshotMsg{HasMode: true, Result: messages.AutoRefreshResult{Mode: config.Mode}}
}

func FetchSnapshot(client *service.Client, withMode bool) tea.Cmd {
	if client == nil {
		return nil
	}
	snapshot := client.Snapshot()
	seq := messages.NextNodeSequence()
	proxies := messages.CoreRequest(snapshot, func(client *service.Client) tea.Msg {
		result := ReadSnapshot(client, false)
		result.Sequence = seq
		return result
	})
	if !withMode {
		return proxies
	}
	mode := messages.CoreRequest(snapshot, func(client *service.Client) tea.Msg { result := readMode(client); result.Sequence = seq; return result })
	return tea.Batch(proxies, mode)
}

func SelectProxy(client *service.Client, group, proxy string) tea.Cmd {
	return SelectProxyWithDisconnect(client, group, proxy, "none")
}

type proxySwitchCompletedMsg struct {
	snapshot messages.NodeSnapshotMsg
	closed   int
}

type modeSwitchCompletedMsg struct {
	modeMsg messages.ConfigModeMsg
	closed  int
}

type groupUnfixCompletedMsg struct {
	group    string
	snapshot messages.NodeSnapshotMsg
	closed   int
	err      error
}

// UnfixProxyGroup clears a fixed node on an automatic policy group via DELETE /proxies/{group}.
func UnfixProxyGroup(client *service.Client, group, policy string) tea.Cmd {
	if client == nil {
		return func() tea.Msg { return groupUnfixCompletedMsg{group: group, err: fmt.Errorf("client is nil")} }
	}
	return messages.CoreRequest(client, func(client *service.Client) tea.Msg {
		if err := client.UnfixProxy(group); err != nil {
			return groupUnfixCompletedMsg{group: group, err: err}
		}
		closed := closeConnectionsForPolicy(client, policy, group)
		seq := messages.NextNodeSequence()
		result := ReadSnapshot(client, false)
		result.Sequence = seq
		return groupUnfixCompletedMsg{group: group, snapshot: result, closed: closed}
	})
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

func closeConnectionsForPolicy(client *service.Client, policy, groupName string) int {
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

// SelectProxyWithDisconnect switches a policy group node and closes stale connections
// according to the configured auto-disconnect strategy.
func SelectProxyWithDisconnect(client *service.Client, group, proxy, policy string) tea.Cmd {
	if client == nil {
		return func() tea.Msg { return messages.ErrMsg{Err: fmt.Errorf("client is nil")} }
	}
	return messages.CoreRequest(client, func(client *service.Client) tea.Msg {
		if err := client.SelectProxy(group, proxy); err != nil {
			return messages.ErrMsg{Err: err}
		}
		closed := closeConnectionsForPolicy(client, policy, group)
		seq := messages.NextNodeSequence()
		result := ReadSnapshot(client, false)
		result.Sequence = seq
		if closed > 0 {
			return proxySwitchCompletedMsg{snapshot: result, closed: closed}
		}
		return result
	})
}

func TestProxy(ctx context.Context, client *service.Client, task service.TestTask, testURL string, timeout int) tea.Cmd {
	return messages.CoreRequest(client, func(client *service.Client) (msg tea.Msg) {
		result := messages.TestDoneMsg{Name: task.Name, Delay: -1, TestURL: testURL, BatchID: task.BatchID, TaskID: task.Index}
		defer func() {
			if r := recover(); r != nil {
				result.Err = fmt.Errorf("panic in TestProxy: %v", r)
				result.Delay = -1
			}
			msg = result
		}()
		if client == nil {
			result.Err = fmt.Errorf("client is nil")
			return
		}
		result.Delay, result.Err = client.TestProxyDelayContext(ctx, task.Name, testURL, timeout)
		if result.Err != nil {
			result.Delay = -1
		}
		return
	})
}

func UpdateConfigMode(client *service.Client, mode string) tea.Cmd {
	return UpdateConfigModeWithDisconnect(client, mode, "none")
}

// UpdateConfigModeWithDisconnect switches the core proxy mode and closes connections when policy == "all".
func UpdateConfigModeWithDisconnect(client *service.Client, mode, policy string) tea.Cmd {
	if client == nil {
		return nil
	}
	return messages.CoreRequest(client, func(client *service.Client) tea.Msg {
		err := client.UpdateConfig(model.UpdateConfigRequest{Mode: mode})
		if err != nil {
			return messages.ErrMsg{Err: err}
		}
		closed := 0
		if policy == "all" {
			closed = closeConnectionsForPolicy(client, "all", "")
		}
		modeMsg := messages.ConfigModeMsg{Mode: mode}
		if closed > 0 {
			return modeSwitchCompletedMsg{modeMsg: modeMsg, closed: closed}
		}
		return modeMsg
	})
}
