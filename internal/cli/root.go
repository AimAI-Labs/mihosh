package cli

import (
	"errors"
	"fmt"
	"io"
	"os"

	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/bootstrap"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"
)

var controllerFlag string

var rootCmd = &cobra.Command{
	Use:           "mihosh",
	Version:       model.Version,
	SilenceErrors: true,
	SilenceUsage:  true,
	PreRunE: func(cmd *cobra.Command, args []string) error {
		return wrapParameterError(cobra.NoArgs(cmd, args))
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		// 默认行为：启动TUI界面。
		// 配置缺失（含首次启动）直接用默认值继续，不在启动期写文件；
		// 连接信息由 mihomo 配置文件自动发现。
		app := bootstrap.NewApp()
		defer app.Close()
		if app.ConfigErr == nil {
			i18n.SetLanguageOverride(app.Config.Language)
		}

		m := tui.NewModel(app)
		closeHistory, historyErr := m.OpenNoticeHistory()
		defer func() {
			if historyErr == nil {
				historyErr = closeHistory()
			}
			if historyErr != nil {
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), i18n.T("statusbar.history_unavailable"))
			}
		}()

		p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
		finalModel, err := p.Run()
		if fm, ok := finalModel.(tui.Model); ok {
			fm.Close()
			if text := fm.ExitNotice(); text != "" {
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), text)
			}
		} else {
			m.Close()
		}
		if app.CoreSvc != nil {
			writeNetworkRecoveryNotice(cmd.ErrOrStderr(), app.CoreSvc.CloseError())
		}
		if err != nil {
			return fmt.Errorf("%s: %w", i18n.T("cli.root.err_start"), err)
		}
		return nil
	},
}

func writeNetworkRecoveryNotice(w io.Writer, err error) {
	if err != nil {
		_, _ = fmt.Fprintln(w, i18n.T("cli.root.network_recovery"))
	}
}

func init() {
	rootCmd.PersistentFlags().StringVarP(&controllerFlag, "controller", "c", "", "")
	rootCmd.AddCommand(newCoreCommand())
	rootCmd.AddCommand(newSetupCommand())
	rootCmd.AddCommand(configCmd)
	rootCmd.AddCommand(listCmd)
	rootCmd.AddCommand(selectCmd)
	rootCmd.AddCommand(testCmd)
	rootCmd.AddCommand(testGroupCmd)
	rootCmd.AddCommand(connectionsCmd)
	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(modeCmd)
	rootCmd.AddCommand(statusCmd)
	rootCmd.AddCommand(serviceCmd)
	rootCmd.AddCommand(doctorCmd)
	rootCmd.AddCommand(proxyOnCmd)
	rootCmd.AddCommand(proxyOffCmd)
	rootCmd.AddCommand(newEnvCommand())
	rootCmd.AddCommand(newActivateCommand(), newProxyCommand())
	rootCmd.AddCommand(newDNSCommand())
	rootCmd.AddCommand(newSyncCommand())
	rootCmd.AddCommand(newSubscriptionCommand())
	rootCmd.AddCommand(newRulesCommand())
	rootCmd.AddCommand(newProviderCommand())
	rootCmd.AddCommand(newLogsCommand())
	rootCmd.AddCommand(newUnlockCommand())
	rootCmd.AddCommand(newRunCommand())
	rootCmd.AddCommand(newTraceCommand())
	rootCmd.AddCommand(newGroupCommand())
	rootCmd.AddCommand(newChainCommand())
	rootCmd.AddCommand(newSiteCommand())
	rootCmd.AddCommand(newControllerCommand())
	rootCmd.AddCommand(newUpdateCommand())
	rootCmd.AddCommand(newUninstallCommand())

	rootCmd.InitDefaultHelpCmd()
	rootCmd.InitDefaultHelpFlag()
	rootCmd.InitDefaultVersionFlag()
	// Cobra 会把根命令的用法函数传给子命令，保留子命令各自的用法和参数列表。
	defaultUsage := rootCmd.UsageFunc()
	rootCmd.SetUsageFunc(func(cmd *cobra.Command) error {
		if cmd.HasParent() {
			return defaultUsage(cmd)
		}
		return writeRootUsage(cmd)
	})
}

