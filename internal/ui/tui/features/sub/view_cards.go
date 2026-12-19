package sub

import (
	"fmt"
	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"net/url"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/AimAI-Labs/mihosh/pkg/utils"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var subUpdateSpinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func subUpdateSpinner(frame int) string {
	n := len(subUpdateSpinnerFrames)
	return subUpdateSpinnerFrames[((frame%n)+n)%n]
}

func renderList(state PageState, grid common.CardGrid) string {
	if len(state.FilteredIdx) == 0 {
		return common.MutedStyle().Render(i18n.T("sub.empty"))
	}
	var badges []string
	var titleWidth int
	if state.ListMode {
		badges, titleWidth = state.listTitles(grid.Window)
	}
	list := grid.Render(func(i, width, height int) string {
		selected := i == grid.Window.Selected
		if state.ListMode {
			return state.renderSubRow(i, selected, width, badges[i-grid.Window.Start], titleWidth)
		}
		p := state.Subs[state.FilteredIdx[i]]
		active := p.UID == state.ActiveUID
		updating := state.IsUpdating(p)
		return renderSubCardFrame(p, active, updating, selected, width, height, state.UpdateAnimFrame)
	})
	list = lipgloss.PlaceHorizontal(state.Width-subScrollWidth, lipgloss.Left, list)
	bar := common.BuildVerticalScrollbar((grid.Rows.End-grid.Rows.Start)*grid.CardHeight,
		grid.TotalRows*grid.CardHeight, grid.Rows.Start*grid.CardHeight, false)
	return lipgloss.JoinHorizontal(lipgloss.Top, list, bar)
}

func renderSubCard(p service.Profile, active, updating, selected bool, width, height int) string {
	return renderSubCardFrame(p, active, updating, selected, width, height, 0)
}

func subCardRefreshButtons(kind service.SourceKind, updating bool, width, height int) (direct, proxy string) {
	if kind != service.SourceRemote || updating || height < 3 {
		return "", ""
	}
	direct = "[" + common.SymbolRefresh + "]"
	proxy = "[" + common.SymbolProxyRoute + "]"
	if lipgloss.Width(direct+" "+proxy)+2 > width-4 {
		return "", ""
	}
	return direct, proxy
}

func subCardRefreshHit(x, width int, direct, proxy string) (useProxy, hit bool) {
	if direct == "" {
		return false, false
	}
	end := width - 2
	proxyStart := end - lipgloss.Width(proxy)
	if x >= proxyStart && x < end {
		return true, true
	}
	directEnd := proxyStart - 1
	return false, x >= directEnd-lipgloss.Width(direct) && x < directEnd
}

