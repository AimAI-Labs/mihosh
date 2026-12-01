package components

import (
	"fmt"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/AimAI-Labs/mihosh/pkg/utils"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type ConnectionGeoDetail struct {
	Info     *model.IPInfo
	Failed   bool
	Expanded bool
}

func (geo ConnectionGeoDetail) CanExpand() bool {
	if geo.Info == nil {
		return false
	}
	_, _, hasCoordinates := coordinates(geo.Info)
	return strings.TrimSpace(geo.Info.Timezone) != "" || hasCoordinates
}

type detailOverviewViewport struct {
	detailTextViewport
	geoToggleRow int
}

// RenderDetailModalLeft renders the overview in a single scrollable panel.
func RenderDetailModalLeft(conn *model.Connection, ipInfo *model.IPInfo, width, height, scrollTop int, isFocused bool) string {
	panel, _ := layoutDetailOverview(conn, ConnectionGeoDetail{Info: ipInfo}, width, height, scrollTop, isFocused, "", ConnectionDetailSelection{})
	return panel
}

func layoutDetailOverview(conn *model.Connection, geo ConnectionGeoDetail, width, height, scrollTop int, isFocused bool, duration string, selection ConnectionDetailSelection) (string, detailOverviewViewport) {
	viewHeight := max(1, height-2)
	contentWidth := max(5, width) - 4
	if duration == "" {
		duration = utils.FormatDuration(conn.Start)
	}
	lines, toggleRow := renderOverviewLines(conn, geo, contentWidth, duration)
	if len(lines) > viewHeight && contentWidth > 1 {
		contentWidth--
		lines, toggleRow = renderOverviewLines(conn, geo, contentWidth, duration)
	}

	plainLines := make([]string, len(lines))
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, contentWidth, "")
		if i != toggleRow {
			plainLines[i] = ansi.Strip(lines[i])
		}
	}
	viewport := detailOverviewViewport{
		detailTextViewport: detailTextViewport{
			text: strings.Join(plainLines, "\n"), width: contentWidth,
			maxScroll: max(0, len(lines)-viewHeight),
		},
		geoToggleRow: -1,
	}
	scrollTop = min(max(0, scrollTop), viewport.maxScroll)
	if toggleRow >= scrollTop && toggleRow < scrollTop+viewHeight {
		viewport.geoToggleRow = 1 + toggleRow - scrollTop
	}
	visible := make([]string, viewHeight)
	offset := 0
	for _, line := range plainLines[:scrollTop] {
		offset += len(line) + 1
	}
	var span [2]int
	if selection.Panel == 0 && selection.Text == viewport.text {
		span = selection.Span
	}
	selectedStyle := lipgloss.NewStyle().Foreground(common.TokyoForeground()).Reverse(true)
	for row := scrollTop; row < min(len(lines), scrollTop+viewHeight); row++ {
		plain, styled := plainLines[row], lines[row]
		viewport.rows = append(viewport.rows, detailTextRow{text: plain, visible: plain, offset: offset})
		start, end := max(0, span[0]-offset), min(len(plain), span[1]-offset)
		if start < end {
			startX, endX := ansi.StringWidth(plain[:start]), ansi.StringWidth(plain[:end])
			styled = ansi.Cut(styled, 0, startX) + selectedStyle.Render(plain[start:end]) + ansi.Cut(styled, endX, contentWidth)
		}
		visible[row-scrollTop] = styled
		offset += len(plain) + 1
	}
	body := strings.Join(visible, "\n")
	if scrollbar := common.BuildVerticalScrollbar(viewHeight, len(lines), scrollTop, isFocused); scrollbar != "" && width > 5 {
		body = joinLineByLine(lipgloss.NewStyle().Width(contentWidth).Render(body), scrollbar)
	}

	borderColor, titleColor := common.TokyoMuted(), common.Primary()
	if isFocused {
		borderColor, titleColor = common.Secondary(), common.Info()
	}
	return common.RenderBorderedPanel(i18n.T("conns.detail.title_overview"), body, width, borderColor, titleColor), viewport
}