func writeRootUsage(cmd *cobra.Command) error {
	var commands strings.Builder
	commands.WriteString(i18n.T("cli.root.commands"))
	for _, child := range cmd.Commands() {
		if child.IsAvailableCommand() || child.Name() == "help" {
			fmt.Fprintf(&commands, "\n  %-*s %s", child.NamePadding(), child.Name(), child.Short)
		}
	}
	usage := strings.Join([]string{
		i18n.T("cli.root.usage"),
		i18n.T("cli.root.flags") + "\n" + strings.TrimRight(cmd.LocalFlags().FlagUsages(), "\n"),
		i18n.T("cli.root.options"),
		i18n.T("cli.root.examples"),
		commands.String(),
		i18n.T("cli.root.more"),
	}, "\n\n")
	_, err := fmt.Fprintln(cmd.OutOrStderr(), usage)
	return err
}

// Execute 执行命令
func Execute() {
	os.Exit(executeRootCommand(rootCmd, os.Stderr))
}

func executeRootCommand(root *cobra.Command, stderr io.Writer) int {
	i18n.Init()
	if cfg, err := config.Load(); err == nil && cfg != nil && cfg.Language != "" {
		i18n.SetLanguageOverride(cfg.Language)
	}
	localizeCommands()
	if err := root.Execute(); err != nil {
		_, _ = fmt.Fprintln(stderr, renderCommandError(err))
		return exitCodeForError(err)
	}
	return exitCodeOK
}

func loadConfigOrDefault() (*config.Config, error) {
	cfg, err := config.Load()
	if errors.Is(err, config.ErrConfigNotFound) {
		defaults := config.DefaultConfig
		return &defaults, nil
	}
	return cfg, err
}

// loadClient 统一构造 API Client：从 mihomo 配置文件解析连接信息，
// 超时取自 Mihosh 配置（加载失败则回退默认）。供所有 CLI 子命令复用，
// 避免各处重复 api.NewClient + endpoint 解析。
func loadClient(cfg *config.Config) *api.Client {
	return bootstrap.NewClient(cfg)
}

func loadClientWithError(cfg *config.Config) (*api.Client, error) {
	if name := strings.TrimSpace(controllerFlag); name != "" {
		entry, err := service.ResolveSavedController(name)
		if err != nil {
			return nil, err
		}
		timeout := config.DefaultConfig.Timeout
		if cfg != nil && cfg.Timeout > 0 {
			timeout = cfg.Timeout
		}
		client := api.NewClient(config.MihomoEndpoint{
			ExternalController: entry.Address,
			Secret:             entry.Secret,
		}, timeout)
		client.UpdateAccess(entry.Address, entry.Secret, entry.AccessMode())
		return client, nil
	}
	return bootstrap.NewClient(cfg), nil
}

func resolveCommandEndpoint(cfg *config.Config, client *api.Client) (config.MihomoEndpoint, error) {
	if strings.TrimSpace(controllerFlag) == "" {
		return config.ResolveMihomoEndpoint(), nil
	}
	if client == nil {
		var err error
		client, err = loadClientWithError(cfg)
		if err != nil {
			return config.MihomoEndpoint{}, wrapParameterError(err)
		}
	}
	ep := client.EndpointSnapshot()
	if ep.MixedPort <= 0 {
		if mc, err := client.GetConfigs(); err == nil && mc != nil {
			if mc.MixedPort > 0 {
				ep.MixedPort = mc.MixedPort
			} else if mc.Port > 0 {
				ep.MixedPort = mc.Port
			}
		}
	}
	if ep.MixedPort <= 0 {
		ep.MixedPort = config.DefaultMihomoEndpoint.MixedPort
	}
	return ep, nil
}

