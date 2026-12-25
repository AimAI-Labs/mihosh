package tui

import (
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/notice"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type noticeDetailView struct {
	modal     dialog.ModalLayout
	maxScroll int
	pageStep  int
}

func (m Model) activeNoticeDetail() notice.DetailItem {
	if m.notice.Detail.Body != "" || m.notice.Detail.Summary != "" {
		return m.notice.Detail
	}
	summary := m.notice.Message.Text
	body := m.notice.Message.Detail
	if body == "" {
		body = summary
		summary = ""
	}
	return notice.DetailItem{
		Time:    m.notice.PublishedAt,
		Level:   m.notice.Message.Level,
		Summary: summary,
		Body:    body,
	}
}

func (m Model) layoutNoticeDetail() noticeDetailView {
	return layoutNoticeDetailModal(m.activeNoticeDetail(), m.width, m.height)
}

func layoutNoticeDetailModal(item notice.DetailItem, width, height int) noticeDetailView {
	const maxW = 80
	panelW := dialog.PanelWidth(width, maxW)
	innerW := max(1, panelW-4)

	palette := theme.Current()
	levelColor := notice.LevelColor(item.Level)
	title := i18n.T("status.notice.detail_title")
	levelLabel := i18n.T("status.notice.level.info")
	switch item.Level {
	case messages.NoticeError:
		title = i18n.T("status.err.detail")
		levelLabel = i18n.T("status.notice.level.error")
	case messages.NoticeWarning:
		levelLabel = i18n.T("status.notice.level.warning")
	case messages.NoticeSuccess:
		levelLabel = i18n.T("status.notice.level.success")
	}

	levelStyle := lipgloss.NewStyle().Foreground(theme.Resolve(levelColor)).Bold(true)
	meta := levelStyle.Render("● " + levelLabel)
	if !item.Time.IsZero() {
		meta += "  " + common.DimStyle().Render(item.Time.Local().Format("2006-01-02 15:04:05"))
	}
	var lines []string
	if item.Copied {
		copiedBadge := lipgloss.NewStyle().Foreground(theme.Resolve(palette.Success)).Render("✓ " + i18n.T("status.notice.copied"))
		if lipgloss.Width(meta+"  "+copiedBadge) <= innerW {
			meta += "  " + copiedBadge
			lines = append(lines, meta)
		} else {
			lines = append(lines, ansi.Truncate(meta, innerW, "…"), ansi.Truncate(copiedBadge, innerW, "…"))
		}
	} else {
		lines = append(lines, ansi.Truncate(meta, innerW, "…"))
	}
	lines = append(lines, dialog.Divider(innerW))

	if item.Summary != "" && item.Summary != item.Body {
		for _, paragraph := range strings.Split(item.Summary, "\n") {
			wrapped := ansi.Wrap(paragraph, innerW, "")
			for _, line := range strings.Split(wrapped, "\n") {
				lines = append(lines, levelStyle.Render(line))
			}
		}
		lines = append(lines, "")
	}

	bodyText := item.Body
	if bodyText == "" {
		bodyText = item.Summary
	}
	textStyle := common.TokyoTextStyle()
	for _, paragraph := range strings.Split(bodyText, "\n") {
		wrapped := ansi.Wrap(paragraph, innerW, "")
		for _, line := range strings.Split(wrapped, "\n") {
			lines = append(lines, textStyle.Render(line))
		}
	}

	maxBodyH := max(2, min(height*60/100, height-8))
	var body []string
	maxScroll := 0
	pageStep := max(1, maxBodyH)
	if len(lines) <= maxBodyH {
		body = lines
	} else {
		viewH := maxBodyH
		if maxBodyH >= 3 {
			viewH = maxBodyH - 1
		}
		maxScroll = max(0, len(lines)-viewH)
		scroll := max(0, min(item.Scroll, maxScroll))
		end := min(len(lines), scroll+viewH)
		body = append([]string(nil), lines[scroll:end]...)
		if maxBodyH >= 3 {
			body = append(body, common.DimStyle().Render(i18n.Tf("status.notice.scroll_pos", scroll+1, end, len(lines))))
		}
		pageStep = max(1, viewH)
	}

	var hints []common.InlineHelpHint
	if maxScroll > 0 {
		hints = append(hints, common.InlineHelpHint{Key: "↑↓", Desc: i18n.T("help.logs_detail.scroll")})
	}
	if common.ClipboardAvailable() {
		hints = append(hints, common.InlineHelpHint{Key: "c", Desc: i18n.T("logs.detail.hint_copy")})
	}
	hints = append(hints, common.InlineHelpHint{Key: "Esc", Desc: i18n.T("help.logs_detail.close"), Tone: common.InlineHelpToneWarning})

	modal := dialog.Modal(dialog.ModalSpec{
		Title:       title,
		Body:        body,
		FooterHints: hints,
		MaxWidth:    maxW,
		Width:       width,
		Height:      height,
		BorderColor: levelColor,
		TitleColor:  levelColor,
	})
	return noticeDetailView{modal: modal, maxScroll: maxScroll, pageStep: pageStep}
}

// overlayErrorPopup renders an error detail modal centered above base.
func overlayErrorPopup(base string, width, height int, errText string) string {
	return layoutNoticeDetailModal(notice.DetailItem{
		Level: messages.NoticeError,
		Body:  errText,
	}, width, height).modal.Overlay(base)
}

func (m Model) handleNoticeDetailKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	lay := m.layoutNoticeDetail()
	switch msg.String() {
	case "esc", "enter", "q":
		m.notice.CloseDetails()
		return m, nil
	case "up", "k":
		m.notice.ScrollDetails(-1, lay.maxScroll)
		return m, nil
	case "down", "j":
		m.notice.ScrollDetails(1, lay.maxScroll)
		return m, nil
	case "pgup":
		m.notice.ScrollDetails(-lay.pageStep, lay.maxScroll)
		return m, nil
	case "pgdown":
		m.notice.ScrollDetails(lay.pageStep, lay.maxScroll)
		return m, nil
	case "c":
		if common.WriteClipboard(m.activeNoticeDetail().CopyText()) {
			m.notice.MarkDetailCopied()
		}
		return m, nil
	}
	if key.Matches(msg, common.Keys.Quit) {
		m.onAppQuit()
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) handleNoticeDetailMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	lay := m.layoutNoticeDetail()
	switch {
	case isMouseWheelUp(msg):
		m.notice.ScrollDetails(-1, lay.maxScroll)
	case isMouseWheelDown(msg):
		m.notice.ScrollDetails(1, lay.maxScroll)
	case isMouseLeftPress(msg):
		if lay.modal.ClickOutside(msg.X, msg.Y) {
			m.notice.CloseDetails()
			return m, nil
		}
		if keyMsg, ok := lay.modal.HitHint(msg.X, msg.Y); ok {
			return m.handleNoticeDetailKey(keyMsg)
		}
	}
	return m, nil
}
