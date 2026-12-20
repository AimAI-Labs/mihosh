package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	domainrules "github.com/AimAI-Labs/mihosh/internal/domain/rules"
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
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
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
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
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
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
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

	var addIndex int
	var addNoResolve bool
	var addOutputRaw string
	addCmd := &cobra.Command{
		Use:  "add <type> [payload] <proxy>",
		Args: cobra.RangeArgs(2, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(addOutputRaw)
			if err != nil {
				return wrapParameterError(err)
			}
			if addIndex < 0 {
				return wrapParameterError(errors.New(i18n.T("cli.rules.err_position")))
			}
			ruleType := normalizeRuleTypeForCLI(args[0])
			var payload, proxy string
			if ruleType == "MATCH" {
				if len(args) == 2 {
					proxy = strings.TrimSpace(args[1])
				} else {
					payload = strings.TrimSpace(args[1])
					proxy = strings.TrimSpace(args[2])
				}
			} else {
				if len(args) != 3 {
					return wrapParameterError(errors.New(i18n.T("cli.rules.err_add_args")))
				}
				payload = strings.TrimSpace(args[1])
				proxy = strings.TrimSpace(args[2])
			}
			if errKey, err := domainrules.ValidateFields(ruleType, payload, proxy, addNoResolve); err != nil {
				return wrapParameterError(errors.New(i18n.T(errKey)))
			}
			line := domainrules.BuildLine(ruleType, payload, proxy, addNoResolve)
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
			}
			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			index := addIndex
			if index == 0 {
				index = 1
			}
			res := service.NewConfigService().ApplyRuleEdit(cmd.Context(), nil, client, service.RuleEdit{
				Rule:  line,
				Index: index,
			})
			return finishRuleEditResult(cmd, format, "add", line, res)
		},
	}
	addCmd.Flags().IntVar(&addIndex, "index", 1, "")
	addCmd.Flags().BoolVar(&addNoResolve, "no-resolve", false, "")
	addCmd.Flags().StringVarP(&addOutputRaw, "output", "o", string(outputFormatPlain), "")

	var editType, editPayload, editProxy, editOutputRaw string
	var editNoResolve bool
	var editPosition int
	editCmd := &cobra.Command{
		Use:  "edit <index>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(editOutputRaw)
			if err != nil {
				return wrapParameterError(err)
			}
			idx, err := strconv.Atoi(strings.TrimSpace(args[0]))
			if err != nil || idx < 0 {
				return wrapParameterError(fmt.Errorf("rule index must be a non-negative integer: %q", args[0]))
			}
			if editPosition < 0 {
				return wrapParameterError(errors.New(i18n.T("cli.rules.err_position")))
			}
			typeChanged := cmd.Flags().Changed("type")
			payloadChanged := cmd.Flags().Changed("payload")
			proxyChanged := cmd.Flags().Changed("proxy")
			noResolveChanged := cmd.Flags().Changed("no-resolve")
			positionChanged := cmd.Flags().Changed("position")
			if !typeChanged && !payloadChanged && !proxyChanged && !noResolveChanged && !positionChanged {
				return wrapParameterError(errors.New(i18n.T("cli.rules.err_edit_empty")))
			}
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
			}
			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			resp, err := client.GetRules()
			if err != nil {
				return wrapNetworkError(fmt.Errorf("%s: %w", i18n.T("cli.rules.err_list"), err))
			}
			if idx >= len(resp.Rules) {
				return wrapParameterError(errors.New(i18n.Tf("cli.rules.err_index_range", idx, len(resp.Rules))))
			}
			target := resp.Rules[idx]
			origType := normalizeRuleTypeForCLI(target.Type)
			origNoResolve := lookupRuleNoResolve(origType, target.Payload, target.Proxy)
			matchLine := domainrules.BuildMatchLine(origType, target.Payload, target.Proxy, origNoResolve)

			nextType, nextPayload, nextProxy, nextNoResolve := origType, target.Payload, target.Proxy, origNoResolve
			if typeChanged {
				nextType = normalizeRuleTypeForCLI(editType)
			}
			if payloadChanged {
				nextPayload = strings.TrimSpace(editPayload)
			}
			if proxyChanged {
				nextProxy = strings.TrimSpace(editProxy)
			}
			if noResolveChanged {
				nextNoResolve = editNoResolve
			}
			if nextType == "MATCH" {
				nextPayload = ""
				nextNoResolve = false
			} else if !domainrules.IsIPRuleType(nextType) {
				nextNoResolve = false
			}
			if errKey, err := domainrules.ValidateFields(nextType, nextPayload, nextProxy, nextNoResolve); err != nil {
				return wrapParameterError(errors.New(i18n.T(errKey)))
			}
			newLine := domainrules.BuildLine(nextType, nextPayload, nextProxy, nextNoResolve)
			res := service.NewConfigService().ApplyRuleEdit(cmd.Context(), nil, client, service.RuleEdit{
				Match: matchLine,
				Rule:  newLine,
				Index: editPosition,
			})
			return finishRuleEditResult(cmd, format, "edit", newLine, res)
		},
	}
	editCmd.Flags().StringVar(&editType, "type", "", "")
	editCmd.Flags().StringVar(&editPayload, "payload", "", "")
	editCmd.Flags().StringVar(&editProxy, "proxy", "", "")
	editCmd.Flags().BoolVar(&editNoResolve, "no-resolve", false, "")
	editCmd.Flags().IntVar(&editPosition, "position", 0, "")
	editCmd.Flags().StringVarP(&editOutputRaw, "output", "o", string(outputFormatPlain), "")

	var deleteOutputRaw string
	deleteCmd := &cobra.Command{
		Use:  "delete <index>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(deleteOutputRaw)
			if err != nil {
				return wrapParameterError(err)
			}
			idx, err := strconv.Atoi(strings.TrimSpace(args[0]))
			if err != nil || idx < 0 {
				return wrapParameterError(fmt.Errorf("rule index must be a non-negative integer: %q", args[0]))
			}
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
			}
			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			resp, err := client.GetRules()
			if err != nil {
				return wrapNetworkError(fmt.Errorf("%s: %w", i18n.T("cli.rules.err_list"), err))
			}
			if idx >= len(resp.Rules) {
				return wrapParameterError(errors.New(i18n.Tf("cli.rules.err_index_range", idx, len(resp.Rules))))
			}
			target := resp.Rules[idx]
			origType := normalizeRuleTypeForCLI(target.Type)
			origNoResolve := lookupRuleNoResolve(origType, target.Payload, target.Proxy)
			matchLine := domainrules.BuildMatchLine(origType, target.Payload, target.Proxy, origNoResolve)
			res := service.NewConfigService().ApplyRuleEdit(cmd.Context(), nil, client, service.RuleEdit{
				Match: matchLine,
			})
			return finishRuleEditResult(cmd, format, "delete", matchLine, res)
		},
	}
	deleteCmd.Flags().StringVarP(&deleteOutputRaw, "output", "o", string(outputFormatPlain), "")

	rulesCmd.AddCommand(listCmd, matchCmd, disableCmd, addCmd, editCmd, deleteCmd)
	return rulesCmd
}

