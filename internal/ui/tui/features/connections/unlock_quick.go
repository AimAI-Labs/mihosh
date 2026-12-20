package connections

import (
	"context"
	"errors"
	"slices"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
)

type unlockQuickPane uint8

const (
	unlockQuickClosed unlockQuickPane = iota
	unlockQuickNodes
	unlockQuickSites
	unlockQuickResults
)

type unlockQuickView struct {
	pane                         unlockQuickPane
	nodes                        []model.UnlockNode
	sites                        []string
	selectedNodes, selectedSites []bool
	nodeCount, siteCount         int
	cursor, column, done         int
	nodeCursor, siteCursor       int
	selectionScroll              [unlockQuickResults]int
	rows                         []model.UnlockNode
	columns                      []int
	results                      []model.UnlockResult
	loading, running             bool
	status                       string
}

type unlockQuickState struct {
	unlockQuickView
	ctx          context.Context
	cancel       context.CancelFunc
	batch        service.TestBatch
	customProbes []model.CustomUnlockProbe
	proxies      []string
}

func (u unlockState) view() unlockView {
	v := u.unlockView
	v.quickView = u.quick.unlockQuickView
	return v
}

func (q *unlockQuickState) stop() {
	if q.cancel != nil {
		q.cancel()
	}
	q.ctx, q.cancel = nil, nil
	q.proxies = nil
	q.loading, q.running = false, false
	q.batch.Cancel()
}

func (s State) openQuickUnlock() (State, tea.Cmd) {
	q := &s.unlock.quick
	q.stop()
	sites := service.UnlockServiceNames()
	customCount := len(s.customUnlockProbes)
	custom := slices.Clone(s.customUnlockProbes)
	for _, probe := range custom {
		sites = append(sites, probe.Name)
	}
	*q = unlockQuickState{unlockQuickView: unlockQuickView{
		pane: unlockQuickNodes, sites: sites, selectedSites: make([]bool, len(sites)), siteCount: len(sites), loading: true,
	}, customProbes: custom}
	_ = customCount
	for i := range q.selectedSites {
		q.selectedSites[i] = true
	}
	q.ctx, q.cancel = context.WithCancel(context.Background())
	ctx := q.ctx
	return s, messages.CoreRequest(s.client, func(client *service.Client) tea.Msg {
		nodes, err := service.UnlockBatchNodes(ctx, client)
		return messages.UnlockBatchNodesMsg{Context: ctx, Nodes: nodes, Err: err}
	})
}

func (s State) applyQuickNodes(msg messages.UnlockBatchNodesMsg) State {
	q := &s.unlock.quick
	if !q.loading || msg.Context != q.ctx {
		return s
	}
	q.stop()
	if msg.Err != nil {
		q.status = "load_failed"
		return s
	}
	q.nodes = msg.Nodes
	q.selectedNodes = make([]bool, len(q.nodes))
	if len(q.nodes) == 0 {
		q.status = "no_nodes"
	}
	return s
}

func (q *unlockQuickState) selectPane(pane unlockQuickPane) {
	if pane == q.pane {
		return
	}
	switch q.pane {
	case unlockQuickNodes:
		q.nodeCursor = q.cursor
	case unlockQuickSites:
		q.siteCursor = q.cursor
	}
	q.cursor = q.cursorFor(pane)
	q.pane = pane
}

func (q unlockQuickView) cursorFor(pane unlockQuickPane) int {
	if pane == q.pane {
		return q.cursor
	}
	switch pane {
	case unlockQuickNodes:
		return q.nodeCursor
	case unlockQuickSites:
		return q.siteCursor
	}
	return 0
}

func (q unlockQuickView) selected(pane unlockQuickPane) []bool {
	if pane == unlockQuickSites {
		return q.selectedSites
	}
	return q.selectedNodes
}

func (q *unlockQuickState) move(delta, height int) {
	if q.pane == unlockQuickResults {
		q.cursor = max(0, min(q.cursor+delta, len(q.rows)-1))
		return
	}
	count := len(q.selected(q.pane))
	capacity := unlockQuickSelectionCapacity(height - 1)
	start := q.selectionWindow(q.pane, capacity).Start
	q.cursor = max(0, min(q.cursor+delta, count-1))
	if capacity > 0 {
		q.selectionScroll[q.pane] = common.ResolveListWindow(count, q.cursor, start, capacity).Start
	}
}

func (q *unlockQuickState) toggle() {
	selection := q.selected(q.pane)
	if q.cursor >= len(selection) {
		return
	}
	count, limit := &q.nodeCount, service.MaxUnlockBatchNodes
	if q.pane == unlockQuickSites {
		count, limit = &q.siteCount, len(selection)
	}
	if selection[q.cursor] {
		selection[q.cursor] = false
		*count -= 1
		q.status = ""
	} else if *count < limit {
		selection[q.cursor] = true
		*count += 1
		q.status = ""
	} else {
		q.status = "node_limit"
	}
}

func (q *unlockQuickState) toggleAllSites() {
	all := q.siteCount != len(q.selectedSites)
	for i := range q.selectedSites {
		q.selectedSites[i] = all
	}
	q.siteCount = 0
	if all {
		q.siteCount = len(q.selectedSites)
	}
	q.status = ""
}

