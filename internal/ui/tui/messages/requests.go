package messages

import (
	"sync/atomic"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	tea "github.com/charmbracelet/bubbletea"
)

var nodeSequence atomic.Uint64

// NextNodeSequence orders snapshot reads at dispatch and writes at confirmation.
func NextNodeSequence() uint64 { return nodeSequence.Add(1) }

// CoreRequest binds every step and the completion (including errors) to one target.
func CoreRequest(client *service.Client, request func(*service.Client) tea.Msg) tea.Cmd {
	if client == nil {
		return func() tea.Msg { return request(nil) }
	}
	snapshot := client.Snapshot()
	return func() tea.Msg {
		return CoreHTTPMsg{Generation: snapshot.Generation(), Payload: request(snapshot)}
	}
}
