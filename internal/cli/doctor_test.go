package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderDoctorJSON(t *testing.T) {
	report := service.DoctorReport{
		Status:   service.DoctorStatusFail,
		Healthy:  false,
		Failed:   1,
		Warnings: 1,
		Checks: []service.DoctorCheck{
			{Name: "external_controller", Status: service.DoctorStatusOK, Message: "valid", Target: "http://127.0.0.1:9090"},
			{Name: "secret", Status: service.DoctorStatusWarn, Message: "not configured"},
			{Name: "mihomo", Status: service.DoctorStatusFail, Message: "API request failed"},
		},
	}

	var out bytes.Buffer
	err := renderDoctorReport(&out, report, outputFormatJSON)
	require.NoError(t, err)

	var got map[string]interface{}
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	assert.Equal(t, "fail", got["status"])
	assert.Equal(t, false, got["healthy"])
	assert.Equal(t, float64(1), got["failed"])
	assert.Equal(t, float64(1), got["warnings"])
	assert.Contains(t, out.String(), `"name": "mihomo"`)
	assert.Contains(t, out.String(), `"status": "fail"`)
}

func TestRenderDoctorPlainAndTable(t *testing.T) {
	report := service.DoctorReport{
		Status:   service.DoctorStatusWarn,
		Healthy:  true,
		Failed:   0,
		Warnings: 1,
		Checks: []service.DoctorCheck{
			{Name: "external_controller", Status: service.DoctorStatusOK, Message: "valid", Target: "http://127.0.0.1:9090"},
			{Name: "secret", Status: service.DoctorStatusWarn, Message: "not configured"},
		},
	}

	i18n.Init()

	for _, tt := range []struct {
		name     string
		format   outputFormat
		contains []string
	}{
		{
			name:   "plain",
			format: outputFormatPlain,
			contains: []string{
				i18n.T("cli.doctor.label_health") + ": warn",
				"[OK] external_controller",
				"[WARN] secret",
				"not configured",
			},
		},
		{
			name:   "table",
			format: outputFormatTable,
			contains: []string{
				"CHECK",
				"STATUS",
				"external_controller",
				"WARN",
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			err := renderDoctorReport(&out, report, tt.format)
			require.NoError(t, err)
			output := out.String()
			for _, want := range tt.contains {
				assert.True(t, strings.Contains(output, want), "expected %q in %q", want, output)
			}
		})
	}
}

func TestDoctorErrorForReportUsesNetworkKindForFailedChecks(t *testing.T) {
	report := service.DoctorReport{
		Status:  service.DoctorStatusFail,
		Failed:  1,
		Healthy: false,
		Checks: []service.DoctorCheck{
			{Name: "mihomo", Status: service.DoctorStatusFail, Message: "connection refused"},
		},
	}

	err := doctorErrorForReport(report)

	require.Error(t, err)
	var cmdErr *commandError
	require.True(t, errors.As(err, &cmdErr))
	assert.Equal(t, commandErrorNetwork, cmdErr.kind)
}

type doctorFailingWriter struct {
	err error
}

func (w doctorFailingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestRenderDoctorReportReturnsWriterError(t *testing.T) {
	want := errors.New("output unavailable")
	for _, format := range []outputFormat{outputFormatPlain, outputFormatTable, outputFormatJSON} {
		t.Run(string(format), func(t *testing.T) {
			err := renderDoctorReport(doctorFailingWriter{err: want}, service.DoctorReport{}, format)
			require.ErrorIs(t, err, want)
		})
	}
}

func TestEnglishCLIOutputHasNoUntranslatedChinese(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")

	report := service.RunDoctorChecks(t.Context(), nil, config.MihomoEndpoint{ExternalController: "ftp://127.0.0.1:9090"})
	_, formatErr := parseOutputFormat("bad-format")
	require.Error(t, formatErr)
	var doctor bytes.Buffer
	require.NoError(t, renderDoctorReport(&doctor, report, outputFormatPlain))
	localizeCommands()
	t.Cleanup(func() {
		i18n.SetLanguageOverride("auto")
		localizeCommands()
	})
	for _, item := range []struct{ name, text string }{
		{"doctor", doctor.String()},
		{"config selector", initialSelectorModel().View()},
		{"unsupported output format", formatErr.Error()},
		{"test usage", testCmd.Use},
	} {
		assert.NotContains(t, item.text, "cli.", item.name)
		assert.False(t, strings.ContainsFunc(item.text, func(r rune) bool { return unicode.Is(unicode.Han, r) }), "%s contains untranslated text: %q", item.name, item.text)
	}
}
