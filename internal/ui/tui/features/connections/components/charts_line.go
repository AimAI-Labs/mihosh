package components

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
)

// Unicode Braille 2x4 点阵位图掩码（行 0..3，列 0..1）
var brailleDotBits = [4][2]uint8{
	{0x01, 0x08},
	{0x02, 0x10},
	{0x04, 0x20},
	{0x40, 0x80},
}

const brailleBase = 0x2800

type fPoint struct {
	x float64
	y float64
}

type brailleCanvas struct {
	cellW    int
	cellH    int
	pxW      int
	pxH      int
	masks    []uint8
	minCellY []int
	topY     []int
}

func newBrailleCanvas(cellW, cellH int) *brailleCanvas {
	pxW := cellW * 2
	pxH := cellH * 4
	nCells := cellW * cellH
	minCellY := make([]int, nCells)
	for i := range minCellY {
		minCellY[i] = pxH
	}
	topY := make([]int, pxW)
	for i := range topY {
		topY[i] = pxH
	}
	return &brailleCanvas{
		cellW:    cellW,
		cellH:    cellH,
		pxW:      pxW,
		pxH:      pxH,
		masks:    make([]uint8, nCells),
		minCellY: minCellY,
		topY:     topY,
	}
}

func (c *brailleCanvas) setPixel(px, py int) {
	if px < 0 || px >= c.pxW || py < 0 || py >= c.pxH {
		return
	}
	cx := px / 2
	cy := py / 4
	idx := cy*c.cellW + cx
	c.masks[idx] |= brailleDotBits[py%4][px%2]
	if py < c.minCellY[idx] {
		c.minCellY[idx] = py
	}
	if py < c.topY[px] {
		c.topY[px] = py
	}
}

func (c *brailleCanvas) drawLine(x0, y0, x1, y1 int) {
	dx := x1 - x0
	if dx < 0 {
		dx = -dx
	}
	dy := y1 - y0
	if dy < 0 {
		dy = -dy
	}
	sx := -1
	if x0 < x1 {
		sx = 1
	}
	sy := -1
	if y0 < y1 {
		sy = 1
	}
	err := dx - dy
	for {
		c.setPixel(x0, y0)
		if x0 == x1 && y0 == y1 {
			break
		}
		e2 := 2 * err
		if e2 > -dy {
			err -= dy
			x0 += sx
		}
		if e2 < dx {
			err += dx
			y0 += sy
		}
	}
}

func (c *brailleCanvas) drawSeries(data []int64, topValue int64, style TrafficChartStyle) {
	if len(data) == 0 || c.pxW <= 0 || c.pxH <= 0 {
		return
	}
	target := c.pxW
	if style == ChartStyleSmooth {
		target = c.cellW
	}
	sampled := downsamplePeak(data, target)
	if len(sampled) == 1 {
		y := valueToSubpixelY(sampled[0], topValue, c.pxH)
		c.setPixel(c.pxW-1, y)
		return
	}

	pts := make([]fPoint, len(sampled))
	lastIdx := float64(len(sampled) - 1)
	for i, v := range sampled {
		pts[i] = fPoint{
			x: float64(i) / lastIdx * float64(c.pxW-1),
			y: valueToSubpixelFloatY(v, topValue, c.pxH),
		}
	}

	if style == ChartStyleSmooth {
		c.drawQuadraticBezier(pts)
		return
	}

	prevX := clampInt(int(math.Round(pts[0].x)), 0, c.pxW-1)
	prevY := clampInt(int(math.Round(pts[0].y)), 0, c.pxH-1)
	for i := 1; i < len(pts); i++ {
		curX := clampInt(int(math.Round(pts[i].x)), 0, c.pxW-1)
		curY := clampInt(int(math.Round(pts[i].y)), 0, c.pxH-1)
		c.drawLine(prevX, prevY, curX, curY)
		prevX, prevY = curX, curY
	}
}

