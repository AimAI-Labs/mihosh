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
	"github.com/charmbracelet/lipgloss"
)

type groupTestURLModal struct {
	open      bool
	group     string
	globalURL string
	input     textinput.Model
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
		input:     ti,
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

func renderGroupTestURLDialog(m groupTestURLModal, width, height int) dialog.Dialog {
	panelW := dialog.PanelWidth(width, 66)
	innerW := max(24, panelW-4)

	labelStyle := lipgloss.NewStyle().Foreground(common.TokyoCyan()).Bold(true)
	mutedStyle := lipgloss.NewStyle().Foreground(common.TokyoMuted())
	errStyle := lipgloss.NewStyle().Foreground(common.TokyoRed())

	lines := []string{
		common.TruncateDisplay(fmt.Sprintf("%s %s", labelStyle.Render(i18n.T("nodes.group_url.group")+":"), m.group), innerW),
		common.TruncateDisplay(fmt.Sprintf("%s %s", mutedStyle.Render(i18n.T("nodes.group_url.global_default")+":"), m.globalURL), innerW),
		"",
		common.TruncateDisplay(labelStyle.Render(i18n.T("nodes.group_url.url_label")+": ")+m.input.View(), innerW),
		mutedStyle.Render(common.TruncateDisplay(i18n.T("nodes.group_url.clear_hint"), innerW)),
	}
	if m.errText != "" {
		lines = append(lines, errStyle.Render(common.TruncateDisplay(m.errText, innerW)))
	}
	lines = append(lines, "")
	lines = append(lines, mutedStyle.Render(common.TruncateDisplay(i18n.T("nodes.group_url.footer"), innerW)))

	return dialog.Panel(i18n.T("nodes.group_url.title"), strings.Join(lines, "\n"), panelW, width, height)
}