func (s State) handleQuickKey(msg tea.KeyMsg) (State, tea.Cmd) {
	q := &s.unlock.quick
	switch msg.String() {
	case "esc", "q":
		return s.backQuickUnlock(), nil
	case "up", "k":
		q.move(-1, s.unlock.height)
	case "down", "j":
		q.move(1, s.unlock.height)
	case "pgup":
		q.move(-10, s.unlock.height)
	case "pgdown":
		q.move(10, s.unlock.height)
	case "left", "h":
		if q.pane == unlockQuickResults {
			q.column = max(0, q.column-1)
		} else {
			q.selectPane(unlockQuickNodes)
		}
	case "right", "l":
		if q.pane == unlockQuickResults {
			q.column = min(len(q.columns)-1, q.column+1)
		} else {
			q.selectPane(unlockQuickSites)
		}
	case "tab":
		if q.pane == unlockQuickNodes {
			q.selectPane(unlockQuickSites)
		} else if q.pane == unlockQuickSites {
			q.selectPane(unlockQuickNodes)
		}
	case " ":
		if q.pane != unlockQuickResults {
			q.toggle()
		}
	case "a":
		if q.pane != unlockQuickResults {
			q.selectPane(unlockQuickSites)
			q.toggleAllSites()
		}
	case "enter":
		return s.startQuickUnlock()
	}
	return s, nil
}

func (s State) backQuickUnlock() State {
	q := &s.unlock.quick
	if q.running {
		q.stop()
		q.status = "canceled"
	} else if q.pane == unlockQuickResults {
		q.selectPane(unlockQuickNodes)
		q.status = ""
	} else {
		q.stop()
		*q = unlockQuickState{}
	}
	return s
}

func (s State) startQuickUnlock() (State, tea.Cmd) {
	q := &s.unlock.quick
	if q.loading || q.pane == unlockQuickResults {
		return s, nil
	}
	if q.nodeCount == 0 || q.siteCount == 0 {
		q.status = "select_required"
		return s, nil
	}
	s.CancelTest()
	q.selectPane(unlockQuickResults)
	q.rows, q.columns, q.column, q.done = nil, nil, 0, 0
	for i, selected := range q.selectedNodes {
		if selected {
			q.rows = append(q.rows, q.nodes[i])
		}
	}
	for i, selected := range q.selectedSites {
		if selected {
			q.columns = append(q.columns, i)
		}
	}
	q.results = make([]model.UnlockResult, len(q.rows)*len(q.columns))
	q.running, q.status = true, "starting"
	q.ctx, q.cancel = context.WithCancel(context.Background())
	ctx, nodes := q.ctx, slices.Clone(q.rows)
	return s, messages.CoreRequest(s.client, func(client *service.Client) tea.Msg {
		proxies, err := service.StartUnlockBatch(ctx, client, nodes)
		return messages.UnlockBatchReadyMsg{Context: ctx, Proxies: proxies, Err: err}
	})
}

func (s State) applyQuickProxies(msg messages.UnlockBatchReadyMsg) (State, tea.Cmd) {
	q := &s.unlock.quick
	if !q.running || msg.Context != q.ctx {
		return s, nil
	}
	if msg.Err != nil || len(msg.Proxies) != len(q.rows) {
		q.stop()
		q.status = "start_failed"
		if errors.Is(msg.Err, service.ErrUnlockLocalCore) {
			q.status = "local_required"
		}
		return s, nil
	}
	q.status = ""
	q.proxies = msg.Proxies
	names := make([]string, len(q.results))
	for i := range names {
		names[i] = q.sites[q.columns[i%len(q.columns)]]
	}
	q.batch = service.NewTestBatch(names)
	return s.launchQuickChecks()
}

func (s State) launchQuickChecks() (State, tea.Cmd) {
	q := &s.unlock.quick
	builtInCount := len(service.UnlockServiceNames())
	custom := slices.Clone(q.customProbes)
	var cmds []tea.Cmd
	for _, task := range q.batch.Take() {
		ctx, proxy := q.ctx, q.proxies[task.Index/len(q.columns)]
		site := q.columns[task.Index%len(q.columns)]
		cmds = append(cmds, messages.CoreRequest(s.client, func(_ *service.Client) tea.Msg {
			var res model.UnlockResult
			if site >= builtInCount && site-builtInCount < len(custom) {
				res = service.CheckCustomUnlock(ctx, proxy, custom[site-builtInCount])
			} else {
				res = service.CheckUnlock(ctx, proxy, site)
			}
			return messages.UnlockTestMsg{
				BatchID: task.BatchID, TaskID: task.Index, Result: res,
			}
		}))
	}
	return s, tea.Batch(cmds...)
}

func (s State) completeQuickCheck(msg messages.UnlockTestMsg) (State, tea.Cmd) {
	q := &s.unlock.quick
	if !q.batch.Complete(msg.BatchID, msg.TaskID) {
		return s, nil
	}
	q.results[msg.TaskID] = msg.Result
	q.done++
	if !q.batch.Active() {
		q.stop()
		return s, nil
	}
	return s.launchQuickChecks()
}

func quickUnlockStatus(key string) string {
	return i18n.T("conns.unlock.batch." + key)
}
