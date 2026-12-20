package cli

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/cobra"
)

func newGroupCommand() *cobra.Command {
	var output string
	cmd := &cobra.Command{Use: "group"}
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
			pinned := slices.Clone(cfg.PinnedGroups)
			hidden := slices.Clone(cfg.HiddenGroups)
			testURLs := make(map[string]string, len(cfg.GroupTestURLs))
			for k, v := range cfg.GroupTestURLs {
				testURLs[k] = v
			}
			out := cmdOut(cmd)
			if format == outputFormatJSON {
				if pinned == nil {
					pinned = []string{}
				}
				if hidden == nil {
					hidden = []string{}
				}
				return writeJSON(out, map[string]any{
					"pinned":    pinned,
					"hidden":    hidden,
					"test_urls": testURLs,
				})
			}
			names := make(map[string]struct{})
			for _, g := range pinned {
				names[g] = struct{}{}
			}
			for _, g := range hidden {
				names[g] = struct{}{}
			}
			for g := range testURLs {
				names[g] = struct{}{}
			}
			if len(names) == 0 {
				_, err = fmt.Fprintln(out, i18n.T("cli.group.empty"))
				return err
			}
			sorted := make([]string, 0, len(names))
			for g := range names {
				sorted = append(sorted, g)
			}
			sort.Strings(sorted)
			if format == outputFormatTable {
				tw := newTabWriter(out)
				_, _ = fmt.Fprintln(tw, "GROUP\tPINNED\tHIDDEN\tTEST_URL")
				for _, g := range sorted {
					_, _ = fmt.Fprintf(tw, "%s\t%t\t%t\t%s\n", g, slices.Contains(pinned, g), slices.Contains(hidden, g), testURLs[g])
				}
				return tw.Flush()
			}
			for _, g := range sorted {
				var tags []string
				if slices.Contains(pinned, g) {
					tags = append(tags, "pinned")
				}
				if slices.Contains(hidden, g) {
					tags = append(tags, "hidden")
				}
				if u := testURLs[g]; u != "" {
					tags = append(tags, "test_url="+u)
				}
				_, _ = fmt.Fprintf(out, "%s: %s\n", g, strings.Join(tags, ", "))
			}
			return nil
		},
	})

	makeToggle := func(action string, isPin, add bool) *cobra.Command {
		return &cobra.Command{
			Use:  action + " <group>",
			Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				format, err := parseOutputFormat(output)
				if err != nil {
					return wrapParameterError(err)
				}
				group := strings.TrimSpace(args[0])
				if group == "" {
					return wrapParameterError(errors.New(i18n.T("cli.group.err_name")))
				}
				cfg, err := loadConfigOrDefault()
				if err != nil {
					return wrapConfigError(err)
				}
				pinned := slices.Clone(cfg.PinnedGroups)
				hidden := slices.Clone(cfg.HiddenGroups)
				target := &pinned
				if !isPin {
					target = &hidden
				}
				idx := slices.Index(*target, group)
				if add && idx < 0 {
					*target = append(*target, group)
				} else if !add && idx >= 0 {
					*target = slices.Delete(*target, idx, idx+1)
				}
				if err := service.NewConfigService().UpdateGroupPrefs(pinned, hidden); err != nil {
					return wrapConfigError(err)
				}
				return writeFieldResult(cmdOut(cmd), format, i18n.Tf("cli.group.updated", group, action),
					outputField{"group", group}, outputField{"action", action})
			},
		}
	}

	var clearURL bool
	testURLCmd := &cobra.Command{
		Use:  "test-url <group> [url]",
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			group := strings.TrimSpace(args[0])
			if group == "" {
				return wrapParameterError(errors.New(i18n.T("cli.group.err_name")))
			}
			if !clearURL && len(args) == 1 {
				cfg, err := loadConfigOrDefault()
				if err != nil {
					return wrapConfigError(err)
				}
				current := ""
				if cfg.GroupTestURLs != nil {
					current = cfg.GroupTestURLs[group]
				}
				return writeFieldResult(cmdOut(cmd), format, current,
					outputField{"group", group}, outputField{"test_url", current})
			}
			if clearURL && len(args) > 1 {
				return wrapParameterError(errors.New(i18n.T("cli.group.err_clear_args")))
			}
			targetURL := ""
			if !clearURL {
				targetURL = strings.TrimSpace(args[1])
			}
			if err := service.NewConfigService().SetGroupTestURL(group, targetURL); err != nil {
				if errors.Is(err, service.ErrInvalidConfigValue) {
					return wrapParameterError(err)
				}
				return wrapConfigError(err)
			}
			return writeFieldResult(cmdOut(cmd), format, i18n.Tf("cli.group.test_url_done", group, targetURL),
				outputField{"group", group}, outputField{"test_url", targetURL})
		},
	}
	testURLCmd.Flags().BoolVar(&clearURL, "clear", false, "")

	cmd.AddCommand(
		makeToggle("pin", true, true),
		makeToggle("unpin", true, false),
		makeToggle("hide", false, true),
		makeToggle("unhide", false, false),
		testURLCmd,
	)
	return cmd
}
