package cli

import (
	"errors"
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

	return []*cobra.Command{delCmd}
}
