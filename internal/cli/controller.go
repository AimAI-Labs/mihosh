package cli

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/cobra"
)

type controllerOutput struct {
	Name      string `json:"name"`
	Address   string `json:"address"`
	Access    string `json:"access"`
	HasSecret bool   `json:"has_secret"`
}

func newControllerCommand() *cobra.Command {
	var output string
	cmd := &cobra.Command{Use: "controller"}
	cmd.PersistentFlags().StringVarP(&output, "output", "o", string(outputFormatPlain), "plain|table|json")

	cmd.AddCommand(&cobra.Command{
		Use:  "list",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			entries, err := service.ListSavedControllers()
			if err != nil {
				return wrapConfigError(err)
			}
			items := make([]controllerOutput, 0, len(entries))
			for _, e := range entries {
				items = append(items, controllerOutput{
					Name:      e.Name,
					Address:   e.Address,
					Access:    string(e.AccessMode()),
					HasSecret: strings.TrimSpace(e.Secret) != "",
				})
			}
			sort.Slice(items, func(i, j int) bool { return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name) })
			out := cmdOut(cmd)
			if format == outputFormatJSON {
				return writeJSON(out, map[string]any{"controllers": items})
			}
			if len(items) == 0 {
				_, err = fmt.Fprintln(out, i18n.T("cli.controller.empty"))
				return err
			}
			if format == outputFormatTable {
				tw := newTabWriter(out)
				_, _ = fmt.Fprintln(tw, "NAME\tADDRESS\tACCESS\tSECRET")
				for _, it := range items {
					sec := "unset"
					if it.HasSecret {
						sec = "set"
					}
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", it.Name, it.Address, it.Access, sec)
				}
				return tw.Flush()
			}
			for _, it := range items {
				_, _ = fmt.Fprintf(out, "%s\t%s\t[%s]\n", it.Name, it.Address, it.Access)
			}
			return nil
		},
	})

	var addSecret, addAccess string
	addCmd := &cobra.Command{
		Use:  "add <name> <address>",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			entry := service.SavedController{
				Name:    strings.TrimSpace(args[0]),
				Address: strings.TrimSpace(args[1]),
				Secret:  addSecret,
				Access:  strings.TrimSpace(addAccess),
			}
			if _, err := service.SaveControllerEntry("", entry); err != nil {
				return wrapParameterError(err)
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.Tf("cli.controller.saved", entry.Name),
				outputField{"name", entry.Name},
				outputField{"address", entry.Address},
				outputField{"access", string(entry.AccessMode())})
		},
	}
	addCmd.Flags().StringVar(&addSecret, "secret", "", "")
	addCmd.Flags().StringVar(&addAccess, "access", "read-only", "")

	var editNewName, editAddr, editSecret, editAccess string
	editCmd := &cobra.Command{
		Use:  "edit <name>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			if !cmd.Flags().Changed("new-name") && !cmd.Flags().Changed("address") && !cmd.Flags().Changed("secret") && !cmd.Flags().Changed("access") {
				return wrapParameterError(errors.New(i18n.T("cli.controller.err_edit_empty")))
			}
			existing, err := service.ResolveSavedController(args[0])
			if err != nil {
				return wrapParameterError(err)
			}
			updated := existing
			if cmd.Flags().Changed("new-name") {
				updated.Name = strings.TrimSpace(editNewName)
			}
			if cmd.Flags().Changed("address") {
				updated.Address = strings.TrimSpace(editAddr)
			}
			if cmd.Flags().Changed("secret") {
				updated.Secret = editSecret
			}
			if cmd.Flags().Changed("access") {
				updated.Access = strings.TrimSpace(editAccess)
			}
			if _, err := service.SaveControllerEntry(existing.Name, updated); err != nil {
				return wrapParameterError(err)
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.Tf("cli.controller.saved", updated.Name),
				outputField{"name", updated.Name},
				outputField{"address", updated.Address},
				outputField{"access", string(updated.AccessMode())})
		},
	}
	editCmd.Flags().StringVar(&editNewName, "new-name", "", "")
	editCmd.Flags().StringVar(&editAddr, "address", "", "")
	editCmd.Flags().StringVar(&editSecret, "secret", "", "")
	editCmd.Flags().StringVar(&editAccess, "access", "", "")

	cmd.AddCommand(addCmd, editCmd, &cobra.Command{
		Use:  "delete <name>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			name := strings.TrimSpace(args[0])
			if _, err := service.DeleteController(name); err != nil {
				return wrapConfigError(err)
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.Tf("cli.controller.deleted", name),
				outputField{"name", name}, outputField{"deleted", "true"})
		},
	}, &cobra.Command{
		Use:  "access <name> <read-only|runtime-control>",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			existing, err := service.ResolveSavedController(args[0])
			if err != nil {
				return wrapParameterError(err)
			}
			existing.Access = strings.TrimSpace(args[1])
			if _, err := service.SaveControllerEntry(existing.Name, existing); err != nil {
				return wrapParameterError(err)
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.Tf("cli.controller.access_done", existing.Name, string(existing.AccessMode())),
				outputField{"name", existing.Name}, outputField{"access", string(existing.AccessMode())})
		},
	}, &cobra.Command{
		Use:  "check <name>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			entry, err := service.ResolveSavedController(args[0])
			if err != nil {
				return wrapParameterError(err)
			}
			ver, err := service.CheckController(cmd.Context(), service.MihomoEndpoint{
				ExternalController: entry.Address,
				Secret:             entry.Secret,
			})
			if err != nil {
				return wrapNetworkError(err)
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.Tf("cli.controller.check_ok", entry.Name, ver),
				outputField{"name", entry.Name}, outputField{"version", ver}, outputField{"reachable", "true"})
		},
	})

	return cmd
}
