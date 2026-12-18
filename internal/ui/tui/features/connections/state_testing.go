package connections

import (
	"context"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	tea "github.com/charmbracelet/bubbletea"
)

func (s State) startSiteTests(indices []int, timeout int) (State, tea.Cmd) {
	if len(indices) == 0 {
		return s, nil
	}
	s.CancelTest()
	names := make([]string, len(indices))
	for i, index := range indices {
		names[i] = s.siteTests[index].Name
		s.siteTests[index].Testing = true
	}
	s.siteTestIndices = indices
	s.siteBatch = service.NewTestBatch(names)
	s.testCtx, s.testCancel = context.WithCancel(context.Background())
	return s.launchSiteTests(timeout)
}

func (s State) launchSiteTests(timeout int) (State, tea.Cmd) {
	var cmds []tea.Cmd
	for _, task := range s.siteBatch.Take() {
		if task.Index < 0 || task.Index >= len(s.siteTestIndices) {
			continue
		}
		index := s.siteTestIndices[task.Index]
		if index < 0 || index >= len(s.siteTests) {
			continue
		}
		site := s.siteTests[index]
		ctx, proxyAddr := s.testCtx, s.proxyAddr
		cmds = append(cmds, messages.CoreRequest(s.client, func(_ *service.Client) tea.Msg {
			result := TestSiteDelay(ctx, proxyAddr, site.Name, site.URL, timeout)().(messages.SiteTestMsg)
			result.BatchID, result.TaskID = task.BatchID, task.Index
			return result
		}))
	}
	return s, tea.Batch(cmds...)
}

func (s State) CompleteSiteTest(msg messages.SiteTestMsg) (State, tea.Cmd) {
	if !s.siteBatch.Complete(msg.BatchID, msg.TaskID) {
		return s, nil
	}
	if msg.TaskID < 0 || msg.TaskID >= len(s.siteTestIndices) {
		return s, nil
	}
	index := s.siteTestIndices[msg.TaskID]
	if index < 0 || index >= len(s.siteTests) {
		return s, nil
	}
	s.siteTests[index].Testing = false
	if msg.Err != nil {
		s.siteTests[index].Delay = 0
		s.siteTests[index].Error = "timeout"
	} else {
		s.siteTests[index].Delay = msg.Delay
		s.siteTests[index].Error = ""
	}
	if !s.siteBatch.Active() {
		s.CancelTest()
		return s, nil
	}
	return s.launchSiteTests(s.timeout)
}
