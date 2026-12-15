package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/spf13/cobra"
)

func newLogsCommand() *cobra.Command {
	var level string
	var lines int
	var outputRaw string

	cmd := &cobra.Command{
		Use:  "logs",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(outputRaw)
			if err != nil {
				return wrapParameterError(err)
			}
			if format == outputFormatTable {
				format = outputFormatPlain
			}
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
			}
			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			endpoint := client.EndpointSnapshot()
			if endpoint.ExternalController == "" {
				endpoint = config.ResolveMihomoEndpoint()
			}
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
			defer stop()

			out := cmd.OutOrStdout()
			if out == nil {
				out = os.Stdout
			}
			ws := api.NewWSClient(endpoint.ExternalController, endpoint.Secret)
			minLevel := strings.ToLower(strings.TrimSpace(level))

			var mu sync.Mutex
			count := 0
			ws.SetLogsHandler(func(entry api.LogData) {
				if !logLevelAllowed(entry.Type, minLevel) {
					return
				}
				mu.Lock()
				defer mu.Unlock()
				if lines > 0 && count >= lines {
					return
				}
				if format == outputFormatJSON {
					b, err := json.Marshal(entry)
					if err == nil {
						_, _ = fmt.Fprintln(out, string(b))
					}
				} else {
					_, _ = fmt.Fprintf(out, "[%s] %s\n", strings.ToUpper(entry.Type), entry.Payload)
				}
				count++
				if lines > 0 && count >= lines {
					stop()
				}
			})
			if err := ws.Start(ctx); err != nil {
				return wrapNetworkError(err)
			}
			<-ctx.Done()
			ws.Stop()
			return nil
		},
	}

	cmd.Flags().StringVar(&level, "level", "info", "")
	cmd.Flags().IntVar(&lines, "lines", 0, "")
	cmd.Flags().StringVarP(&outputRaw, "output", "o", string(outputFormatPlain), "")
	return cmd
}

func logLevelAllowed(entryType, minLevel string) bool {
	rank := func(lvl string) int {
		switch strings.ToLower(strings.TrimSpace(lvl)) {
		case "debug":
			return 0
		case "info", "":
			return 1
		case "warning", "warn":
			return 2
		case "error", "err":
			return 3
		case "silent":
			return 4
		default:
			return 1
		}
	}
	return rank(entryType) >= rank(minLevel)
}
