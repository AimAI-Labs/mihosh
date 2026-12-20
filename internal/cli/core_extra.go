package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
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

	return []*cobra.Command{delCmd, extCmd, basicCmd, geoCmd}
}
