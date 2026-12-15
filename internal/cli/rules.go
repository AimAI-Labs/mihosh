package cli

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	domainrules "github.com/AimAI-Labs/mihosh/internal/domain/rules"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/cobra"
)

type ruleListOutput struct {
	Rules []model.Rule `json:"rules"`
}

type ruleMatchOutput struct {
	Target         string      `json:"target"`
	Matched        bool        `json:"matched"`
	Index          int         `json:"index"`
	Rule           *model.Rule `json:"rule,omitempty"`
	SkippedDynamic []string    `json:"skipped_dynamic,omitempty"`
}

func newRulesCommand() *cobra.Command {
	rulesCmd := &cobra.Command{
		Use: "rules",
	}

	var listOutputRaw string
	listCmd := &cobra.Command{
		Use:  "list",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(listOutputRaw)
			if err != nil {
				return wrapParameterError(err)
			}
			cfg, err := config.Load()
			if err != nil {
				c := config.DefaultConfig
				cfg = &c
			}
			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			resp, err := client.GetRules()
			if err != nil {
				return wrapNetworkError(fmt.Errorf("%s: %w", i18n.T("cli.rules.err_list"), err))
			}
			out := cmd.OutOrStdout()
			if out == nil {
				out = os.Stdout
			}
			return renderRulesList(out, resp.Rules, format)
		},
	}
	listCmd.Flags().StringVarP(&listOutputRaw, "output", "o", string(outputFormatPlain), "")

	var matchOutputRaw string
	var matchPort string
	var matchProcess string
	matchCmd := &cobra.Command{
		Use:  "match <target>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(matchOutputRaw)
			if err != nil {
				return wrapParameterError(err)
			}
			target := strings.TrimSpace(args[0])
			if target == "" {
				return wrapParameterError(fmt.Errorf("target cannot be empty"))
			}
			cfg, err := config.Load()
			if err != nil {
				c := config.DefaultConfig
				cfg = &c
			}
			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			resp, err := client.GetRules()
			if err != nil {
				return wrapNetworkError(fmt.Errorf("%s: %w", i18n.T("cli.rules.err_list"), err))
			}
			input := domainrules.ParseMatchTarget(target)
			if strings.TrimSpace(matchPort) != "" {
				input.Port = strings.TrimSpace(matchPort)
			}
			if strings.TrimSpace(matchProcess) != "" {
				input.Process = strings.TrimSpace(matchProcess)
			}
			res := domainrules.MatchRules(resp.Rules, nil, input)
			out := cmd.OutOrStdout()
			if out == nil {
				out = os.Stdout
			}
			return renderRulesMatch(out, target, res, format)
		},
	}
	matchCmd.Flags().StringVarP(&matchOutputRaw, "output", "o", string(outputFormatPlain), "")
	matchCmd.Flags().StringVar(&matchPort, "port", "", "")
	matchCmd.Flags().StringVar(&matchProcess, "process", "", "")

	var enableFlag bool
	var disableOutputRaw string
	disableCmd := &cobra.Command{
		Use:  "disable <index>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(disableOutputRaw)
			if err != nil {
				return wrapParameterError(err)
			}
			idx, err := strconv.Atoi(strings.TrimSpace(args[0]))
			if err != nil || idx < 0 {
				return wrapParameterError(fmt.Errorf("rule index must be a non-negative integer: %q", args[0]))
			}
			cfg, err := config.Load()
			if err != nil {
				c := config.DefaultConfig
				cfg = &c
			}
			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			disabled := !enableFlag
			if err := client.DisableRules(map[int]bool{idx: disabled}); err != nil {
				return wrapNetworkError(err)
			}
			out := cmd.OutOrStdout()
			if out == nil {
				out = os.Stdout
			}
			if format == outputFormatJSON {
				return writeJSON(out, map[string]any{"index": idx, "disabled": disabled})
			}
			if disabled {
				_, err = fmt.Fprintln(out, i18n.Tf("cli.rules.disabled_done", idx))
			} else {
				_, err = fmt.Fprintln(out, i18n.Tf("cli.rules.enabled_done", idx))
			}
			return err
		},
	}
	disableCmd.Flags().BoolVar(&enableFlag, "enable", false, "")
	disableCmd.Flags().StringVarP(&disableOutputRaw, "output", "o", string(outputFormatPlain), "")

	rulesCmd.AddCommand(listCmd, matchCmd, disableCmd)
	return rulesCmd
}

func renderRulesList(w io.Writer, ruleList []model.Rule, format outputFormat) error {
	switch format {
	case outputFormatJSON:
		return writeJSON(w, ruleListOutput{Rules: ruleList})
	case outputFormatTable:
		_, _ = fmt.Fprintf(w, "%-6s %-16s %-32s %-16s %s\n", "#", "TYPE", "PAYLOAD", "POLICY", "STATE")
		for i, r := range ruleList {
			state := "active"
			if r.IsDisabled() {
				state = "disabled"
			}
			_, _ = fmt.Fprintf(w, "%-6d %-16s %-32s %-16s %s\n", i, r.Type, r.Payload, r.Proxy, state)
		}
		return nil
	default:
		for i, r := range ruleList {
			tag := ""
			if r.IsDisabled() {
				tag = " [OFF]"
			}
			_, _ = fmt.Fprintf(w, "%d: %s,%s,%s%s\n", i, r.Type, r.Payload, r.Proxy, tag)
		}
		return nil
	}
}

func renderRulesMatch(w io.Writer, target string, res domainrules.MatchResult, format outputFormat) error {
	if format == outputFormatJSON {
		out := ruleMatchOutput{
			Target:         target,
			Matched:        res.Matched,
			Index:          res.Index,
			SkippedDynamic: res.SkippedDynamic,
		}
		if res.Matched {
			r := res.Rule
			out.Rule = &r
		}
		return writeJSON(w, out)
	}
	if res.Matched {
		_, _ = fmt.Fprintln(w, i18n.Tf("rules.match.matched", res.Index+1, res.Rule.Type, res.Rule.Payload, res.Rule.Proxy))
	} else {
		_, _ = fmt.Fprintln(w, i18n.T("rules.match.no_match"))
	}
	if len(res.SkippedDynamic) > 0 {
		_, _ = fmt.Fprintln(w, i18n.Tf("rules.match.dynamic_caveat", strings.Join(res.SkippedDynamic, ", ")))
	}
	return nil
}
