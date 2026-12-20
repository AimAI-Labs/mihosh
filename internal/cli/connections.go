package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/AimAI-Labs/mihosh/pkg/utils"
	"github.com/spf13/cobra"
)

var connectionsOutput string

var connectionsCmd = &cobra.Command{
	Use:  "connections [--output json|table|plain]",
	Args: cobra.NoArgs,
	Example: `  mihosh connections
  mihosh connections --output table
  mihosh connections --output json`,
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := parseOutputFormat(connectionsOutput)
		if err != nil {
			return wrapParameterError(err)
		}

		cfg, err := loadConfigOrDefault()
		if err != nil {
			return wrapConfigError(fmt.Errorf("%s: %w", i18n.T("cli.connections.err_load_config"), err))
		}

		client, err := loadClientWithError(cfg)
		if err != nil {
			return wrapParameterError(err)
		}
		connSvc := service.NewConnectionService(client)

		conns, err := connSvc.GetConnections()
		if err != nil {
			return wrapNetworkError(fmt.Errorf("%s: %w", i18n.T("cli.connections.err_get_conns"), err))
		}

		if err := renderConnections(os.Stdout, *conns, format); err != nil {
			return fmt.Errorf("%s: %w", i18n.T("cli.connections.err_render"), err)
		}
		return nil
	},
}

func init() {
	connectionsCmd.Flags().StringVarP(&connectionsOutput, "output", "o", string(outputFormatPlain), "")
	connectionsCmd.AddCommand(newConnectionsCloseCommand())
}

func newConnectionsCloseCommand() *cobra.Command {
	var all bool
	var process, src, proto, chain, output string
	cmd := &cobra.Command{
		Use:  "close [id]",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			hasFilter := strings.TrimSpace(process) != "" || strings.TrimSpace(src) != "" || strings.TrimSpace(proto) != "" || strings.TrimSpace(chain) != ""
			modes := 0
			if len(args) == 1 {
				modes++
			}
			if all {
				modes++
			}
			if hasFilter {
				modes++
			}
			if modes != 1 {
				return wrapParameterError(errors.New(i18n.T("cli.connections.err_close_args")))
			}
			if proto != "" && !strings.EqualFold(proto, "tcp") && !strings.EqualFold(proto, "udp") {
				return wrapParameterError(errors.New(i18n.T("cli.connections.err_proto")))
			}
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
			}
			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			out := cmdOut(cmd)
			switch {
			case len(args) == 1:
				id := strings.TrimSpace(args[0])
				if err := client.CloseConnection(id); err != nil {
					return wrapNetworkError(err)
				}
				return writeFieldResult(out, format, i18n.Tf("cli.connections.close_one_done", id),
					outputField{"id", id}, outputField{"closed", "1"})
			case all:
				if err := client.CloseAllConnections(); err != nil {
					return wrapNetworkError(err)
				}
				return writeFieldResult(out, format, i18n.T("cli.connections.close_all_done"),
					outputField{"all", "true"})
			default:
				conns, err := client.GetConnections()
				if err != nil {
					return wrapNetworkError(err)
				}
				matched := filterConnectionsForClose(conns.Connections, process, src, proto, chain)
				var closed, failed atomic.Int64
				sem := make(chan struct{}, max(1, model.TestConcurrency))
				var wg sync.WaitGroup
				for _, id := range matched {
					wg.Add(1)
					go func(connID string) {
						defer wg.Done()
						sem <- struct{}{}
						defer func() { <-sem }()
						if err := client.CloseConnectionContext(cmd.Context(), connID); err != nil {
							failed.Add(1)
						} else {
							closed.Add(1)
						}
					}(id)
				}
				wg.Wait()
				if format == outputFormatJSON {
					return writeJSON(out, map[string]any{
						"matched": len(matched),
						"closed":  closed.Load(),
						"failed":  failed.Load(),
					})
				}
				return writeFieldResult(out, format, i18n.Tf("cli.connections.close_filter_done", closed.Load(), len(matched), failed.Load()),
					outputField{"matched", strconv.Itoa(len(matched))},
					outputField{"closed", strconv.FormatInt(closed.Load(), 10)},
					outputField{"failed", strconv.FormatInt(failed.Load(), 10)})
			}
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "")
	cmd.Flags().StringVar(&process, "process", "", "")
	cmd.Flags().StringVar(&src, "src", "", "")
	cmd.Flags().StringVar(&proto, "proto", "", "")
	cmd.Flags().StringVar(&chain, "chain", "", "")
	cmd.Flags().StringVarP(&output, "output", "o", string(outputFormatPlain), "")
	return cmd
}

