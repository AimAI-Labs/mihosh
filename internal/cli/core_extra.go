package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	coreinfra "github.com/AimAI-Labs/mihosh/internal/infrastructure/core"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/cobra"
)

func newCoreExtraCommands(output *string) []*cobra.Command {
	// C12: core delete --version <ver>
	var delVersion string
	delCmd := &cobra.Command{
		Use:  "delete",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(*output)
			if err != nil {
				return wrapParameterError(err)
			}
			ver := strings.TrimSpace(delVersion)
			if ver == "" {
				return wrapParameterError(errors.New(i18n.T("cli.core.activate_requires_version")))
			}
			svc := service.NewCoreService()
			defer svc.Close()
			if err := svc.DeleteVersion(cmd.Context(), ver); err != nil {
				return wrapGeneralError(err)
			}
			if format == outputFormatJSON {
				return writeJSON(cmdOut(cmd), map[string]string{"action": "delete", "version": ver, "result": "ok"})
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.Tf("cli.core.delete_done", ver),
				outputField{"action", "delete"}, outputField{"version", ver})
		},
	}
	delCmd.Flags().StringVar(&delVersion, "version", "", "")

	// C13: core external
	var extAddr, extSecret string
	var extPort int
	extCmd := &cobra.Command{
		Use:  "external",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(*output)
			if err != nil {
				return wrapParameterError(err)
			}
			svc := service.NewCoreService()
			defer svc.Close()
			if strings.TrimSpace(extAddr) == "" {
				err = svc.UseExternal()
			} else {
				err = svc.ConnectExternal(extAddr, extSecret, extPort)
			}
			if err != nil {
				return wrapParameterError(err)
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.T("cli.core.external_done"),
				outputField{"mode", "external"}, outputField{"controller", strings.TrimSpace(extAddr)})
		},
	}
	extCmd.Flags().StringVar(&extAddr, "address", "", "")
	extCmd.Flags().StringVar(&extSecret, "secret", "", "")
	extCmd.Flags().IntVar(&extPort, "port", 7890, "")

	// C13: core basic
	basicCmd := &cobra.Command{
		Use:  "basic",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return coreActionResult(cmd, *output, "basic-config", func(ctx context.Context) (any, error) {
				svc := service.NewCoreService()
				defer svc.Close()
				res, err := svc.UseBasicConfig(ctx)
				if err != nil {
					return nil, err
				}
				return map[string]string{
					"action":  "basic-config",
					"stage":   "complete",
					"backup":  res.BackupName,
					"applied": strconv.FormatBool(res.CoreApplied),
					"result":  "ok",
				}, nil
			})
		},
	}

	// C14: core geo list | update
	geoCmd := &cobra.Command{Use: "geo"}
	geoCmd.AddCommand(&cobra.Command{
		Use:  "list",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(*output)
			if err != nil {
				return wrapParameterError(err)
			}
			svc := service.NewCoreService()
			defer svc.Close()
			files, err := svc.GeoDataFiles()
			if err != nil {
				return wrapGeneralError(err)
			}
			out := cmdOut(cmd)
			if format == outputFormatJSON {
				return writeJSON(out, map[string]any{"files": files})
			}
			if format == outputFormatTable {
				tw := newTabWriter(out)
				_, _ = fmt.Fprintln(tw, "KEY\tNAME\tEXISTS\tUPDATABLE\tSIZE")
				for _, f := range files {
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%t\t%t\t%d\n", f.Key, f.Name, f.Exists, f.Updatable, f.Size)
				}
				return tw.Flush()
			}
			for _, f := range files {
				_, _ = fmt.Fprintf(out, "%s\t%s\texists=%t\tupdatable=%t\tsize=%d\n", f.Key, f.Name, f.Exists, f.Updatable, f.Size)
			}
			return nil
		},
	})
	var geoAPI bool
	geoUpdateCmd := &cobra.Command{
		Use:  "update [mmdb|geoip|geosite|asn|all]",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(*output)
			if err != nil {
				return wrapParameterError(err)
			}
			if geoAPI {
				if len(args) != 0 {
					return wrapParameterError(errors.New(i18n.T("cli.core.err_geo_api_args")))
				}
				cfg, err := loadConfigOrDefault()
				if err != nil {
					return wrapConfigError(err)
				}
				client, err := loadClientWithError(cfg)
				if err != nil {
					return wrapParameterError(err)
				}
				if err := client.UpdateGeoData(); err != nil {
					return wrapNetworkError(err)
				}
				return writeFieldResult(cmdOut(cmd), format, i18n.T("cli.core.geo_api_done"),
					outputField{"action", "geo-update-api"}, outputField{"result", "ok"})
			}
			if len(args) != 1 {
				return wrapParameterError(errors.New(i18n.T("cli.core.err_geo_args")))
			}
			key := strings.ToLower(strings.TrimSpace(args[0]))
			svc := service.NewCoreService()
			defer svc.Close()
			ctx, cancel := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer cancel()
			if key == "all" {
				files, err := svc.GeoDataFiles()
				if err != nil {
					return wrapGeneralError(err)
				}
				updated := []string{}
				for _, f := range files {
					if !f.Updatable {
						continue
					}
					if err := svc.UpdateGeoData(ctx, f.Key, nil); err != nil {
						return wrapNetworkError(err)
					}
					updated = append(updated, f.Key)
				}
				return writeFieldResult(cmdOut(cmd), format, i18n.Tf("cli.core.geo_updated", strings.Join(updated, ",")),
					outputField{"updated", strings.Join(updated, ",")})
			}
			if err := svc.UpdateGeoData(ctx, key, nil); err != nil {
				return wrapNetworkError(err)
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.Tf("cli.core.geo_updated", key),
				outputField{"updated", key})
		},
	}
	geoUpdateCmd.Flags().BoolVar(&geoAPI, "api", false, "")
	geoCmd.AddCommand(geoUpdateCmd)

	// C15: core network show | set | probe
	netCmd := &cobra.Command{Use: "network"}
	netCmd.AddCommand(&cobra.Command{
		Use:  "show",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(*output)
			if err != nil {
				return wrapParameterError(err)
			}
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
			}
			accels := make([]string, 0, len(cfg.Core.Accelerators))
			for _, a := range cfg.Core.Accelerators {
				accels = append(accels, a.URL)
			}
			route := cfg.Core.DownloadRoute
			if route == "" {
				route = "auto"
			}
			proxyMasked := service.RedactDSN(cfg.Core.Proxy)
			if format == outputFormatJSON {
				return writeJSON(cmdOut(cmd), map[string]any{
					"route":           route,
					"proxy":           proxyMasked,
					"accelerators":    accels,
					"timeout_seconds": cfg.Core.DownloadTimeoutSeconds,
				})
			}
			return writeFieldResult(cmdOut(cmd), format,
				fmt.Sprintf("route=%s proxy=%s timeout=%ds", route, proxyMasked, cfg.Core.DownloadTimeoutSeconds),
				outputField{"route", route},
				outputField{"proxy", proxyMasked},
				outputField{"accelerators", strings.Join(accels, ",")},
				outputField{"timeout_seconds", strconv.Itoa(cfg.Core.DownloadTimeoutSeconds)})
		},
	})
	var netRoute, netProxy, netAccels string
	var netTimeout int
	netSetCmd := &cobra.Command{
		Use:  "set",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(*output)
			if err != nil {
				return wrapParameterError(err)
			}
			routeChanged := cmd.Flags().Changed("route")
			proxyChanged := cmd.Flags().Changed("proxy")
			accelsChanged := cmd.Flags().Changed("accelerators")
			timeoutChanged := cmd.Flags().Changed("timeout")
			if !routeChanged && !proxyChanged && !accelsChanged && !timeoutChanged {
				return wrapParameterError(errors.New(i18n.T("cli.core.err_network_empty")))
			}
			svc := service.NewCoreService()
			defer svc.Close()
			if routeChanged {
				if err := svc.SaveDownloadRoute(strings.ToLower(strings.TrimSpace(netRoute))); err != nil {
					return wrapParameterError(err)
				}
			}
			if proxyChanged || accelsChanged || timeoutChanged {
				cfg, err := loadConfigOrDefault()
				if err != nil {
					return wrapConfigError(err)
				}
				proxy := cfg.Core.Proxy
				if proxyChanged {
					proxy = netProxy
				}
				accels := cfg.Core.Accelerators
				if accelsChanged {
					accels = nil
					for _, raw := range strings.Split(netAccels, ",") {
						if u := strings.TrimSpace(raw); u != "" {
							accels = append(accels, coreinfra.Accelerator{URL: u, Metadata: true, Asset: true})
						}
					}
				}
				timeoutSec := cfg.Core.DownloadTimeoutSeconds
				if timeoutChanged {
					timeoutSec = netTimeout
				}
				if err := svc.SaveNetwork(proxy, accels, timeoutSec); err != nil {
					return wrapParameterError(err)
				}
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.T("cli.core.network_saved"), outputField{"saved", "true"})
		},
	}
	netSetCmd.Flags().StringVar(&netRoute, "route", "", "")
	netSetCmd.Flags().StringVar(&netProxy, "proxy", "", "")
	netSetCmd.Flags().StringVar(&netAccels, "accelerators", "", "")
	netSetCmd.Flags().IntVar(&netTimeout, "timeout", 0, "")
	netCmd.AddCommand(netSetCmd)
	netCmd.AddCommand(&cobra.Command{
		Use:  "probe [url]",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(*output)
			if err != nil {
				return wrapParameterError(err)
			}
			var targets []string
			if len(args) == 1 {
				targets = []string{strings.TrimSpace(args[0])}
			} else {
				for _, a := range service.DefaultAccelerators() {
					targets = append(targets, a.URL)
				}
			}
			type probeRow struct {
				URL       string `json:"url"`
				LatencyMS int64  `json:"latency_ms"`
				OK        bool   `json:"ok"`
				Error     string `json:"error,omitempty"`
			}
			rows := make([]probeRow, len(targets))
			var wg sync.WaitGroup
			for i, addr := range targets {
				wg.Add(1)
				go func(idx int, u string) {
					defer wg.Done()
					ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Second)
					defer cancel()
					dur, pErr := service.ProbeAccelerator(ctx, u)
					row := probeRow{URL: u, LatencyMS: dur.Milliseconds(), OK: pErr == nil}
					if pErr != nil {
						row.Error = pErr.Error()
					}
					rows[idx] = row
				}(i, addr)
			}
			wg.Wait()
			out := cmdOut(cmd)
			if format == outputFormatJSON {
				return writeJSON(out, map[string]any{"results": rows})
			}
			if format == outputFormatTable {
				tw := newTabWriter(out)
				_, _ = fmt.Fprintln(tw, "URL\tOK\tLATENCY_MS\tERROR")
				for _, r := range rows {
					_, _ = fmt.Fprintf(tw, "%s\t%t\t%d\t%s\n", r.URL, r.OK, r.LatencyMS, r.Error)
				}
				return tw.Flush()
			}
			for _, r := range rows {
				if r.OK {
					_, _ = fmt.Fprintf(out, "%s: %dms\n", r.URL, r.LatencyMS)
				} else {
					_, _ = fmt.Fprintf(out, "%s: ERROR (%s)\n", r.URL, r.Error)
				}
			}
			return nil
		},
	})

	// C16: core config show | set | clear
	cfgCmd := &cobra.Command{Use: "config"}
	cfgCmd.AddCommand(&cobra.Command{
		Use:  "show",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(*output)
			if err != nil {
				return wrapParameterError(err)
			}
			overrides, err := service.NewConfigService().ReadMihomoOverrides()
			if err != nil {
				return wrapConfigError(err)
			}
			masked := make(map[string]string, len(overrides))
			for k, v := range overrides {
				if k == "secret" && v != "" {
					masked[k] = "***"
				} else {
					masked[k] = v
				}
			}
			out := cmdOut(cmd)
			if format == outputFormatJSON {
				return writeJSON(out, map[string]any{"overrides": masked})
			}
			keys := make([]string, 0, len(masked))
			for k := range masked {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			if len(keys) == 0 {
				_, err = fmt.Fprintln(out, i18n.T("cli.core.config_empty"))
				return err
			}
			if format == outputFormatTable {
				tw := newTabWriter(out)
				_, _ = fmt.Fprintln(tw, "KEY\tVALUE")
				for _, k := range keys {
					_, _ = fmt.Fprintf(tw, "%s\t%s\n", k, masked[k])
				}
				return tw.Flush()
			}
			for _, k := range keys {
				_, _ = fmt.Fprintf(out, "%s=%s\n", k, masked[k])
			}
			return nil
		},
	})
	cfgCmd.AddCommand(&cobra.Command{
		Use:  "set <key> <value>",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return applyCoreConfigOverride(cmd, *output, args[0], args[1], false)
		},
	})
	cfgCmd.AddCommand(&cobra.Command{
		Use:  "clear <key>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return applyCoreConfigOverride(cmd, *output, args[0], "", true)
		},
	})

	// C17: API maintenance commands
	reloadCmd := &cobra.Command{
		Use:  "reload",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(*output)
			if err != nil {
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
			if err := client.ReloadConfigsAPI(); err != nil {
				return wrapNetworkError(err)
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.T("cli.core.reload_done"),
				outputField{"action", "reload"}, outputField{"result", "ok"})
		},
	}
	apiRestartCmd := &cobra.Command{
		Use:  "api-restart",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(*output)
			if err != nil {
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
			if err := client.RestartCore(); err != nil {
				return wrapNetworkError(err)
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.T("cli.core.api_restart_done"),
				outputField{"action", "api-restart"}, outputField{"result", "ok"})
		},
	}
	var upgradeChannel string
	apiUpgradeCmd := &cobra.Command{
		Use:  "api-upgrade",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(*output)
			if err != nil {
				return wrapParameterError(err)
			}
			ch := strings.ToLower(strings.TrimSpace(upgradeChannel))
			if ch == "auto" {
				ch = ""
			}
			if ch != "" && ch != "release" && ch != "alpha" {
				return wrapParameterError(errors.New(i18n.T("cli.core.err_upgrade_channel")))
			}
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
			}
			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			if err := client.UpgradeCore(ch); err != nil {
				return wrapNetworkError(err)
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.T("cli.core.api_upgrade_done"),
				outputField{"action", "api-upgrade"}, outputField{"channel", ch})
		},
	}
	apiUpgradeCmd.Flags().StringVar(&upgradeChannel, "channel", "", "")

	return []*cobra.Command{delCmd, extCmd, basicCmd, geoCmd, netCmd, cfgCmd, reloadCmd, apiRestartCmd, apiUpgradeCmd}
}

