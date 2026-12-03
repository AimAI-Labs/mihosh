package tui

import (
	"fmt"
	"runtime"
	"runtime/metrics"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/styles"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/AimAI-Labs/mihosh/pkg/utils"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type appMemoryStats struct {
	Net        int64
	Total      int64
	Released   int64
	HeapLive   int64
	HeapIdle   int64
	Stacks     int64
	GCGoal     int64
	GCCycles   uint64
	Goroutines int
}

func readAppMemoryStats() appMemoryStats {
	samples := [8]metrics.Sample{
		{Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/released:bytes"},
		{Name: "/gc/heap/live:bytes"},
		{Name: "/memory/classes/heap/free:bytes"},
		{Name: "/memory/classes/heap/unused:bytes"},
		{Name: "/memory/classes/heap/stacks:bytes"},
		{Name: "/gc/heap/goal:bytes"},
		{Name: "/gc/cycles/total:gc-cycles"},
	}
	metrics.Read(samples[:])
	uintVal := func(idx int) uint64 {
		if samples[idx].Value.Kind() != metrics.KindUint64 {
			return 0
		}
		return samples[idx].Value.Uint64()
	}
	total := int64(uintVal(0))
	released := int64(uintVal(1))
	return appMemoryStats{
		Net:        max(0, total-released),
		Total:      total,
		Released:   released,
		HeapLive:   int64(uintVal(2)),
		HeapIdle:   int64(uintVal(3)) + int64(uintVal(4)),
		Stacks:     int64(uintVal(5)),
		GCGoal:     int64(uintVal(6)),
		GCCycles:   uintVal(7),
		Goroutines: runtime.NumGoroutine(),
	}
}

type detailPalette struct {
	muted   lipgloss.Style
	value   lipgloss.Style
	up      lipgloss.Style
	down    lipgloss.Style
	warning lipgloss.Style
	accent  lipgloss.Style
}

func newDetailPalette() detailPalette {
	return detailPalette{
		muted:   lipgloss.NewStyle().Foreground(theme.Resolve(styles.Gray())),
		value:   lipgloss.NewStyle().Foreground(theme.Resolve(styles.Text())),
		up:      lipgloss.NewStyle().Foreground(theme.Resolve(styles.Success())),
		down:    lipgloss.NewStyle().Foreground(theme.Resolve(styles.Primary())),
		warning: lipgloss.NewStyle().Foreground(theme.Resolve(styles.Warning())),
		accent:  lipgloss.NewStyle().Foreground(theme.Resolve(styles.Secondary())).Bold(true),
	}
}

func (m Model) metricDetailRows(metric string, inner int) []string {
	p := newDetailPalette()
	var rows []string
	switch metric {
	case "speed":
		rows = m.speedDetailRows(inner, p)
	case "total":
		rows = m.totalDetailRows(inner, p)
	case "core_memory":
		rows = m.coreMemoryDetailRows(inner, p)
	case "connections":
		rows = m.connectionsDetailRows(inner, p)
	case "app_memory":
		rows = appMemoryDetailRows(inner, p)
	case "peak":
		rows = m.peakDetailRows(inner, p)
	}
	if len(rows) == 0 {
		rows = []string{p.muted.Render("--")}
	}
	for i := range rows {
		if inner > 0 {
			rows[i] = ansi.Truncate(rows[i], inner, "…")
		}
	}
	return rows
}

func (m Model) linkStatusText() string {
	if m.connectionChecking || !m.connectionChecked && m.client != nil {
		return i18n.T("statusbar.connecting")
	}
	if m.connectionChecked && !m.connectionReady {
		return i18n.T("statusbar.disconnected")
	}
	return ""
}

func formatDetailKV(label, val string, inner int, p detailPalette) string {
	if inner <= 0 {
		return ""
	}
	labelW := min(18, max(10, inner/3))
	if labelW >= inner-2 {
		labelW = max(1, inner/2)
	}
	padded := common.PadString(ansi.Truncate(label, labelW, "…"), labelW)
	return p.muted.Render(padded) + " " + val
}

func detailSectionHeader(title string, p detailPalette) string {
	return p.accent.Render(title)
}

func renderSparkline(values []int64, width int) string {
	if width <= 0 || len(values) == 0 {
		return "--"
	}
	blocks := []rune("▁▂▃▄▅▆▇█")
	start := max(0, len(values)-width)
	window := values[start:]
	maxVal := int64(0)
	for _, v := range window {
		if v > maxVal {
			maxVal = v
		}
	}
	var b strings.Builder
	b.Grow(len(window) * 3)
	for _, v := range window {
		if v <= 0 || maxVal <= 0 {
			b.WriteRune(blocks[0])
			continue
		}
		idx := int((v * int64(len(blocks)-1)) / maxVal)
		if idx < 0 {
			idx = 0
		} else if idx >= len(blocks) {
			idx = len(blocks) - 1
		}
		b.WriteRune(blocks[idx])
	}
	return b.String()
}

func renderIntSparkline(values []int, width int) string {
	if len(values) == 0 {
		return "--"
	}
	converted := make([]int64, len(values))
	for i, v := range values {
		converted[i] = int64(v)
	}
	return renderSparkline(converted, width)
}

func sparklineWidth(inner int) int {
	labelW := min(18, max(10, inner/3))
	return max(6, inner-labelW-1)
}

func int64Stats(values []int64) (minV, maxV, avgV int64) {
	if len(values) == 0 {
		return 0, 0, 0
	}
	minV, maxV = values[0], values[0]
	var sum int64
	for _, v := range values {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
		sum += v
	}
	avgV = sum / int64(len(values))
	return minV, maxV, avgV
}

func intStats(values []int) (maxV, avgV int) {
	if len(values) == 0 {
		return 0, 0
	}
	maxV = values[0]
	sum := 0
	for _, v := range values {
		if v > maxV {
			maxV = v
		}
		sum += v
	}
	return maxV, sum / len(values)
}

func connDisplayHost(c model.Connection) string {
	for _, candidate := range []string{c.Metadata.Host, c.Metadata.SniffHost, c.Metadata.DestinationIP, c.Metadata.Process} {
		if candidate != "" {
			return candidate
		}
	}
	return "--"
}

func connList(resp *model.ConnectionsResponse) []model.Connection {
	if resp == nil {
		return nil
	}
	return resp.Connections
}

func (m Model) speedDetailRows(inner int, p detailPalette) []string {
	linkStatus := m.linkStatusText()
	var rows []string
	if linkStatus != "" {
		rows = append(rows, formatDetailKV(i18n.T("statusbar.detail.status"), p.warning.Render(linkStatus), inner, p))
	}

	var curUp, curDown, avgUp, avgDown, peakUp, peakDown int64
	var upHist, downHist []int64
	if linkStatus == "" && m.chartData != nil {
		upHist = m.chartData.SpeedUpHistory
		downHist = m.chartData.SpeedDownHistory
		if len(upHist) > 0 {
			curUp = upHist[len(upHist)-1]
			_, peakUp, avgUp = int64Stats(upHist)
		}
		if len(downHist) > 0 {
			curDown = downHist[len(downHist)-1]
			_, peakDown, avgDown = int64Stats(downHist)
		}
	}

	if linkStatus == "" && len(upHist) > 0 && len(downHist) > 0 {
		rows = append(rows,
			formatDetailKV(i18n.T("statusbar.detail.current_up"), p.up.Render("↑"+utils.FormatBytes(curUp)+"/s"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.current_down"), p.down.Render("↓"+utils.FormatBytes(curDown)+"/s"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.combined_speed"), p.value.Render(utils.FormatBytes(curUp+curDown)+"/s"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.recent_avg"), p.up.Render("↑"+utils.FormatBytes(avgUp)+"/s")+"  "+p.down.Render("↓"+utils.FormatBytes(avgDown)+"/s"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.recent_peak"), p.up.Render("↑"+utils.FormatBytes(peakUp)+"/s")+"  "+p.down.Render("↓"+utils.FormatBytes(peakDown)+"/s"), inner, p),
		)
	} else {
		rows = append(rows,
			formatDetailKV(i18n.T("statusbar.detail.current_up"), p.muted.Render("↑--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.current_down"), p.muted.Render("↓--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.combined_speed"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.recent_avg"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.recent_peak"), p.muted.Render("--"), inner, p),
		)
	}

	sw := sparklineWidth(inner)
	rows = append(rows,
		formatDetailKV(i18n.T("statusbar.detail.up_trend"), p.up.Render(renderSparkline(upHist, sw)), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.down_trend"), p.down.Render(renderSparkline(downHist, sw)), inner, p),
		detailSectionHeader(i18n.T("statusbar.detail.top_transfers"), p),
	)

	var active []model.Connection
	if linkStatus == "" {
		for _, c := range connList(m.connsState.Connections) {
			if c.UploadSpeed > 0 || c.DownloadSpeed > 0 {
				active = append(active, c)
			}
		}
		sort.Slice(active, func(i, j int) bool {
			si := active[i].UploadSpeed + active[i].DownloadSpeed
			sj := active[j].UploadSpeed + active[j].DownloadSpeed
			if si != sj {
				return si > sj
			}
			hi, hj := connDisplayHost(active[i]), connDisplayHost(active[j])
			if hi != hj {
				return hi < hj
			}
			return active[i].ID < active[j].ID
		})
	}
	if len(active) == 0 {
		rows = append(rows, "  "+p.muted.Render(i18n.T("statusbar.detail.no_transfers")))
		return rows
	}
	for i := 0; i < min(3, len(active)); i++ {
		c := active[i]
		rate := p.up.Render("↑"+utils.FormatBytes(c.UploadSpeed)+"/s") + " " + p.down.Render("↓"+utils.FormatBytes(c.DownloadSpeed)+"/s")
		rateW := lipgloss.Width(rate)
		nameMax := max(6, inner-rateW-4)
		name := common.PadString(ansi.Truncate(connDisplayHost(c), nameMax, "…"), nameMax)
		rows = append(rows, fmt.Sprintf("  %s %s", p.value.Render(name), rate))
	}
	return rows
}

func (m Model) totalDetailRows(inner int, p detailPalette) []string {
	linkStatus := m.linkStatusText()
	var rows []string
	if linkStatus != "" {
		rows = append(rows, formatDetailKV(i18n.T("statusbar.detail.status"), p.warning.Render(linkStatus), inner, p))
	}

	conns := m.connsState.Connections
	if linkStatus != "" || conns == nil {
		rows = append(rows,
			formatDetailKV(i18n.T("statusbar.detail.total_traffic"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.total_up"), p.muted.Render("↑--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.total_down"), p.muted.Render("↓--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.ratio"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.active_traffic"), p.muted.Render("--"), inner, p),
			detailSectionHeader(i18n.T("statusbar.detail.top_traffic"), p),
			"  "+p.muted.Render(i18n.T("statusbar.detail.no_connections")),
		)
		return rows
	}

	upTotal := max(0, conns.UploadTotal)
	downTotal := max(0, conns.DownloadTotal)
	grandTotal := upTotal + downTotal
	upPct, downPct := 0.0, 0.0
	if grandTotal > 0 {
		upPct = float64(upTotal) * 100 / float64(grandTotal)
		downPct = float64(downTotal) * 100 / float64(grandTotal)
	}
	barW := sparklineWidth(inner)
	ratioBar := p.muted.Render("--")
	if grandTotal > 0 && barW >= 4 {
		upCells := int(float64(barW)*float64(upTotal)/float64(grandTotal) + 0.5)
		upCells = max(0, min(barW, upCells))
		if upTotal > 0 && upCells == 0 {
			upCells = 1
		}
		if downTotal > 0 && upCells == barW {
			upCells = barW - 1
		}
		downCells := barW - upCells
		ratioBar = p.up.Render(strings.Repeat("█", upCells)) + p.down.Render(strings.Repeat("█", downCells))
	}

	var activeUp, activeDown int64
	for _, c := range conns.Connections {
		activeUp += c.Upload
		activeDown += c.Download
	}

	rows = append(rows,
		formatDetailKV(i18n.T("statusbar.detail.total_traffic"), p.value.Render(utils.FormatBytes(grandTotal)), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.total_up"), p.up.Render(fmt.Sprintf("↑%s (%.1f%%)", utils.FormatBytes(upTotal), upPct)), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.total_down"), p.down.Render(fmt.Sprintf("↓%s (%.1f%%)", utils.FormatBytes(downTotal), downPct)), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.ratio"), ratioBar, inner, p),
		formatDetailKV(i18n.T("statusbar.detail.active_traffic"), p.up.Render("↑"+utils.FormatBytes(activeUp))+" "+p.down.Render("↓"+utils.FormatBytes(activeDown))+" "+p.muted.Render(fmt.Sprintf("(%d)", len(conns.Connections))), inner, p),
		detailSectionHeader(i18n.T("statusbar.detail.top_traffic"), p),
	)

	if len(conns.Connections) == 0 {
		rows = append(rows, "  "+p.muted.Render(i18n.T("statusbar.detail.no_connections")))
		return rows
	}
	ranked := slices.Clone(conns.Connections)
	sort.Slice(ranked, func(i, j int) bool {
		ti := ranked[i].Upload + ranked[i].Download
		tj := ranked[j].Upload + ranked[j].Download
		if ti != tj {
			return ti > tj
		}
		hi, hj := connDisplayHost(ranked[i]), connDisplayHost(ranked[j])
		if hi != hj {
			return hi < hj
		}
		return ranked[i].ID < ranked[j].ID
	})
	for i := 0; i < min(3, len(ranked)); i++ {
		c := ranked[i]
		traffic := p.up.Render("↑"+utils.FormatBytes(c.Upload)) + " " + p.down.Render("↓"+utils.FormatBytes(c.Download))
		tW := lipgloss.Width(traffic)
		nameMax := max(6, inner-tW-4)
		name := common.PadString(ansi.Truncate(connDisplayHost(c), nameMax, "…"), nameMax)
		rows = append(rows, fmt.Sprintf("  %s %s", p.value.Render(name), traffic))
	}
	return rows
}

func (m Model) coreMemoryDetailRows(inner int, p detailPalette) []string {
	linkStatus := m.linkStatusText()
	var rows []string
	if linkStatus != "" {
		rows = append(rows, formatDetailKV(i18n.T("statusbar.detail.status"), p.warning.Render(linkStatus), inner, p))
	}

	var memHist []int64
	var osLimit int64
	if linkStatus == "" && m.chartData != nil {
		memHist = m.chartData.MemoryHistory
		osLimit = m.chartData.MemoryOSLimit
	}

	if len(memHist) == 0 {
		rows = append(rows,
			formatDetailKV(i18n.T("statusbar.detail.mem_inuse"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.mem_limit"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.mem_min_avg"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.recent_peak"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.mem_delta"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.mem_trend"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.workload"), p.muted.Render("--"), inner, p),
		)
		return rows
	}

	curMem := memHist[len(memHist)-1]
	minMem, peakMem, avgMem := int64Stats(memHist)
	limitText := p.muted.Render(i18n.T("statusbar.detail.mem_unlimited"))
	if osLimit > 0 {
		pct := float64(curMem) * 100 / float64(osLimit)
		limitText = p.value.Render(fmt.Sprintf("%s (%.1f%%)", utils.FormatBytes(osLimit), pct))
	}
	delta := curMem - memHist[0]
	deltaStr := "±0 B"
	deltaStyle := p.muted
	if delta > 0 {
		deltaStr = "+" + utils.FormatBytes(delta)
		deltaStyle = p.warning
	} else if delta < 0 {
		deltaStr = "-" + utils.FormatBytes(-delta)
		deltaStyle = p.up
	}

	connCount := len(connList(m.connsState.Connections))
	workload := fmt.Sprintf("%s · %s",
		i18n.Tf("statusbar.connections_count", fmt.Sprint(connCount)),
		layout.StatusModeLabel(m.nodesState.Mode),
	)

	rows = append(rows,
		formatDetailKV(i18n.T("statusbar.detail.mem_inuse"), p.down.Render(utils.FormatBytes(curMem)), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.mem_limit"), limitText, inner, p),
		formatDetailKV(i18n.T("statusbar.detail.mem_min_avg"), p.value.Render(utils.FormatBytes(minMem)+" / "+utils.FormatBytes(avgMem)), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.recent_peak"), p.value.Render(utils.FormatBytes(peakMem)), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.mem_delta"), deltaStyle.Render(deltaStr)+" "+p.muted.Render("("+i18n.Tf("statusbar.detail.samples", len(memHist))+")"), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.mem_trend"), p.down.Render(renderSparkline(memHist, sparklineWidth(inner))), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.workload"), p.value.Render(workload), inner, p),
	)
	return rows
}

type countPair struct {
	name  string
	count int
}

func topCounts(counts map[string]int, limit int) []countPair {
	pairs := make([]countPair, 0, len(counts))
	for k, v := range counts {
		pairs = append(pairs, countPair{name: k, count: v})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].count != pairs[j].count {
			return pairs[i].count > pairs[j].count
		}
		return pairs[i].name < pairs[j].name
	})
	if len(pairs) > limit {
		pairs = pairs[:limit]
	}
	return pairs
}