func renderSubCardFrame(p service.Profile, active, updating, selected bool, width, height, animFrame int) string {
	palette := theme.Current()
	frame, border, titleColor := theme.Frame(), palette.Border, palette.Bright
	if selected {
		frame, border, titleColor = lipgloss.DoubleBorder(), palette.Primary, palette.Primary
	}
	if active {
		border = palette.Success
	}
	badges := subscriptionStatusBadges(p, active)
	if updating {
		badges = subscriptionUpdatingBadge(animFrame)
	}
	if height < 3 {
		line := lipgloss.NewStyle().Width(width).Render(formatSubscriptionTitle(p.Name, titleColor, badges, width))
		return lipgloss.PlaceVertical(height, lipgloss.Top, line)
	}

	inner := max(1, width-4)
	kind, source := i18n.T("sub.card.local"), p.Source.Path
	action := ""
	if p.Source.Kind == service.SourceRemote {
		kind, source = i18n.T("sub.card.remote"), ""
		if u, err := url.Parse(p.Source.URL); err == nil {
			source = u.Hostname()
		}
		if direct, proxy := subCardRefreshButtons(p.Source.Kind, updating, width, height); direct != "" {
			style := lipgloss.NewStyle().Foreground(theme.Resolve(palette.Primary))
			action = style.Render(direct) + " " + style.Render(proxy)
		}
	}
	source = strings.Join(strings.Fields(ansi.Strip(source)), " ")
	headingMax := inner
	if action != "" {
		headingMax = max(0, inner-lipgloss.Width(action)-1)
	}
	muted := common.MutedStyle()
	// 待应用时优先为类型和状态留位，窄卡仍保留名称、状态和刷新按钮。
	waiting := subscriptionApplyStatus(p, active) == service.ProfileApplyWaiting
	if p.Source.Kind == service.SourceRemote && waiting && !updating && badges != "" &&
		lipgloss.Width(kind+" "+badges)+1+min(4, lipgloss.Width(p.Name)) <= headingMax {
		badges = muted.Render(kind) + " " + badges
		kind = ""
	}
	title := formatSubscriptionTitle(p.Name, titleColor, badges, headingMax)
	if kind != "" && lipgloss.Width(title+" "+kind) <= headingMax {
		title += " " + muted.Render(kind)
	} else if source == "" {
		source = kind
	}

	relative := relativeTime(p.UpdatedAt)
	updated := muted.Render(relative)
	// 时间过长时先省略标签，给来源至少留出四列。
	timeWidth := inner - min(4, lipgloss.Width(source)) - 1
	var details []string
	if p.UpdatedAt > 0 {
		if label := i18n.Tf("sub.card.updated", relative); lipgloss.Width(label) <= timeWidth {
			updated = lipgloss.NewStyle().Foreground(theme.Resolve(palette.Orange)).Render(label)
		}
		stamp := time.Unix(p.UpdatedAt, 0).Local().Format("2006-01-02 15:04")
		if updating {
			stamp = renderUpdatingTime(stamp, animFrame)
		}
		details = append(details, stamp)
	}
	if !updating && p.Update.AttemptAt > 0 {
		attemptSec := p.Update.AttemptAt / int64(time.Second)
		if p.UpdatedAt == 0 || attemptSec != p.UpdatedAt || p.Update.Fetch != service.ProfileFetchReady || p.Update.Apply == service.ProfileApplyFailed {
			details = append(details, time.Unix(0, p.Update.AttemptAt).Local().Format("01-02 15:04"))
		}
	}
	if p.Source.Kind == service.SourceRemote && p.Source.UpdateInterval > 0 {
		details = append(details, "↻ "+service.FormatUpdateInterval(p.Source.UpdateInterval))
	}
	var usage []string
	var expiry string
	if p.Source.Kind == service.SourceRemote && p.Usage != nil {
		usage, expiry = subCardUsage(p.Usage, inner)
	}
	// 矮窗口先收起空行和次要时间信息，至少能放下用量与进度条时保留到期提醒。
	room := height - 4 - len(usage)
	showMeta := room >= 2 || room == 1 && expiry == ""
	if lipgloss.Width(updated) > timeWidth {
		updated = ""
	} else if updating && (p.UpdatedAt <= 0 || !showMeta) {
		// 没有绝对时间或卡片太矮时，在相对时间上显示动画。
		updated = muted.Render(renderUpdatingTime(ansi.Strip(updated), animFrame))
	}
	lines := []string{
		common.CardHeading(inner, title, action),
		common.CardHeading(inner, muted.Render(source), updated),
	}
	if showMeta {
		meta := muted.Render(strings.Join(details, " · "))
		lines = append(lines, common.CardHeading(inner, meta, formatSubDiffBadge(p.Update.LastDiff)))
		room--
	}
	if room > 0 || expiry != "" && height >= 7 {
		lines = append(lines, expiry)
	}
	lines = append(lines, usage...)
	for len(lines) < height-2 {
		lines = append(lines, "")
	}
	if updating {
		return common.RenderCardWithFlowingBorder(width, frame, border, lines[:height-2], animFrame)
	}
	return common.RenderCardWithBorder(width, frame, border, lines[:height-2])
}

func subCardUsage(u *service.SubscriptionUsage, inner int) (rows []string, expiry string) {
	palette := theme.Current()
	health := service.EvaluateSubscriptionHealth(u, time.Now())
	if u.ExpiresAt > 0 {
		date := time.Unix(u.ExpiresAt, 0).Local().Format("2006-01-02 15:04")
		switch {
		case health.Expired:
			expiry = common.ErrorStyle().Render(i18n.Tf("sub.card.expired", date))
		case health.ExpiringSoon:
			expiry = common.WarningStyle().Render(i18n.Tf("sub.card.expiring_soon", date, health.DaysLeft))
		default:
			expiry = common.MutedStyle().Render(i18n.Tf("sub.card.expires", date))
		}
	}

	remaining := ""
	if u.TotalBytes > 0 {
		color := palette.Primary
		switch {
		case health.QuotaExhausted:
			color = palette.Danger
		case health.QuotaLow:
			color = palette.Warning
		}
		accent := lipgloss.NewStyle().Foreground(theme.Resolve(color))
		used := lipgloss.NewStyle().Foreground(theme.Resolve(palette.Bright)).Bold(true).Render(utils.FormatBytes(u.UsedBytes))
		total := common.MutedStyle().Render(utils.FormatBytes(u.TotalBytes))
		ratio := min(1, max(0, float64(u.UsedBytes)/float64(u.TotalBytes)))
		percent := accent.Bold(true).Render(fmt.Sprintf("%.0f%%", ratio*100))
		filled := int(float64(inner) * ratio)
		rows = append(rows,
			common.CardHeading(inner, i18n.Tf("sub.card.traffic", used, total), percent),
			accent.Render(strings.Repeat("━", filled))+common.TableBorderStyle().Render(strings.Repeat("─", inner-filled)),
		)
		remaining = i18n.Tf("sub.card.remaining", utils.FormatBytes(max(0, u.TotalBytes-u.UsedBytes)))
	} else if u.UsedBytes > 0 {
		rows = append(rows, i18n.Tf("sub.card.used", utils.FormatBytes(u.UsedBytes)))
	}

	var transfer []string
	if u.UploadBytes != nil {
		transfer = append(transfer, common.SuccessStyle().Render("↑"+utils.FormatBytes(*u.UploadBytes)))
	}
	if u.DownloadBytes != nil {
		transfer = append(transfer, lipgloss.NewStyle().Foreground(theme.Resolve(palette.Info)).Render("↓"+utils.FormatBytes(*u.DownloadBytes)))
	}
	transferred := strings.Join(transfer, "  ")
	if lipgloss.Width(transferred) > inner {
		transferred = strings.Join(transfer, " ")
	}
	if remaining != "" && lipgloss.Width(remaining+" "+transferred) > inner {
		rows = append(rows, remaining)
		remaining = ""
	}
	if remaining != "" || transferred != "" {
		rows = append(rows, common.CardHeading(inner, remaining, transferred))
	}
	return rows, expiry
}

