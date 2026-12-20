package cli

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/cobra"
)

func newCoreExtraCommands(output *string) []*cobra.Command {
	// C12: core delete --version <ver>
	var delVersion string
	delCmd := &cobra.Command{
		Use:  "delete",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(*output)
			if err != nil {
				return wrapParameterError(err)
			}
			ver := strings.TrimSpace(delVersion)
			if ver == "" {
				return wrapParameterError(errors.New(i18n.T("cli.core.activate_requires_version")))
			}
			svc := service.NewCoreService()
			defer svc.Close()
			if err := svc.DeleteVersion(cmd.Context(), ver); err != nil {
				return wrapGeneralError(err)
			}
			if format == outputFormatJSON {
				return writeJSON(cmdOut(cmd), map[string]string{"action": "delete", "version": ver, "result": "ok"})
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.Tf("cli.core.delete_done", ver),
				outputField{"action", "delete"}, outputField{"version", ver})
		},
	}
	delCmd.Flags().StringVar(&delVersion, "version", "", "")

	// C13: core external
	var extAddr, extSecret string
	var extPort int
	extCmd := &cobra.Command{
		Use:  "external",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(*output)
			if err != nil {
				return wrapParameterError(err)
			}
			svc := service.NewCoreService()
			defer svc.Close()
			if strings.TrimSpace(extAddr) == "" {
				err = svc.UseExternal()
			} else {
				err = svc.ConnectExternal(extAddr, extSecret, extPort)
			}
			if err != nil {
				return wrapParameterError(err)
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.T("cli.core.external_done"),
				outputField{"mode", "external"}, outputField{"controller", strings.TrimSpace(extAddr)})
		},
	}
	extCmd.Flags().StringVar(&extAddr, "address", "", "")
	extCmd.Flags().StringVar(&extSecret, "secret", "", "")
	extCmd.Flags().IntVar(&extPort, "port", 7890, "")

	// C13: core basic
	basicCmd := &cobra.Command{
		Use:  "basic",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return coreActionResult(cmd, *output, "basic-config", func(ctx context.Context) (any, error) {
				svc := service.NewCoreService()
				defer svc.Close()
				res, err := svc.UseBasicConfig(ctx)
				if err != nil {
					return nil, err
				}
				return map[string]string{
					"action":  "basic-config",
					"stage":   "complete",
					"backup":  res.BackupName,
					"applied": strconv.FormatBool(res.CoreApplied),
					"result":  "ok",
				}, nil
			})
		},
	}

	return []*cobra.Command{delCmd, extCmd, basicCmd}
}
