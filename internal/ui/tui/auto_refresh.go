package tui

import (
	"reflect"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/nodes"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	tea "github.com/charmbracelet/bubbletea"
)

func fetchAutoRefresh(client *service.Client, current nodes.State, seq uint64) tea.Cmd {
	return messages.CoreRequest(client, func(client *service.Client) tea.Msg {
		snapshot := nodes.ReadSnapshot(client, true)
		if snapshot.Err != nil {
			return messages.AutoRefreshMsg{Sequence: seq, Err: snapshot.Err}
		}
		return messages.AutoRefreshMsg{Sequence: seq, Result: snapshot.Result, Changed: detectAutoRefreshChange(current, snapshot.Result)}
	})
}

func detectAutoRefreshChange(current nodes.State, result messages.AutoRefreshResult) bool {
	if current.Mode != "" && result.Mode != "" && current.Mode != result.Mode {
		return true
	}
	if !reflect.DeepEqual(current.GroupNames, result.OrderedNames) {
		return true
	}
	if len(current.Groups) != len(result.Groups) {
		return true
	}
	for name, group := range result.Groups {
		currentGroup, ok := current.Groups[name]
		if !ok {
			return true
		}
		if currentGroup.Now != group.Now || !reflect.DeepEqual(currentGroup.All, group.All) {
			return true
		}
	}
	return false
}
