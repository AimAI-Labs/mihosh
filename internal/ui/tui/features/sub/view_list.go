package sub

import (
	"fmt"
	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type subLayoutMenu struct {
	cards, list string
	start       int
}

func subLayoutTabs(width int) subLayoutMenu {
	cards := " " + common.SymbolLayoutCards + " "
	list := " " + common.SymbolLayoutColumns + " "
	return subLayoutMenu{cards: cards, list: list, start: width - 1 - lipgloss.Width(cards+"│"+list)}
}

func subLayoutMenuWidth(width int) int {
	menu := subLayoutTabs(width)
	if menu.start < 1 {
		return 0
	}
	return width - 1 - menu.start
}

func (m subLayoutMenu) render(listMode bool) string {
	if m.start < 1 {
		return ""
	}
	palette := theme.Current()
	tab := lipgloss.NewStyle().Foreground(theme.Resolve(palette.Primary))
	active := tab.Background(theme.Resolve(palette.Selected)).Foreground(theme.Resolve(palette.Info)).Bold(true)
	cards, list := tab.Render(m.cards), tab.Render(m.list)
	if listMode {
		list = active.Render(m.list)
	} else {
		cards = active.Render(m.cards)
	}
	return cards + common.MutedStyle().Render("│") + list
}

func subLayoutHit(x, y, width int) (listMode, hit bool) {
	menu := subLayoutTabs(width)
	if y != 1 || menu.start < 1 || x < menu.start || x >= width-1 {
		return false, false
	}
	separator := menu.start + lipgloss.Width(menu.cards)
	return x > separator, x != separator
}

func renderSubRow(p service.Profile, position int, active, updating, selected bool, width int) string {
	return renderSubRowFrame(p, position, active, updating, selected, width, 0)
}

func renderSubRowFrame(p service.Profile, position int, active, updating, selected bool, width, animFrame int) string {
	palette := theme.Current()
	cell := func(text string, span int, color lipgloss.Color) string {
		text = strings.Join(strings.Fields(ansi.Strip(text)), " ")
		return lipgloss.NewStyle().Foreground(theme.Resolve(color)).Width(span).Render(ansi.Truncate(text, span, "…"))
	}
	cursor, mark := common.SymbolSelectInactive, "  "
	if selected {
		cursor = lipgloss.NewStyle().Foreground(theme.Resolve(palette.Primary)).Render(common.SymbolSelectActive)
	}
	if active {
		mark = lipgloss.NewStyle().Foreground(theme.Resolve(palette.Success)).Render("● ")
	}
	prefix := cursor + mark + " " + cell(fmt.Sprintf("%d.", position), 5, palette.Success) + " "
	updated, updateColor := relativeTime(p.UpdatedAt), palette.Muted
	badges := subscriptionStatusBadges(p, active)
	if updating {
		updated = subUpdateSpinner(animFrame) + " " + i18n.T("sub.updating")
		updateColor = palette.Info
		badges = subscriptionUpdatingBadge(animFrame)
	}

	const uidWidth, kindWidth, timeWidth = 8, 6, 14
	available := width - lipgloss.Width(prefix)
	flex := available - uidWidth - kindWidth - timeWidth - 4
	var row string
	if flex >= 16 {
		nameWidth := max(8, flex/8)
		if badgeW := common.DisplayWidth(badges); badgeW > 0 {
			cleanName := strings.Join(strings.Fields(ansi.Strip(p.Name)), " ")
			desired := min(common.DisplayWidth(cleanName), 22) + 1 + badgeW
			maxNameSlot := max(8, flex-10)
			nameWidth = min(maxNameSlot, max(nameWidth, desired))
		}
		nameCell := common.PadString(formatSubscriptionTitle(p.Name, palette.Bright, badges, nameWidth), nameWidth)
		kindColor := palette.Primary
		if p.Source.Kind == service.SourceLocal {
			kindColor = palette.Secondary
		}
		row = strings.Join([]string{
			nameCell,
			cell(p.UID, uidWidth, palette.Muted),
			cell(p.Source.Kind.String(), kindWidth, kindColor),
			cell(p.Source.Display(), flex-nameWidth, palette.Secondary),
			cell(updated, timeWidth, updateColor),
		}, " ")
	} else if available >= timeWidth+9 {
		nameSlotW := available - timeWidth - 1
		row = common.PadString(formatSubscriptionTitle(p.Name, palette.Bright, badges, nameSlotW), nameSlotW) +
			" " + cell(updated, timeWidth, updateColor)
	} else {
		row = formatSubscriptionTitle(p.Name, palette.Bright, badges, max(1, available))
	}
	row = prefix + row
	if selected {
		row = lipgloss.NewStyle().Background(theme.Resolve(palette.Selected)).Render(row)
	}
	return ansi.Truncate(row, width, "…")
}
