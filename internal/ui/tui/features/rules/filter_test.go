package rules

import (
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/require"
)

// keyMsg helper: create a tea.KeyMsg from a single rune
func keyMsg(r rune) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
}

// pressKey helper: create a tea.KeyMsg from a key name
func pressKey(name string) tea.KeyMsg {
	switch name {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case "backspace":
		return tea.KeyMsg{Type: tea.KeyBackspace}
	}
	return tea.KeyMsg{}
}

func TestTypeFiltersShareLayoutWithTheRuleList(t *testing.T) {
	s := State{}.ApplyRules([]model.Rule{
		{Type: "Domain", Payload: "a.example", Proxy: "DIRECT"},
		{Type: "IPCIDR", Payload: "192.0.2.0/24", Proxy: "REJECT"},
	})
	s, _ = s.Update(keyMsg('t'))
	require.True(t, s.showTypeFilter)
	require.False(t, s.InputCapture().Active)
	for _, width := range []int{45, 80, 120} {
		page := s.ToPageState(width, 28)
		rows, hits := typeFilterLayout(page)
		require.NotEmpty(t, rows)
		view := strings.Split(ansi.Strip(RenderRulesPage(page)), "\n")
		firstRule := rulesHeaderHeight + len(rows)
		require.Contains(t, view[firstRule], "a.example")
		require.Equal(t, 0, ResolveMouseHit(page, firstRule))
		for _, hit := range hits {
			if hit.name == "DOMAIN" {
				searching, _ := s.Update(keyMsg('/'))
				selected, _ := searching.HandleMouseLeft(hit.x, hit.y, width, 28)
				require.False(t, selected.ruleFilterMode)
				require.Equal(t, []int{0}, selected.filteredRuleIndices)
				selectedPage := selected.ToPageState(width, 28)
				selectedRows, selectedHits := typeFilterLayout(selectedPage)
				require.Len(t, selectedRows, len(rows)+2)
				selectedHit := selectedHits[0]
				require.Equal(t, hit.x+1, selectedHit.x)
				require.Equal(t, hit.width-2, selectedHit.width)
				require.Equal(t, rulesHeaderHeight, selectedHit.y)
				selectedFirstRule := rulesHeaderHeight + len(selectedRows)
				require.Equal(t, 0, ResolveMouseHit(selectedPage, selectedFirstRule))
				cleared, _ := selected.HandleMouseLeft(selectedHit.x+selectedHit.width-1, selectedHit.y+2, width, 28)
				require.Empty(t, cleared.selectedTypes)
				require.Equal(t, []int{0, 1}, cleared.filteredRuleIndices)
				clearedRows, _ := typeFilterLayout(cleared.ToPageState(width, 28))
				require.Len(t, clearedRows, len(rows))
				require.Equal(t, 0, ResolveMouseHit(cleared.ToPageState(width, 28), firstRule))
			}
			if hit.name == "DOMAIN-SUFFIX" {
				require.False(t, hit.enabled)
				next, _ := s.HandleMouseLeft(hit.x, hit.y, width, 28)
				require.Empty(t, next.selectedTypes)
			}
		}
	}
	s, _ = s.Update(keyMsg(' '))
	require.Equal(t, []string{"DOMAIN"}, s.selectedTypes)
	s, _ = s.Update(keyMsg('t'))
	require.False(t, s.showTypeFilter)
	require.Equal(t, []int{0}, s.filteredRuleIndices)
	s, _ = s.Update(keyMsg('t'))
	s, _ = s.Update(pressKey("esc"))
	require.Empty(t, s.selectedTypes)
	require.Len(t, s.filteredRuleIndices, 2)
}

