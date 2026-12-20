package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/cobra"
)

func newLogsCommand() *cobra.Command {
	var level string
	var lines int
	var filterText string
	var exportPath string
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
			ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
			defer stop()

			out := cmd.OutOrStdout()
			if out == nil {
				out = os.Stdout
			}
			ws := api.NewWSClient(endpoint.ExternalController, endpoint.Secret)
			minLevel := strings.ToLower(strings.TrimSpace(level))
			keyword := strings.ToLower(strings.TrimSpace(filterText))
			exportEnabled := cmd.Flags().Changed("export")
			maxExport := max(lines, 1000)

			var mu sync.Mutex
			count := 0
			connected := false
			reachedLimit := false
			var streamErr error
			var captured []model.LogEntry
			ws.SetStatusHandler(func(st api.WSStatus) {
				if st.Stream != api.WSLogs {
					return
				}
				mu.Lock()
				defer mu.Unlock()
				if st.Err == nil {
					connected = true
					return
				}
				if !connected && streamErr == nil {
					streamErr = st.Err
					stop()
				}
			})
			ws.SetLogsHandler(func(entry api.LogData) {
				if !logLevelAllowed(entry.Type, minLevel) {
					return
				}
				if keyword != "" && !strings.Contains(strings.ToLower(entry.Payload), keyword) {
					return
				}
				mu.Lock()
				defer mu.Unlock()
				if lines > 0 && count >= lines {
					return
				}
				if exportEnabled {
					if len(captured) >= maxExport {
						captured = append(captured[1:], model.LogEntry{
							Type: entry.Type, Payload: entry.Payload, Timestamp: time.Now(),
						})
					} else {
						captured = append(captured, model.LogEntry{
							Type: entry.Type, Payload: entry.Payload, Timestamp: time.Now(),
						})
					}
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
					reachedLimit = true
					stop()
				}
			})
			if err := ws.StartStreams(ctx, api.WSLogs); err != nil {
				return wrapNetworkError(err)
			}
			<-ctx.Done()
			ws.Stop()
			mu.Lock()
			finalLimit := reachedLimit
			finalErr := streamErr
			finalCaptured := captured
			mu.Unlock()
			if exportEnabled && len(finalCaptured) > 0 {
				target := strings.TrimSpace(exportPath)
				var saved string
				var exportErr error
				if target == "" || target == "auto" {
					saved, exportErr = service.ExportLogs(finalCaptured, time.Now())
				} else if info, statErr := os.Stat(target); statErr == nil && info.IsDir() {
					saved, exportErr = service.ExportLogsToDir(target, finalCaptured, time.Now())
				} else {
					saved, exportErr = service.ExportLogsToFile(target, finalCaptured)
				}
				if exportErr != nil {
					return wrapGeneralError(exportErr)
				}
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), i18n.Tf("cli.logs.exported", saved))
			}
			if !finalLimit && finalErr != nil {
				return wrapNetworkError(finalErr)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&level, "level", "info", "")
	cmd.Flags().IntVar(&lines, "lines", 0, "")
	cmd.Flags().StringVar(&filterText, "filter", "", "")
	cmd.Flags().StringVar(&exportPath, "export", "", "")
	if f := cmd.Flags().Lookup("export"); f != nil {
		f.NoOptDefVal = "auto"
	}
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
