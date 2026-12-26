package connections

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type siteEditorState struct {
	open      bool
	items     []model.SiteTestConfig
	cursor    int
	adding    bool
	nameInput common.TextInput
	urlInput  common.TextInput
	focus     int // 0=name, 1=url
	errText   string
	saving    bool
}

type siteTestsSavedMsg struct {
	sites []model.SiteTestConfig
	err   error
}

func (s *siteEditorState) close() {
	*s = siteEditorState{}
}

func siteConfigsFromTests(custom []model.SiteTestConfig, current []model.SiteTest) []model.SiteTestConfig {
	if len(custom) > 0 {
		out := make([]model.SiteTestConfig, len(custom))
		copy(out, custom)
		return out
	}
	out := make([]model.SiteTestConfig, 0, len(current))
	for _, item := range current {
		out = append(out, model.SiteTestConfig{Name: item.Name, URL: item.URL, Icon: item.Icon})
	}
	return out
}

func (s *State) openSiteEditor() {
	items := siteConfigsFromTests(s.customSites, s.siteTests)
	s.siteEditor = siteEditorState{
		open:  true,
		items: items,
	}
}

func newSiteEditorInput(placeholder string) common.TextInput {
	in := textinput.New()
	in.Placeholder = placeholder
	in.CharLimit = 256
	in.Width = 42
	return common.TextInput{Model: &in}
}

func (s State) handleSiteEditorKey(msg tea.KeyMsg) (State, tea.Cmd) {
	ed := &s.siteEditor
	if ed.saving {
		return s, nil
	}
	if ed.adding {
		switch {
		case key.Matches(msg, common.Keys.Escape):
			ed.adding = false
			ed.errText = ""
			return s, nil
		case msg.Type == tea.KeyTab, msg.Type == tea.KeyShiftTab, key.Matches(msg, common.Keys.Up), key.Matches(msg, common.Keys.Down):
			ed.focus = 1 - ed.focus
			if ed.focus == 0 {
				ed.nameInput.Focus()
				ed.urlInput.Blur()
			} else {
				ed.nameInput.Blur()
				ed.urlInput.Focus()
			}
			return s, nil
		case key.Matches(msg, common.Keys.Enter):
			if ed.focus == 0 {
				ed.focus = 1
				ed.nameInput.Blur()
				ed.urlInput.Focus()
				return s, nil
			}
			name := strings.TrimSpace(ed.nameInput.Value())
			rawURL := strings.TrimSpace(ed.urlInput.Value())
			parsed, err := url.Parse(rawURL)
			if name == "" || err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
				ed.errText = i18n.T("conns.site_editor.invalid_entry")
				return s, nil
			}
			ed.items = append(ed.items, model.SiteTestConfig{
				Name: name,
				URL:  rawURL,
				Icon: "●",
			})
			ed.cursor = len(ed.items) - 1
			ed.adding = false
			ed.errText = ""
			return s, nil
		}
		var cmd tea.Cmd
		if ed.focus == 0 {
			ed.nameInput, cmd = ed.nameInput.Update(msg)
		} else {
			ed.urlInput, cmd = ed.urlInput.Update(msg)
		}
		return s, cmd
	}

	switch {
	case key.Matches(msg, common.Keys.Escape), msg.String() == "q":
		ed.close()
		return s, nil
	case key.Matches(msg, common.Keys.Up), msg.String() == "k":
		if ed.cursor > 0 {
			ed.cursor--
		}
	case key.Matches(msg, common.Keys.Down), msg.String() == "j":
		if ed.cursor < len(ed.items)-1 {
			ed.cursor++
		}
	case msg.String() == "K":
		if ed.cursor > 0 && ed.cursor < len(ed.items) {
			ed.items[ed.cursor], ed.items[ed.cursor-1] = ed.items[ed.cursor-1], ed.items[ed.cursor]
			ed.cursor--
		}
	case msg.String() == "J":
		if ed.cursor >= 0 && ed.cursor < len(ed.items)-1 {
			ed.items[ed.cursor], ed.items[ed.cursor+1] = ed.items[ed.cursor+1], ed.items[ed.cursor]
			ed.cursor++
		}
	case msg.String() == "d":
		if ed.cursor >= 0 && ed.cursor < len(ed.items) {
			ed.items = append(ed.items[:ed.cursor], ed.items[ed.cursor+1:]...)
			ed.cursor = max(0, min(ed.cursor, len(ed.items)-1))
		}
	case msg.String() == "n":
		ed.adding = true
		ed.errText = ""
		ed.focus = 0
		ed.nameInput = newSiteEditorInput(i18n.T("conns.site_editor.name_placeholder"))
		ed.urlInput = newSiteEditorInput("https://example.com")
		ed.nameInput.Focus()
	case msg.String() == "R":
		ed.items = siteConfigsFromTests(nil, model.DefaultSiteTests())
		ed.cursor = 0
		return s.saveSiteEditor(nil)
	case key.Matches(msg, common.Keys.Enter), msg.String() == "ctrl+s":
		return s.saveSiteEditor(ed.items)
	}
	return s, nil
}

