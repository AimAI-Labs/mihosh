package nodes

import (
	"context"
	"errors"
	"fmt"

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
	if client == nil {
		return func() tea.Msg { return messages.ErrMsg{Err: fmt.Errorf("client is nil")} }
	}
	return messages.CoreRequest(client, func(client *service.Client) tea.Msg {
		if err := client.SelectProxy(group, proxy); err != nil {
			return messages.ErrMsg{Err: err}
		}
		seq := messages.NextNodeSequence()
		result := ReadSnapshot(client, false)
		result.Sequence = seq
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
	if client == nil {
		return nil
	}
	return messages.CoreRequest(client, func(client *service.Client) tea.Msg {
		err := client.UpdateConfig(model.UpdateConfigRequest{Mode: mode})
		if err != nil {
			return messages.ErrMsg{Err: err}
		}
		return messages.ConfigModeMsg{Mode: mode}
	})
}
