package common

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestLineLayoutMatchesTerminalWidths(t *testing.T) {
	for _, blocks := range [][]string{
		nil, {""}, {"a\n中\n"}, {"a", "", "b\n"}, {"🇨🇳", "e\u0301", "\x1b[34m节点\x1b[0m\n🙂"},
		{"\n", strings.Repeat("测试", 80), "x\n\n"},
	} {
		want := lipgloss.JoinVertical(lipgloss.Left, blocks...)
		if got := JoinLines(blocks...); got != want {
			t.Fatalf("join %q got %q, want %q", blocks, got, want)
		}
		for h := 1; h <= 10; h++ {
			lines := strings.Split(want, "\n")
			for len(lines) < h {
				lines = append(lines, "")
			}
			if got := ClampHeight(want, h); got != strings.Join(lines[:h], "\n") {
				t.Fatalf("height %d changed line content for %q", h, blocks)
			}
		}
	}
	hints := []InlineHelpHint{{Key: "↑↓", Desc: "切换"}, {Key: "?", Desc: "Help"}, {Key: "↵", Desc: "确定"}}
	if InlineHintsWidth(hints) != lipgloss.Width(FormatInlineHintRow(hints)) {
		t.Fatal("hint measurements differ from rendered text")
	}
}

func TestFilterListInputDoesNotChangePreviousFrame(t *testing.T) {
	list := NewFilterList()
	initial := list
	list.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")})
	list.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("测")})
	focused := list
	list.Update(tea.KeyMsg{Type: tea.KeyEnter})
	list.ResetFilter()
	if initial.FilterMode() || initial.FilterValue() != "" || !focused.filterInput.Focused() ||
		focused.FilterValue() != "测" || list.FilterMode() || list.FilterValue() != "" {
		t.Fatal("editing or resetting a filter changed a different frame")
	}
}

func TestContainsLowerMatchesUnicodeLowercase(t *testing.T) {
	for _, field := range []string{"", "Chrome.EXE", "大写ÄÖ", "Kelvin", "A\xff", strings.Repeat("AB", 68)} {
		for _, word := range []string{"", "a", "exe", "äö", "kelvin", "ab", "\uFFFD"} {
			if ContainsLower(field, word) != strings.Contains(strings.ToLower(field), word) {
				t.Fatalf("inconsistent match for %q in %q", word, field)
			}
		}
	}
}
