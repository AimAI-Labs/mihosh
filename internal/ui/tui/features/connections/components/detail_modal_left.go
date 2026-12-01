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

// RenderDetailModalLeft renders the overview in a single scrollable panel.
func RenderDetailModalLeft(conn *model.Connection, ipInfo *model.IPInfo, width, height, scrollTop int, isFocused bool) string {
	panel, _ := layoutDetailOverview(conn, ipInfo, width, height, scrollTop, isFocused)
	return panel
}

func layoutDetailOverview(conn *model.Connection, ipInfo *model.IPInfo, width, height, scrollTop int, isFocused bool) (string, int) {
	viewHeight := max(5, height) - 2
	contentWidth := max(5, width) - 4
	lines := renderOverviewLines(conn, ipInfo, contentWidth)
	if len(lines) > viewHeight && contentWidth > 1 {
		contentWidth--
		lines = renderOverviewLines(conn, ipInfo, contentWidth)
	}

	maxScroll := max(0, len(lines)-viewHeight)
	scrollTop = min(max(0, scrollTop), maxScroll)
	visible := make([]string, viewHeight)
	copy(visible, lines[scrollTop:])
	body := strings.Join(visible, "\n")
	if scrollbar := common.BuildVerticalScrollbar(viewHeight, len(lines), scrollTop, isFocused); scrollbar != "" && width > 5 {
		body = joinLineByLine(lipgloss.NewStyle().Width(contentWidth).Render(body), scrollbar)
	}

	borderColor, titleColor := common.TokyoMuted(), common.Primary()
	if isFocused {
		borderColor, titleColor = common.Secondary(), common.Info()
	}
	return common.RenderBorderedPanel(i18n.T("conns.detail.title_overview"), body, width, borderColor, titleColor), maxScroll
}

func renderOverviewLines(conn *model.Connection, ipInfo *model.IPInfo, width int) []string {
	labelStyle := lipgloss.NewStyle().Foreground(common.Primary())
	valueStyle := lipgloss.NewStyle().Foreground(common.TokyoForeground())
	sectionStyle := labelStyle.Bold(true)

	connRows := getConnInfoRows(conn, width)
	var lines []string
	for _, row := range connRows {
		first, rest, multiline := strings.Cut(row[1], "\n")
		lines = append(lines, wrapKVRow(row[0], first, width, labelStyle, valueStyle)...)
		if multiline {
			lines = append(lines, wrapStyledLines(rest, width, valueStyle)...)
		}
	}
	lines = append(lines, "", sectionStyle.Render(i18n.T("conns.detail.title_geo")))
	for _, row := range getIPGeoInfoRows(ipInfo) {
		lines = append(lines, wrapKVRow(row[0], row[1], width, labelStyle, valueStyle)...)
	}
	return lines
}

func getConnInfoRows(conn *model.Connection, width int) [][]string {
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

	rows := [][]string{
		{i18n.T("conns.detail.label.host"), host},
		{i18n.T("conns.detail.label.target"), target},
		{i18n.T("conns.detail.label.source"), source},
		{i18n.T("conns.detail.label.protocol"), protocol},
		{i18n.T("conns.detail.label.rule"), rule},
		{chainLabel, chain},
		{i18n.T("conns.detail.label.duration"), utils.FormatDuration(conn.Start)},
		{i18n.T("conns.detail.label.traffic"), fmt.Sprintf("↓%s  ↑%s", utils.FormatBytes(conn.Download), utils.FormatBytes(conn.Upload))},
	}

	if conn.UploadSpeed > 0 || conn.DownloadSpeed > 0 {
		rows = append(rows, []string{
			i18n.T("conns.detail.label.speed"),
			fmt.Sprintf("↓%s/s  ↑%s/s", utils.FormatBytes(conn.DownloadSpeed), utils.FormatBytes(conn.UploadSpeed)),
		})
	}

	process := firstNonEmpty(conn.Metadata.Process, conn.Metadata.ProcessPath)
	if process != "" {
		rows = append(rows, []string{i18n.T("conns.detail.label.process"), process})
	}

	return rows
}

func getIPGeoInfoRows(ipInfo *model.IPInfo) [][]string {
	if ipInfo == nil {
		return [][]string{{i18n.T("conns.detail.label.status"), i18n.T("conns.detail.loading_geo")}}
	}

	ip := firstNonEmpty(ipInfo.IP, ipInfo.Query, "-")
	location := strings.Join(nonEmptyStrings(ipInfo.Country, ipInfo.RegionName, ipInfo.City), ", ")
	if location == "" {
		location = i18n.T("conns.detail.unknown")
	}

	asn := firstNonEmpty(formatASNInt(ipInfo.ASN), ipInfo.AS)
	if asn == "" {
		asn = "-"
	}

	network := firstNonEmpty(ipInfo.ISP, ipInfo.Org, ipInfo.Organization, ipInfo.ASNOrganization, "-")

	rows := [][]string{
		{i18n.T("conns.detail.label.ip"), ip},
		{i18n.T("conns.detail.label.location"), location},
		{i18n.T("conns.detail.label.asn"), asn},
		{i18n.T("conns.detail.label.network"), network},
	}

	if timezone := firstNonEmpty(ipInfo.Timezone); timezone != "" {
		rows = append(rows, []string{i18n.T("conns.detail.label.timezone"), timezone})
	}

	lat, lon, hasCoord := coordinates(ipInfo)
	if hasCoord {
		rows = append(rows, []string{i18n.T("conns.detail.label.coordinates"), fmt.Sprintf("%.3f, %.3f", lat, lon)})
	}

	return rows
}
