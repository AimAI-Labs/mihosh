package cli

import (
	"context"
	"errors"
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

type unlockNodeCLIResult struct {
	Node     string            `json:"node"`
	Provider string            `json:"provider,omitempty"`
	Results  []unlockCLIResult `json:"results"`
}

func newUnlockCommand() *cobra.Command {
	var serviceFilter string
	var nodesRaw string
	var listNodes bool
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
			out := cmd.OutOrStdout()
			if out == nil {
				out = os.Stdout
			}
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}

			if listNodes || strings.TrimSpace(nodesRaw) != "" {
				client, err := loadClientWithError(cfg)
				if err != nil {
					return wrapParameterError(err)
				}
				available, err := service.UnlockBatchNodes(ctx, client)
				if err != nil {
					return wrapNetworkError(err)
				}
				if listNodes {
					return renderUnlockNodes(out, available, format)
				}
				selected, err := selectUnlockNodes(available, nodesRaw)
				if err != nil {
					return wrapParameterError(err)
				}
				tasks := collectUnlockTasks(cfg, serviceFilter)
				batchCtx, cancel := context.WithCancel(ctx)
				defer cancel()
				proxies, err := service.StartUnlockBatch(batchCtx, client, selected)
				if err != nil {
					if errors.Is(err, service.ErrUnlockLocalCore) {
						return wrapConfigError(err)
					}
					return wrapNetworkError(err)
				}
				matrix := make([]unlockNodeCLIResult, len(selected))
				sem := make(chan struct{}, 4)
				var wg sync.WaitGroup
				for ni, node := range selected {
					matrix[ni] = unlockNodeCLIResult{
						Node:     node.Name,
						Provider: node.Provider,
						Results:  make([]unlockCLIResult, len(tasks)),
					}
					for ti, task := range tasks {
						wg.Add(1)
						go func(nodeIdx, taskIdx int, proxyAddr string, t unlockProbeTask) {
							defer wg.Done()
							sem <- struct{}{}
							defer func() { <-sem }()
							res := runUnlockProbeTask(batchCtx, proxyAddr, t)
							matrix[nodeIdx].Results[taskIdx] = unlockCLIResult{
								Service: t.name,
								Status:  string(res.Status),
								Region:  res.Region,
							}
						}(ni, ti, proxies[ni], task)
					}
				}
				wg.Wait()
				return renderUnlockMatrix(out, matrix, format)
			}

			endpoint, err := resolveCommandEndpoint(cfg, nil)
			if err != nil {
				return err
			}
			proxyAddr := service.EndpointProxyURL(endpoint)
			if proxyAddr == "" {
				return wrapParameterError(fmt.Errorf("%s", i18n.T("cli.proxy.empty_address")))
			}

			tasks := collectUnlockTasks(cfg, serviceFilter)
			results := make([]unlockCLIResult, len(tasks))
			sem := make(chan struct{}, 4)
			var wg sync.WaitGroup
			for i, task := range tasks {
				wg.Add(1)
				go func(pos int, t unlockProbeTask) {
					defer wg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					res := runUnlockProbeTask(ctx, proxyAddr, t)
					results[pos] = unlockCLIResult{
						Service: t.name,
						Status:  string(res.Status),
						Region:  res.Region,
					}
				}(i, task)
			}
			wg.Wait()
			return renderUnlockResults(out, results, format)
		},
	}

	cmd.Flags().StringVar(&serviceFilter, "service", "", "")
	cmd.Flags().StringVar(&nodesRaw, "nodes", "", "")
	cmd.Flags().BoolVar(&listNodes, "list-nodes", false, "")
	cmd.Flags().StringVarP(&outputRaw, "output", "o", string(outputFormatPlain), "")
	return cmd
}

type unlockProbeTask struct {
	name   string
	idx    int
	custom *model.CustomUnlockProbe
}

