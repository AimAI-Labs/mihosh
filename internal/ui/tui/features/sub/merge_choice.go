package sub

import (
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type mergeChoiceModal struct {
	open     bool
	uid      string
	name     string
	selected int // 0 = global merge.yaml, 1 = per-profile merge.yaml
}

func (s State) openMergeChoiceModal() (State, tea.Cmd) {
	if s.selected < 0 || s.selected >= len(s.filteredIdx) {
		return s.openMergeExternalEditorFor("")
	}
	p := s.subs[s.filteredIdx[s.selected]]
	s.mergeChoice = mergeChoiceModal{
		open:     true,
		uid:      p.UID,
		name:     p.Name,
		selected: 0,
	}
	return s, nil
}

func (s State) handleMergeChoiceKey(msg tea.KeyMsg) (State, tea.Cmd) {
	switch {
	case key.Matches(msg, common.Keys.Escape), msg.String() == "q":
		s.mergeChoice = mergeChoiceModal{}
		return s, nil
	case key.Matches(msg, common.Keys.Up):
		s.mergeChoice.selected = 0
		return s, nil
	case key.Matches(msg, common.Keys.Down):
		s.mergeChoice.selected = 1
		return s, nil
	case msg.String() == "1":
		s.mergeChoice = mergeChoiceModal{}
		return s.openMergeExternalEditorFor("")
	case msg.String() == "2":
		uid := s.mergeChoice.uid
		s.mergeChoice = mergeChoiceModal{}
		return s.openMergeExternalEditorFor(uid)
	case key.Matches(msg, common.Keys.Enter):
		uid := ""
		if s.mergeChoice.selected == 1 {
			uid = s.mergeChoice.uid
		}
		s.mergeChoice = mergeChoiceModal{}
		return s.openMergeExternalEditorFor(uid)
	}
	return s, nil
}

func layoutMergeChoiceModal(m mergeChoiceModal, width, height int) dialog.ModalLayout {
	panelW := dialog.PanelWidth(width, 62)
	innerW := max(24, panelW-4)
	items := []string{
		i18n.T("sub.merge_choice.global"),
		i18n.Tf("sub.merge_choice.profile", m.name),
	}
	selectedStyle := lipgloss.NewStyle().
		Background(theme.Resolve(common.TokyoSelected())).
		Foreground(theme.Resolve(common.TokyoCyan())).
		Bold(true)
	normalStyle := lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoForeground()))
	lines := make([]string, 0, len(items))
	for i, label := range items {
		prefix := "  "
		if i == m.selected {
			prefix = "▸ "
		}
		row := common.TruncateDisplay(prefix+label, innerW)
		if i == m.selected {
			lines = append(lines, selectedStyle.Render(common.PadString(row, innerW)))
		} else {
			lines = append(lines, normalStyle.Render(row))
		}
	}
	hints := []common.InlineHelpHint{
		{Key: "↑↓", Desc: i18n.T("help.sub.select")},
		{Key: "Enter", Desc: i18n.T("sub.merge_choice.edit"), Tone: common.InlineHelpTonePrimary},
		{Key: "Esc", Desc: i18n.T("core.dialog.cancel"), Tone: common.InlineHelpToneWarning},
	}
	return dialog.Modal(dialog.ModalSpec{
		Title:         i18n.T("sub.merge_choice.title"),
		Body:          lines,
		FooterHints:   hints,
		MaxWidth:      62,
		Width:         width,
		Height:        height,
		ReserveBottom: 1,
	})
}

func (s State) clickMergeChoice(x, y, width, height int) (State, tea.Cmd) {
	layout := layoutMergeChoiceModal(s.mergeChoice, width, height)
	if layout.ClickOutside(x, y) {
		s.mergeChoice = mergeChoiceModal{}
		return s, nil
	}
	if row, ok := layout.BodyRowAt(x, y); ok && (row == 0 || row == 1) {
		uid := ""
		if row == 1 {
			uid = s.mergeChoice.uid
		}
		s.mergeChoice = mergeChoiceModal{}
		return s.openMergeExternalEditorFor(uid)
	}
	if keyMsg, ok := layout.HitHint(x, y); ok {
		return s.handleMergeChoiceKey(keyMsg)
	}
	return s, nil
}
