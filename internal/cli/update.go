package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/cobra"
)

func newUpdateCommand() *cobra.Command {
	return newUpdateCommandWithService(service.NewUpdateService)
}

func newUpdateCommandWithService(svcFactory func() *service.UpdateService) *cobra.Command {
	var (
		checkOnly bool
		output    string
	)
	cmd := &cobra.Command{
		Use:           "update",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args: func(cmd *cobra.Command, args []string) error {
			return wrapParameterError(cobra.NoArgs(cmd, args))
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			svc := svcFactory()
			ctx, cancel := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer cancel()

			if format == outputFormatPlain {
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), i18n.T("update.checking"))
			}

			opts := service.UpdateOptions{
				CheckOnly:            checkOnly,
				AllowSudo:            true,
				AllowInteractiveSudo: format != outputFormatJSON && isTerminalInput(cmd.InOrStdin()),
				StreamCommandOutput:  format == outputFormatPlain,
				Stdin:                cmd.InOrStdin(),
				Stdout:               cmd.OutOrStdout(),
				Stderr:               cmd.ErrOrStderr(),
			}
			if format == outputFormatPlain {
				opts.OnProgress = func(stage, detail string) {
					switch stage {
					case "brew":
						_, _ = fmt.Fprintln(cmd.ErrOrStderr(), i18n.Tf("cli.update.progress_brew", detail))
					case "download":
						_, _ = fmt.Fprintln(cmd.ErrOrStderr(), i18n.Tf("cli.update.progress_download", detail))
					}
				}
			}

			res, err := svc.Update(ctx, opts)
			if err != nil {
				if isUpdateNetworkError(err) {
					return wrapNetworkError(err)
				}
				return wrapGeneralError(err)
			}
			return writeUpdateResult(cmd.OutOrStdout(), format, res)
		},
	}

	cmd.Flags().BoolVar(&checkOnly, "check", false, "check for updates without installing")
	cmd.Flags().StringVarP(&output, "output", "o", "plain", "plain|table|json")
	return cmd
}

func isUpdateNetworkError(err error) bool {
	if isLikelyNetworkError(err) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"request failed",
		"download failed",
		"unexpected status code",
		"network request failed",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func writeUpdateResult(out io.Writer, format outputFormat, res service.UpdateResult) error {
	switch format {
	case outputFormatJSON:
		return writeJSON(out, res)
	case outputFormatTable:
		return writeUpdateTable(out, res)
	default:
		_, err := fmt.Fprintln(out, service.FormatUpdateSummary(res))
		return err
	}
}

func writeUpdateTable(out io.Writer, res service.UpdateResult) error {
	w := newTabWriter(out)
	if _, err := fmt.Fprintf(w, "%s\t%s\n", i18n.T("cli.update.col_field"), i18n.T("cli.update.col_value")); err != nil {
		return err
	}
	statusLabel := res.Status
	if key := "cli.update.status_" + res.Status; res.Status != "" && i18n.T(key) != key {
		statusLabel = i18n.T(key)
	}
	methodLabel := string(res.Method)
	if key := "cli.update.method_" + string(res.Method); res.Method != "" && i18n.T(key) != key {
		methodLabel = i18n.T(key)
	}
	rows := [][2]string{
		{i18n.T("cli.update.field_status"), statusLabel},
		{i18n.T("cli.update.field_method"), methodLabel},
		{i18n.T("cli.update.field_current"), res.CurrentVersion},
	}
	if res.LatestVersion != "" {
		rows = append(rows, [2]string{i18n.T("cli.update.field_latest"), res.LatestVersion})
	}
	if res.ExecutablePath != "" {
		rows = append(rows, [2]string{i18n.T("cli.update.field_executable"), res.ExecutablePath})
	}
	if res.Command != "" {
		rows = append(rows, [2]string{i18n.T("cli.update.field_command"), res.Command})
	}
	if res.ReleaseURL != "" {
		rows = append(rows, [2]string{i18n.T("cli.update.field_release"), res.ReleaseURL})
	}
	if res.ServiceBinary != "" {
		rows = append(rows, [2]string{i18n.T("cli.update.field_service_binary"), res.ServiceBinary})
	}
	if res.UsedSudo {
		rows = append(rows, [2]string{i18n.T("cli.update.field_sudo"), "true"})
	}
	for _, warning := range res.Warnings {
		rows = append(rows, [2]string{i18n.T("cli.update.field_warning"), warning})
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(w, "%s\t%s\n", row[0], row[1]); err != nil {
			return err
		}
	}
	return w.Flush()
}
