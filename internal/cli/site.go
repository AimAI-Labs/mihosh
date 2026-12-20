package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/cobra"
)

type siteProbeOutput struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	DelayMS int    `json:"delay_ms"`
	Error   string `json:"error,omitempty"`
}

func newSiteCommand() *cobra.Command {
	var output string
	cmd := &cobra.Command{Use: "site"}
	cmd.PersistentFlags().StringVarP(&output, "output", "o", string(outputFormatPlain), "plain|table|json")

	cmd.AddCommand(&cobra.Command{
		Use:  "list",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
			}
			custom := len(cfg.SiteTests) > 0
			sites := model.ResolveSiteTests(cfg.SiteTests)
			out := cmdOut(cmd)
			if format == outputFormatJSON {
				return writeJSON(out, map[string]any{"custom": custom, "sites": sites})
			}
			if format == outputFormatTable {
				tw := newTabWriter(out)
				_, _ = fmt.Fprintln(tw, "NAME\tURL\tICON")
				for _, s := range sites {
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", s.Name, s.URL, s.Icon)
				}
				return tw.Flush()
			}
			for _, s := range sites {
				_, _ = fmt.Fprintf(out, "%s\t%s\n", s.Name, s.URL)
			}
			return nil
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:  "test [name]",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
			}
			ep, err := resolveCommandEndpoint(cfg, nil)
			if err != nil {
				return err
			}
			proxyURL := service.EndpointProxyURL(ep)
			allSites := model.ResolveSiteTests(cfg.SiteTests)
			var targets []model.SiteTest
			if len(args) == 1 {
				want := strings.TrimSpace(args[0])
				for _, s := range allSites {
					if strings.EqualFold(s.Name, want) {
						targets = append(targets, s)
						break
					}
				}
				if len(targets) == 0 {
					return wrapParameterError(errors.New(i18n.Tf("cli.site.err_not_found", want)))
				}
			} else {
				targets = allSites
			}
			results := make([]siteProbeOutput, len(targets))
			limit := max(1, min(model.TestConcurrency, 4))
			sem := make(chan struct{}, limit)
			var wg sync.WaitGroup
			for i, site := range targets {
				wg.Add(1)
				go func(idx int, s model.SiteTest) {
					defer wg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					delay, probeErr := service.ProbeSiteDelay(cmd.Context(), proxyURL, s.URL, cfg.Timeout)
					res := siteProbeOutput{Name: s.Name, URL: s.URL, DelayMS: delay}
					if probeErr != nil {
						res.Error = probeErr.Error()
					}
					results[idx] = res
				}(i, site)
			}
			wg.Wait()
			out := cmdOut(cmd)
			if format == outputFormatJSON {
				return writeJSON(out, map[string]any{"results": results})
			}
			if format == outputFormatTable {
				tw := newTabWriter(out)
				_, _ = fmt.Fprintln(tw, "NAME\tDELAY_MS\tURL\tERROR")
				for _, r := range results {
					delayStr := strconv.Itoa(r.DelayMS)
					if r.Error != "" {
						delayStr = "-"
					}
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.Name, delayStr, r.URL, r.Error)
				}
				return tw.Flush()
			}
			for _, r := range results {
				if r.Error != "" {
					_, _ = fmt.Fprintf(out, "%s: ERROR (%s)\n", r.Name, r.Error)
				} else {
					_, _ = fmt.Fprintf(out, "%s: %dms\n", r.Name, r.DelayMS)
				}
			}
			return nil
		},
	})

	var icon string
	addCmd := &cobra.Command{
		Use:  "add <name> <url>",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			name := strings.TrimSpace(args[0])
			targetURL := strings.TrimSpace(args[1])
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
			}
			items := siteTestConfigsFromResolved(model.ResolveSiteTests(cfg.SiteTests))
			updated := false
			for i := range items {
				if strings.EqualFold(items[i].Name, name) {
					items[i].Name = name
					items[i].URL = targetURL
					if cmd.Flags().Changed("icon") {
						items[i].Icon = strings.TrimSpace(icon)
					}
					updated = true
					break
				}
			}
			if !updated {
				items = append(items, model.SiteTestConfig{Name: name, URL: targetURL, Icon: strings.TrimSpace(icon)})
			}
			if err := service.NewConfigService().SetSiteTests(items); err != nil {
				if errors.Is(err, service.ErrInvalidConfigValue) {
					return wrapParameterError(err)
				}
				return wrapConfigError(err)
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.Tf("cli.site.add_done", name, targetURL),
				outputField{"name", name}, outputField{"url", targetURL})
		},
	}
	addCmd.Flags().StringVar(&icon, "icon", "", "")

	deleteCmd := &cobra.Command{
		Use:  "delete <name>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			name := strings.TrimSpace(args[0])
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
			}
			items := siteTestConfigsFromResolved(model.ResolveSiteTests(cfg.SiteTests))
			next := make([]model.SiteTestConfig, 0, len(items))
			found := false
			for _, item := range items {
				if strings.EqualFold(item.Name, name) {
					found = true
					continue
				}
				next = append(next, item)
			}
			if !found {
				return wrapParameterError(errors.New(i18n.Tf("cli.site.err_not_found", name)))
			}
			if err := service.NewConfigService().SetSiteTests(next); err != nil {
				return wrapConfigError(err)
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.Tf("cli.site.delete_done", name),
				outputField{"name", name}, outputField{"deleted", "true"})
		},
	}

	resetCmd := &cobra.Command{
		Use:  "reset",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			if err := service.NewConfigService().SetSiteTests(nil); err != nil {
				return wrapConfigError(err)
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.T("cli.site.reset_done"),
				outputField{"reset", "true"})
		},
	}

	cmd.AddCommand(addCmd, deleteCmd, resetCmd)
	return cmd
}

func siteTestConfigsFromResolved(sites []model.SiteTest) []model.SiteTestConfig {
	out := make([]model.SiteTestConfig, 0, len(sites))
	for _, s := range sites {
		out = append(out, model.SiteTestConfig{Name: s.Name, URL: s.URL, Icon: s.Icon})
	}
	return out
}
