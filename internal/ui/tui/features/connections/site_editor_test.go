package connections

import (
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSiteEditorAddReorderDeleteAndReset(t *testing.T) {
	s := NewState("", model.DefaultSiteTests(), nil, 5000, nil)
	s.openSiteEditor()
	require.True(t, s.siteEditor.open)
	initialLen := len(s.siteEditor.items)
	require.Greater(t, initialLen, 2)

	// Move cursor down once and shift item up with 'K'.
	secondName := s.siteEditor.items[1].Name
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyDown})
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'K'}})
	assert.Equal(t, secondName, s.siteEditor.items[0].Name)

	// Open add form with 'n', type Name & URL, confirm.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	require.True(t, s.siteEditor.adding)
	for _, r := range "Docs" {
		s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	for _, r := range "https://example.org" {
		s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	assert.False(t, s.siteEditor.adding)
	require.Len(t, s.siteEditor.items, initialLen+1)
	assert.Equal(t, "Docs", s.siteEditor.items[initialLen].Name)

	// Delete newly added site and save in-memory (no configSvc).
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	require.Len(t, s.siteEditor.items, initialLen)

	s, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	assert.False(t, s.siteEditor.open)
	assert.NotNil(t, cmd)
}

func TestSetCustomProbesPreservesMeasuredDelay(t *testing.T) {
	initial := []model.SiteTest{
		{Name: "GitHub", URL: "https://github.com", Icon: "G", Delay: 85},
	}
	s := NewState("", initial, nil, 5000, nil)
	s = s.SetCustomProbes(
		[]model.SiteTestConfig{
			{Name: "GH", URL: "https://github.com"},
			{Name: "Custom", URL: "https://example.com"},
		},
		[]model.CustomUnlockProbe{{Name: "CustomAI", URL: "https://api.example.com"}},
	)
	require.Len(t, s.siteTests, 2)
	assert.Equal(t, 85, s.siteTests[0].Delay)
	assert.Equal(t, "●", s.siteTests[1].Icon)

	s.openUnlock()
	assert.Greater(t, len(s.unlock.items), 1)
	assert.Equal(t, "CustomAI", s.unlock.items[len(s.unlock.items)-1].name)
}

func TestSiteEditorMouseInteractionAndNoLeak(t *testing.T) {
	s := NewState("", model.DefaultSiteTests(), nil, 5000, nil)
	s.connViewMode = ConnViewTraffic
	s.openSiteEditor()
	require.True(t, s.siteEditor.open)
	require.Greater(t, len(s.siteEditor.items), 2)

	// Wheel down moves cursor inside site editor, not underlying page.
	s, _ = s.HandleMouseScroll(false, 10, 10, 100, 30)
	assert.Equal(t, 1, s.siteEditor.cursor)

	// Clicking row 2 inside list selects item 2 and keeps modal open.
	lay := layoutSiteEditorDialog(s.siteEditor, 100, 30)
	left, top, _, _ := lay.modal.Dialog.Bounds()
	s, _ = s.HandleMouseLeft(left+4, top+1+lay.listStart+2, 100, 30)
	require.True(t, s.siteEditor.open)
	assert.Equal(t, 2, s.siteEditor.cursor)

	// Clicking Cancel closes editor.
	cancelX := left + 2 + lay.modal.Cancel.X
	cancelY := top + 1 + lay.modal.ButtonsTop + lay.modal.Cancel.Y
	s, _ = s.HandleMouseLeft(cancelX, cancelY, 100, 30)
	assert.False(t, s.siteEditor.open)

	// Clicking outside closes editor without triggering traffic site test.
	s.openSiteEditor()
	require.True(t, s.siteEditor.open)
	s, cmd := s.HandleMouseLeft(0, 0, 100, 30)
	assert.False(t, s.siteEditor.open)
	assert.Nil(t, cmd)
}

func TestSiteEditorTableColumnAlignmentAndNarrowWidth(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	findRuneCols := func(line string, target rune) []int {
		var cols []int
		for idx, r := range line {
			if r == target {
				cols = append(cols, common.DisplayWidth(line[:idx]))
			}
		}
		return cols
	}

	for _, lang := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(lang)

		s := NewState("", nil, nil, 5000, nil).SetCustomProbes([]model.SiteTestConfig{
			{Name: "GH", URL: "https://github.com"},
			{Name: "OpenAI API", URL: "https://api.openai.com"},
			{Name: "谷歌测速", URL: "https://www.google.com/generate_204"},
		}, nil)
		s.openSiteEditor()
		require.True(t, s.siteEditor.open)

		lay := layoutSiteEditorDialog(s.siteEditor, 100, 30)
		require.Equal(t, 2, lay.listStart)

		rendered := ansi.Strip(lay.modal.Dialog.View())
		if lang == "zh-CN" {
			t.Logf("zh-CN 100x30 site editor:\n%s", rendered)
		}
		viewLines := strings.Split(rendered, "\n")
		for _, line := range viewLines {
			require.LessOrEqual(t, lipgloss.Width(line), 100)
		}

		left, top, right, _ := lay.modal.Dialog.Bounds()
		innerSlice := func(line string) string {
			return ansi.Cut(line, left+2, right-2)
		}
		headerInner := innerSlice(viewLines[top+1])
		ruleInner := innerSlice(viewLines[top+2])
		urlLabel := i18n.T("conns.site_editor.url_label")
		require.Contains(t, headerInner, i18n.T("conns.site_editor.name_label"))
		require.Contains(t, headerInner, urlLabel)
		require.Contains(t, headerInner, "1/3")

		headerCols := findRuneCols(headerInner, '│')
		ruleCols := findRuneCols(ruleInner, '┼')
		require.Len(t, headerCols, 2, "expected 2 header separators in %q", headerInner)
		require.Equal(t, headerCols, ruleCols, "header rule intersections misaligned: header=%q rule=%q", headerInner, ruleInner)

		headerLine := viewLines[top+1]
		urlCol := common.DisplayWidth(headerLine[:strings.Index(headerLine, urlLabel)])
		for idx, expectedURL := range []string{"https://github.com", "https://api.openai.com", "https://www.google.com"} {
			rowLine := viewLines[top+1+lay.listStart+idx]
			rowInner := innerSlice(rowLine)
			require.Equal(t, headerCols, findRuneCols(rowInner, '│'), "row %d separators misaligned: %q", idx, rowInner)
			pos := strings.Index(rowLine, expectedURL)
			require.Greater(t, pos, 0, "expected URL %q on row %d: %q", expectedURL, idx, rowLine)
			require.Equal(t, urlCol, common.DisplayWidth(rowLine[:pos]), "URL column misaligned on row %d: %q", idx, rowLine)
		}

		// Clicking the table header does not change cursor; clicking row 2 selects row 2 and updates position indicator.
		s, _ = s.HandleMouseLeft(left+4, top+1, 100, 30)
		assert.Equal(t, 0, s.siteEditor.cursor)
		s, _ = s.HandleMouseLeft(left+4, top+1+lay.listStart+2, 100, 30)
		assert.Equal(t, 2, s.siteEditor.cursor)
		updatedLay := layoutSiteEditorDialog(s.siteEditor, 100, 30)
		updatedHeader := innerSlice(strings.Split(ansi.Strip(updatedLay.modal.Dialog.View()), "\n")[top+1])
		require.Contains(t, updatedHeader, "3/3")

		// Narrow viewport clips cleanly without wrapping any row past viewport width.
		narrowLay := layoutSiteEditorDialog(s.siteEditor, 44, 24)
		for _, line := range strings.Split(ansi.Strip(narrowLay.modal.Dialog.View()), "\n") {
			require.LessOrEqual(t, lipgloss.Width(line), 44)
		}
	}
}
