package guide

import (
	"fmt"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
)

// Render 渲染引导弹窗 View
func (s State) Render(width, height int) string {
	if !s.Active {
		return ""
	}

	t := theme.Current()

	// 弹窗尺寸计算
	dialogWidth := width * 3 / 5
	if dialogWidth < 50 {
		dialogWidth = 50
	}
	if dialogWidth > width-4 {
		dialogWidth = max(1, width-4)
	}

	titleStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Primary).
		MarginBottom(1)

	subtitleStyle := lipgloss.NewStyle().
		Foreground(t.Muted).
		MarginBottom(1)

	labelStyle := lipgloss.NewStyle().
		Foreground(t.Secondary).
		Bold(true)

	valStyle := lipgloss.NewStyle().
		Foreground(t.Foreground)

	errStyle := lipgloss.NewStyle().
		Foreground(t.Danger).
		MarginTop(1).
		MarginBottom(1)

	var infoContent string
	if s.Endpoint != "" {
		infoContent += fmt.Sprintf("%s: %s\n", labelStyle.Render(i18n.T("guide.current_endpoint")), valStyle.Render(s.Endpoint))
	}
	if s.SecretMasked != "" {
		infoContent += fmt.Sprintf("%s: %s\n", labelStyle.Render(i18n.T("guide.current_secret")), valStyle.Render(s.SecretMasked))
	}

	var errContent string
	if s.ErrMessage != "" {
		errContent = errStyle.Render(fmt.Sprintf("⚠️ %s", s.ErrMessage))
	}

	// 按钮样式
	normalBtnStyle := lipgloss.NewStyle().
		Foreground(t.Muted)

	activeBtnStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Primary)

	labels := []string{"guide.btn_edit", "guide.btn_retry", "guide.btn_close", "core.action.doctor"}
	buttons := make([]string, len(labels))
	for i, label := range labels {
		text := i18n.T(label)
		if i == s.FocusedButton {
			buttons[i] = activeBtnStyle.Render("▸ " + text)
		} else {
			buttons[i] = normalBtnStyle.Render("  " + text)
		}
	}
	btnBar := lipgloss.JoinVertical(lipgloss.Left, buttons...)
	if dialogWidth >= 80 {
		btnBar = lipgloss.JoinHorizontal(lipgloss.Center, buttons[0], "   ", buttons[1], "   ", buttons[2], "   ", buttons[3])
	}

	body := lipgloss.JoinVertical(
		lipgloss.Left,
		titleStyle.Render(i18n.T("guide.title")),
		subtitleStyle.Render(i18n.T("guide.subtitle")),
		infoContent,
		errContent,
		"",
		btnBar,
	)

	dialogBox := lipgloss.NewStyle().
		Border(theme.Frame()).
		BorderForeground(t.Primary).
		Padding(1, 2).
		Width(dialogWidth).
		Render(body)

	return dialog.New(dialogBox, width, height).Clipped().View()
}