func applyCoreConfigOverride(cmd *cobra.Command, output, key, val string, clear bool) error {
	format, err := parseOutputFormat(output)
	if err != nil {
		return wrapParameterError(err)
	}
	key = strings.TrimSpace(key)
	if !clear {
		if err := service.ValidateMihomoOverride(key, val); err != nil {
			return wrapParameterError(err)
		}
	}
	cfgSvc := service.NewConfigService()
	overrides, err := cfgSvc.ReadMihomoOverrides()
	if err != nil {
		return wrapConfigError(err)
	}
	if overrides == nil {
		overrides = map[string]string{}
	}
	if clear {
		delete(overrides, key)
	} else {
		overrides[key] = val
	}
	cfg, err := loadConfigOrDefault()
	if err != nil {
		return wrapConfigError(err)
	}
	client, err := loadClientWithError(cfg)
	if err != nil {
		return wrapParameterError(err)
	}
	coreSvc := service.NewCoreService()
	defer coreSvc.Close()
	res := cfgSvc.ApplyMihomoOverrides(cmd.Context(), coreSvc, client, overrides)
	if res.Err != nil {
		return wrapGeneralError(res.Err)
	}
	displayVal := val
	if key == "secret" && displayVal != "" {
		displayVal = "***"
	}
	return writeFieldResult(cmdOut(cmd), format, i18n.Tf("cli.core.config_done", key),
		outputField{"key", key}, outputField{"value", displayVal}, outputField{"applied", strconv.FormatBool(res.Applied)})
}
