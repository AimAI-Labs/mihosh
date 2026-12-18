package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/cobra"
)

type unlockCLIResult struct {
	Service string `json:"service"`
	Status  string `json:"status"`
	Region  string `json:"region,omitempty"`
}

func newUnlockCommand() *cobra.Command {
	var serviceFilter string
	var outputRaw string

	cmd := &cobra.Command{
		Use:  "unlock",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(outputRaw)
			if err != nil {
				return wrapParameterError(err)
			}
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
			}
			endpoint, err := resolveCommandEndpoint(cfg, nil)
			if err != nil {
				return err
			}
			proxyAddr := service.EndpointProxyURL(endpoint)
			if proxyAddr == "" {
				return wrapParameterError(fmt.Errorf("%s", i18n.T("cli.proxy.empty_address")))
			}

			type probeTask struct {
				name   string
				idx    int
				custom *model.CustomUnlockProbe
			}
			var tasks []probeTask
			filter := strings.ToLower(strings.TrimSpace(serviceFilter))
			for i, name := range service.UnlockServiceNames() {
				if filter == "" || strings.Contains(strings.ToLower(name), filter) {
					tasks = append(tasks, probeTask{name: name, idx: i})
				}
			}
			for i := range cfg.CustomUnlockProbes {
				p := cfg.CustomUnlockProbes[i]
				if filter == "" || strings.Contains(strings.ToLower(p.Name), filter) {
					tasks = append(tasks, probeTask{name: p.Name, idx: -1, custom: &p})
				}
			}

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			results := make([]unlockCLIResult, len(tasks))
			sem := make(chan struct{}, 4)
			var wg sync.WaitGroup
			for i, task := range tasks {
				wg.Add(1)
				go func(pos int, t probeTask) {
					defer wg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					var res model.UnlockResult
					if t.custom != nil {
						res = service.CheckCustomUnlock(ctx, proxyAddr, *t.custom)
					} else {
						res = service.CheckUnlock(ctx, proxyAddr, t.idx)
					}
					results[pos] = unlockCLIResult{
						Service: t.name,
						Status:  string(res.Status),
						Region:  res.Region,
					}
				}(i, task)
			}
			wg.Wait()

			out := cmd.OutOrStdout()
			if out == nil {
				out = os.Stdout
			}
			return renderUnlockResults(out, results, format)
		},
	}

	cmd.Flags().StringVar(&serviceFilter, "service", "", "")
	cmd.Flags().StringVarP(&outputRaw, "output", "o", string(outputFormatPlain), "")
	return cmd
}

func renderUnlockResults(w io.Writer, results []unlockCLIResult, format outputFormat) error {
	if format == outputFormatJSON {
		return writeJSON(w, map[string]any{"results": results})
	}
	if format == outputFormatTable {
		_, _ = fmt.Fprintf(w, "%-24s %-14s %s\n", "SERVICE", "STATUS", "REGION")
		for _, r := range results {
			_, _ = fmt.Fprintf(w, "%-24s %-14s %s\n", r.Service, r.Status, r.Region)
		}
		return nil
	}
	for _, r := range results {
		if r.Region != "" {
			_, _ = fmt.Fprintf(w, "%s: %s (%s)\n", r.Service, r.Status, r.Region)
		} else {
			_, _ = fmt.Fprintf(w, "%s: %s\n", r.Service, r.Status)
		}
	}
	return nil
}