func (c *brailleCanvas) drawQuadraticBezier(pts []fPoint) {
	start := pts[0]
	for i := 1; i < len(pts); i++ {
		ctrl := pts[i]
		end := pts[len(pts)-1]
		if i < len(pts)-1 {
			end = fPoint{
				x: (ctrl.x + pts[i+1].x) / 2,
				y: (ctrl.y + pts[i+1].y) / 2,
			}
		}
		dist := math.Hypot(ctrl.x-start.x, ctrl.y-start.y) + math.Hypot(end.x-ctrl.x, end.y-ctrl.y)
		steps := max(4, int(math.Ceil(dist)))

		prevX := clampInt(int(math.Round(start.x)), 0, c.pxW-1)
		prevY := clampInt(int(math.Round(start.y)), 0, c.pxH-1)
		for s := 1; s <= steps; s++ {
			t := float64(s) / float64(steps)
			omt := 1 - t
			bx := omt*omt*start.x + 2*omt*t*ctrl.x + t*t*end.x
			by := omt*omt*start.y + 2*omt*t*ctrl.y + t*t*end.y
			curX := clampInt(int(math.Round(bx)), 0, c.pxW-1)
			curY := clampInt(int(math.Round(by)), 0, c.pxH-1)
			c.drawLine(prevX, prevY, curX, curY)
			prevX, prevY = curX, curY
		}
		start = end
	}
}

func downsamplePeak(data []int64, target int) []int64 {
	if target <= 0 || len(data) <= target {
		return data
	}
	if target == 1 {
		return []int64{common.FindMax(data)}
	}
	out := make([]int64, target)
	n := len(data)
	for i := 0; i < target; i++ {
		start := i * n / target
		end := (i + 1) * n / target
		if end <= start {
			end = start + 1
		}
		if end > n {
			end = n
		}
		peak := data[start]
		for j := start + 1; j < end; j++ {
			if data[j] > peak {
				peak = data[j]
			}
		}
		out[i] = peak
	}
	return out
}

func valueToSubpixelFloatY(val, topValue int64, pxH int) float64 {
	if topValue <= 0 || pxH <= 1 {
		return float64(max(0, pxH-1))
	}
	ratio := float64(val) / float64(topValue)
	if ratio < 0 {
		ratio = 0
	} else if ratio > 1 {
		ratio = 1
	}
	return float64(pxH-1) * (1 - ratio)
}