func renderOverviewLines(conn *model.Connection, geo ConnectionGeoDetail, width int, duration string) ([]string, int) {
	labelStyle := lipgloss.NewStyle().Foreground(common.Primary())
	valueStyle := lipgloss.NewStyle().Foreground(common.TokyoForeground())
	sectionStyle := labelStyle.Bold(true)

	connRows, statsRows := getConnInfoRows(conn, width, duration)
	var lines []string
	for _, row := range connRows {
		first, rest, multiline := strings.Cut(row[1], "\n")
		lines = append(lines, wrapKVRow(row[0], first, width, labelStyle, valueStyle)...)
		if multiline {
			lines = append(lines, wrapStyledLines(rest, width, valueStyle)...)
		}
	}
	lines = append(lines, "")
	for _, row := range getIPGeoInfoRows(conn.Metadata.DestinationIP, geo) {
		lines = append(lines, wrapKVRow(row[0], row[1], width, labelStyle, valueStyle)...)
	}
	toggleRow := -1
	if geo.CanExpand() {
		toggleRow = len(lines)
		hint := "conns.detail.geo_expand"
		if geo.Expanded {
			hint = "conns.detail.geo_collapse"
		}
		lines = append(lines, sectionStyle.Render("[e] "+i18n.T(hint)))
		if geo.Expanded {
			if timezone := strings.TrimSpace(geo.Info.Timezone); timezone != "" {
				lines = append(lines, wrapKVRow(i18n.T("conns.detail.label.timezone"), timezone, width, labelStyle, valueStyle)...)
			}
			if lat, lon, ok := coordinates(geo.Info); ok {
				lines = append(lines, wrapKVRow(i18n.T("conns.detail.label.coordinates"), fmt.Sprintf("%.3f, %.3f", lat, lon), width, labelStyle, valueStyle)...)
			}
		}
	}
	lines = append(lines, "")
	for _, row := range statsRows {
		lines = append(lines, wrapKVRow(row[0], row[1], width, labelStyle, valueStyle)...)
	}
	return lines, toggleRow
}

func getConnInfoRows(conn *model.Connection, width int, duration string) ([][]string, [][]string) {
	host := firstNonEmpty(conn.Metadata.Host, conn.Metadata.SniffHost, "-")
	source := formatEndpoint(conn.Metadata.SourceIP, conn.Metadata.SourcePort)
	target := formatEndpoint(conn.Metadata.DestinationIP, conn.Metadata.DestinationPort)

	network := strings.ToUpper(firstNonEmpty(conn.Metadata.Network, "-"))
	connType := strings.ToUpper(firstNonEmpty(conn.Metadata.Type, "-"))
	protocol := fmt.Sprintf("%s/%s", network, connType)

	rule := firstNonEmpty(strings.Join(nonEmptyStrings(conn.Rule, conn.RulePayload), " · "), "-")
	chainLabel := i18n.T("conns.detail.label.chain")
	chain := firstNonEmpty(strings.Join(conn.Chains, " → "), "DIRECT")
	if len(conn.Chains) > 1 && ansi.StringWidth(chainLabel+": "+chain) > width {
		chain = strings.Join(conn.Chains, "\n→ ")
	}

	primary := [][]string{
		{i18n.T("conns.detail.label.host"), host},
		{i18n.T("conns.detail.label.target"), target},
		{i18n.T("conns.detail.label.source"), source},
		{i18n.T("conns.detail.label.protocol"), protocol},
		{i18n.T("conns.detail.label.rule"), rule},
		{chainLabel, chain},
	}
	stats := [][]string{
		{i18n.T("conns.detail.label.duration"), duration},
		{i18n.T("conns.detail.label.traffic"), fmt.Sprintf("↓%s  ↑%s", utils.FormatBytes(conn.Download), utils.FormatBytes(conn.Upload))},
	}

	if conn.UploadSpeed > 0 || conn.DownloadSpeed > 0 {
		stats = append(stats, []string{
			i18n.T("conns.detail.label.speed"),
			fmt.Sprintf("↓%s/s  ↑%s/s", utils.FormatBytes(conn.DownloadSpeed), utils.FormatBytes(conn.UploadSpeed)),
		})
	}

	process := firstNonEmpty(conn.Metadata.Process, conn.Metadata.ProcessPath)
	if process != "" {
		stats = append(stats, []string{i18n.T("conns.detail.label.process"), process})
	}

	return primary, stats
}

func getIPGeoInfoRows(address string, geo ConnectionGeoDetail) [][]string {
	info := geo.Info
	if info == nil {
		status := "conns.detail.loading_geo"
		switch {
		case strings.TrimSpace(address) == "":
			status = "conns.detail.geo_no_address"
		case geo.Failed:
			status = "conns.detail.geo_failed"
		}
		return [][]string{{i18n.T("conns.detail.label.status"), i18n.T(status)}}
	}

	country := firstNonEmpty(info.Country, info.CountryCode, info.CountryCodeApi)
	region := firstNonEmpty(info.RegionName, info.Region)
	location := strings.Join(nonEmptyStrings(country, region, info.City), " · ")
	asn, asOrg, _ := strings.Cut(strings.TrimSpace(info.AS), " ")
	operator := firstNonEmpty(info.ISP, info.Org, info.Organization, info.ASNOrganization, asOrg)
	network := strings.Join(nonEmptyStrings(firstNonEmpty(formatASNInt(info.ASN), asn), operator), " · ")
	return [][]string{
		{i18n.T("conns.detail.label.location"), firstNonEmpty(location, i18n.T("conns.detail.unknown"))},
		{i18n.T("conns.detail.label.network"), firstNonEmpty(network, "-")},
	}
}