func filterConnectionsForClose(conns []model.Connection, process, src, proto, chain string) []string {
	procQ := strings.ToLower(strings.TrimSpace(process))
	srcQ := strings.ToLower(strings.TrimSpace(src))
	protoQ := strings.ToLower(strings.TrimSpace(proto))
	chainQ := strings.ToLower(strings.TrimSpace(chain))
	var ids []string
	for _, c := range conns {
		if c.ID == "" {
			continue
		}
		if protoQ != "" && !strings.EqualFold(c.Metadata.Network, protoQ) {
			continue
		}
		if procQ != "" && !strings.Contains(strings.ToLower(c.Metadata.Process), procQ) {
			continue
		}
		if srcQ != "" && !strings.Contains(strings.ToLower(c.Metadata.SourceIP), srcQ) {
			continue
		}
		if chainQ != "" && !slices.ContainsFunc(c.Chains, func(hop string) bool {
			return strings.Contains(strings.ToLower(hop), chainQ)
		}) {
			continue
		}
		ids = append(ids, c.ID)
	}
	return ids
}

func renderConnections(w io.Writer, conns model.ConnectionsResponse, format outputFormat) error {
	switch format {
	case outputFormatJSON:
		return renderConnectionsJSON(w, conns)
	case outputFormatTable:
		return renderConnectionsTable(w, conns)
	case outputFormatPlain:
		renderConnectionsPlain(w, conns)
		return nil
	default:
		return fmt.Errorf("%s", i18n.Tf("cli.connections.unsupported_format", format))
	}
}

type connectionOutputItem struct {
	Source      string `json:"source"`
	Destination string `json:"destination"`
	SourceIP    string `json:"source_ip"`
	SourcePort  string `json:"source_port"`
	DestIP      string `json:"destination_ip"`
	DestPort    string `json:"destination_port"`
	Chain       string `json:"chain"`
}

func renderConnectionsJSON(w io.Writer, conns model.ConnectionsResponse) error {
	items := make([]connectionOutputItem, 0, len(conns.Connections))
	for _, conn := range conns.Connections {
		chain := "DIRECT"
		if len(conn.Chains) > 0 {
			chain = conn.Chains[len(conn.Chains)-1]
		}
		items = append(items, connectionOutputItem{
			Source:      fmt.Sprintf("%s:%s", conn.Metadata.SourceIP, conn.Metadata.SourcePort),
			Destination: fmt.Sprintf("%s:%s", conn.Metadata.DestinationIP, conn.Metadata.DestinationPort),
			SourceIP:    conn.Metadata.SourceIP,
			SourcePort:  conn.Metadata.SourcePort,
			DestIP:      conn.Metadata.DestinationIP,
			DestPort:    conn.Metadata.DestinationPort,
			Chain:       chain,
		})
	}

	payload := struct {
		ActiveConnections int                    `json:"active_connections"`
		UploadTotal       int64                  `json:"upload_total"`
		DownloadTotal     int64                  `json:"download_total"`
		Connections       []connectionOutputItem `json:"connections"`
	}{
		ActiveConnections: len(conns.Connections),
		UploadTotal:       conns.UploadTotal,
		DownloadTotal:     conns.DownloadTotal,
		Connections:       items,
	}

	return writeJSON(w, payload)
}

func renderConnectionsTable(w io.Writer, conns model.ConnectionsResponse) error {
	if _, err := fmt.Fprintf(w, "ACTIVE_CONNECTIONS: %d\n", len(conns.Connections)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "UPLOAD_TOTAL: %s\n", utils.FormatBytes(conns.UploadTotal)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "DOWNLOAD_TOTAL: %s\n\n", utils.FormatBytes(conns.DownloadTotal)); err != nil {
		return err
	}

	tw := newTabWriter(w)
	if _, err := fmt.Fprintln(tw, "SOURCE\tDESTINATION\tCHAIN"); err != nil {
		return err
	}
	for _, conn := range conns.Connections {
		chain := "DIRECT"
		if len(conn.Chains) > 0 {
			chain = conn.Chains[len(conn.Chains)-1]
		}

		if _, err := fmt.Fprintf(tw, "%s:%s\t%s:%s\t%s\n",
			conn.Metadata.SourceIP,
			conn.Metadata.SourcePort,
			conn.Metadata.DestinationIP,
			conn.Metadata.DestinationPort,
			chain,
		); err != nil {
			return err
		}
	}
	return tw.Flush()
}

func renderConnectionsPlain(w io.Writer, conns model.ConnectionsResponse) {
	_, _ = fmt.Fprintf(w, "%s: %d\n", i18n.T("cli.connections.label_active"), len(conns.Connections))
	_, _ = fmt.Fprintf(w, "%s: %s\n", i18n.T("cli.connections.label_upload"), utils.FormatBytes(conns.UploadTotal))
	_, _ = fmt.Fprintf(w, "%s: %s\n", i18n.T("cli.connections.label_download"), utils.FormatBytes(conns.DownloadTotal))
	_, _ = fmt.Fprintf(w, "\n%s\n", i18n.T("cli.connections.label_list"))

	for _, conn := range conns.Connections {
		chain := "DIRECT"
		if len(conn.Chains) > 0 {
			chain = conn.Chains[len(conn.Chains)-1]
		}
		_, _ = fmt.Fprintf(w, "  %s:%s -> %s:%s [%s]\n",
			conn.Metadata.SourceIP,
			conn.Metadata.SourcePort,
			conn.Metadata.DestinationIP,
			conn.Metadata.DestinationPort,
			chain,
		)
	}
}
