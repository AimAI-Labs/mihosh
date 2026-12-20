package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/cobra"
)

var selectCmd = newSelectCommand()

func newSelectCommand() *cobra.Command {
	var output string
	var unfix bool
	var noDisconnect bool
	cmd := &cobra.Command{
		Use: "select <group> <proxy> | select --unfix <group>",
		Example: `  mihosh select Proxy "HK 01"
  mihosh select Auto SG-BGP
  mihosh select --unfix Auto`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			if unfix {
				if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
					return wrapParameterError(fmt.Errorf("%s", i18n.T("cli.select.err_unfix_args")))
				}
			} else if len(args) != 2 {
				return wrapParameterError(fmt.Errorf("%s", i18n.T("cli.select.err_select_args")))
			}
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(fmt.Errorf("%s: %w", i18n.T("cli.select.err_load_config"), err))
			}

			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			proxySvc := service.NewProxyService(client, cfg.TestURL, cfg.Timeout)
			disconnectPolicy := cfg.AutoDisconnect
			if noDisconnect {
				disconnectPolicy = ""
			}

			if unfix {
				if err := proxySvc.UnfixProxy(args[0]); err != nil {
					return wrapNetworkError(fmt.Errorf("%s: %w", i18n.T("cli.select.err_unfix"), err))
				}
				closed := service.CloseConnectionsForPolicy(client, disconnectPolicy, args[0])
				fields := []outputField{{"group", args[0]}, {"unfixed", "true"}}
				if closed > 0 {
					fields = append(fields, outputField{"closed", strconv.Itoa(closed)})
				}
				return writeFieldResult(cmd.OutOrStdout(), format, i18n.Tf("cli.select.unfix_success", args[0]), fields...)
			}

			if err := proxySvc.SelectProxy(args[0], args[1]); err != nil {
				return wrapNetworkError(fmt.Errorf("%s: %w", i18n.T("cli.select.err_select"), err))
			}
			closed := service.CloseConnectionsForPolicy(client, disconnectPolicy, args[0])
			fields := []outputField{{"group", args[0]}, {"proxy", args[1]}}
			if closed > 0 {
				fields = append(fields, outputField{"closed", strconv.Itoa(closed)})
			}
			return writeFieldResult(cmd.OutOrStdout(), format, i18n.Tf("cli.select.success", args[0], args[1]), fields...)
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "plain", "plain|table|json")
	cmd.Flags().BoolVar(&unfix, "unfix", false, "")
	cmd.Flags().BoolVar(&noDisconnect, "no-disconnect", false, "")
	return cmd
}