func (s State) saveSiteEditor(items []model.SiteTestConfig) (State, tea.Cmd) {
	clean := make([]model.SiteTestConfig, len(items))
	copy(clean, items)
	s.siteEditor.saving = true
	cfgSvc := s.configSvc
	if cfgSvc == nil {
		s.siteEditor.close()
		s = s.SetCustomProbes(clean, s.customUnlockProbes)
		return s, func() tea.Msg {
			return messages.NoticeMsg{Text: i18n.T("conns.site_editor.saved"), Level: messages.NoticeSuccess}
		}
	}
	return s, func() tea.Msg {
		err := cfgSvc.SetSiteTests(clean)
		return siteTestsSavedMsg{sites: clean, err: err}
	}
}

type siteEditorLayout struct {
	modal       dialog.ModalLayout
	listStart   int
	listOffset  int
	listVisible int
	nameRow     int
	urlRow      int
}

func layoutSiteEditorDialog(ed siteEditorState, width, height int) siteEditorLayout {
	panelW := dialog.PanelWidth(width, 76)
	innerW := max(24, panelW-4)

	title := i18n.T("conns.site_editor.title")
	labelStyle := common.TokyoCyanStyle()
	headerStyle := lipgloss.NewStyle().Foreground(theme.Resolve(common.TokyoBlue())).Bold(true)
	borderStyle := common.TableBorderStyle()
	normalStyle := common.TokyoTextStyle()
	selectedStyle := lipgloss.NewStyle().
		Background(theme.Resolve(common.TokyoSelected())).
		Foreground(theme.Resolve(common.TokyoCyan())).
		Bold(true)
	mutedStyle := common.TokyoMutedStyle()
	errStyle := common.TokyoRedStyle()

	var lines []string
	lay := siteEditorLayout{nameRow: -1, urlRow: -1}
	var hints []common.InlineHelpHint

	if ed.adding {
		lines = append(lines, labelStyle.Render(i18n.T("conns.site_editor.add_title")))
		lay.nameRow = len(lines)
		lines = append(lines, dialog.FormatInputRow(i18n.T("conns.site_editor.name_label"), ed.nameInput.Snapshot(), innerW, ed.focus == 0))
		lay.urlRow = len(lines)
		lines = append(lines, dialog.FormatInputRow(i18n.T("conns.site_editor.url_label"), ed.urlInput.Snapshot(), innerW, ed.focus == 1))
		if ed.errText != "" {
			lines = append(lines, errStyle.Render(common.TruncateDisplay(ed.errText, innerW)))
		}
		hints = []common.InlineHelpHint{
			{Key: "Tab", Desc: i18n.T("core.inline.field"), Tone: common.InlineHelpToneInfo},
			{Key: "Enter", Desc: i18n.T("core.dialog.confirm"), Tone: common.InlineHelpTonePrimary},
			{Key: "Esc", Desc: i18n.T("settings.sync.back"), Tone: common.InlineHelpToneWarning},
		}
	} else {
		if len(ed.items) == 0 {
			lay.listStart = len(lines)
			lines = append(lines, mutedStyle.Render(i18n.T("conns.site_editor.empty")))
		} else {
			const sepW = 3 // " │ "
			prefixW := common.DisplayWidth(common.SymbolSelectActive)
			blankPrefix := strings.Repeat(" ", prefixW)
			idxW := max(1, len(fmt.Sprintf("%d", len(ed.items))))
			nameLabel := i18n.T("conns.site_editor.name_label")
			urlLabel := i18n.T("conns.site_editor.url_label")

			nameW := common.DisplayWidth(nameLabel)
			for _, item := range ed.items {
				nameW = max(nameW, common.DisplayWidth(item.Name))
			}
			maxNameW := max(6, min(20, (innerW-prefixW-idxW-sepW*2)/3))
			nameW = min(nameW, maxNameW)
			nameW = max(1, min(nameW, max(1, innerW-prefixW-idxW-sepW*2-1)))
			urlW := max(1, innerW-prefixW-idxW-sepW-nameW-sepW)

			sep := borderStyle.Render(" │ ")
			idxHeader := headerStyle.Render(fmt.Sprintf("%*s", idxW, "#"))
			nameHeader := headerStyle.Render(common.PadString(ansi.Truncate(nameLabel, nameW, "…"), nameW))
			urlLabelCell := ansi.Truncate(urlLabel, urlW, "…")
			curPos := max(0, min(ed.cursor, len(ed.items)-1)) + 1
			posText := fmt.Sprintf("%d/%d", curPos, len(ed.items))
			urlHeader := headerStyle.Render(urlLabelCell)
			if pad := urlW - common.DisplayWidth(urlLabelCell) - len(posText); pad >= 2 {
				urlHeader += strings.Repeat(" ", pad) + mutedStyle.Render(posText)
			}
			headerRow := blankPrefix + idxHeader + sep + nameHeader + sep + urlHeader
			lines = append(lines, headerRow)

			leftSeg := prefixW + idxW + 1
			midSeg := nameW + 2
			rightSeg := max(0, innerW-leftSeg-1-midSeg-1)
			headerRule := borderStyle.Render(
				strings.Repeat("─", leftSeg) + "┼" + strings.Repeat("─", midSeg) + "┼" + strings.Repeat("─", rightSeg),
			)
			lines = append(lines, headerRule)
			lay.listStart = len(lines)

			maxRows := min(10, len(ed.items))
			start := max(0, min(ed.cursor-maxRows/2, len(ed.items)-maxRows))
			end := min(len(ed.items), start+maxRows)
			lay.listOffset = start
			lay.listVisible = end - start
			for i := start; i < end; i++ {
				item := ed.items[i]
				idxCell := fmt.Sprintf("%*d", idxW, i+1)
				nameCell := common.PadString(ansi.Truncate(item.Name, nameW, "…"), nameW)
				urlCell := ansi.Truncate(item.URL, urlW, "…")
				if i == ed.cursor {
					rowText := common.SymbolSelectActive + idxCell + " │ " + nameCell + " │ " + urlCell
					lines = append(lines, selectedStyle.Render(common.PadString(rowText, innerW)))
					continue
				}
				lines = append(lines, blankPrefix+mutedStyle.Render(idxCell)+sep+normalStyle.Render(nameCell)+sep+mutedStyle.Render(urlCell))
			}
		}
		if ed.errText != "" {
			lines = append(lines, errStyle.Render(common.TruncateDisplay(ed.errText, innerW)))
		}
		hints = []common.InlineHelpHint{
			{Key: "n", Desc: i18n.T("help.rules.hint_add"), Tone: common.InlineHelpToneSuccess},
			{Key: "d", Desc: i18n.T("help.rules.hint_delete"), Tone: common.InlineHelpToneDanger},
			{Key: "Enter", Desc: i18n.T("core.inline.save"), Tone: common.InlineHelpTonePrimary},
			{Key: "Esc", Desc: i18n.T("core.dialog.cancel"), Tone: common.InlineHelpToneWarning},
		}
	}

	lay.modal = dialog.Modal(dialog.ModalSpec{
		Title:         title,
		Body:          lines,
		ShowButtons:   true,
		FooterHints:   hints,
		MaxWidth:      76,
		Width:         width,
		Height:        height,
		ReserveBottom: 1,
	})
	return lay
}