func localizeCommands() {
	if rules, _, err := rootCmd.Find([]string{"rules"}); err == nil && rules != nil {
		rules.Short = i18n.T("cli.rules.short")
		for _, action := range rules.Commands() {
			if key := "cli.rules." + action.Name() + ".short"; i18n.T(key) != key {
				action.Short = i18n.T(key)
			}
			for _, flag := range []string{"index", "no-resolve", "type", "payload", "proxy", "position", "port", "process", "enable", "output"} {
				if option := action.Flags().Lookup(flag); option != nil {
					key := "cli.rules.flag_" + strings.ReplaceAll(flag, "-", "_")
					if label := i18n.T(key); label != key {
						option.Usage = label
					}
				}
			}
		}
	}
	if sub, _, err := rootCmd.Find([]string{"sub"}); err == nil {
		sub.Short = i18n.T("cli.sub.short")
		for _, action := range sub.Commands() {
			action.Short = i18n.T("cli.sub." + action.Name())
			for _, flag := range []string{
				"stdin", "all", "template", "use-proxy", "user-agent", "skip-tls-verify", "interval", "fetch",
				"proxy", "direct", "name", "source", "global", "edit", "editor", "apply", "file", "clear", "show",
				"activated", "ignore-indent", "ignore-whitespace", "ignore-format", "ignore-punctuation", "diff",
			} {
				if option := action.Flags().Lookup(flag); option != nil {
					key := "cli.sub.flag_" + strings.ReplaceAll(flag, "-", "_")
					if label := i18n.T(key); label != key {
						option.Usage = label
					}
				}
			}
		}
	}
	if activate, _, err := rootCmd.Find([]string{"activate"}); err == nil {
		activate.Short = i18n.T("cli.activate.short")
	}
	if proxy, _, err := rootCmd.Find([]string{"proxy"}); err == nil {
		proxy.Short = i18n.T("cli.proxy.short")
		for _, action := range proxy.Commands() {
			action.Short = i18n.T("cli.proxy." + action.Name() + ".short")
		}
	}
	if env, _, err := rootCmd.Find([]string{"env"}); err == nil {
		env.Short, env.Long = i18n.T("cli.env.short"), i18n.T("cli.env.long")
	}
	if core, _, err := rootCmd.Find([]string{"core"}); err == nil {
		core.Short = i18n.T("cli.core.short")
		for _, child := range core.Commands() {
			child.Short = i18n.T("core.action." + child.Name())
			if child.Name() == "network-recover" {
				child.Short = i18n.T("core.action.recover")
			}
			if key := "cli.core." + child.Name() + ".short"; i18n.T(key) != key {
				child.Short = i18n.T(key)
			}
			for _, nested := range child.Commands() {
				prefix := "core.network."
				if child.Name() == "service" {
					prefix = "core.service."
				}
				if key := "cli.core." + child.Name() + "." + nested.Name() + ".short"; i18n.T(key) != key {
					nested.Short = i18n.T(key)
				} else if label := i18n.T(prefix + nested.Name()); label != prefix+nested.Name() {
					nested.Short = label
				}
			}
			for _, flagName := range []string{"version", "file", "sha256", "address", "secret", "port", "api", "route", "proxy", "accelerators", "timeout", "channel"} {
				if flag := child.Flags().Lookup(flagName); flag != nil {
					if label := i18n.T("cli.core." + flagName); label != "cli.core."+flagName {
						flag.Usage = label
					}
				}
			}
		}
	}
	if setup, _, err := rootCmd.Find([]string{"setup"}); err == nil {
		setup.Short = i18n.T("cli.setup.short")
		if f := setup.Flags().Lookup("start"); f != nil {
			f.Usage = i18n.T("cli.setup.flag_start")
		}
	}
	if tr, _, err := rootCmd.Find([]string{"trace"}); err == nil && tr != nil {
		tr.Short = i18n.T("cli.trace.short")
		tr.Long = i18n.T("cli.trace.long")
		for _, flag := range []string{"type", "port", "process", "probe", "output"} {
			if f := tr.Flags().Lookup(flag); f != nil {
				f.Usage = i18n.T("cli.trace.flag_" + flag)
			}
		}
	}
	if dns, _, err := rootCmd.Find([]string{"dns"}); err == nil && dns != nil {
		dns.Short = i18n.T("cli.dns.short")
		if q, _, qErr := dns.Find([]string{"query"}); qErr == nil && q != nil {
			q.Short = i18n.T("cli.dns.query.short")
			q.Long = i18n.T("cli.dns.query.long")
			if f := q.Flags().Lookup("type"); f != nil {
				f.Usage = i18n.T("cli.dns.query.flag_type")
			}
			if f := q.Flags().Lookup("output"); f != nil {
				f.Usage = i18n.T("cli.dns.query.flag_output")
			}
		}
		if fl, _, fErr := dns.Find([]string{"flush"}); fErr == nil && fl != nil {
			fl.Short = i18n.T("cli.dns.flush.short")
			if f := fl.Flags().Lookup("fakeip"); f != nil {
				f.Usage = i18n.T("cli.dns.flush.flag_fakeip")
			}
			if f := fl.Flags().Lookup("all"); f != nil {
				f.Usage = i18n.T("cli.dns.flush.flag_all")
			}
			if f := fl.Flags().Lookup("output"); f != nil {
				f.Usage = i18n.T("cli.dns.query.flag_output")
			}
		}
	}
	if syncCmd, _, err := rootCmd.Find([]string{"sync"}); err == nil && syncCmd != nil {
		syncCmd.Short = i18n.T("cli.sync.short")
		for _, subName := range []string{"export", "import", "push", "pull", "status", "config"} {
			if sub, _, subErr := syncCmd.Find([]string{subName}); subErr == nil && sub != nil {
				sub.Short = i18n.T("cli.sync." + subName + ".short")
				if f := sub.Flags().Lookup("output"); f != nil {
					f.Usage = i18n.T("cli.sync.flag_output")
				}
				if f := sub.Flags().Lookup("dsn"); f != nil {
					f.Usage = i18n.T("cli.sync.flag_dsn")
				}
				if f := sub.Flags().Lookup("key"); f != nil {
					f.Usage = i18n.T("cli.sync.flag_key")
				}
				if f := sub.Flags().Lookup("no-redact"); f != nil {
					f.Usage = i18n.T("cli.sync.flag_no_redact")
				}
				if f := sub.Flags().Lookup("clear-dsn"); f != nil {
					f.Usage = i18n.T("cli.sync.flag_clear_dsn")
				}
			}
		}
	}
	if ctrlCmd, _, err := rootCmd.Find([]string{"controller"}); err == nil && ctrlCmd != nil {
		ctrlCmd.Short = i18n.T("cli.controller.short")
		for _, sub := range ctrlCmd.Commands() {
			if key := "cli.controller." + sub.Name() + ".short"; i18n.T(key) != key {
				sub.Short = i18n.T(key)
			}
			for _, flagName := range []string{"secret", "access", "new-name", "address"} {
				if f := sub.Flags().Lookup(flagName); f != nil {
					f.Usage = i18n.T("cli.controller.flag_" + strings.ReplaceAll(flagName, "-", "_"))
				}
			}
		}
	}
	if updateCmd, _, err := rootCmd.Find([]string{"update"}); err == nil && updateCmd != nil {
		updateCmd.Short = i18n.T("cli.update.short")
		updateCmd.Long = i18n.T("cli.update.long")
		if f := updateCmd.Flags().Lookup("check"); f != nil {
			f.Usage = i18n.T("cli.update.flag_check")
		}
		if f := updateCmd.Flags().Lookup("output"); f != nil {
			f.Usage = i18n.T("cli.update.flag_output")
		}
	}
	if uninstallCmd, _, err := rootCmd.Find([]string{"uninstall"}); err == nil && uninstallCmd != nil {
		uninstallCmd.Short = i18n.T("cli.uninstall.short")
		uninstallCmd.Long = i18n.T("cli.uninstall.long")
		if f := uninstallCmd.Flags().Lookup("keep-config"); f != nil {
			f.Usage = i18n.T("cli.uninstall.flag_keep_config")
		}
		if f := uninstallCmd.Flags().Lookup("yes"); f != nil {
			f.Usage = i18n.T("cli.uninstall.flag_yes")
		}
		if f := uninstallCmd.Flags().Lookup("dry-run"); f != nil {
			f.Usage = i18n.T("cli.uninstall.flag_dry_run")
		}
		if f := uninstallCmd.Flags().Lookup("output"); f != nil {
			f.Usage = i18n.T("cli.uninstall.flag_output")
		}
	}
	rootCmd.Short = i18n.T("cli.root.short")
	rootCmd.Long = i18n.T("cli.root.long")
	rootCmd.Flags().Lookup("help").Usage = i18n.T("cli.root.flag_help")
	if f := rootCmd.Flags().Lookup("version"); f != nil {
		f.Usage = i18n.T("cli.root.flag_version")
	}
	for _, name := range []string{"help", "logs", "provider", "run", "unlock"} {
		if cmd, _, err := rootCmd.Find([]string{name}); err == nil {
			cmd.Short = i18n.T("cli." + name + ".short")
		}
	}
	if f := rootCmd.PersistentFlags().Lookup("controller"); f != nil {
		f.Usage = i18n.T("cli.root.flag_controller")
	}

	statusCmd.Short = i18n.T("cli.status.short")
	statusCmd.Long = i18n.T("cli.status.long")

	configCmd.Short = i18n.T("cli.config.short")
	configShowCmd.Short = i18n.T("cli.config.show.short")
	configShowCmd.Long = i18n.T("cli.config.show.long")
	configSetCmd.Short = i18n.T("cli.config.set.short")
	configSetCmd.Long = i18n.T("cli.config.set.long")
	configEditCmd.Short = i18n.T("cli.config.edit.short")
	configEditCmd.Long = i18n.T("cli.config.edit.long")

	connectionsCmd.Short = i18n.T("cli.connections.short")
	connectionsCmd.Long = i18n.T("cli.connections.long")

	listCmd.Short = i18n.T("cli.list.short")
	listCmd.Long = i18n.T("cli.list.long")

	modeCmd.Short = i18n.T("cli.mode.short")
	modeCmd.Long = i18n.T("cli.mode.long")

	selectCmd.Short = i18n.T("cli.select.short")
	selectCmd.Long = i18n.T("cli.select.long")

	testCmd.Use = i18n.T("cli.test.use")
	testCmd.Short = i18n.T("cli.test.short")
	testCmd.Long = i18n.T("cli.test.long")
	testGroupCmd.Short = i18n.T("cli.test_group.short")

	versionCmd.Short = i18n.T("cli.version.short")
	versionCmd.Long = i18n.T("cli.version.long")

	// cobra generated completion command
	if completionCmd, _, err := rootCmd.Find([]string{"completion"}); err == nil && completionCmd != nil {
		completionCmd.Short = i18n.T("cli.completion.short")
		completionCmd.Long = i18n.T("cli.completion.long")
	}

	serviceCmd.Short = i18n.T("cli.service.short")
	serviceCmd.Long = i18n.T("cli.service.long")
	if c, _, err := serviceCmd.Find([]string{"logs"}); err == nil && c != nil {
		c.Short = i18n.T("cli.service.logs.short")
		if f := c.Flags().Lookup("lines"); f != nil {
			f.Usage = i18n.T("cli.service.logs.flag_lines")
		}
		if f := c.Flags().Lookup("follow"); f != nil {
			f.Usage = i18n.T("cli.service.logs.flag_follow")
		}
	}
	for _, action := range []string{"start", "stop", "restart", "enable", "disable", "status"} {
		if c, _, err := serviceCmd.Find([]string{action}); err == nil && c != nil {
			c.Short = i18n.T("cli.service.action." + action)
		}
	}

	doctorCmd.Short = i18n.T("cli.doctor.short")
	doctorCmd.Long = i18n.T("cli.doctor.long")

	proxyOnCmd.Short = i18n.T("cli.proxy.on.short")
	proxyOnCmd.Long = i18n.T("cli.proxy.on.long")
	proxyOffCmd.Short = i18n.T("cli.proxy.off.short")
	proxyOffCmd.Long = i18n.T("cli.proxy.off.long")

	// Set flag descriptions
	for _, cmd := range []*cobra.Command{modeCmd, selectCmd, configSetCmd} {
		cmd.Flags().Lookup("output").Usage = i18n.T("cli.status.flag_output")
	}
	if f := selectCmd.Flags().Lookup("unfix"); f != nil {
		f.Usage = i18n.T("cli.select.flag_unfix")
	}
	if f := selectCmd.Flags().Lookup("fastest"); f != nil {
		f.Usage = i18n.T("cli.select.flag_fastest")
	}
	if f := selectCmd.Flags().Lookup("retest"); f != nil {
		f.Usage = i18n.T("cli.select.flag_retest")
	}
	if f := selectCmd.Flags().Lookup("no-disconnect"); f != nil {
		f.Usage = i18n.T("cli.select.flag_no_disconnect")
	}
	if f := modeCmd.Flags().Lookup("no-disconnect"); f != nil {
		f.Usage = i18n.T("cli.select.flag_no_disconnect")
	}
	if f := doctorCmd.Flags().Lookup("probe"); f != nil {
		f.Usage = i18n.T("cli.doctor.flag_probe")
	}
	if grp, _, err := rootCmd.Find([]string{"group"}); err == nil && grp != nil {
		grp.Short = i18n.T("cli.group.short")
		for _, sub := range grp.Commands() {
			if key := "cli.group." + sub.Name() + ".short"; i18n.T(key) != key {
				sub.Short = i18n.T(key)
			}
			if f := sub.Flags().Lookup("clear"); f != nil {
				f.Usage = i18n.T("cli.group.flag_clear")
			}
		}
	}
	if ch, _, err := rootCmd.Find([]string{"chain"}); err == nil && ch != nil {
		ch.Short = i18n.T("cli.chain.short")
		for _, sub := range ch.Commands() {
			if key := "cli.chain." + sub.Name() + ".short"; i18n.T(key) != key {
				sub.Short = i18n.T(key)
			}
		}
	}
	if st, _, err := rootCmd.Find([]string{"site"}); err == nil && st != nil {
		st.Short = i18n.T("cli.site.short")
		for _, sub := range st.Commands() {
			if key := "cli.site." + sub.Name() + ".short"; i18n.T(key) != key {
				sub.Short = i18n.T(key)
			}
			if f := sub.Flags().Lookup("icon"); f != nil {
				f.Usage = i18n.T("cli.site.flag_icon")
			}
		}
	}
	if lg, _, err := rootCmd.Find([]string{"logs"}); err == nil && lg != nil {
		if f := lg.Flags().Lookup("filter"); f != nil {
			f.Usage = i18n.T("cli.logs.flag_filter")
		}
		if f := lg.Flags().Lookup("export"); f != nil {
			f.Usage = i18n.T("cli.logs.flag_export")
		}
	}
	if ul, _, err := rootCmd.Find([]string{"unlock"}); err == nil && ul != nil {
		if f := ul.Flags().Lookup("nodes"); f != nil {
			f.Usage = i18n.T("cli.unlock.flag_nodes")
		}
		if f := ul.Flags().Lookup("list-nodes"); f != nil {
			f.Usage = i18n.T("cli.unlock.flag_list_nodes")
		}
	}
	if closeCmd, _, err := connectionsCmd.Find([]string{"close"}); err == nil && closeCmd != nil {
		closeCmd.Short = i18n.T("cli.connections.close.short")
		for _, flag := range []string{"all", "process", "src", "proto", "chain", "output"} {
			if f := closeCmd.Flags().Lookup(flag); f != nil {
				f.Usage = i18n.T("cli.connections.flag_" + flag)
			}
		}
	}
	if f := statusCmd.Flags().Lookup("output"); f != nil {
		f.Usage = i18n.T("cli.status.flag_output")
	}
	if f := statusCmd.Flags().Lookup("format"); f != nil {
		f.Usage = i18n.T("cli.status.flag_format")
	}
	if f := statusCmd.Flags().Lookup("compact"); f != nil {
		f.Usage = i18n.T("cli.status.flag_compact")
	}
	if f := statusCmd.Flags().Lookup("cache-ttl"); f != nil {
		f.Usage = i18n.T("cli.status.flag_cache_ttl")
	}
	if f := configShowCmd.Flags().Lookup("output"); f != nil {
		f.Usage = i18n.T("cli.config.show.flag_output")
	}
	if f := configEditCmd.Flags().Lookup("editor"); f != nil {
		f.Usage = i18n.T("cli.config.edit.flag_editor")
	}
	if f := configEditCmd.Flags().Lookup("path"); f != nil {
		f.Usage = i18n.T("cli.config.edit.flag_path")
	}
	if f := connectionsCmd.Flags().Lookup("output"); f != nil {
		f.Usage = i18n.T("cli.connections.flag_output")
	}
	if f := listCmd.Flags().Lookup("output"); f != nil {
		f.Usage = i18n.T("cli.list.flag_output")
	}
	if f := testCmd.Flags().Lookup("output"); f != nil {
		f.Usage = i18n.T("cli.test.flag_output")
	}
	if f := versionCmd.Flags().Lookup("output"); f != nil {
		f.Usage = i18n.T("cli.version.flag_output")
	}
	if f := serviceCmd.PersistentFlags().Lookup("unit"); f != nil {
		f.Usage = i18n.T("cli.service.flag_unit")
	}
	if f := doctorCmd.Flags().Lookup("output"); f != nil {
		f.Usage = i18n.T("cli.doctor.flag_output")
	}
}
