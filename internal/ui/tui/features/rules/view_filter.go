package rules

import (
	"slices"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Built-in Mihomo routing types, plus any additional types advertised by the controller.
var builtinFilterTypes = []string{
	"DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "DOMAIN-WILDCARD", "DOMAIN-REGEX", "GEOSITE",
	"IP-CIDR", "IP-SUFFIX", "IP-ASN", "GEOIP", "SRC-GEOIP", "SRC-IP-ASN", "SRC-IP-CIDR", "SRC-IP-SUFFIX",
	"DST-PORT", "SRC-PORT", "IN-PORT", "IN-TYPE", "IN-USER", "IN-NAME", "REMATCH-NAME",
	"PROCESS-PATH", "PROCESS-PATH-WILDCARD", "PROCESS-PATH-REGEX", "PROCESS-NAME", "PROCESS-NAME-WILDCARD", "PROCESS-NAME-REGEX",
	"UID", "NETWORK", "DSCP", "RULE-SET", "AND", "OR", "NOT", "SUB-RULE", "MATCH",
}

var filterTypeNames = func() map[string]string {
	names := make(map[string]string, len(builtinFilterTypes))
	for _, name := range builtinFilterTypes {
		names[strings.ReplaceAll(name, "-", "")] = name
	}
	// Mihomo reports IP-CIDR6 as IPCIDR and SUB-RULE as SubRules.
	names["IPCIDR6"] = "IP-CIDR"
	names["SUBRULES"] = "SUB-RULE"
	return names
}()

func filterTypeName(name string) string {
	name = strings.ToUpper(name)
	if label, ok := filterTypeNames[strings.ReplaceAll(name, "-", "")]; ok {
		return label
	}
	return name
}

func ruleFilterTypes(present []string) []string {
	types := builtinFilterTypes
	for _, name := range present {
		if !slices.Contains(builtinFilterTypes, name) {
			if len(types) == len(builtinFilterTypes) {
				types = slices.Clone(builtinFilterTypes)
			}
			types = append(types, name)
		}
	}
	return types
}

type typeFilterHit struct {
	name                       string
	index, x, y, width, height int
	enabled                    bool
}

func typeFilterLayout(state PageState) ([]string, []typeFilterHit) {
	if !state.ShowTypeFilter {
		return nil, nil
	}
	var rows []string
	var hits []typeFilterHit
	var row []string
	x, focusRow := 0, 0
	width := max(1, state.Width)
	adjustedColors := detectAndAdjustDomainColors(state.ColorAdjustLight, state.ColorAdjustDark)
	frame := theme.Frame()
	for i, name := range ruleFilterTypes(state.AvailableTypes) {
		present := slices.Contains(state.AvailableTypes, name)
		selected := present && slices.Contains(state.SelectedTypes, name)
		style := common.MutedStyle()
		color := common.Muted()
		if present {
			color = getAdjustedRuleTypeColor(name, adjustedColors)
			style = style.Foreground(color).Bold(selected)
		}
		focused := i == state.TypeFilterCursor
		style = style.Underline(focused)
		var label string
		hitHeight := 1
		if width >= 3 {
			label = ansi.Truncate(name, width-2, "…")
			if selected {
				style = style.Border(frame).BorderForeground(color)
				hitHeight = 3
			} else {
				label = " " + label + " "
				if present {
					// Reserve the border rows so toggling this type never moves its neighbors.
					style = style.Margin(1, 0)
				}
			}
		} else {
			label = ansi.Truncate(name, width, "…")
		}
		chip := style.Render(label)
		span := lipgloss.Width(chip)
		if x > 0 && x+1+span > width {
			rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Center, row...))
			row, x = row[:0], 0
		}
		if x > 0 {
			row = append(row, " ")
			x++
		}
		if focused {
			focusRow = len(rows)
		}
		hits = append(hits, typeFilterHit{name: name, index: i, x: x, y: len(rows), width: span, height: hitHeight, enabled: present})
		row = append(row, chip)
		x += span
	}
	rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Center, row...))
	offsets := make([]int, len(rows)+1)
	for i, row := range rows {
		offsets[i+1] = offsets[i] + lipgloss.Height(row)
	}
	height := max(1, state.Height-rulesFixedLines-rulesMinHeight)
	if width >= 3 && len(state.AvailableTypes) > 0 {
		height = max(3, height)
	}
	// Break pages at fixed row boundaries so clicking a visible type keeps the same page.
	start, end := 0, len(rows)
	for i := range rows {
		if offsets[i+1]-offsets[start] <= height {
			continue
		}
		if i > focusRow {
			end = i
			break
		}
		start = i
	}
	visible := hits[:0]
	for _, hit := range hits {
		if hit.y >= start && hit.y < end {
			rowHeight := offsets[hit.y+1] - offsets[hit.y]
			hit.y = rulesHeaderHeight + offsets[hit.y] - offsets[start] + (rowHeight-hit.height)/2
			visible = append(visible, hit)
		}
	}
	return strings.Split(strings.Join(rows[start:end], "\n"), "\n"), visible
}