func collectUnlockTasks(cfg *service.Config, serviceFilter string) []unlockProbeTask {
	var tasks []unlockProbeTask
	filter := strings.ToLower(strings.TrimSpace(serviceFilter))
	for i, name := range service.UnlockServiceNames() {
		if filter == "" || strings.Contains(strings.ToLower(name), filter) {
			tasks = append(tasks, unlockProbeTask{name: name, idx: i})
		}
	}
	if cfg != nil {
		for i := range cfg.CustomUnlockProbes {
			p := cfg.CustomUnlockProbes[i]
			if filter == "" || strings.Contains(strings.ToLower(p.Name), filter) {
				tasks = append(tasks, unlockProbeTask{name: p.Name, idx: -1, custom: &p})
			}
		}
	}
	return tasks
}

func runUnlockProbeTask(ctx context.Context, proxyAddr string, t unlockProbeTask) model.UnlockResult {
	if t.custom != nil {
		return service.CheckCustomUnlock(ctx, proxyAddr, *t.custom)
	}
	return service.CheckUnlock(ctx, proxyAddr, t.idx)
}

func selectUnlockNodes(available []model.UnlockNode, raw string) ([]model.UnlockNode, error) {
	trimmed := strings.TrimSpace(raw)
	if strings.EqualFold(trimmed, "all") {
		if len(available) == 0 {
			return nil, errors.New(i18n.T("cli.unlock.err_no_nodes"))
		}
		if len(available) > service.MaxUnlockBatchNodes {
			return available[:service.MaxUnlockBatchNodes], nil
		}
		return available, nil
	}
	parts := strings.Split(trimmed, ",")
	var selected []model.UnlockNode
	for _, part := range parts {
		want := strings.TrimSpace(part)
		if want == "" {
			continue
		}
		found := false
		for _, node := range available {
			if strings.EqualFold(node.Name, want) {
				selected = append(selected, node)
				found = true
				break
			}
		}
		if !found {
			return nil, errors.New(i18n.Tf("cli.unlock.err_node_not_found", want))
		}
	}
	if len(selected) == 0 {
		return nil, errors.New(i18n.T("cli.unlock.err_no_nodes"))
	}
	if len(selected) > service.MaxUnlockBatchNodes {
		return nil, errors.New(i18n.Tf("cli.unlock.err_max_nodes", service.MaxUnlockBatchNodes))
	}
	return selected, nil
}

func renderUnlockNodes(w io.Writer, nodes []model.UnlockNode, format outputFormat) error {
	if format == outputFormatJSON {
		if nodes == nil {
			nodes = []model.UnlockNode{}
		}
		return writeJSON(w, map[string]any{"nodes": nodes})
	}
	if format == outputFormatTable {
		tw := newTabWriter(w)
		_, _ = fmt.Fprintln(tw, "NODE\tPROVIDER")
		for _, n := range nodes {
			_, _ = fmt.Fprintf(tw, "%s\t%s\n", n.Name, n.Provider)
		}
		return tw.Flush()
	}
	for _, n := range nodes {
		if n.Provider != "" {
			_, _ = fmt.Fprintf(w, "%s (%s)\n", n.Name, n.Provider)
		} else {
			_, _ = fmt.Fprintln(w, n.Name)
		}
	}
	return nil
}

func renderUnlockMatrix(w io.Writer, matrix []unlockNodeCLIResult, format outputFormat) error {
	if format == outputFormatJSON {
		return writeJSON(w, map[string]any{"matrix": matrix})
	}
	if format == outputFormatTable {
		tw := newTabWriter(w)
		_, _ = fmt.Fprintln(tw, "NODE\tSERVICE\tSTATUS\tREGION")
		for _, row := range matrix {
			for _, r := range row.Results {
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", row.Node, r.Service, r.Status, r.Region)
			}
		}
		return tw.Flush()
	}
	for _, row := range matrix {
		_, _ = fmt.Fprintf(w, "== %s ==\n", row.Node)
		_ = renderUnlockResults(w, row.Results, outputFormatPlain)
	}
	return nil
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
