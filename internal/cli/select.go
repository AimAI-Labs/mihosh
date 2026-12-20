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

var selectCmd = newSelectCommand()

func newSelectCommand() *cobra.Command {
	var output string
	var unfix bool
	var fastest bool
	var retest bool
	var noDisconnect bool
	cmd := &cobra.Command{
		Use: "select <group> <proxy> | select --unfix <group> | select --fastest <group>",
		Example: `  mihosh select Proxy "HK 01"
  mihosh select Auto SG-BGP
  mihosh select --unfix Auto
  mihosh select --fastest Proxy`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			if unfix && fastest {
				return wrapParameterError(fmt.Errorf("%s", i18n.T("cli.select.err_mode_conflict")))
			}
			if unfix {
				if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
					return wrapParameterError(fmt.Errorf("%s", i18n.T("cli.select.err_unfix_args")))
				}
			} else if fastest {
				if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
					return wrapParameterError(fmt.Errorf("%s", i18n.T("cli.select.err_fastest_args")))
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
			effectiveTestURL := cfg.TestURL
			if len(args) > 0 && cfg.GroupTestURLs != nil {
				if custom := strings.TrimSpace(cfg.GroupTestURLs[args[0]]); custom != "" {
					effectiveTestURL = custom
				}
			}
			proxySvc := service.NewProxyService(client, effectiveTestURL, cfg.Timeout)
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

			if fastest {
				groupName := args[0]
				if retest {
					_ = proxySvc.TestGroupDelay(groupName)
				}
				proxies, err := proxySvc.GetProxies()
				if err != nil {
					return wrapNetworkError(fmt.Errorf("%s: %w", i18n.T("cli.select.err_fastest"), err))
				}
				bestNode, bestDelay := pickFastestGroupNode(proxies, groupName)
				if bestNode == "" && !retest {
					if err := proxySvc.TestGroupDelay(groupName); err == nil {
						if refreshed, rErr := proxySvc.GetProxies(); rErr == nil {
							bestNode, bestDelay = pickFastestGroupNode(refreshed, groupName)
						}
					}
				}
				if bestNode == "" {
					return wrapNetworkError(fmt.Errorf("%s", i18n.Tf("cli.select.err_no_fastest", groupName)))
				}
				if err := proxySvc.SelectProxy(groupName, bestNode); err != nil {
					return wrapNetworkError(fmt.Errorf("%s: %w", i18n.T("cli.select.err_select"), err))
				}
				closed := service.CloseConnectionsForPolicy(client, disconnectPolicy, groupName)
				fields := []outputField{{"group", groupName}, {"proxy", bestNode}, {"delay", strconv.Itoa(bestDelay)}}
				if closed > 0 {
					fields = append(fields, outputField{"closed", strconv.Itoa(closed)})
				}
				return writeFieldResult(cmd.OutOrStdout(), format, i18n.Tf("cli.select.fastest_success", groupName, bestNode, bestDelay), fields...)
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
	cmd.Flags().BoolVar(&fastest, "fastest", false, "")
	cmd.Flags().BoolVar(&retest, "retest", false, "")
	cmd.Flags().BoolVar(&noDisconnect, "no-disconnect", false, "")
	return cmd
}

func pickFastestGroupNode(proxies map[string]model.Proxy, groupName string) (string, int) {
	group, ok := proxies[groupName]
	if !ok || len(group.All) == 0 {
		return "", 0
	}
	bestName := ""
	bestDelay := 0
	for _, member := range group.All {
		proxy, exists := proxies[member]
		if !exists || len(proxy.History) == 0 {
			continue
		}
		delay := proxy.History[len(proxy.History)-1].Delay
		if delay <= 0 {
			continue
		}
		if bestName == "" || delay < bestDelay {
			bestName = member
			bestDelay = delay
		}
	}
	return bestName, bestDelay
}