func formatCountPairs(pairs []countPair) string {
	if len(pairs) == 0 {
		return "--"
	}
	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, fmt.Sprintf("%s (%d)", p.name, p.count))
	}
	return strings.Join(parts, " · ")
}

func (m Model) connectionsDetailRows(inner int, p detailPalette) []string {
	linkStatus := m.linkStatusText()
	var rows []string
	if linkStatus != "" {
		rows = append(rows, formatDetailKV(i18n.T("statusbar.detail.status"), p.warning.Render(linkStatus), inner, p))
	}

	var connHist []int
	if linkStatus == "" && m.chartData != nil {
		connHist = m.chartData.ConnCountHistory
	}
	conns := connList(m.connsState.Connections)
	if linkStatus != "" || m.connsState.Connections == nil {
		rows = append(rows,
			formatDetailKV(i18n.T("statusbar.detail.active_conns"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.peak_avg"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.protocols"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.conn_trend"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.top_outbounds"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.top_processes"), p.muted.Render("--"), inner, p),
		)
		return rows
	}

	cur := len(conns)
	peak, avg := intStats(connHist)
	if len(connHist) == 0 {
		peak, avg = cur, cur
	}

	var tcpCount, udpCount, otherCount int
	outbounds := make(map[string]int)
	sources := make(map[string]int)
	for _, c := range conns {
		switch strings.ToUpper(c.Metadata.Network) {
		case "TCP":
			tcpCount++
		case "UDP":
			udpCount++
		default:
			otherCount++
		}
		outbound := "DIRECT"
		if len(c.Chains) > 0 && c.Chains[0] != "" {
			outbound = c.Chains[0]
		}
		outbounds[outbound]++
		sources[connDisplayHost(c)]++
	}

	proto := fmt.Sprintf("TCP %d · UDP %d", tcpCount, udpCount)
	if otherCount > 0 {
		proto += fmt.Sprintf(" · Other %d", otherCount)
	}

	rows = append(rows,
		formatDetailKV(i18n.T("statusbar.detail.active_conns"), p.down.Render(fmt.Sprint(cur)), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.peak_avg"), p.value.Render(fmt.Sprintf("%d / %d", peak, avg)), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.protocols"), p.value.Render(proto), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.conn_trend"), p.down.Render(renderIntSparkline(connHist, sparklineWidth(inner))), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.top_outbounds"), p.value.Render(formatCountPairs(topCounts(outbounds, 3))), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.top_processes"), p.value.Render(formatCountPairs(topCounts(sources, 3))), inner, p),
	)
	return rows
}

func appMemoryDetailRows(inner int, p detailPalette) []string {
	stats := readAppMemoryStats()
	return []string{
		formatDetailKV(i18n.T("statusbar.detail.go_net"), p.down.Render(utils.FormatBytes(stats.Net)), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.go_heap_live"), p.value.Render(utils.FormatBytes(stats.HeapLive)), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.go_heap_idle"), p.value.Render(utils.FormatBytes(stats.HeapIdle)), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.go_released"), p.up.Render(utils.FormatBytes(stats.Released)), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.go_stacks"), p.value.Render(utils.FormatBytes(stats.Stacks)), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.go_reserved"), p.value.Render(utils.FormatBytes(stats.Total)), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.go_gc_goal"), p.value.Render(utils.FormatBytes(stats.GCGoal)), inner, p),
		formatDetailKV(i18n.T("statusbar.detail.go_gc_goroutines"), p.value.Render(i18n.Tf("statusbar.detail.gc_cycles", stats.GCCycles)+" · "+i18n.Tf("statusbar.detail.goroutines", stats.Goroutines)), inner, p),
	}
}

