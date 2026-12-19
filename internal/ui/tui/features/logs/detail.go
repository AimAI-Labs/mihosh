package logs

import (
	"fmt"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
)

// OverlayLogDetailPopup 将日志详情弹窗叠加在 base 页面之上
func OverlayLogDetailPopup(
	base string,
	log *model.LogEntry,
	parsed *ParsedLog,
	resolved *model.ResolvedIP,
	sourcePrivate bool,
	width, height, scroll int,
) string {
	return layoutLogDetailPopup(log, parsed, resolved, sourcePrivate, width, height, scroll, false, false).Dialog.Overlay(base, true)
}

func layoutLogDetailPopup(
	log *model.LogEntry,
	parsed *ParsedLog,
	resolved *model.ResolvedIP,
	sourcePrivate bool,
	width, height, scroll int,
	readOnly, remote bool,
) dialog.ModalLayout {
	panelW := dialog.PanelWidth(width, 96)
	innerW := max(20, panelW-4)

	labelStyle := common.TokyoCyanStyle()
	valStyle := common.TokyoTextStyle()
	mutedStyle := common.TokyoMutedStyle()

	var lines []string
	if parsed != nil && (parsed.Protocol != "" || parsed.DestHost != "" || parsed.MatchRule != "") {
		row := func(label, val string) {
			if strings.TrimSpace(val) == "" {
				return
			}
			lines = append(lines, common.TruncateDisplay(labelStyle.Render(label+": ")+valStyle.Render(val), innerW))
		}
		if parsed.Protocol != "" {
			row(i18n.T("logs.detail.protocol"), parsed.Protocol)
		}
		if parsed.SourceIP != "" {
			row(i18n.T("logs.detail.source_addr"), FormatEndpoint(parsed.SourceIP, parsed.SourcePort))
		}
		if resolved != nil && resolved.AppName != "" {
			val := resolved.AppName
			if resolved.AppDetail != "" {
				val += " (" + resolved.AppDetail + ")"
			}
			row(i18n.T("logs.detail.source"), val)
		} else if sourcePrivate {
			lines = append(lines, mutedStyle.Render(strings.TrimSpace(i18n.T("logs.detail.source_loading"))))
		}
		if parsed.DestHost != "" {
			row(i18n.T("logs.detail.dest"), FormatEndpoint(parsed.DestHost, parsed.DestPort))
		}
		if parsed.MatchRule != "" {
			row(i18n.T("logs.detail.rule"), parsed.MatchRule)
		}
		if parsed.ProxyChain != "" {
			row(i18n.T("logs.detail.chain"), parsed.ProxyChain)
		}
		lines = append(lines, "")
	}

	if log != nil {
		levelColor := logLevelColors()[log.Type]
		if levelColor == "" {
			levelColor = common.TokyoMuted()
		}
		meta := fmt.Sprintf("%s  %s",
			common.DimStyle().Render(log.Timestamp.Format("2006-01-02 15:04:05")),
			lipgloss.NewStyle().Foreground(levelColor).Bold(true).Render(strings.ToUpper(log.Type)),
		)
		lines = append(lines, meta)
		lines = append(lines, labelStyle.Render(i18n.T("logs.detail.raw")))
		wrapped := lipgloss.NewStyle().Foreground(common.TokyoMuted()).Width(innerW).Render(log.Payload)
		lines = append(lines, strings.Split(wrapped, "\n")...)
	}

	maxBodyH := max(6, height-9)
	totalLines := len(lines)
	if scroll > totalLines-maxBodyH {
		scroll = totalLines - maxBodyH
	}
	if scroll < 0 {
		scroll = 0
	}
	endIdx := min(totalLines, scroll+maxBodyH)

	var body []string
	if scroll > 0 {
		body = append(body, common.DimStyle().Render(i18n.Tf("logs.detail.more_above", scroll)))
	}
	if totalLines > 0 {
		body = append(body, lines[scroll:endIdx]...)
	}
	if endIdx < totalLines {
		body = append(body, common.DimStyle().Render(i18n.Tf("logs.detail.more_below", totalLines-endIdx)))
	}

	hints := []common.InlineHelpHint{
		{Key: "↑↓", Desc: i18n.T("help.logs_detail.scroll")},
	}
	if parsed != nil && parsed.DestHost != "" && !readOnly && !remote {
		hints = append(hints, common.InlineHelpHint{Key: "a", Desc: i18n.T("logs.hint_quick_rule"), Tone: common.InlineHelpToneSuccess})
	}
	if parsed != nil && parsed.RuleType != "" {
		hints = append(hints, common.InlineHelpHint{Key: "r", Desc: i18n.T("logs.hint_jump_rule"), Tone: common.InlineHelpToneInfo})
	}
	if parsed != nil && len(parsed.Chains) > 0 {
		hints = append(hints, common.InlineHelpHint{Key: "g", Desc: i18n.T("logs.hint_jump_group"), Tone: common.InlineHelpToneInfo})
	}
	hints = append(hints,
		common.InlineHelpHint{Key: "c", Desc: i18n.T("logs.detail.hint_copy")},
		common.InlineHelpHint{Key: "Esc", Desc: i18n.T("help.logs_detail.close"), Tone: common.InlineHelpToneWarning},
	)

	return dialog.Modal(dialog.ModalSpec{
		Title:         i18n.T("logs.detail.title"),
		Body:          body,
		FooterHints:   hints,
		MaxWidth:      96,
		Width:         width,
		Height:        height,
		ReserveBottom: 1,
	})
}