func valueToSubpixelY(val, topValue int64, pxH int) int {
	return clampInt(int(math.Round(valueToSubpixelFloatY(val, topValue, pxH))), 0, max(0, pxH-1))
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// sliceTrafficWindow 按时间窗口裁剪历史速率数据与时间戳
func sliceTrafficWindow(chartData *model.ChartData, timeRange TrafficTimeRange) (up, down []int64, ts []time.Time) {
	if chartData == nil {
		return nil, nil, nil
	}
	n := min(len(chartData.SpeedUpHistory), len(chartData.SpeedDownHistory))
	if n == 0 {
		return nil, nil, nil
	}
	up = chartData.SpeedUpHistory[len(chartData.SpeedUpHistory)-n:]
	down = chartData.SpeedDownHistory[len(chartData.SpeedDownHistory)-n:]
	maxSamples := int(timeRange) * 60

	if len(chartData.SpeedTimestamps) >= n {
		tsAll := chartData.SpeedTimestamps[len(chartData.SpeedTimestamps)-n:]
		lastTS := tsAll[n-1]
		firstTS := tsAll[0]
		if !lastTS.IsZero() && !firstTS.IsZero() && lastTS.Sub(firstTS) > 2*time.Second {
			cutoff := lastTS.Add(-time.Duration(timeRange) * time.Minute)
			start := n - 1
			for i := 0; i < n; i++ {
				if !tsAll[i].IsZero() && !tsAll[i].Before(cutoff) {
					start = i
					break
				}
			}
			return up[start:], down[start:], tsAll[start:]
		}
		start := max(0, n-maxSamples)
		return up[start:], down[start:], tsAll[start:]
	}

	start := max(0, n-maxSamples)
	return up[start:], down[start:], nil
}

type cellStyleToken uint8

const (
	cellStyleNone cellStyleToken = iota
	cellStyleUp
	cellStyleDown
	cellStyleUpFaint
	cellStyleDownFaint
	cellStyleGrid
)

type timeTick struct {
	col   int
	start int
	label string
}

// RenderTrafficLineChart 渲染 Clash Verge Rev 风格的 Braille 曲线/折线双通道流量图表
func RenderTrafficLineChart(
	uploadData []int64,
	downloadData []int64,
	timestamps []time.Time,
	formatFunc func(int64) string,
	width int,
	height int,
	opts ChartRenderOptions,
) string {
	if width < 16 {
		width = 16
	}
	if height < 5 {
		height = 5
	}
	if formatFunc == nil {
		formatFunc = FormatSpeed
	}
	opts = NormalizeChartOptions(opts)

	showTimeAxis := height >= 6
	plotH := height - 2
	if showTimeAxis {
		plotH = height - 3
	}

	peak := max(common.FindMax(uploadData), common.FindMax(downloadData))
	topValue := int64(1024)
	if peak > 0 {
		topValue = max(peak+1, int64(math.Ceil(float64(peak)*1.1)))
	}
	midValue := topValue / 2

	topLabel := formatFunc(topValue)
	midLabel := formatFunc(midValue)
	zeroLabel := formatFunc(0)
	labelWidth := max(8, lipgloss.Width(topLabel), lipgloss.Width(midLabel), lipgloss.Width(zeroLabel))

	plotW := max(8, width-labelWidth-2)

	upColor := theme.Resolve(common.Success())
	downColor := theme.Resolve(common.Primary())
	mutedColor := theme.Resolve(common.TokyoMuted())

	upStyle := lipgloss.NewStyle().Foreground(upColor)
	downStyle := lipgloss.NewStyle().Foreground(downColor)
	upFaintStyle := lipgloss.NewStyle().Foreground(upColor).Faint(true)
	downFaintStyle := lipgloss.NewStyle().Foreground(downColor).Faint(true)
	labelStyle := lipgloss.NewStyle().Foreground(mutedColor)
	axisStyle := lipgloss.NewStyle().Foreground(mutedColor)
	gridStyle := lipgloss.NewStyle().Foreground(mutedColor).Faint(true)

	styleForToken := func(tok cellStyleToken) lipgloss.Style {
		switch tok {
		case cellStyleUp:
			return upStyle
		case cellStyleDown:
			return downStyle
		case cellStyleUpFaint:
			return upFaintStyle
		case cellStyleDownFaint:
			return downFaintStyle
		case cellStyleGrid:
			return gridStyle
		default:
			return lipgloss.NewStyle()
		}
	}

	var lines []string

	// 顶部图例与实时速度行
	lines = append(lines, renderTrafficChartHeader(uploadData, downloadData, peak, formatFunc, width, upStyle, downStyle, labelStyle))

	// 双系列 Braille 光栅化
	upCanvas := newBrailleCanvas(plotW, plotH)
	downCanvas := newBrailleCanvas(plotW, plotH)
	upCanvas.drawSeries(uploadData, topValue, opts.Style)
	downCanvas.drawSeries(downloadData, topValue, opts.Style)

	midRow := plotH / 2
	showMidTick := plotH >= 4

	for cy := 0; cy < plotH; cy++ {
		var yLabel string
		var axisSep string
		switch {
		case cy == 0:
			yLabel = labelStyle.Render(fmt.Sprintf("%*s", labelWidth, topLabel))
			axisSep = axisStyle.Render(" ┤")
		case showMidTick && cy == midRow:
			yLabel = labelStyle.Render(fmt.Sprintf("%*s", labelWidth, midLabel))
			axisSep = axisStyle.Render(" ┤")
		default:
			yLabel = strings.Repeat(" ", labelWidth)
			axisSep = axisStyle.Render(" │")
		}

		var rowBuf strings.Builder
		var runBuf strings.Builder
		runTok := cellStyleNone
		flushRun := func() {
			if runBuf.Len() == 0 {
				return
			}
			if runTok == cellStyleNone {
				rowBuf.WriteString(runBuf.String())
			} else {
				rowBuf.WriteString(styleForToken(runTok).Render(runBuf.String()))
			}
			runBuf.Reset()
		}

		cellMidY := cy*4 + 2
		for cx := 0; cx < plotW; cx++ {
			idx := cy*plotW + cx
			upMask := upCanvas.masks[idx]
			downMask := downCanvas.masks[idx]

			var ch rune
			var tok cellStyleToken

			if upMask != 0 || downMask != 0 {
				ch = rune(brailleBase | int(upMask|downMask))
				if upMask != 0 && (downMask == 0 || upCanvas.minCellY[idx] <= downCanvas.minCellY[idx]) {
					tok = cellStyleUp
				} else {
					tok = cellStyleDown
				}
			} else if opts.Style == ChartStyleSmooth {
				px := cx * 2
				if upCanvas.topY[px] >= upCanvas.pxH && downCanvas.topY[px] >= downCanvas.pxH && px+1 < upCanvas.pxW {
					px++
				}
				upCovers := upCanvas.topY[px] < upCanvas.pxH-1 && cellMidY > upCanvas.topY[px]
				downCovers := downCanvas.topY[px] < downCanvas.pxH-1 && cellMidY > downCanvas.topY[px]
				switch {
				case upCovers && downCovers:
					ch = '⠄'
					if downCanvas.topY[px] >= upCanvas.topY[px] {
						tok = cellStyleDownFaint
					} else {
						tok = cellStyleUpFaint
					}
				case upCovers:
					ch = '⠄'
					tok = cellStyleUpFaint
				case downCovers:
					ch = '⠄'
					tok = cellStyleDownFaint
				case showMidTick && cy == midRow:
					ch = '┄'
					tok = cellStyleGrid
				default:
					ch = ' '
					tok = cellStyleNone
				}
			} else if showMidTick && cy == midRow {
				ch = '┄'
				tok = cellStyleGrid
			} else {
				ch = ' '
				tok = cellStyleNone
			}

			if tok != runTok {
				flushRun()
				runTok = tok
			}
			runBuf.WriteRune(ch)
		}
		flushRun()

		lines = append(lines, yLabel+axisSep+rowBuf.String())
	}

	ticks := computeTimeAxisTicks(plotW, timestamps, opts.TimeRange)

	// X 轴线（含内部时间刻度点）
	xAxisRunes := make([]rune, plotW)
	for i := range xAxisRunes {
		xAxisRunes[i] = '─'
	}
	if showTimeAxis && len(ticks) > 2 {
		for _, tk := range ticks[1 : len(ticks)-1] {
			if tk.col > 0 && tk.col < plotW-1 {
				xAxisRunes[tk.col] = '┬'
			}
		}
	}
	zeroAxisPrefix := labelStyle.Render(fmt.Sprintf("%*s", labelWidth, zeroLabel)) + axisStyle.Render(" └")
	lines = append(lines, zeroAxisPrefix+axisStyle.Render(string(xAxisRunes)))

	// X 轴时间标签行
	if showTimeAxis {
		lines = append(lines, renderTimeAxisLine(labelWidth, plotW, ticks, labelStyle))
	}

	return strings.Join(lines, "\n")
}

func renderTrafficChartHeader(
	uploadData []int64,
	downloadData []int64,
	peak int64,
	formatFunc func(int64) string,
	width int,
	upStyle lipgloss.Style,
	downStyle lipgloss.Style,
	mutedStyle lipgloss.Style,
) string {
	var lastUp, lastDown int64
	if len(uploadData) > 0 {
		lastUp = uploadData[len(uploadData)-1]
	}
	if len(downloadData) > 0 {
		lastDown = downloadData[len(downloadData)-1]
	}

	left := upStyle.Render("● ↑"+i18n.T("conns.chart_legend_up")+" "+formatFunc(lastUp)) +
		"  " +
		downStyle.Render("● ↓"+i18n.T("conns.chart_legend_down")+" "+formatFunc(lastDown))

	if lipgloss.Width(left) > width {
		left = upStyle.Render("● ↑"+formatFunc(lastUp)) + "  " + downStyle.Render("● ↓"+formatFunc(lastDown))
	}
	if lipgloss.Width(left) > width {
		return common.TruncateDisplay(left, width)
	}

	if peak > 0 {
		peakText := mutedStyle.Render(i18n.Tf("conns.chart_peak", formatFunc(peak)))
		gap := width - lipgloss.Width(left) - lipgloss.Width(peakText)
		if gap >= 2 {
			return left + strings.Repeat(" ", gap) + peakText
		}
	}

	return left
}

func computeTimeAxisTicks(plotW int, timestamps []time.Time, timeRange TrafficTimeRange) []timeTick {
	if plotW <= 0 {
		return nil
	}

	formatAtRatio := func(ratio float64) string {
		if len(timestamps) >= 2 {
			startTS := timestamps[0]
			endTS := timestamps[len(timestamps)-1]
			if !startTS.IsZero() && !endTS.IsZero() && endTS.After(startTS) {
				span := endTS.Sub(startTS)
				ts := startTS.Add(time.Duration(ratio * float64(span)))
				if timeRange == ChartRange1m || span < 2*time.Minute {
					return ts.Format("04:05")
				}
				return ts.Format("15:04")
			}
		}

		totalSec := int(timeRange) * 60
		secOffset := int(math.Round((1 - ratio) * float64(totalSec)))
		if secOffset <= 0 {
			return "0s"
		}
		if timeRange > ChartRange1m && secOffset%60 == 0 {
			return fmt.Sprintf("-%dm", secOffset/60)
		}
		return fmt.Sprintf("-%ds", secOffset)
	}

	firstLabel := formatAtRatio(0)
	lastLabel := formatAtRatio(1)
	if len(firstLabel)+1+len(lastLabel) > plotW {
		return []timeTick{{col: 0, start: 0, label: firstLabel}}
	}

	lastStart := plotW - len(lastLabel)
	ticks := []timeTick{{col: 0, start: 0, label: firstLabel}}
	prevEnd := len(firstLabel)

	maxLabels := min(5, max(2, plotW/14))
	if maxLabels > 2 {
		for i := 1; i < maxLabels-1; i++ {
			col := i * (plotW - 1) / (maxLabels - 1)
			ratio := float64(col) / float64(max(1, plotW-1))
			lbl := formatAtRatio(ratio)
			start := col - len(lbl)/2
			end := start + len(lbl)
			if start >= prevEnd+2 && end+2 <= lastStart {
				ticks = append(ticks, timeTick{col: col, start: start, label: lbl})
				prevEnd = end
			}
		}
	}

	ticks = append(ticks, timeTick{col: plotW - 1, start: lastStart, label: lastLabel})
	return ticks
}

func renderTimeAxisLine(labelWidth, plotW int, ticks []timeTick, labelStyle lipgloss.Style) string {
	buf := make([]byte, plotW)
	for i := range buf {
		buf[i] = ' '
	}
	for _, tk := range ticks {
		if tk.start < 0 || tk.start+len(tk.label) > plotW {
			continue
		}
		copy(buf[tk.start:], tk.label)
	}
	return strings.Repeat(" ", labelWidth+2) + labelStyle.Render(string(buf))
}
