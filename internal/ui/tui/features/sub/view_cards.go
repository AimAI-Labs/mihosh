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
		if updating {
			action = lipgloss.NewStyle().Foreground(theme.Resolve(palette.Info)).Bold(true).Render(subUpdateSpinner(animFrame))
		} else if direct, proxy := subCardRefreshButtons(p.Source.Kind, updating, width, height); direct != "" {
			style := lipgloss.NewStyle().Foreground(theme.Resolve(palette.Primary))
			action = style.Render(direct) + " " + style.Render(proxy)
		}
	}
	if source != "" {
		kind += " · " + strings.Join(strings.Fields(ansi.Strip(source)), " ")
	}
	if diffText := formatSubDiffBadge(p.Update.LastDiff); diffText != "" {
		kind += " · " + diffText
	}
	updated := i18n.T("sub.never_updated")
	if p.UpdatedAt > 0 {
		updated = i18n.Tf("sub.card.updated", relativeTime(p.UpdatedAt))
		updated += " · " + time.Unix(p.UpdatedAt, 0).Local().Format("2006-01-02 15:04")
	}
	if !updating && p.Update.AttemptAt > 0 {
		attemptSec := p.Update.AttemptAt / int64(time.Second)
		if p.UpdatedAt == 0 || attemptSec != p.UpdatedAt || p.Update.Fetch != service.ProfileFetchReady || p.Update.Apply == service.ProfileApplyFailed {
			updated += " · " + time.Unix(0, p.Update.AttemptAt).Local().Format("01-02 15:04")
		}
	}
	if p.Source.Kind == service.SourceRemote && p.Source.UpdateInterval > 0 {
		updated += " · ↻ " + service.FormatUpdateInterval(p.Source.UpdateInterval)
	}
	if updating {
		updated = lipgloss.NewStyle().Foreground(theme.Resolve(palette.Info)).Render(subUpdateSpinner(animFrame) + " " + i18n.T("sub.updating"))
	}

	headingMax := inner
	if action != "" {
		headingMax = max(0, inner-lipgloss.Width(action)-1)
	}
	title := formatSubscriptionTitle(p.Name, titleColor, badges, headingMax)
	traffic, expiry, transfer, progress := "", "", "", ""
	if u := p.Usage; p.Source.Kind == service.SourceRemote && u != nil {
		health := service.EvaluateSubscriptionHealth(u, time.Now())
		var details []string
		if u.TotalBytes > 0 {
			ratio := min(1, max(0, float64(u.UsedBytes)/float64(u.TotalBytes)))
			barColor := palette.Primary
			if health != nil {
				if health.QuotaExhausted {
					barColor = palette.Danger
				} else if health.QuotaLow {
					barColor = palette.Warning
				}
			}
			trafficText := i18n.Tf("sub.card.traffic", utils.FormatBytes(u.UsedBytes), utils.FormatBytes(u.TotalBytes)) +
				fmt.Sprintf(" · %.0f%%", ratio*100)
			if health != nil && (health.QuotaExhausted || health.QuotaLow) {
				traffic = lipgloss.NewStyle().Foreground(theme.Resolve(barColor)).Render(trafficText)
			} else {
				traffic = trafficText
			}
			details = append(details, i18n.Tf("sub.card.remaining", utils.FormatBytes(max(0, u.TotalBytes-u.UsedBytes))))
			filled := int(float64(inner) * ratio)
			progress = lipgloss.NewStyle().Foreground(theme.Resolve(barColor)).Render(strings.Repeat("━", filled)) +
				lipgloss.NewStyle().Foreground(theme.Resolve(palette.Border)).Render(strings.Repeat("─", inner-filled))
		} else if u.UsedBytes > 0 {
			traffic = i18n.Tf("sub.card.used", utils.FormatBytes(u.UsedBytes))
		}
		if u.UploadBytes != nil {
			details = append(details, "↑"+utils.FormatBytes(*u.UploadBytes))
		}
		if u.DownloadBytes != nil {
			details = append(details, "↓"+utils.FormatBytes(*u.DownloadBytes))
		}
		transfer = strings.Join(details, " · ")
		if u.ExpiresAt > 0 {
			expires := time.Unix(u.ExpiresAt, 0).Local()
			if health != nil && health.Expired {
				expiry = lipgloss.NewStyle().Foreground(theme.Resolve(palette.Danger)).
					Render(i18n.Tf("sub.card.expired", expires.Format("2006-01-02 15:04")))
			} else if health != nil && health.ExpiringSoon {
				expiry = common.WarningStyle().Render(i18n.Tf("sub.card.expiring_soon", expires.Format("2006-01-02 15:04"), health.DaysLeft))
			} else {
				expiry = i18n.Tf("sub.card.expires", expires.Format("2006-01-02 15:04"))
			}
		}
	}
	lines := []string{common.CardHeading(inner, title, action)}
	lines = append(lines, kind, updated, traffic, expiry, transfer, progress, "")
	if updating {
		return common.RenderCardWithFlowingBorder(width, frame, border, lines[:height-2], animFrame)
	}
	return common.RenderCardWithBorder(width, frame, border, lines[:height-2])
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
	apply := p.Update.Apply
	if !active && apply == service.ProfileApplyApplied {
		apply = service.ProfileApplyWaiting
	}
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
