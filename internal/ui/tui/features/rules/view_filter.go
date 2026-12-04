package rules

import (
	"slices"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	typeFilterBorderTop    = "▁"
	typeFilterBorderBottom = "▔"
	typeFilterBorderLeft   = "▕"
	typeFilterBorderRight  = "▏"
	typeFilterBorderBoth   = "═"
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

type typeFilterItem struct {
	name       string
	label      string
	index      int
	x          int
	labelWidth int
	span       int
	present    bool
	selected   bool
	focused    bool
	color      lipgloss.Color
}

type typeFilterBorderCell struct {
	glyph string
	color lipgloss.Color
}

func typeFilterLayout(state PageState) ([]string, []typeFilterHit) {
	if !state.ShowTypeFilter {
		return nil, nil
	}
	width := max(1, state.Width)
	bordered := width >= 3
	adjustedColors := detectAndAdjustDomainColors(state.ColorAdjustLight, state.ColorAdjustDark)

	var logicalRows [][]typeFilterItem
	var row []typeFilterItem
	x, focusRow := 0, 0

	for i, name := range ruleFilterTypes(state.AvailableTypes) {
		present := slices.Contains(state.AvailableTypes, name)
		selected := present && slices.Contains(state.SelectedTypes, name)
		color := common.Muted()
		if present {
			color = getAdjustedRuleTypeColor(name, adjustedColors)
		}
		focused := i == state.TypeFilterCursor

		var label string
		var labelWidth, span int
		if bordered {
			label = ansi.Truncate(name, width-2, "…")
			labelWidth = lipgloss.Width(label)
			span = labelWidth + 2
			if x > 0 && x+span > width {
				logicalRows = append(logicalRows, row)
				row, x = nil, 0
			}
		} else {
			label = ansi.Truncate(name, width, "…")
			labelWidth = lipgloss.Width(label)
			span = labelWidth
			if x > 0 && x+1+span > width {
				logicalRows = append(logicalRows, row)
				row, x = nil, 0
			}
			if x > 0 {
				x++
			}
		}
		if focused {
			focusRow = len(logicalRows)
		}
		row = append(row, typeFilterItem{
			name:       name,
			label:      label,
			index:      i,
			x:          x,
			labelWidth: labelWidth,
			span:       span,
			present:    present,
			selected:   selected,
			focused:    focused,
			color:      color,
		})
		x += span
	}
	if len(row) > 0 {
		logicalRows = append(logicalRows, row)
	}

	budget := max(1, state.Height-rulesFixedLines-rulesMinHeight)
	var start, end int
	if !bordered {
		rowsPerPage := budget
		// Break pages at fixed row boundaries so clicking a visible type keeps the same page.
		page := focusRow / rowsPerPage
		start = page * rowsPerPage
		end = min(len(logicalRows), start+rowsPerPage)
	} else {
		budget = max(3, budget)
		start, end = 0, len(logicalRows)
		for i := range logicalRows {
			if typeFilterSliceHeight(logicalRows, start, i+1) <= budget {
				continue
			}
			if i > focusRow {
				end = i
				break
			}
			start = i
		}
	}

	var hits []typeFilterHit
	if !bordered {
		lines := make([]string, 0, end-start)
		for r := start; r < end; r++ {
			var sb strings.Builder
			for idx, it := range logicalRows[r] {
				if idx > 0 {
					sb.WriteByte(' ')
				}
				sb.WriteString(typeFilterTextStyle(it).Render(it.label))
				hits = append(hits, typeFilterHit{
					name:    it.name,
					index:   it.index,
					x:       it.x,
					y:       rulesHeaderHeight + (r - start),
					width:   it.span,
					height:  1,
					enabled: it.present,
				})
			}
			lines = append(lines, sb.String())
		}
		return lines, hits
	}

	lines := make([]string, 0, typeFilterSliceHeight(logicalRows, start, end))
	if rowHasSelected(logicalRows[start]) {
		lines = append(lines, renderTypeFilterBorderRow(nil, logicalRows[start]))
	}
	for r := start; r < end; r++ {
		textLineIdx := len(lines)
		lines = append(lines, renderTypeFilterTextRow(logicalRows[r]))
		for _, it := range logicalRows[r] {
			hitY := rulesHeaderHeight + textLineIdx
			hitHeight := 1
			if it.selected {
				hitY = rulesHeaderHeight + textLineIdx - 1
				hitHeight = 3
			}
			hits = append(hits, typeFilterHit{
				name:    it.name,
				index:   it.index,
				x:       it.x,
				y:       hitY,
				width:   it.span,
				height:  hitHeight,
				enabled: it.present,
			})
		}
		if r+1 < end {
			if rowHasSelected(logicalRows[r]) || rowHasSelected(logicalRows[r+1]) {
				lines = append(lines, renderTypeFilterBorderRow(logicalRows[r], logicalRows[r+1]))
			}
		} else {
			lines = append(lines, renderTypeFilterBorderRow(logicalRows[r], nil))
		}
	}
	return lines, hits
}

func rowHasSelected(items []typeFilterItem) bool {
	for _, it := range items {
		if it.selected {
			return true
		}
	}
	return false
}

func typeFilterSliceHeight(rows [][]typeFilterItem, start, end int) int {
	if start >= end {
		return 0
	}
	h := end - start + 1
	if rowHasSelected(rows[start]) {
		h++
	}
	for r := start; r+1 < end; r++ {
		if rowHasSelected(rows[r]) || rowHasSelected(rows[r+1]) {
			h++
		}
	}
	return h
}

func typeFilterTextStyle(it typeFilterItem) lipgloss.Style {
	style := common.MutedStyle()
	if it.present {
		style = lipgloss.NewStyle().Foreground(it.color).Bold(it.selected)
	}
	return style.Underline(it.focused)
}

func renderTypeFilterTextRow(items []typeFilterItem) string {
	var sb strings.Builder
	for _, it := range items {
		text := typeFilterTextStyle(it).Render(it.label)
		if it.selected {
			borderStyle := lipgloss.NewStyle().Foreground(it.color)
			sb.WriteString(borderStyle.Render(typeFilterBorderLeft))
			sb.WriteString(text)
			sb.WriteString(borderStyle.Render(typeFilterBorderRight))
		} else {
			sb.WriteByte(' ')
			sb.WriteString(text)
			sb.WriteByte(' ')
		}
	}
	return sb.String()
}

func renderTypeFilterBorderRow(upper, lower []typeFilterItem) string {
	maxCol := 0
	for _, it := range upper {
		if it.selected {
			maxCol = max(maxCol, it.x+1+it.labelWidth)
		}
	}
	for _, it := range lower {
		if it.selected {
			maxCol = max(maxCol, it.x+1+it.labelWidth)
		}
	}
	if maxCol == 0 {
		return ""
	}
	cells := make([]typeFilterBorderCell, maxCol)
	for _, it := range upper {
		if !it.selected {
			continue
		}
		for col := it.x + 1; col < it.x+1+it.labelWidth; col++ {
			cells[col] = typeFilterBorderCell{glyph: typeFilterBorderBottom, color: it.color}
		}
	}
	for _, it := range lower {
		if !it.selected {
			continue
		}
		for col := it.x + 1; col < it.x+1+it.labelWidth; col++ {
			if cells[col].glyph != "" {
				cells[col] = typeFilterBorderCell{glyph: typeFilterBorderBoth, color: it.color}
			} else {
				cells[col] = typeFilterBorderCell{glyph: typeFilterBorderTop, color: it.color}
			}
		}
	}
	var sb strings.Builder
	for i := 0; i < len(cells); {
		cell := cells[i]
		j := i + 1
		for j < len(cells) && cells[j] == cell {
			j++
		}
		runLen := j - i
		if cell.glyph == "" {
			sb.WriteString(strings.Repeat(" ", runLen))
		} else {
			sb.WriteString(lipgloss.NewStyle().Foreground(cell.color).Render(strings.Repeat(cell.glyph, runLen)))
		}
		i = j
	}
	return sb.String()
}