func normalizeRuleTypeForCLI(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if norm, ok := domainrules.NormalizeType(trimmed); ok {
		return norm
	}
	return strings.ToUpper(trimmed)
}

func lookupRuleNoResolve(normType, payload, proxy string) bool {
	flags := service.RuleNoResolveFlags()
	if len(flags) == 0 {
		return false
	}
	key, _ := domainrules.ParseKey(domainrules.BuildLine(normType, payload, proxy, false))
	return flags[key]
}

type ruleEditOutput struct {
	Action             string `json:"action"`
	Rule               string `json:"rule"`
	WriteOK            bool   `json:"write_ok"`
	Applied            bool   `json:"applied"`
	Restarted          bool   `json:"restarted,omitempty"`
	NeedsRestart       bool   `json:"needs_restart,omitempty"`
	Remote             bool   `json:"remote,omitempty"`
	RemoteNotPersisted bool   `json:"remote_not_persisted,omitempty"`
	Restored           bool   `json:"restored,omitempty"`
	BackupName         string `json:"backup_name,omitempty"`
}

func finishRuleEditResult(cmd *cobra.Command, format outputFormat, action, ruleLine string, res service.MihomoOverridesSaveResult) error {
	out := cmd.OutOrStdout()
	if out == nil {
		out = os.Stdout
	}
	payload := ruleEditOutput{
		Action:             action,
		Rule:               ruleLine,
		WriteOK:            res.WriteOK,
		Applied:            res.Applied,
		Restarted:          res.Restarted,
		NeedsRestart:       res.NeedsRestart,
		Remote:             res.Remote,
		RemoteNotPersisted: res.RemoteNotPersisted,
		Restored:           res.Restored,
		BackupName:         res.BackupName,
	}
	if res.Err != nil {
		if format == outputFormatJSON {
			_ = writeJSON(out, map[string]any{
				"action":   action,
				"rule":     ruleLine,
				"write_ok": res.WriteOK,
				"applied":  res.Applied,
				"restored": res.Restored,
				"remote":   res.Remote,
				"error":    res.Err.Error(),
			})
		}
		if errors.Is(res.Err, service.ErrRemoteRuleEditRequiresSubscription) || errors.Is(res.Err, service.ErrRuleEditTarget) {
			return wrapConfigError(res.Err)
		}
		return wrapGeneralError(res.Err)
	}
	switch format {
	case outputFormatJSON:
		return writeJSON(out, payload)
	case outputFormatTable:
		tw := newTabWriter(out)
		_, _ = fmt.Fprintln(tw, "ACTION\tRULE\tWRITE_OK\tAPPLIED\tRESTARTED\tNEEDS_RESTART\tREMOTE\tBACKUP")
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%t\t%t\t%t\t%t\t%t\t%s\n",
			payload.Action, payload.Rule, payload.WriteOK, payload.Applied, payload.Restarted, payload.NeedsRestart, payload.Remote, payload.BackupName)
		return tw.Flush()
	default:
		switch action {
		case "add":
			_, err := fmt.Fprintln(out, i18n.Tf("cli.rules.add_done", ruleLine))
			return err
		case "edit":
			_, err := fmt.Fprintln(out, i18n.Tf("cli.rules.edit_done", ruleLine))
			return err
		default:
			_, err := fmt.Fprintln(out, i18n.Tf("cli.rules.delete_done", ruleLine))
			return err
		}
	}
}

func renderRulesList(w io.Writer, ruleList []model.Rule, format outputFormat) error {
	switch format {
	case outputFormatJSON:
		if ruleList == nil {
			ruleList = []model.Rule{}
		}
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
