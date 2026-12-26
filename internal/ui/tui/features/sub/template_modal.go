package sub

import (
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type templateModal struct {
	open       bool
	nameInput  common.TextInput
	errText    string
	submitting bool
}

type templateCreatedMsg struct {
	uid  string
	name string
	err  error
}

func newTemplateModal() templateModal {
	ti := textinput.New()
	ti.Prompt = "> "
	ti.CharLimit = 64
	ti.Placeholder = i18n.T("sub.template.placeholder")
	ti.Focus()
	return templateModal{open: true, nameInput: common.TextInput{Model: &ti}}
}

func (s State) handleTemplateKey(msg tea.KeyMsg) (State, tea.Cmd) {
	if s.template.submitting {
		return s, nil
	}
	switch msg.Type {
	case tea.KeyEsc:
		s.template = templateModal{}
		return s, nil
	case tea.KeyEnter:
		name := strings.TrimSpace(s.template.nameInput.Value())
		if name == "" {
			s.template.errText = i18n.T("sub.add_err_name")
			return s, nil
		}
		if s.svc == nil {
			s.template.errText = errNoService.Error()
			return s, nil
		}
		s.template.submitting = true
		s.template.errText = ""
		svc := s.svc
		return s, func() tea.Msg {
			p, err := svc.AddProfileFromTemplate(name)
			return templateCreatedMsg{uid: p.UID, name: p.Name, err: err}
		}
	}
	var cmd tea.Cmd
	s.template.nameInput, cmd = s.template.nameInput.Update(msg)
	return s, cmd
}

func layoutTemplateModal(m templateModal, width, height int) dialog.ModalLayout {
	panelW := dialog.PanelWidth(width, 60)
	innerW := max(20, panelW-4)
	input := m.nameInput.Snapshot()
	input.Width = max(12, innerW-4)

	lines := []string{
		common.TokyoCyanStyle().Render(i18n.T("sub.template.label")),
		input.View(),
		common.TokyoMutedStyle().Render(common.TruncateDisplay(i18n.T("sub.template.desc"), innerW)),
	}
	if m.errText != "" {
		lines = append(lines, common.TokyoRedStyle().Render(common.TruncateDisplay(m.errText, innerW)))
	}
	hints := []common.InlineHelpHint{
		{Key: "Enter", Desc: i18n.T("sub.template.create"), Tone: common.InlineHelpTonePrimary},
		{Key: "Esc", Desc: i18n.T("core.dialog.cancel"), Tone: common.InlineHelpToneWarning},
	}
	return dialog.Modal(dialog.ModalSpec{
		Title:         i18n.T("sub.template.title"),
		Body:          lines,
		ShowButtons:   true,
		FooterHints:   hints,
		MaxWidth:      60,
		Width:         width,
		Height:        height,
		ReserveBottom: 1,
	})
}

func (s State) clickTemplateModal(x, y, width, height int) (State, tea.Cmd) {
	if s.template.submitting {
		return s, nil
	}
	lay := layoutTemplateModal(s.template, width, height)
	if lay.ClickOutside(x, y) {
		s.template = templateModal{}
		return s, nil
	}
	if confirm, cancel := lay.HitButton(x, y); confirm {
		return s.handleTemplateKey(tea.KeyMsg{Type: tea.KeyEnter})
	} else if cancel {
		s.template = templateModal{}
		return s, nil
	}
	if keyMsg, ok := lay.HitHint(x, y); ok {
		return s.handleTemplateKey(keyMsg)
	}
	return s, nil
}

func templateCreatedNoticeCmd(svc *service.ProfileService, msg templateCreatedMsg) tea.Cmd {
	return tea.Batch(
		FetchSubs(svc),
		func() tea.Msg {
			return messages.NoticeMsg{Text: i18n.Tf("sub.template.created", msg.name), Level: messages.NoticeSuccess}
		},
	)
}
