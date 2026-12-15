package palette

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Action reports the high-level outcome of handling a key in the command palette.
type Action uint8

const (
	ActionNone Action = iota
	ActionClose
	ActionExecute
)

// Command describes a single executable entry shown inside the command palette.
type Command struct {
	ID       string
	Category string
	Title    string
	Subtitle string
	Keywords string
	Disabled bool
}

// State holds the interactive filter query, ranked matches, cursor, and scroll offset.
type State struct {
	query    string
	items    []Command
	filtered []Command
	cursor   int
	scroll   int
}

// New initializes a command palette with the provided commands.
func New(items []Command) State {
	cp := append([]Command(nil), items...)
	s := State{items: cp}
	s.applyFilter()
	return s
}

// Query returns the current search input text.
func (s State) Query() string { return s.query }

// Filtered returns the currently matching commands ordered by relevance.
func (s State) Filtered() []Command { return s.filtered }

// Selected returns the currently highlighted command, if any.
func (s State) Selected() (Command, bool) {
	if len(s.filtered) == 0 || s.cursor < 0 || s.cursor >= len(s.filtered) {
		return Command{}, false
	}
	return s.filtered[s.cursor], true
}

// SetQuery updates the filter query and resets selection cleanly.
func (s State) SetQuery(q string) State {
	if s.query == q {
		return s
	}
	s.query = q
	s.applyFilter()
	return s
}

// Move shifts the cursor by delta items and clamps within the filtered list.
func (s State) Move(delta int) State {
	if len(s.filtered) == 0 {
		s.cursor = 0
		s.scroll = 0
		return s
	}
	s.cursor = max(0, min(s.cursor+delta, len(s.filtered)-1))
	return s
}

// HandleKey processes typing, navigation, confirm, and cancel keys.
func (s State) HandleKey(msg tea.KeyMsg) (State, Action) {
	switch msg.Type {
	case tea.KeyEsc:
		return s, ActionClose
	case tea.KeyEnter:
		cmd, ok := s.Selected()
		if !ok || cmd.Disabled {
			return s, ActionNone
		}
		return s, ActionExecute
	case tea.KeyUp:
		return s.Move(-1), ActionNone
	case tea.KeyDown:
		return s.Move(1), ActionNone
	case tea.KeyPgUp:
		return s.Move(-5), ActionNone
	case tea.KeyPgDown:
		return s.Move(5), ActionNone
	case tea.KeyBackspace:
		runes := []rune(s.query)
		if len(runes) > 0 {
			s = s.SetQuery(string(runes[:len(runes)-1]))
		}
		return s, ActionNone
	case tea.KeyCtrlU, tea.KeyCtrlW:
		return s.SetQuery(""), ActionNone
	case tea.KeyCtrlP:
		return s.Move(-1), ActionNone
	case tea.KeyCtrlN:
		return s.Move(1), ActionNone
	case tea.KeySpace:
		return s.SetQuery(s.query + " "), ActionNone
	case tea.KeyRunes:
		if msg.Alt {
			return s, ActionNone
		}
		var b strings.Builder
		b.WriteString(s.query)
		for _, r := range msg.Runes {
			if !unicode.IsControl(r) {
				b.WriteRune(r)
			}
		}
		return s.SetQuery(b.String()), ActionNone
	}
	return s, ActionNone
}

type rankedCommand struct {
	cmd   Command
	score int
	order int
}

func (s *State) applyFilter() {
	trimmed := strings.TrimSpace(s.query)
	if trimmed == "" {
		s.filtered = append([]Command(nil), s.items...)
		s.cursor = 0
		s.scroll = 0
		return
	}
	var ranked []rankedCommand
	for idx, cmd := range s.items {
		if ok, score := scoreCommand(cmd, trimmed); ok {
			ranked = append(ranked, rankedCommand{cmd: cmd, score: score, order: idx})
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].order < ranked[j].order
	})
	s.filtered = make([]Command, len(ranked))
	for i, r := range ranked {
		s.filtered[i] = r.cmd
	}
	s.cursor = 0
	s.scroll = 0
}

func scoreCommand(cmd Command, query string) (bool, int) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true, 0
	}
	title := strings.ToLower(cmd.Title)
	cat := strings.ToLower(cmd.Category)
	sub := strings.ToLower(cmd.Subtitle)
	kw := strings.ToLower(cmd.Keywords)
	haystack := strings.TrimSpace(strings.Join([]string{title, cat, sub, kw}, " "))

	if title == q {
		return true, 1000
	}
	if strings.HasPrefix(title, q) {
		return true, 800
	}
	if strings.Contains(title, q) {
		return true, 600
	}
	if strings.Contains(kw, q) || strings.Contains(cat, q) || strings.Contains(sub, q) {
		return true, 450
	}
	if subseqScore, ok := subsequenceMatchScore(haystack, q); ok {
		return true, 200 + subseqScore
	}
	return false, 0
}

