package nodes

import (
	"fmt"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type groupTestURLModal struct {
	open      bool
	group     string
	globalURL string
	input     common.TextInput
	errText   string
	saving    bool
}

type groupTestURLSavedMsg struct {
	group string
	url   string
	err   error
}

func newGroupTestURLModal(group, currentURL, globalURL string) groupTestURLModal {
	ti := textinput.New()
	ti.Placeholder = globalURL
	ti.CharLimit = 256
	ti.Width = 46
	ti.SetValue(currentURL)
	ti.Focus()
	return groupTestURLModal{
		open:      true,
		group:     group,
		globalURL: globalURL,
		input:     common.TextInput{Model: &ti},
	}
}

func (s State) openSelectedGroupURLModal() State {
	if s.readOnly || len(s.GroupNames) == 0 || s.SelectedGroup < 0 || s.SelectedGroup >= len(s.GroupNames) {
		return s
	}
	group := s.GroupNames[s.SelectedGroup]
	s.groupURLModal = newGroupTestURLModal(group, s.groupTestURLs[group], s.testURL)
	return s
}

func (s State) handleGroupURLModalKey(msg tea.KeyMsg) (State, tea.Cmd) {
	if s.groupURLModal.saving {
		return s, nil
	}
	switch {
	case key.Matches(msg, common.Keys.Escape):
		s.groupURLModal = groupTestURLModal{}
		return s, nil
	case key.Matches(msg, common.Keys.Enter):
		group := s.groupURLModal.group
		rawURL := strings.TrimSpace(s.groupURLModal.input.Value())
		if s.configSvc == nil {
			s = s.setGroupTestURLMemory(group, rawURL)
			s.groupURLModal = groupTestURLModal{}
			return s, groupURLNoticeCmd(group, rawURL)
		}
		cfgSvc := s.configSvc
		s.groupURLModal.saving = true
		return s, func() tea.Msg {
			return groupTestURLSavedMsg{
				group: group,
				url:   rawURL,
				err:   cfgSvc.SetGroupTestURL(group, rawURL),
			}
		}
	}
	var cmd tea.Cmd
	s.groupURLModal.input, cmd = s.groupURLModal.input.Update(msg)
	return s, cmd
}

func (s State) setGroupTestURLMemory(group, rawURL string) State {
	next := make(map[string]string, len(s.groupTestURLs)+1)
	for k, v := range s.groupTestURLs {
		next[k] = v
	}
	if rawURL == "" {
		delete(next, group)
	} else {
		next[group] = rawURL
	}
	if len(next) == 0 {
		next = nil
	}
	s.groupTestURLs = next
	return s
}

func groupURLNoticeCmd(group, rawURL string) tea.Cmd {
	if rawURL == "" {
		return nodesNoticeCmd(i18n.Tf("nodes.group_url.cleared", group), messages.NoticeInfo)
	}
	return nodesNoticeCmd(i18n.Tf("nodes.group_url.saved", group, rawURL), messages.NoticeSuccess)
}

func layoutGroupTestURLDialog(m groupTestURLModal, width, height int) dialog.ModalLayout {
	panelW := dialog.PanelWidth(width, 66)
	innerW := max(24, panelW-4)

	labelStyle := common.TokyoCyanStyle()
	mutedStyle := common.TokyoMutedStyle()
	errStyle := common.TokyoRedStyle()

	lines := []string{
		common.TruncateDisplay(fmt.Sprintf("%s %s", labelStyle.Render(i18n.T("nodes.group_url.group")+":"), m.group), innerW),
		common.TruncateDisplay(fmt.Sprintf("%s %s", mutedStyle.Render(i18n.T("nodes.group_url.global_default")+":"), m.globalURL), innerW),
		"",
		dialog.FormatInputRow(i18n.T("nodes.group_url.url_label"), m.input.Snapshot(), innerW, true),
		mutedStyle.Render(common.TruncateDisplay(i18n.T("nodes.group_url.clear_hint"), innerW)),
	}
	if m.errText != "" {
		lines = append(lines, errStyle.Render(common.TruncateDisplay(m.errText, innerW)))
	}

	hints := []common.InlineHelpHint{
		{Key: "Enter", Desc: i18n.T("core.inline.save"), Tone: common.InlineHelpTonePrimary},
		{Key: "Esc", Desc: i18n.T("core.dialog.cancel"), Tone: common.InlineHelpToneWarning},
	}

	return dialog.Modal(dialog.ModalSpec{
		Title:         i18n.T("nodes.group_url.title"),
		Body:          lines,
		ShowButtons:   true,
		FooterHints:   hints,
		MaxWidth:      66,
		Width:         width,
		Height:        height,
		ReserveBottom: 1,
	})
}

func renderGroupTestURLDialog(m groupTestURLModal, width, height int) dialog.Dialog {
	return layoutGroupTestURLDialog(m, width, height).Dialog
}

func (s State) clickGroupURLModal(x, y, width, height int) (State, tea.Cmd) {
	if s.groupURLModal.saving {
		return s, nil
	}
	lay := layoutGroupTestURLDialog(s.groupURLModal, width, height)
	if lay.ClickOutside(x, y) {
		s.groupURLModal = groupTestURLModal{}
		return s, nil
	}
	if confirm, cancel := lay.HitButton(x, y); confirm {
		return s.handleGroupURLModalKey(tea.KeyMsg{Type: tea.KeyEnter})
	} else if cancel {
		s.groupURLModal = groupTestURLModal{}
		return s, nil
	}
	if keyMsg, ok := lay.HitHint(x, y); ok {
		return s.handleGroupURLModalKey(keyMsg)
	}
	return s, nil
}