func renderSiteEditorDialog(ed siteEditorState, width, height int) dialog.Dialog {
	return layoutSiteEditorDialog(ed, width, height).modal.Dialog
}

func (s State) clickSiteEditor(x, y, width, height int) (State, tea.Cmd) {
	if s.siteEditor.saving {
		return s, nil
	}
	lay := layoutSiteEditorDialog(s.siteEditor, width, height)
	if lay.modal.ClickOutside(x, y) {
		s.siteEditor.close()
		return s, nil
	}
	if confirm, cancel := lay.modal.HitButton(x, y); confirm {
		if s.siteEditor.adding {
			s.siteEditor.focus = 1
			s.siteEditor.nameInput.Blur()
			s.siteEditor.urlInput.Focus()
		}
		return s.handleSiteEditorKey(tea.KeyMsg{Type: tea.KeyEnter})
	} else if cancel {
		return s.handleSiteEditorKey(tea.KeyMsg{Type: tea.KeyEsc})
	}
	if keyMsg, ok := lay.modal.HitHint(x, y); ok {
		return s.handleSiteEditorKey(keyMsg)
	}
	if row, ok := lay.modal.BodyRowAt(x, y); ok {
		if s.siteEditor.adding {
			switch row {
			case lay.nameRow:
				s.siteEditor.focus = 0
				s.siteEditor.nameInput.Focus()
				s.siteEditor.urlInput.Blur()
			case lay.urlRow:
				s.siteEditor.focus = 1
				s.siteEditor.nameInput.Blur()
				s.siteEditor.urlInput.Focus()
			}
			return s, nil
		}
		itemRow := row - lay.listStart
		if itemRow >= 0 && itemRow < lay.listVisible {
			s.siteEditor.cursor = lay.listOffset + itemRow
		}
	}
	return s, nil
}

func (s State) scrollSiteEditor(up bool) State {
	if s.siteEditor.adding || len(s.siteEditor.items) == 0 {
		return s
	}
	if up {
		if s.siteEditor.cursor > 0 {
			s.siteEditor.cursor--
		}
	} else if s.siteEditor.cursor < len(s.siteEditor.items)-1 {
		s.siteEditor.cursor++
	}
	return s
}

func mergeCustomSiteTests(sites []model.SiteTestConfig, existing []model.SiteTest) []model.SiteTest {
	next := model.ResolveSiteTests(sites)
	byURL := make(map[string]model.SiteTest, len(existing))
	for _, item := range existing {
		byURL[item.URL] = item
	}
	for i := range next {
		if prev, ok := byURL[next[i].URL]; ok {
			next[i].Delay = prev.Delay
			next[i].Error = prev.Error
		}
	}
	return next
}