// 复用边框动画帧，在原有时间文字上从左向右扫过高亮，保留终端底色。
func renderUpdatingTime(label string, frame int) string {
	chars := []rune(label)
	start := max(0, frame) % (len(chars) + 1)
	end := min(len(chars), start+2)
	light := lipgloss.NewStyle().Foreground(theme.Resolve(theme.Current().Bright)).Bold(true)
	return string(chars[:start]) + light.Render(string(chars[start:end])) + string(chars[end:])
}

func subscriptionUpdatingBadge(frame int) string {
	palette := theme.Current()
	// Foreground-only styling keeps cards free of 48;2; background fills.
	return lipgloss.NewStyle().Foreground(theme.Resolve(palette.Info)).Bold(true).
		Render("[" + subUpdateSpinner(frame) + " " + i18n.T("sub.updating") + "]")
}

func formatSubDiffBadge(diff *service.SubscriptionDiffSummary) string {
	if diff == nil || !diff.HasDelta() {
		return ""
	}
	return fmt.Sprintf("+%d/-%d", diff.AddedNodes, diff.RemovedNodes)
}

func formatSubscriptionTitle(name string, titleColor lipgloss.Color, badges string, maxWidth int) string {
	cleanName := strings.Join(strings.Fields(ansi.Strip(name)), " ")
	titleStyle := lipgloss.NewStyle().Foreground(theme.Resolve(titleColor)).Bold(true)
	if badges == "" || maxWidth <= 0 {
		return titleStyle.Render(ansi.Truncate(cleanName, max(0, maxWidth), "…"))
	}
	badgeW := common.DisplayWidth(badges)
	nameW := common.DisplayWidth(cleanName)
	if nameW+1+badgeW <= maxWidth {
		return titleStyle.Render(cleanName) + " " + badges
	}
	if availName := maxWidth - badgeW - 1; availName >= 4 {
		return titleStyle.Render(ansi.Truncate(cleanName, availName, "…")) + " " + badges
	}
	minNameW := min(nameW, max(4, maxWidth/3))
	availBadgeW := max(0, maxWidth-minNameW-1)
	if availBadgeW == 0 {
		return titleStyle.Render(ansi.Truncate(cleanName, maxWidth, "…"))
	}
	return titleStyle.Render(ansi.Truncate(cleanName, minNameW, "…")) + " " + ansi.Truncate(badges, availBadgeW, "…")
}

func subscriptionApplyStatus(p service.Profile, active bool) string {
	if !active && p.Update.Apply == service.ProfileApplyApplied {
		return service.ProfileApplyWaiting
	}
	return p.Update.Apply
}

func subscriptionStatusBadges(p service.Profile, active bool) string {
	palette := theme.Current()
	renderBadge := func(label string, color lipgloss.Color) string {
		// Foreground-only styling preserves the terminal default card background (no 48;2; fills).
		return lipgloss.NewStyle().Foreground(theme.Resolve(color)).Bold(true).Render("[" + label + "]")
	}
	var badges []string
	hasPending := p.Update.Fetch == service.ProfileFetchPending || p.Update.PendingCandidateAt() != 0
	if p.Update.Fetch != "" && p.Update.Fetch != service.ProfileFetchReady {
		color := palette.Danger
		if p.Update.Fetch == service.ProfileFetchPending {
			color = palette.Warning
		}
		badges = append(badges, renderBadge(i18n.T("sub.update."+p.Update.Fetch), color))
	}
	if p.Update.Fetch != service.ProfileFetchPending && hasPending {
		badges = append(badges, renderBadge(i18n.T("sub.update.pending"), palette.Warning))
	}
	apply := subscriptionApplyStatus(p, active)
	if apply != "" && (apply != service.ProfileApplyWaiting || !hasPending) {
		color := palette.Danger
		switch apply {
		case service.ProfileApplyApplied:
			color = palette.Success
		case service.ProfileApplyWaiting:
			color = palette.Info
		}
		badges = append(badges, renderBadge(i18n.T("sub.apply."+apply), color))
	}
	return strings.Join(badges, " ")
}