func maxWithIndex(values []int64) (int64, int) {
	if len(values) == 0 {
		return 0, -1
	}
	bestVal := values[0]
	bestIdx := 0
	for i, v := range values {
		if v > bestVal {
			bestVal = v
			bestIdx = i
		}
	}
	return bestVal, bestIdx
}

func formatSampleTime(timestamps []time.Time, idx int) string {
	if idx < 0 || idx >= len(timestamps) || timestamps[idx].IsZero() {
		return ""
	}
	return timestamps[idx].Local().Format("15:04:05")
}

func (m Model) peakDetailRows(inner int, p detailPalette) []string {
	linkStatus := m.linkStatusText()
	var rows []string
	if linkStatus != "" {
		rows = append(rows, formatDetailKV(i18n.T("statusbar.detail.status"), p.warning.Render(linkStatus), inner, p))
	}

	var upHist, downHist []int64
	var timestamps []time.Time
	if linkStatus == "" && m.chartData != nil {
		upHist = m.chartData.SpeedUpHistory
		downHist = m.chartData.SpeedDownHistory
		timestamps = m.chartData.SpeedTimestamps
	}

	if len(downHist) == 0 && len(upHist) == 0 {
		rows = append(rows,
			formatDetailKV(i18n.T("statusbar.detail.peak_down"), p.muted.Render("↓--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.peak_up"), p.muted.Render("↑--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.current_down_pct"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.current_up_pct"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.window"), p.muted.Render("--"), inner, p),
			formatDetailKV(i18n.T("statusbar.detail.down_trend"), p.muted.Render("--"), inner, p),
		)
		return rows
	}

	peakDown, peakDownIdx := maxWithIndex(downHist)
	peakUp, peakUpIdx := maxWithIndex(upHist)
	var curDown, curUp, avgDown, avgUp int64
	if len(downHist) > 0 {
		curDown = downHist[len(downHist)-1]
		_, _, avgDown = int64Stats(downHist)
	}
	if len(upHist) > 0 {
		curUp = upHist[len(upHist)-1]
		_, _, avgUp = int64Stats(upHist)
	}

	peakDownText := p.down.Render("↓" + utils.FormatBytes(peakDown) + "/s")
	if ts := formatSampleTime(timestamps, peakDownIdx); ts != "" {
		peakDownText += " " + p.muted.Render("@ "+ts)
	}
	peakUpText := p.up.Render("↑" + utils.FormatBytes(peakUp) + "/s")
	if ts := formatSampleTime(timestamps, peakUpIdx); ts != "" {
		peakUpText += " " + p.muted.Render("@ "+ts)
	}

	downPctText := p.down.Render("↓" + utils.FormatBytes(curDown) + "/s")
	if peakDown > 0 {
		downPctText += " " + p.muted.Render(fmt.Sprintf("(%.0f%%)", float64(curDown)*100/float64(peakDown)))
	}
	upPctText := p.up.Render("↑" + utils.FormatBytes(curUp) + "/s")
	if peakUp > 0 {
		upPctText += " " + p.muted.Render(fmt.Sprintf("(%.0f%%)", float64(curUp)*100/float64(peakUp)))
	}

	sampleCount := max(len(downHist), len(upHist))
	windowText := p.value.Render(i18n.Tf("statusbar.detail.samples", sampleCount)) + " " +
		p.muted.Render("·") + " " +
		p.down.Render("↓"+utils.FormatBytes(avgDown)+"/s") + " " +
		p.up.Render("↑"+utils.FormatBytes(avgUp)+"/s")

	rows = append(rows,
		formatDetailKV(i18n.T("statusbar.detail.peak_down"), peakDownText, inner, p),
		formatDetailKV(i18n.T("statusbar.detail.peak_up"), peakUpText, inner, p),
		formatDetailKV(i18n.T("statusbar.detail.current_down_pct"), downPctText, inner, p),
		formatDetailKV(i18n.T("statusbar.detail.current_up_pct"), upPctText, inner, p),
		formatDetailKV(i18n.T("statusbar.detail.window"), windowText, inner, p),
		formatDetailKV(i18n.T("statusbar.detail.down_trend"), p.down.Render(renderSparkline(downHist, sparklineWidth(inner))), inner, p),
	)
	return rows
}
