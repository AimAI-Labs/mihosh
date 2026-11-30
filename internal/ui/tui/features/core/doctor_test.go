package core

import (
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDoctorModalShowsTargetAndRejectsStaleResults(t *testing.T) {
	i18n.Init()
	svc := service.NewCoreService()
	t.Cleanup(svc.Close)
	state := State{svc: svc, viewWidth: 54, viewHeight: 26}
	state, cmd := state.choose("doctor")
	require.NotNil(t, cmd)
	assert.True(t, state.InputCapture().Active)
	assert.Contains(t, state.Render(54, 26), service.DoctorProbeURL)

	report := service.DoctorReport{Checks: []service.DoctorCheck{{
		Name: "mihomo_api", Status: service.DoctorStatusFail,
		Message: i18n.T("doctor.auth_failed"), Hint: i18n.T("doctor.hint.auth"),
		Target: "http://user:password@controller.example/?token=private",
	}}}
	state, _ = state.Update(messages.CoreDoctorResultMsg{Generation: state.doctor.generation - 1, Report: report})
	assert.Empty(t, state.doctor.report.Checks)
	state, _ = state.Update(messages.CoreDoctorResultMsg{Generation: state.doctor.generation, Report: report})
	assert.Contains(t, state.Render(72, 26), i18n.T("doctor.auth_failed"))
	state, _ = state.Update(coreKey("3"))
	assert.True(t, state.doctor.open)
	assert.Zero(t, state.tab)
	assert.NotContains(t, doctorReportText(state.doctor.report), "token=private")
	assert.NotContains(t, doctorReportText(state.doctor.report), "password")

	popup, row := state.doctor.layout(54, 26)
	left, top, _, _ := popup.Bounds()
	state, cmd = state.clickDoctor(messages.PageMouseClickMsg{X: left + 1, Y: top + row, Width: 54, Height: 26})
	require.NotNil(t, cmd)
	assert.True(t, state.doctor.running)
	state, _ = state.doctorKey("esc")
	assert.False(t, state.InputCapture().Active)
}

func TestDoctorModalRendersGlobalDialogAndAlignedTable(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	report := service.DoctorReport{
		Checks: []service.DoctorCheck{
			{
				Name:    "mihosh_config",
				Status:  service.DoctorStatusOK,
				Message: "ok-config-msg",
				Target:  "/secret/path/config.yaml",
			},
			{
				Name:    "secret",
				Status:  service.DoctorStatusWarn,
				Message: "warn-secret-msg",
			},
			{
				Name:    "proxy_http",
				Status:  service.DoctorStatusFail,
				Message: "fail-http-msg",
				Hint:    "check-route-hint",
			},
		},
	}

	for _, lang := range []string{"zh-CN", "en-US"} {
		t.Run(lang, func(t *testing.T) {
			i18n.SetLanguageOverride(lang)
			d := doctorState{open: true, report: report}
			popup, _ := d.layout(84, 24)
			plain := ansi.Strip(popup.View())
			lines := strings.Split(strings.TrimSpace(plain), "\n")
			require.NotEmpty(t, lines)
			assert.Contains(t, lines[0], "╭─ "+i18n.T("core.action.doctor")+" ")

			findRow := func(token string) string {
				for _, line := range lines {
					if strings.Contains(line, token) {
						return line
					}
				}
				t.Fatalf("missing row containing %q in:\n%s", token, plain)
				return ""
			}

			okRow := findRow("ok-config-msg")
			warnRow := findRow("warn-secret-msg")
			failRow := findRow("fail-http-msg")
			hintRow := findRow("check-route-hint")

			statusOffset := func(row, glyph string) int {
				idx := strings.Index(row, glyph)
				require.NotEqual(t, -1, idx, row)
				return lipgloss.Width(row[:idx])
			}
			msgOffset := func(row, msg string) int {
				idx := strings.Index(row, msg)
				require.NotEqual(t, -1, idx, row)
				return lipgloss.Width(row[:idx])
			}

			okStatusCol := statusOffset(okRow, "✓ ")
			assert.Equal(t, okStatusCol, statusOffset(warnRow, "! "))
			assert.Equal(t, okStatusCol, statusOffset(failRow, "✗ "))

			okMsgCol := msgOffset(okRow, "ok-config-msg")
			assert.Equal(t, okMsgCol, msgOffset(warnRow, "warn-secret-msg"))
			assert.Equal(t, okMsgCol, msgOffset(failRow, "fail-http-msg"))
			assert.Equal(t, okMsgCol, msgOffset(hintRow, "↳ check-route-hint"))

			narrowPopup, _ := d.layout(30, 20)
			narrowOut := ansi.Strip(narrowPopup.View())
			assert.Contains(t, narrowOut, "fail-http-msg")
			for _, row := range strings.Split(narrowOut, "\n") {
				assert.LessOrEqual(t, lipgloss.Width(row), 30)
			}

			clippedText := doctorReportText(report)
			assert.NotContains(t, clippedText, "/secret/path/config.yaml")
			assert.Contains(t, clippedText, "↳ check-route-hint")
		})
	}
}
