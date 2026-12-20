package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/cobra"
)

var modeCmd = newModeCommand()

func newModeCommand() *cobra.Command {
	var output string
	var noDisconnect bool
	cmd := &cobra.Command{
		Use:  "mode [rule|global|direct]",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(fmt.Errorf("%s: %w", i18n.T("cli.mode.err_load_config"), err))
			}

			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}

			if len(args) == 0 {
				// Get configs
				configs, err := client.GetConfigs()
				if err != nil {
					return wrapNetworkError(fmt.Errorf("%s: %w", i18n.T("cli.mode.err_get"), err))
				}
				return writeFieldResult(cmd.OutOrStdout(), format, i18n.Tf("cli.mode.current", configs.Mode),
					outputField{"mode", configs.Mode})
			}

			// Set mode
			mode := strings.ToLower(args[0])
			if mode != "rule" && mode != "global" && mode != "direct" {
				return wrapParameterError(fmt.Errorf("%s", i18n.Tf("cli.mode.err_unknown", mode)))
			}

			err = client.UpdateConfig(model.UpdateConfigRequest{Mode: mode})
			if err != nil {
				return wrapNetworkError(fmt.Errorf("%s: %w", i18n.T("cli.mode.err_set"), err))
			}

			fields := []outputField{{"mode", mode}}
			if !noDisconnect && cfg.AutoDisconnect == "all" {
				if closed := service.CloseConnectionsForPolicy(client, "all", ""); closed > 0 {
					fields = append(fields, outputField{"closed", strconv.Itoa(closed)})
				}
			}

			return writeFieldResult(cmd.OutOrStdout(), format, i18n.Tf("cli.mode.switched", mode), fields...)
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "plain", "plain|table|json")
	cmd.Flags().BoolVar(&noDisconnect, "no-disconnect", false, "")
	return cmd
}