func TestTypeFilterColorsMatchRuleList(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })

	s := State{}.ApplyRules([]model.Rule{
		{Type: "DomainKeyword", Payload: "example"},
		{Type: "IPCIDR6", Payload: "2001:db8::/32"},
		{Type: "ProcessName", Payload: "curl"},
	})
	s, _ = s.Update(keyMsg('t'))
	page := s.ToPageState(120, 28)
	view := RenderRulesPage(page)
	for _, tc := range []struct {
		label, ruleType string
		color           lipgloss.Color
	}{
		{"DOMAIN-KEYWORD", "DomainKeyword", common.Info()},
		{"IP-CIDR", "IPCIDR6", common.Purple()},
		{"PROCESS-NAME", "ProcessName", common.Bright()},
	} {
		style := lipgloss.NewStyle().Foreground(tc.color)
		require.Contains(t, view, style.Render(tc.label))
		require.Contains(t, view, style.Bold(true).Width(16).Render(tc.ruleType))
	}
	require.Contains(t, view, common.MutedStyle().Render("GEOSITE"))

	page.SelectedTypes = []string{"DOMAIN-KEYWORD"}
	rows, _ := typeFilterLayout(page)
	style := lipgloss.NewStyle().Foreground(common.Info()).Bold(true)
	view = strings.Join(rows, "\n")
	require.Contains(t, view, style.Render("DOMAIN-KEYWORD"))
	require.Contains(t, ansi.Strip(view), " "+strings.Repeat(typeFilterBorderTop, len("DOMAIN-KEYWORD")))
	require.Contains(t, ansi.Strip(view), typeFilterBorderLeft+"DOMAIN-KEYWORD"+typeFilterBorderRight)
	require.Contains(t, ansi.Strip(view), " "+strings.Repeat(typeFilterBorderBottom, len("DOMAIN-KEYWORD")))
}

func TestTypeFilterShowsWholeFocusedBorderWhenScrolled(t *testing.T) {
	name := "自定义规则类型示例"
	page := PageState{
		ShowTypeFilter:   true,
		AvailableTypes:   []string{name},
		SelectedTypes:    []string{name},
		TypeFilterCursor: len(builtinFilterTypes),
		Width:            12,
		Height:           rulesFixedLines + rulesMinHeight + 3,
	}
	rows, hits := typeFilterLayout(page)
	require.Len(t, rows, 3)
	require.Equal(t, []typeFilterHit{
		{name: name, index: page.TypeFilterCursor, x: 1, y: rulesHeaderHeight, width: 9, enabled: true},
		{name: name, index: page.TypeFilterCursor, y: rulesHeaderHeight + 1, width: 11, enabled: true},
		{name: name, index: page.TypeFilterCursor, x: 1, y: rulesHeaderHeight + 2, width: 9, enabled: true},
	}, hits)
	for _, row := range rows {
		require.LessOrEqual(t, lipgloss.Width(row), page.Width)
	}
}

func TestTypeFilterClickKeepsScrolledPage(t *testing.T) {
	s := State{showTypeFilter: true, availableTypes: builtinFilterTypes, typeFilterCursor: 9}
	const width, height = 12, rulesFixedLines + rulesMinHeight + 9
	_, hits := typeFilterLayout(s.ToPageState(width, height))
	require.NotEmpty(t, hits)
	first := hits[0]
	require.Equal(t, "IP-ASN", first.name)
	s, _ = s.HandleMouseLeft(first.x, first.y, width, height)
	require.Equal(t, []string{first.name}, s.selectedTypes)
	selectedRows, selectedHits := typeFilterLayout(s.ToPageState(width, height))
	require.LessOrEqual(t, len(selectedRows), 9)
	require.Equal(t, first.name, selectedHits[0].name)
}

func TestTypeFilterUpdatesAvailabilityAndKeepsSearchAvailable(t *testing.T) {
	s := State{}.ApplyRules([]model.Rule{{Type: "Domain", Payload: "a.example", Proxy: "DIRECT"}})
	s, _ = s.Update(keyMsg('t'))
	s, _ = s.Update(keyMsg(' '))
	s, _ = s.Update(keyMsg('/'))
	require.True(t, s.ruleFilterMode)
	s = s.ApplyRules([]model.Rule{
		{Type: "ProcessNameRegex", Payload: "curl", Proxy: "DIRECT"},
		{Type: "SubRules", Payload: "example"},
		{Type: "IP-CIDR6", Payload: "2001:db8::/32", Proxy: "DIRECT"},
	})
	require.Empty(t, s.selectedTypes)
	require.Equal(t, []string{"IP-CIDR", "PROCESS-NAME-REGEX", "SUB-RULE"}, s.availableTypes)
}

func TestRulesClickSearchBarFocusesAndOutsideExits(t *testing.T) {
	s := State{}.ApplyRules([]model.Rule{{Type: "Domain", Payload: "a.example", Proxy: "DIRECT"}})
	s, _ = s.HandleMouseLeft(4, 1, 80, 24)
	require.True(t, s.ruleFilterMode)
	s, _ = s.HandleMouseLeft(4, rulesHeaderHeight+1, 80, 24)
	require.False(t, s.ruleFilterMode)
}