func subsequenceMatchScore(text, query string) (int, bool) {
	qRunes := []rune(query)
	if len(qRunes) == 0 {
		return 0, true
	}
	qi := 0
	consecutive := 0
	bonus := 0
	for _, r := range text {
		if r == qRunes[qi] {
			consecutive++
			bonus += consecutive * 4
			qi++
			if qi == len(qRunes) {
				return bonus, true
			}
		} else {
			consecutive = 0
		}
	}
	return 0, false
}

// SelectVisibleIndex selects the filtered command at absolute index idx if valid and enabled.
func (s *State) SelectVisibleIndex(idx int) bool {
	if idx < 0 || idx >= len(s.filtered) || s.filtered[idx].Disabled {
		return false
	}
	s.cursor = idx
	return true
}

// Layout holds rendered modal geometry alongside visible list metrics for mouse hit-testing.
type Layout struct {
	Modal     dialog.ModalLayout
	ListStart int
	Scroll    int
	Visible   int
}

// Layout builds a standardized themed dialog.ModalLayout with clickable footer hints.
func (s *State) Layout(title, placeholder, emptyText string, hints []common.InlineHelpHint, width, height int) Layout {
	return s.buildLayout(title, placeholder, emptyText, hints, "", width, height)
}

// Render builds a themed centered dialog panel for the current palette state.
func (s *State) Render(title, placeholder, emptyText, footer string, width, height int) dialog.Dialog {
	return s.buildLayout(title, placeholder, emptyText, nil, footer, width, height).Modal.Dialog
}

func (s *State) buildLayout(title, placeholder, emptyText string, hints []common.InlineHelpHint, footer string, width, height int) Layout {
	panelW := dialog.PanelWidth(width, 68)
	innerW := max(20, panelW-4)

	muted := common.TokyoMutedStyle()
	promptStyle := common.TokyoCyanStyle()
	inputStyle := common.TokyoTextStyle()
	selectedStyle := lipgloss.NewStyle().
		Background(theme.Resolve(common.TokyoSelected())).
		Foreground(theme.Resolve(common.TokyoCyan())).
		Bold(true)
	catStyle := lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoPurple()))
	normalStyle := common.TokyoTextStyle()
	disabledStyle := muted

	var inputView string
	if s.query == "" {
		inputView = promptStyle.Render("> ") + muted.Render(common.TruncateDisplay(placeholder, max(6, innerW-2)))
	} else {
		inputView = promptStyle.Render("> ") + inputStyle.Render(common.TruncateDisplay(s.query, max(6, innerW-3))+"_")
	}

	lines := []string{
		inputView,
		dialog.Divider(innerW),
	}
	listStart := len(lines)
	visible := 0

	maxVisible := min(10, max(4, height-10))
	if len(s.filtered) == 0 {
		lines = append(lines, muted.Render(common.TruncateDisplay(emptyText, innerW)))
	} else {
		s.scroll = max(0, min(s.scroll, max(0, len(s.filtered)-maxVisible)))
		if s.cursor < s.scroll {
			s.scroll = s.cursor
		}
		if s.cursor >= s.scroll+maxVisible {
			s.scroll = s.cursor - maxVisible + 1
		}
		end := min(len(s.filtered), s.scroll+maxVisible)
		visible = end - s.scroll
		for i := s.scroll; i < end; i++ {
			cmd := s.filtered[i]
			row := formatCommandRow(cmd, innerW, i == s.cursor, catStyle, normalStyle, selectedStyle, disabledStyle, muted)
			lines = append(lines, row)
		}
	}

	modal := dialog.Modal(dialog.ModalSpec{
		Title:       title,
		Body:        lines,
		FooterHints: hints,
		FooterText:  footer,
		MaxWidth:    68,
		Width:       width,
		Height:      height,
	})
	return Layout{
		Modal:     modal,
		ListStart: listStart,
		Scroll:    s.scroll,
		Visible:   visible,
	}
}

func formatCommandRow(
	cmd Command,
	innerW int,
	selected bool,
	catStyle, normalStyle, selectedStyle, disabledStyle, muted lipgloss.Style,
) string {
	prefix := "  "
	if selected {
		prefix = common.SymbolSelectActive
	}
	label := cmd.Title
	if cmd.Category != "" {
		label = fmt.Sprintf("[%s] %s", cmd.Category, cmd.Title)
	}
	if cmd.Subtitle != "" {
		label += " — " + cmd.Subtitle
	}
	truncated := common.TruncateDisplay(prefix+label, innerW)
	if selected {
		return selectedStyle.Render(common.PadString(truncated, innerW))
	}
	if cmd.Disabled {
		return disabledStyle.Render(truncated)
	}
	if cmd.Category == "" {
		return normalStyle.Render(truncated)
	}
	catTag := catStyle.Render("[" + cmd.Category + "]")
	rest := cmd.Title
	if cmd.Subtitle != "" {
		rest += " " + muted.Render("— "+cmd.Subtitle)
	}
	raw := prefix + catTag + " " + normalStyle.Render(rest)
	return common.TruncateDisplay(raw, innerW)
}
