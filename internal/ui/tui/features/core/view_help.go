package core

import (
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/x/ansi"
	"runtime"
)

func (s State) ReleaseHelpDetails() (platform, asset string) {
	platform = runtime.GOOS + "/" + runtime.GOARCH
	if r, ok := s.selectedRelease(); ok && len(r.Assets) > 0 {
		asset = r.Assets[0].Name
	}
	return platform, asset
}

func (s State) ReleaseHelpNotes() []string {
	var notes []string
	if r, ok := s.selectedRelease(); ok {
		notes = append(notes, r.Version()+" · "+s.releaseBadge(r), releaseInfo(r))
	}
	return append(notes, s.releaseCaption())
}

func (s State) inlineHelpHints() []common.InlineHelpHint {
	if s.doctor.open {
		return []common.InlineHelpHint{{Key: "↑↓", Desc: i18n.T("core.inline.scroll")}, {Key: "Esc", Desc: i18n.T("core.inline.cancel")}}
	}
	if s.tab == 4 && !s.Editing && !s.busy() && s.task == "" && s.Err == nil {
		if s.serviceFocus && s.hasServiceCard() {
			hints := []common.InlineHelpHint{
				{Key: "↑↓", Desc: i18n.T("core.inline.scroll")},
				{Key: "←→", Desc: i18n.T("core.inline.select")},
				{Key: "Enter", Desc: i18n.T("core.inline.run")},
				{Key: "Tab/Esc", Desc: i18n.T("core.tab.mihomo"), Action: "tab"},
			}
			return append(hints, common.InlineHelpHint{Key: "?", Desc: i18n.T("core.inline.help")})
		}
		hints := s.editor.InlineHelpHints()
		if s.hasServiceCard() && !s.editor.IsEditing() {
			svcHint := common.InlineHelpHint{Key: "Tab", Desc: i18n.T("core.inline.service")}
			if len(hints) > 0 {
				last := hints[len(hints)-1]
				return append(hints[:len(hints)-1], svcHint, last)
			}
		}
		return hints
	}
	hints := []common.InlineHelpHint{
		{Key: "↑↓", Desc: i18n.T("core.inline.select")},
		{Key: "←→", Desc: i18n.T("core.inline.sections")},
		{Key: "Enter", Desc: i18n.T("core.inline.run")},
	}
	if s.isAdvancedPage() && !s.Editing && !s.busy() {
		items := s.actions()
		action := items[min(s.selected, len(items)-1)].action
		if _, isSwitch := s.switchValue(action); isSwitch && s.switchUnavailable(action) == "" {
			hints = append(hints, common.InlineHelpHint{Key: "Space", Desc: i18n.T("core.inline.toggle")})
		}
	}
	if s.isDownloadsPage() {
		primary := i18n.T("core.inline.download")
		if s.tab == 3 {
			primary = i18n.T("core.geo.update")
		}
		hints[2].Desc = primary
		hints = append(hints, common.InlineHelpHint{Key: "z", Desc: i18n.T("core.action.restart")})
		if s.tab == 1 {
			hints = append(hints, common.InlineHelpHint{Key: "a", Desc: i18n.T("core.inline.activate")}, common.InlineHelpHint{Key: "4", Desc: i18n.T("core.tab.geo")})
		} else {
			hints = append(hints, common.InlineHelpHint{Key: "2", Desc: i18n.T("core.tab.versions")})
		}
	}
	if s.Editing {
		switch {
		case s.form == "details":
			return []common.InlineHelpHint{
				{Key: "↑↓", Desc: i18n.T("core.inline.scroll")},
				{Key: "Esc", Desc: i18n.T("core.inline.cancel")},
			}
		case s.form == "delete-picker" || s.form == "download-route":
			return []common.InlineHelpHint{
				{Key: "↑↓", Desc: i18n.T("core.inline.select")},
				{Key: "Enter", Desc: i18n.T("core.inline.run")},
				{Key: "Esc", Desc: i18n.T("core.inline.cancel")},
			}
		case isChoiceForm(s.form):
			if s.operationBusy(s.form) {
				return []common.InlineHelpHint{
					{Key: "…", Desc: i18n.T("core.inline.wait")},
					{Key: "Esc", Desc: i18n.T("core.inline.cancel")},
				}
			}
			return []common.InlineHelpHint{
				{Key: "Enter", Desc: i18n.T("core.inline.run"), Tone: choiceHintTone(s.form)},
				{Key: "Esc", Desc: i18n.T("core.inline.cancel")},
			}
		default:
			if s.busy() && s.form != "network" {
				return []common.InlineHelpHint{
					{Key: "…", Desc: i18n.T("core.inline.wait")},
					{Key: "Esc", Desc: i18n.T("core.inline.cancel")},
				}
			}
			var formHints []common.InlineHelpHint
			if len(s.fields) > 1 {
				formHints = append(formHints, common.InlineHelpHint{Key: "Tab", Desc: i18n.T("core.inline.field")})
			}
			if s.form == "network" && s.focus == acceleratorField {
				formHints = append(formHints,
					common.InlineHelpHint{Key: "↑↓", Desc: i18n.T("core.inline.select")},
					common.InlineHelpHint{Key: "Ctrl+T", Desc: i18n.T("core.accelerator_probe")},
				)
			}
			return append(formHints,
				common.InlineHelpHint{Key: "Enter", Desc: i18n.T("core.inline.save"), Tone: common.InlineHelpToneSuccess},
				common.InlineHelpHint{Key: "Esc", Desc: i18n.T("core.inline.cancel")},
			)
		}
	}
	help := common.InlineHelpHint{Key: "?", Desc: i18n.T("core.inline.help")}
	if s.busy() {
		if !s.isDownloadsPage() || !s.activeDownload().downloading() {
			hints = hints[:2]
		}
		help = s.cancelHint()
	} else if s.task != "" || s.Err != nil {
		hints = hints[:2]
		help = common.InlineHelpHint{Key: "Enter/Esc", Desc: i18n.T("core.inline.dismiss")}
	}
	return append(hints, help)
}

func choiceHintTone(form string) common.InlineHelpTone {
	switch form {
	case "stop", "delete-version":
		return common.InlineHelpToneDanger
	case "restart", "recover":
		return common.InlineHelpToneWarning
	default:
		return common.InlineHelpTonePrimary
	}
}

func (s State) inlineHelp(width int) string {
	width = max(1, width-1)
	hints := common.FitInlineHints(s.inlineHelpHints(), width)
	return ansi.Truncate(common.FormatInlineHintRow(hints), width, "")
}