func TestTypeFilterUniformCompactSpacing(t *testing.T) {
	page := PageState{
		ShowTypeFilter: true,
		AvailableTypes: []string{"DOMAIN", "PROCESS-PATH"},
		Width:          80,
		Height:         40,
	}
	rows, hits := typeFilterLayout(page)
	require.NotEmpty(t, hits)

	var rowYs []int
	for _, hit := range hits {
		if len(rowYs) == 0 || rowYs[len(rowYs)-1] != hit.y {
			rowYs = append(rowYs, hit.y)
		}
	}
	require.GreaterOrEqual(t, len(rowYs), 3)
	for i := 1; i < len(rowYs); i++ {
		require.Equal(t, 1, rowYs[i]-rowYs[i-1])
	}
	require.Len(t, rows, len(rowYs)+1)

	firstTextRow := ansi.Strip(rows[0])
	require.Contains(t, firstTextRow, "DOMAIN  DOMAIN-SUFFIX")
	require.NotContains(t, firstTextRow, "DOMAIN   DOMAIN-SUFFIX")

	page.SelectedTypes = []string{"DOMAIN"}
	selectedRows, selectedHits := typeFilterLayout(page)
	require.Len(t, selectedRows, len(rows)+2)
	var belowYs []int
	row0Bottom := rulesHeaderHeight + 3
	for _, hit := range selectedHits {
		if hit.y >= row0Bottom && (len(belowYs) == 0 || belowYs[len(belowYs)-1] != hit.y) {
			belowYs = append(belowYs, hit.y)
		}
	}
	require.GreaterOrEqual(t, len(belowYs), 2)
	for i := 1; i < len(belowYs); i++ {
		require.Equal(t, 1, belowYs[i]-belowYs[i-1])
	}
}

func TestTypeFilterSharedBorderTrackOverlap(t *testing.T) {
	base := PageState{
		ShowTypeFilter: true,
		AvailableTypes: []string{"DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD"},
		Width:          28,
		Height:         40,
	}
	unselectedRows, _ := typeFilterLayout(base)

	selected := base
	selected.SelectedTypes = []string{"DOMAIN-SUFFIX", "DOMAIN-KEYWORD"}
	rows, _ := typeFilterLayout(selected)
	require.Len(t, rows, len(unselectedRows)+3)
	for _, row := range rows {
		require.LessOrEqual(t, lipgloss.Width(row), selected.Width)
	}

	shared := ansi.Strip(rows[2])
	expected := " " +
		strings.Repeat(typeFilterBorderTop, 8) +
		strings.Repeat(typeFilterBorderBoth, 6) +
		strings.Repeat(typeFilterBorderBottom, 7)
	require.Equal(t, expected, shared)
	for _, tc := range []struct {
		x    int
		want []string
	}{
		{0, []string{"DOMAIN-SUFFIX", "DOMAIN-KEYWORD"}}, // blank cell
		{8, []string{"DOMAIN-SUFFIX"}},                   // lower top border
		{9, []string{"DOMAIN-SUFFIX"}},                   // shared stroke uses lower color
		{15, []string{"DOMAIN-KEYWORD"}},                 // upper bottom border
	} {
		s := State{showTypeFilter: true, availableTypes: base.AvailableTypes, selectedTypes: selected.SelectedTypes}
		next, _ := s.HandleMouseLeft(tc.x, rulesHeaderHeight+2, base.Width, base.Height)
		require.Equal(t, tc.want, next.selectedTypes, "column %d", tc.x)
	}
}

func TestTypeFilterFocusUnderlineOnlyCoversKeyword(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })

	page := PageState{
		ShowTypeFilter:   true,
		AvailableTypes:   []string{"DOMAIN", "DOMAIN-SUFFIX"},
		TypeFilterCursor: 0,
		Width:            80,
		Height:           24,
	}
	rows, _ := typeFilterLayout(page)
	color := getAdjustedRuleTypeColor("DOMAIN", detectAndAdjustDomainColors(0, 0))
	focused := lipgloss.NewStyle().Foreground(color).Underline(true).Render("DOMAIN")
	require.Contains(t, rows[0], " "+focused+" ")
}
