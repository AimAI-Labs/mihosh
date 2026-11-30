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

func renderList(state PageState, grid common.CardGrid) string {
	if len(state.FilteredIdx) == 0 {
		return common.MutedStyle().Render(i18n.T("sub.empty"))
	}
	list := grid.Render(func(i, width, height int) string {
		p := state.Subs[state.FilteredIdx[i]]
		active, updating, selected := p.UID == state.ActiveUID, p.UID == state.UpdatingUID, i == grid.Window.Selected
		if state.ListMode {
			return renderSubRow(p, i+1, active, updating, selected, width)
		}
		return renderSubCard(p, active, updating, selected, width, height)
	})
	list = lipgloss.PlaceHorizontal(state.Width-subScrollWidth, lipgloss.Left, list)
	bar := common.BuildVerticalScrollbar((grid.Rows.End-grid.Rows.Start)*grid.CardHeight,
		grid.TotalRows*grid.CardHeight, grid.Rows.Start*grid.CardHeight, false)
	return lipgloss.JoinHorizontal(lipgloss.Top, list, bar)
}

func renderSubCard(p service.Profile, active, updating, selected bool, width, height int) string {
	palette := theme.Current()
	frame, border, titleColor := theme.Frame(), palette.Border, palette.Bright
	if selected {
		frame, border, titleColor = lipgloss.DoubleBorder(), palette.Primary, palette.Primary
	}
	if active {
		border = palette.Success
	}
	title := strings.Join(strings.Fields(ansi.Strip(p.Name)), " ")
	title = lipgloss.NewStyle().Foreground(theme.Resolve(titleColor)).Bold(true).Render(title)
	if height < 3 {
		line := lipgloss.NewStyle().Width(width).Render(ansi.Truncate(title, width, "…"))
		return lipgloss.PlaceVertical(height, lipgloss.Top, line)
	}

	kind, source := i18n.T("sub.card.local"), p.Source.Path
	action := ""
	if p.Source.Kind == service.SourceRemote {
		kind, source = i18n.T("sub.card.remote"), ""
		if u, err := url.Parse(p.Source.URL); err == nil {
			source = u.Hostname()
		}
		action = lipgloss.NewStyle().Foreground(theme.Resolve(palette.Primary)).Render("↻")
		if updating {
			action = lipgloss.NewStyle().Foreground(theme.Resolve(palette.Info)).Render("⟳")
		}
	}
	if source != "" {
		kind += " · " + strings.Join(strings.Fields(ansi.Strip(source)), " ")
	}
	updated := i18n.T("sub.never_updated")
	if p.UpdatedAt > 0 {
		updated = i18n.Tf("sub.card.updated", relativeTime(p.UpdatedAt))
		updated += " · " + time.Unix(p.UpdatedAt, 0).Local().Format("2006-01-02 15:04")
	}
	if p.Source.Kind == service.SourceRemote && p.Source.UpdateInterval > 0 {
		updated += " · ↻ " + service.FormatUpdateInterval(p.Source.UpdateInterval)
	}
	if updating {
		updated = i18n.T("sub.updating")
	}

	inner := max(1, width-4)
	traffic, expiry, transfer, progress := "", "", "", ""
	if u := p.Usage; p.Source.Kind == service.SourceRemote && u != nil {
		var details []string
		if u.TotalBytes > 0 {
			ratio := min(1, max(0, float64(u.UsedBytes)/float64(u.TotalBytes)))
			traffic = i18n.Tf("sub.card.traffic", utils.FormatBytes(u.UsedBytes), utils.FormatBytes(u.TotalBytes)) +
				fmt.Sprintf(" · %.0f%%", ratio*100)
			details = append(details, i18n.Tf("sub.card.remaining", utils.FormatBytes(max(0, u.TotalBytes-u.UsedBytes))))
			filled := int(float64(inner) * ratio)
			progress = lipgloss.NewStyle().Foreground(theme.Resolve(palette.Primary)).Render(strings.Repeat("━", filled)) +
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
			if expires.Before(time.Now()) {
				expiry = common.WarningStyle().Render(i18n.Tf("sub.card.expired", expires.Format("2006-01-02 15:04")))
			} else {
				expiry = i18n.Tf("sub.card.expires", expires.Format("2006-01-02 15:04"))
			}
		}
	}
	lines := []string{common.CardHeading(inner, title, action)}
	if status := subscriptionStatus(p, active); status != "" {
		lines = append(lines, status)
	}
	lines = append(lines, kind, updated, traffic, expiry, transfer, progress, "")
	return common.RenderCardWithBorder(width, frame, border, lines[:height-2])
}

func subscriptionStatus(p service.Profile, active bool) string {
	var status []string
	if p.Update.Fetch != "" && p.Update.Fetch != service.ProfileFetchReady {
		status = append(status, i18n.T("sub.update."+p.Update.Fetch))
	}
	apply := p.Update.Apply
	if !active && apply == service.ProfileApplyApplied {
		apply = "waiting"
	}
	if apply != "" && (apply != "waiting" || p.Update.Fetch != service.ProfileFetchPending) {
		status = append(status, i18n.T("sub.apply."+apply))
	}
	if p.Update.AttemptAt > 0 {
		status = append(status, time.Unix(0, p.Update.AttemptAt).Local().Format("01-02 15:04"))
	}
	return strings.Join(status, " · ")
}
