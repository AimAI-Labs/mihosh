package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/cobra"
)

type providerOutputItem struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Vehicle   string `json:"vehicle"`
	Count     int    `json:"count"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

func newProviderCommand() *cobra.Command {
	providerCmd := &cobra.Command{
		Use: "provider",
	}

	var listKind string
	var listOutputRaw string
	listCmd := &cobra.Command{
		Use:  "list",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(listOutputRaw)
			if err != nil {
				return wrapParameterError(err)
			}
			kindFilter := strings.ToLower(strings.TrimSpace(listKind))
			if kindFilter != "" && kindFilter != "all" && kindFilter != "proxy" && kindFilter != "rule" {
				return wrapParameterError(fmt.Errorf("provider --type must be proxy, rule, or all"))
			}
			cfg, err := config.Load()
			if err != nil {
				c := config.DefaultConfig
				cfg = &c
			}
			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			var items []providerOutputItem
			if kindFilter == "" || kindFilter == "all" || kindFilter == "proxy" {
				proxies, err := client.GetProviders(model.ProxyProvider)
				if err != nil {
					return wrapNetworkError(err)
				}
				for _, p := range proxies {
					items = append(items, providerOutputItem{
						Kind:      "proxy",
						Name:      p.Name,
						Vehicle:   p.Vehicle,
						Count:     p.Count,
						UpdatedAt: p.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
					})
				}
			}
			if kindFilter == "" || kindFilter == "all" || kindFilter == "rule" {
				rules, err := client.GetProviders(model.RuleProvider)
				if err != nil {
					return wrapNetworkError(err)
				}
				for _, p := range rules {
					items = append(items, providerOutputItem{
						Kind:      "rule",
						Name:      p.Name,
						Vehicle:   p.Vehicle,
						Count:     p.Count,
						UpdatedAt: p.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
					})
				}
			}
			out := cmd.OutOrStdout()
			if out == nil {
				out = os.Stdout
			}
			return renderProvidersList(out, items, format)
		},
	}
	listCmd.Flags().StringVar(&listKind, "type", "all", "")
	listCmd.Flags().StringVarP(&listOutputRaw, "output", "o", string(outputFormatPlain), "")

	var refreshType string
	var refreshOutputRaw string
	refreshCmd := &cobra.Command{
		Use:  "refresh <name>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(refreshOutputRaw)
			if err != nil {
				return wrapParameterError(err)
			}
			kind, err := parseProviderKind(refreshType)
			if err != nil {
				return wrapParameterError(err)
			}
			cfg, err := config.Load()
			if err != nil {
				c := config.DefaultConfig
				cfg = &c
			}
			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			if err := client.RefreshProvider(kind, args[0]); err != nil {
				return wrapNetworkError(err)
			}
			out := cmd.OutOrStdout()
			if out == nil {
				out = os.Stdout
			}
			if format == outputFormatJSON {
				return writeJSON(out, map[string]any{"name": args[0], "type": string(kind), "refreshed": true})
			}
			_, err = fmt.Fprintln(out, i18n.Tf("cli.provider.refreshed", args[0]))
			return err
		},
	}
	refreshCmd.Flags().StringVar(&refreshType, "type", "proxy", "")
	refreshCmd.Flags().StringVarP(&refreshOutputRaw, "output", "o", string(outputFormatPlain), "")

	var checkOutputRaw string
	checkCmd := &cobra.Command{
		Use:  "check <name>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(checkOutputRaw)
			if err != nil {
				return wrapParameterError(err)
			}
			cfg, err := config.Load()
			if err != nil {
				c := config.DefaultConfig
				cfg = &c
			}
			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			if err := client.CheckProxyProvider(args[0]); err != nil {
				return wrapNetworkError(err)
			}
			out := cmd.OutOrStdout()
			if out == nil {
				out = os.Stdout
			}
			if format == outputFormatJSON {
				return writeJSON(out, map[string]any{"name": args[0], "checked": true})
			}
			_, err = fmt.Fprintln(out, i18n.Tf("cli.provider.checked", args[0]))
			return err
		},
	}
	checkCmd.Flags().StringVarP(&checkOutputRaw, "output", "o", string(outputFormatPlain), "")

	providerCmd.AddCommand(listCmd, refreshCmd, checkCmd)
	return providerCmd
}

func parseProviderKind(raw string) (model.ProviderKind, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "proxy", "proxies":
		return model.ProxyProvider, nil
	case "rule", "rules":
		return model.RuleProvider, nil
	default:
		return "", fmt.Errorf("provider --type must be proxy or rule")
	}
}

func renderProvidersList(w io.Writer, items []providerOutputItem, format outputFormat) error {
	if format == outputFormatJSON {
		return writeJSON(w, map[string]any{"providers": items})
	}
	if len(items) == 0 {
		_, err := fmt.Fprintln(w, i18n.T("cli.provider.empty"))
		return err
	}
	if format == outputFormatTable {
		_, _ = fmt.Fprintf(w, "%-8s %-20s %-10s %-8s %s\n", "KIND", "NAME", "VEHICLE", "COUNT", "UPDATED")
		for _, item := range items {
			_, _ = fmt.Fprintf(w, "%-8s %-20s %-10s %-8d %s\n", item.Kind, item.Name, item.Vehicle, item.Count, item.UpdatedAt)
		}
		return nil
	}
	for _, item := range items {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%d\n", item.Kind, item.Name, item.Vehicle, item.Count)
	}
	return nil
}
