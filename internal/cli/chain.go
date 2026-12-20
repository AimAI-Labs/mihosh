package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/cobra"
)

func newChainCommand() *cobra.Command {
	var output string
	cmd := &cobra.Command{Use: "chain"}
	cmd.PersistentFlags().StringVarP(&output, "output", "o", string(outputFormatPlain), "plain|table|json")

	cmd.AddCommand(&cobra.Command{
		Use:  "list",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			edits, err := service.NewConfigService().ReadProxyChains()
			if err != nil {
				return wrapConfigError(err)
			}
			chains := edits.Chains
			out := cmdOut(cmd)
			if format == outputFormatJSON {
				if chains == nil {
					chains = []service.ProxyChain{}
				}
				return writeJSON(out, map[string]any{"chains": chains})
			}
			if len(chains) == 0 {
				_, err = fmt.Fprintln(out, i18n.T("cli.chain.empty"))
				return err
			}
			if format == outputFormatTable {
				tw := newTabWriter(out)
				_, _ = fmt.Fprintln(tw, "GROUP\tENABLED\tNODES")
				for _, c := range chains {
					_, _ = fmt.Fprintf(tw, "%s\t%t\t%s\n", c.Group, c.Enabled, strings.Join(c.Nodes, " -> "))
				}
				return tw.Flush()
			}
			for _, c := range chains {
				state := "enabled"
				if !c.Enabled {
					state = "disabled"
				}
				_, _ = fmt.Fprintf(out, "%s [%s]: %s\n", c.Group, state, strings.Join(c.Nodes, " -> "))
			}
			return nil
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:  "set <group> <hop1> <hop2> [hop3...]",
		Args: cobra.MinimumNArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			group := strings.TrimSpace(args[0])
			hops := make([]string, 0, len(args)-1)
			for _, hop := range args[1:] {
				if trimmed := strings.TrimSpace(hop); trimmed != "" {
					hops = append(hops, trimmed)
				}
			}
			chain := service.ProxyChain{Group: group, Nodes: hops, Enabled: true}
			if err := service.ValidateProxyChain(chain); err != nil {
				return wrapParameterError(err)
			}
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
			}
			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			res := service.NewConfigService().ApplyProxyChain(cmd.Context(), nil, client, chain)
			if res.Err != nil {
				if errors.Is(res.Err, service.ErrRemoteChainEditRequiresSubscription) {
					return wrapConfigError(res.Err)
				}
				return wrapGeneralError(res.Err)
			}
			out := cmdOut(cmd)
			if format == outputFormatJSON {
				return writeJSON(out, map[string]any{
					"action":    "set",
					"group":     group,
					"nodes":     hops,
					"write_ok":  res.WriteOK,
					"applied":   res.Applied,
					"restarted": res.Restarted,
					"remote":    res.Remote,
					"backup":    res.BackupName,
				})
			}
			return writeFieldResult(out, format, i18n.Tf("cli.chain.set_done", group, strings.Join(hops, " -> ")),
				outputField{"group", group}, outputField{"nodes", strings.Join(hops, " -> ")})
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:  "clear <group>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			group := strings.TrimSpace(args[0])
			if group == "" {
				return wrapParameterError(errors.New(i18n.T("cli.group.err_name")))
			}
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
			}
			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			chain := service.ProxyChain{Group: group, Nodes: nil, Enabled: false}
			res := service.NewConfigService().ApplyProxyChain(cmd.Context(), nil, client, chain)
			if res.Err != nil {
				if errors.Is(res.Err, service.ErrRemoteChainEditRequiresSubscription) {
					return wrapConfigError(res.Err)
				}
				return wrapGeneralError(res.Err)
			}
			out := cmdOut(cmd)
			if format == outputFormatJSON {
				return writeJSON(out, map[string]any{
					"action":   "clear",
					"group":    group,
					"write_ok": res.WriteOK,
					"applied":  res.Applied,
					"remote":   res.Remote,
				})
			}
			return writeFieldResult(out, format, i18n.Tf("cli.chain.clear_done", group),
				outputField{"group", group}, outputField{"cleared", "true"})
		},
	})

	return cmd
}
