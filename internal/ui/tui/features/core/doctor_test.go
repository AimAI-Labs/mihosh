package core

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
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
