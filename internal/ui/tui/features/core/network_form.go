package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const acceleratorField = 1

var acceleratorPresets = [...]service.Accelerator{
	service.DefaultAccelerators()[0],
	{URL: "https://ghfast.top/", Asset: true},
	{URL: "https://gh.chjina.com/", Asset: true},
}

type networkForm struct {
	configured   []service.Accelerator
	clicks       common.DoubleClickDetector[struct{}]
	pendingClick messages.CoreAcceleratorClickTimeoutMsg
	ctx          context.Context
	cancel       context.CancelFunc
	generation   uint64
	probes       [len(acceleratorPresets)]acceleratorProbe
}

type acceleratorProbe struct {
	latency time.Duration
	pending bool
	failed  bool
}

func (n *networkForm) close() {
	if n.cancel != nil {
		n.cancel()
		*n = networkForm{generation: n.generation + 1}
	}
}

func sameAccelerator(a, b string) bool {
	return strings.EqualFold(strings.TrimSuffix(a, "/"), strings.TrimSuffix(b, "/"))
}

func (s State) acceleratorURLs() []string {
	var urls []string
	for raw := range strings.SplitSeq(s.fields[acceleratorField].Value(), ",") {
		if url := strings.TrimSpace(raw); url != "" {
			urls = append(urls, url)
		}
	}
	return urls
}

func (s State) selectedAccelerator() int {
	urls := s.acceleratorURLs()
	if len(urls) == 0 {
		return -1
	}
	return slices.IndexFunc(acceleratorPresets[:], func(p service.Accelerator) bool {
		return sameAccelerator(p.URL, urls[0])
	})
}

func (s State) selectAccelerator(index int) State {
	selected := s.selectedAccelerator()
	if index == selected {
		return s
	}
	urls := s.acceleratorURLs()
	if selected >= 0 {
		urls = urls[1:]
	}
	address := acceleratorPresets[index].URL
	urls = slices.DeleteFunc(urls, func(url string) bool { return sameAccelerator(url, address) })
	value := strings.Join(append([]string{address}, urls...), ",")
	if utf8.RuneCountInString(value) > s.fields[acceleratorField].CharLimit {
		s.formErr = errors.New(i18n.T("core.accelerator_limit"))
		return s
	}
	s.fields[acceleratorField].SetValue(value)
	s.fields[acceleratorField].CursorStart()
	s.formErr = nil
	return s
}

func (s State) configuredAccelerators() []service.Accelerator {
	gateways := []service.Accelerator{}
	for _, address := range s.acceleratorURLs() {
		gateway := service.Accelerator{URL: address, Metadata: true, Asset: true}
		for _, known := range [][]service.Accelerator{acceleratorPresets[:], s.networkForm.configured} {
			if i := slices.IndexFunc(known, func(a service.Accelerator) bool { return sameAccelerator(a.URL, address) }); i >= 0 {
				gateway.Metadata, gateway.Asset = known[i].Metadata, known[i].Asset
			}
		}
		gateways = append(gateways, gateway)
	}
	return gateways
}

func (s State) clickAccelerator(index int, now time.Time) (State, tea.Cmd) {
	if s.networkForm.clicks.IsDoubleClick(struct{}{}, index, now) {
		s.networkForm.clicks = common.DoubleClickDetector[struct{}]{}
		s.networkForm.pendingClick = messages.CoreAcceleratorClickTimeoutMsg{}
		return s.selectAccelerator(index), nil
	}
	var probe tea.Cmd
	if pending := s.networkForm.pendingClick; !pending.At.IsZero() {
		s, probe = s.probeAccelerator(pending.Index)
	}
	click := messages.CoreAcceleratorClickTimeoutMsg{Generation: s.networkForm.generation, Index: index, At: now}
	s.networkForm.pendingClick = click
	return s, tea.Batch(probe, tea.Tick(common.DefaultDoubleClickThreshold, func(time.Time) tea.Msg { return click }))
}

func (s State) probeAccelerator(index int) (State, tea.Cmd) {
	if index < 0 || s.networkForm.probes[index].pending {
		return s, nil
	}
	s.networkForm.probes[index] = acceleratorProbe{pending: true}
	ctx, generation := s.networkForm.ctx, s.networkForm.generation
	return s, func() tea.Msg {
		latency, err := service.ProbeAccelerator(ctx, acceleratorPresets[index].URL)
		return messages.CoreAcceleratorProbeMsg{Generation: generation, Index: index, Latency: latency, Err: err}
	}
}

func (s State) acceleratorButtons(width, y int) ([]string, []releaseControl) {
	t := theme.Current()
	muted := common.TokyoMutedStyle()
	button := lipgloss.NewStyle().Foreground(theme.Resolve(t.Info)).Background(theme.Resolve(t.Overlay))
	selected := lipgloss.NewStyle().Foreground(theme.Resolve(t.Primary)).Background(theme.Resolve(t.Selected)).Bold(true)
	active := s.selectedAccelerator()
	var rows []string
	var controls []releaseControl
	var row string
	x := 0
	const statusWidth = 6
	for i, preset := range acceleratorPresets {
		host := strings.TrimSuffix(strings.TrimPrefix(preset.URL, "https://"), "/")
		if lipgloss.Width(host)+statusWidth+3 <= width {
			host = " " + host + " "
		}
		style := button
		if i == active {
			style = selected
		}
		status, statusStyle := "—", muted
		probe := s.networkForm.probes[i]
		switch {
		case probe.pending:
			status = "…"
		case probe.failed:
			status, statusStyle = i18n.T("core.accelerator_unavailable"), lipgloss.NewStyle().Foreground(theme.Resolve(t.Danger))
		case probe.latency > 0:
			status, statusStyle = fmt.Sprintf("%dms", max(int64(1), probe.latency.Milliseconds())), lipgloss.NewStyle().Foreground(theme.Resolve(t.Success))
		}
		itemWidth := lipgloss.Width(host) + 1 + statusWidth
		if x > 0 && x+1+itemWidth > width {
			rows = append(rows, row)
			row, x = "", 0
		}
		if x > 0 {
			row += " "
			x++
		}
		row += style.Render(host) + " " + statusStyle.Render(common.PadString(status, statusWidth))
		controls = append(controls, releaseControl{
			actionHit: actionHit{x: 2 + x, y: y + len(rows), width: itemWidth, height: 1, index: i},
			action:    "accelerator",
		})
		x += itemWidth
	}
	return append(rows, row), controls
}
