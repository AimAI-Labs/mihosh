package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
)

var (
	doctorOutput string
	doctorProbe  bool
)

var doctorCmd = &cobra.Command{
	Use:  "doctor [--output json|table|plain]",
	Args: cobra.NoArgs,
	Example: `  mihosh doctor
  mihosh doctor --probe
  mihosh doctor --output table
  mihosh doctor --output json`,
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := parseOutputFormat(doctorOutput)
		if err != nil {
			return wrapParameterError(err)
		}

		cfg, err := config.Load()
		if err != nil {
			if errors.Is(err, config.ErrConfigNotFound) {
				// 使用默认配置（Timeout 为毫秒，不可硬编码为 5）以便能继续测试
				defaults := config.DefaultConfig
				cfg = &defaults
			} else {
				return wrapConfigError(fmt.Errorf("%s: %w", i18n.T("cli.doctor.err_load_config"), err))
			}
		}

		// 连接信息由 mihomo 配置文件或 -c 控制器解析
		endpoint, err := resolveCommandEndpoint(cfg, nil)
		if err != nil {
			return err
		}
		coreSvc := service.NewCoreService()
		defer coreSvc.Close()
		remote := strings.TrimSpace(controllerFlag) != ""
		report := coreSvc.DiagnoseEndpoint(cmd.Context(), cfg, endpoint, remote, doctorProbe)
		if err := renderDoctorReport(cmdOut(cmd), report, format); err != nil {
			return fmt.Errorf("%s: %w", i18n.T("cli.doctor.err_render"), err)
		}
		return doctorErrorForReport(report)
	},
}

func init() {
	doctorCmd.Flags().StringVarP(&doctorOutput, "output", "o", string(outputFormatPlain), "")
	doctorCmd.Flags().BoolVar(&doctorProbe, "probe", false, "")
}

func renderDoctorReport(w io.Writer, report service.DoctorReport, format outputFormat) error {
	switch format {
	case outputFormatJSON:
		return writeJSON(w, report)
	case outputFormatTable:
		return renderDoctorTable(w, report)
	case outputFormatPlain:
		return renderDoctorPlain(w, report)
	default:
		return fmt.Errorf("%s", i18n.Tf("cli.doctor.unsupported_format", format))
	}
}

func renderDoctorPlain(w io.Writer, report service.DoctorReport) error {
	if _, err := fmt.Fprintf(w, "%s: %s\n", i18n.T("cli.doctor.label_health"), report.Status); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, i18n.Tf("cli.doctor.label_fail_warn", report.Failed, report.Warnings)); err != nil {
		return err
	}
	for _, check := range report.Checks {
		targetStr := ""
		if check.Target != "" && check.Target != "-" {
			targetStr = fmt.Sprintf(" (%s)", check.Target)
		}
		if _, err := fmt.Fprintf(w, "[%s] %s%s: %s\n", strings.ToUpper(string(check.Status)), check.Name, targetStr, check.Message); err != nil {
			return err
		}
		if check.Hint != "" {
			if _, err := fmt.Fprintf(w, "      %s: %s\n", i18n.T("cli.doctor.label_hint"), check.Hint); err != nil {
				return err
			}
		}
	}
	return nil
}

func renderDoctorTable(w io.Writer, report service.DoctorReport) error {
	rows := make([][]string, 0, len(report.Checks)+1)
	rows = append(rows, []string{"CHECK", "STATUS", "TARGET", "MESSAGE", "HINT"})
	for _, check := range report.Checks {
		target := check.Target
		if target == "" {
			target = "-"
		}
		rows = append(rows, []string{
			check.Name,
			strings.ToUpper(string(check.Status)),
			target,
			check.Message,
			check.Hint,
		})
	}
	var widths [5]int
	for _, row := range rows {
		for col, cell := range row {
			if w := ansi.StringWidth(cell); w > widths[col] {
				widths[col] = w
			}
		}
	}
	var b strings.Builder
	for _, row := range rows {
		b.Reset()
		for col, cell := range row {
			if col > 0 {
				b.WriteString("  ")
			}
			b.WriteString(cell)
			if col < len(row)-1 {
				if pad := widths[col] - ansi.StringWidth(cell); pad > 0 {
					b.WriteString(strings.Repeat(" ", pad))
				}
			}
		}
		if _, err := fmt.Fprintln(w, strings.TrimRight(b.String(), " ")); err != nil {
			return err
		}
	}
	return nil
}

func doctorErrorForReport(report service.DoctorReport) error {
	if report.Failed == 0 {
		return nil
	}
	return wrapNetworkError(fmt.Errorf("%s", i18n.Tf("cli.doctor.err_health_fail", report.Failed)))
}
