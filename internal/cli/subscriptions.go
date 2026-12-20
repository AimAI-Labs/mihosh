package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
)

type subscriptionOutput struct {
	UID          string                           `json:"uid"`
	Name         string                           `json:"name"`
	SourceKind   string                           `json:"source_kind"`
	Active       bool                             `json:"active"`
	LastSuccess  int64                            `json:"last_success,omitempty"`
	LastAttempt  int64                            `json:"last_attempt,omitempty"`
	UpdateStatus string                           `json:"update_status,omitempty"`
	ApplyStatus  string                           `json:"apply_status,omitempty"`
	LastDiff     *service.SubscriptionDiffSummary `json:"last_diff,omitempty"`
	Health       *service.SubscriptionHealth      `json:"health,omitempty"`
}

func newSubscriptionCommand() *cobra.Command {
	var output string
	sub := &cobra.Command{Use: "sub"}
	sub.PersistentFlags().StringVarP(&output, "output", "o", string(outputFormatPlain), "plain|table|json")
	sub.AddCommand(&cobra.Command{
		Use:  "list",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			profiles, active, err := service.NewProfileService(nil).ListProfiles()
			if err != nil {
				return wrapConfigError(errors.New(i18n.T("cli.sub.err_load")))
			}
			records := make([]subscriptionOutput, 0, len(profiles))
			rows := make([][]string, 0, len(profiles))
			for _, p := range profiles {
				apply := p.Update.Apply
				if active != p.UID && apply == service.ProfileApplyApplied {
					apply = "waiting"
				}
				record := subscriptionOutput{
					UID: p.UID, Name: subscriptionLabel(p.Name), SourceKind: p.Source.Kind.String(),
					Active: active == p.UID, LastSuccess: p.UpdatedAt, LastAttempt: p.Update.AttemptAt / 1_000_000_000,
					UpdateStatus: p.Update.Fetch, ApplyStatus: apply,
					LastDiff: p.Update.LastDiff, Health: service.EvaluateSubscriptionHealth(p.Usage, time.Now()),
				}
				records = append(records, record)
				rows = append(rows, []string{record.UID, record.Name, record.SourceKind, strconv.FormatBool(record.Active),
					formatSubscriptionTime(record.LastSuccess), formatSubscriptionTime(record.LastAttempt), record.UpdateStatus, record.ApplyStatus})
			}
			return writeSubscriptionOutput(cmd.OutOrStdout(), format, records,
				[]string{"UID", "NAME", "SOURCE", "ACTIVE", "LAST_SUCCESS", "LAST_ATTEMPT", "UPDATE", "APPLY"}, rows)
		},
	})

	var stdin bool
	var fromTemplate bool
	var addUseProxy bool
	var addUserAgent string
	var addSkipTLS bool
	var addInterval int
	var addFetch bool
	add := &cobra.Command{
		Use:  "add <name> [source]",
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			if addInterval < 0 {
				return wrapParameterError(errors.New(i18n.T("cli.sub.err_interval")))
			}
			name := strings.TrimSpace(args[0])
			if name == "" {
				return wrapParameterError(errors.New(i18n.T("cli.sub.err_name")))
			}
			svc := service.NewProfileService(nil)
			var p service.Profile
			if fromTemplate {
				if stdin || len(args) != 1 {
					return wrapParameterError(errors.New(i18n.T("cli.sub.err_template_args")))
				}
				p, err = svc.AddProfileFromTemplate(name)
			} else {
				if (stdin && len(args) != 1) || (!stdin && len(args) != 2) {
					return wrapParameterError(errors.New(i18n.T("cli.sub.err_source_args")))
				}
				source, srcErr := subscriptionSource(cmd.InOrStdin(), args[1:], stdin)
				if srcErr != nil {
					return wrapParameterError(srcErr)
				}
				if source.Kind == service.SourceRemote {
					source.UseProxy = addUseProxy
					source.UserAgent = strings.TrimSpace(addUserAgent)
					source.InsecureSkipVerify = addSkipTLS
					source.UpdateInterval = addInterval
				}
				p, err = svc.AddProfile(name, source)
			}
			if errors.Is(err, service.ErrDuplicateProfileName) {
				return wrapConfigError(errors.New(i18n.T("sub.err.duplicate_name")))
			}
			if err != nil {
				return wrapConfigError(errors.New(i18n.T("cli.sub.err_add")))
			}
			stage := "added"
			if addFetch && p.Source.Kind == service.SourceRemote {
				updateRes, updateErr := svc.UpdateProfile(cmd.Context(), p.UID)
				if updateErr != nil {
					stage = updateRes.Stage
				} else if updateRes.Stage != "" {
					stage = updateRes.Stage
				}
			}
			return writeFieldResult(cmd.OutOrStdout(), format, p.UID+"\t"+subscriptionLabel(p.Name),
				outputField{"uid", p.UID}, outputField{"name", subscriptionLabel(p.Name)}, outputField{"stage", stage})
		},
	}
	add.Flags().BoolVar(&stdin, "stdin", false, "")
	add.Flags().BoolVar(&fromTemplate, "template", false, "")
	add.Flags().BoolVar(&addUseProxy, "use-proxy", false, "")
	add.Flags().StringVar(&addUserAgent, "user-agent", "", "")
	add.Flags().BoolVar(&addSkipTLS, "skip-tls-verify", false, "")
	add.Flags().IntVar(&addInterval, "interval", 0, "")
	add.Flags().BoolVar(&addFetch, "fetch", false, "")
	sub.AddCommand(add)

	var editName, editSource, editUserAgent string
	var editUseProxy, editSkipTLS bool
	var editInterval int
	editCmd := &cobra.Command{
		Use:  "edit <name-or-id>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			nameChanged := cmd.Flags().Changed("name")
			sourceChanged := cmd.Flags().Changed("source")
			proxyChanged := cmd.Flags().Changed("use-proxy")
			uaChanged := cmd.Flags().Changed("user-agent")
			skipChanged := cmd.Flags().Changed("skip-tls-verify")
			intervalChanged := cmd.Flags().Changed("interval")
			if !nameChanged && !sourceChanged && !proxyChanged && !uaChanged && !skipChanged && !intervalChanged {
				return wrapParameterError(errors.New(i18n.T("cli.sub.err_edit_empty")))
			}
			if intervalChanged && editInterval < 0 {
				return wrapParameterError(errors.New(i18n.T("cli.sub.err_interval")))
			}
			svc := service.NewProfileService(nil)
			uid, err := lookupSubscription(svc, args[0])
			if err != nil {
				return err
			}
			profiles, _, err := svc.ListProfiles()
			if err != nil {
				return wrapConfigError(errors.New(i18n.T("cli.sub.err_load")))
			}
			var current service.Profile
			for _, p := range profiles {
				if p.UID == uid {
					current = p
					break
				}
			}
			nextName := current.Name
			if nameChanged {
				nextName = strings.TrimSpace(editName)
				if nextName == "" {
					return wrapParameterError(errors.New(i18n.T("cli.sub.err_name")))
				}
			}
			nextSrc := current.Source
			if sourceChanged {
				nextSrc, err = subscriptionSource(cmd.InOrStdin(), []string{editSource}, false)
				if err != nil {
					return wrapParameterError(err)
				}
				if nextSrc.Kind == service.SourceRemote {
					nextSrc.UseProxy = current.Source.UseProxy
					nextSrc.UserAgent = current.Source.UserAgent
					nextSrc.InsecureSkipVerify = current.Source.InsecureSkipVerify
					nextSrc.UpdateInterval = current.Source.UpdateInterval
				}
			}
			if proxyChanged {
				nextSrc.UseProxy = editUseProxy
			}
			if uaChanged {
				nextSrc.UserAgent = strings.TrimSpace(editUserAgent)
			}
			if skipChanged {
				nextSrc.InsecureSkipVerify = editSkipTLS
			}
			if intervalChanged {
				nextSrc.UpdateInterval = editInterval
			}
			if err := svc.EditProfile(uid, nextName, nextSrc); err != nil {
				if errors.Is(err, service.ErrDuplicateProfileName) {
					return wrapConfigError(errors.New(i18n.T("sub.err.duplicate_name")))
				}
				return wrapConfigError(fmt.Errorf("%s: %w", i18n.T("cli.sub.err_edit"), err))
			}
			return writeFieldResult(cmd.OutOrStdout(), format, uid+"\t"+subscriptionLabel(nextName),
				outputField{"uid", uid}, outputField{"name", subscriptionLabel(nextName)}, outputField{"stage", "edited"})
		},
	}
	editCmd.Flags().StringVar(&editName, "name", "", "")
	editCmd.Flags().StringVar(&editSource, "source", "", "")
	editCmd.Flags().BoolVar(&editUseProxy, "use-proxy", false, "")
	editCmd.Flags().StringVar(&editUserAgent, "user-agent", "", "")
	editCmd.Flags().BoolVar(&editSkipTLS, "skip-tls-verify", false, "")
	editCmd.Flags().IntVar(&editInterval, "interval", 0, "")
	sub.AddCommand(editCmd)

	sub.AddCommand(&cobra.Command{
		Use:  "delete <name-or-id>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			svc := service.NewProfileService(nil)
			uid, err := lookupSubscription(svc, args[0])
			if err != nil {
				return err
			}
			profiles, _, _ := svc.ListProfiles()
			name := uid
			for _, p := range profiles {
				if p.UID == uid {
					name = subscriptionLabel(p.Name)
					break
				}
			}
			if err := svc.DeleteProfile(uid); err != nil {
				return wrapConfigError(fmt.Errorf("%s: %w", i18n.T("cli.sub.err_delete"), err))
			}
			return writeFieldResult(cmd.OutOrStdout(), format, uid+"\t"+name,
				outputField{"uid", uid}, outputField{"name", name}, outputField{"stage", "deleted"})
		},
	})

	var all bool
	var updateProxy bool
	var updateDirect bool
	update := &cobra.Command{
		Use:  "update [name-or-id]",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			if (all && len(args) != 0) || (!all && len(args) != 1) {
				return wrapParameterError(errors.New(i18n.T("cli.sub.err_update_args")))
			}
			if updateProxy && updateDirect {
				return wrapParameterError(errors.New(i18n.T("cli.sub.err_update_route_conflict")))
			}
			var useProxyOverride *bool
			if updateProxy {
				v := true
				useProxyOverride = &v
			} else if updateDirect {
				v := false
				useProxyOverride = &v
			}
			svc := service.NewProfileService(nil)
			var batch service.BatchUpdateResult
			if all {
				batch, err = svc.UpdateAllRemoteProfilesWithProxy(cmd.Context(), useProxyOverride)
				if err != nil {
					return wrapConfigError(errors.New(i18n.T("cli.sub.err_load")))
				}
			} else {
				uid, err := lookupSubscription(svc, args[0])
				if err != nil {
					return err
				}
				batch = svc.BatchUpdateRemoteProfilesWithProxy(cmd.Context(), []string{uid}, useProxyOverride)
			}
			rows := make([][]string, 0, len(batch.Items))
			for _, item := range batch.Items {
				diffCol := "-"
				if item.Diff != nil && item.Diff.HasDelta() {
					diffCol = fmt.Sprintf("+%d/-%d", item.Diff.AddedNodes, item.Diff.RemovedNodes)
				}
				healthCol := formatCLIHealthLabel(item.Health)
				rows = append(rows, []string{item.UID, subscriptionLabel(item.Name), item.Stage, diffCol, healthCol})
			}
			for i := range batch.Items {
				batch.Items[i].Name = subscriptionLabel(batch.Items[i].Name)
			}
			if err := writeSubscriptionOutput(cmd.OutOrStdout(), format, batch,
				[]string{"UID", "NAME", "STAGE", "DIFF", "HEALTH"}, rows); err != nil {
				return err
			}
			return subscriptionBatchError(batch)
		},
	}
	update.Flags().BoolVar(&all, "all", false, "")
	update.Flags().BoolVar(&updateProxy, "proxy", false, "")
	update.Flags().BoolVar(&updateDirect, "direct", false, "")
	sub.AddCommand(update)

	sub.AddCommand(&cobra.Command{
		Use:  "activate <name-or-id>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(errors.New(i18n.T("cli.sub.err_load")))
			}
			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			svc := service.NewProfileService(client)
			uid, err := lookupSubscription(svc, args[0])
			if err != nil {
				return err
			}
			result, applyErr := svc.Activate(uid)
			stage := "waiting"
			var required service.SourceRequiredError
			if errors.As(applyErr, &required) {
				stage = string(required)
			} else if applyErr != nil {
				stage = "failed"
			} else if result.NeedsRestart {
				stage = "needs_restart"
			} else if result.CoreApplied {
				stage = "applied"
			}
			if format == outputFormatJSON {
				err = writeJSON(cmd.OutOrStdout(), map[string]any{"uid": uid, "stage": stage,
					"config_written": result.ConfigWritten, "core_applied": result.CoreApplied, "active_saved": result.ActiveSaved,
					"remote": result.Remote, "needs_restart": result.NeedsRestart, "restarted": result.Restarted, "merge_warning": result.MergeErr != nil})
			} else {
				err = writeFieldResult(cmd.OutOrStdout(), format, uid+"\t"+stage, outputField{"uid", uid}, outputField{"stage", stage})
			}
			if err != nil {
				return err
			}
			if required != "" {
				return wrapConfigError(required)
			}
			if applyErr != nil {
				return wrapGeneralError(errors.New(i18n.T("cli.sub.err_activate")))
			}
			return nil
		},
	})

	var mergeFile string
	var mergeClear bool
	var mergeShow bool
	var mergeGlobal bool
	var mergeEdit bool
	var mergeEditor string
	var mergeApply bool
	mergeCmd := &cobra.Command{
		Use:  "merge [name-or-id]",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			if (mergeGlobal && len(args) != 0) || (!mergeGlobal && len(args) != 1) {
				return wrapParameterError(errors.New(i18n.T("cli.sub.err_merge_args")))
			}
			modeCount := 0
			if mergeEdit {
				modeCount++
			}
			if strings.TrimSpace(mergeFile) != "" {
				modeCount++
			}
			if mergeClear {
				modeCount++
			}
			if modeCount > 1 {
				return wrapParameterError(errors.New(i18n.T("cli.sub.err_merge_flags")))
			}
			svc := service.NewProfileService(nil)
			uid := ""
			if !mergeGlobal {
				uid, err = lookupSubscription(svc, args[0])
				if err != nil {
					return err
				}
			}
			readMerge := func() ([]byte, error) {
				if mergeGlobal {
					return svc.LoadMerge()
				}
				return svc.ReadProfileMerge(uid)
			}
			writeMerge := func(data []byte) error {
				if mergeGlobal {
					return svc.SaveMerge(data)
				}
				return svc.SaveProfileMerge(uid, data)
			}
			applyIfNeeded := func(cleared []string) (applied bool, res service.ActivateResult, applyErr error) {
				shouldApply := mergeApply
				if mergeEdit && !cmd.Flags().Changed("apply") {
					shouldApply = true
				}
				if !shouldApply {
					return false, service.ActivateResult{}, nil
				}
				cfg, err := loadConfigOrDefault()
				if err != nil {
					return false, service.ActivateResult{}, wrapConfigError(errors.New(i18n.T("cli.sub.err_load")))
				}
				client, err := loadClientWithError(cfg)
				if err != nil {
					return false, service.ActivateResult{}, wrapParameterError(err)
				}
				applySvc := service.NewProfileService(client)
				res, applied, applyErr = applySvc.ApplyMergeIfActive(uid, cleared)
				if applyErr != nil {
					return applied, res, wrapGeneralError(applyErr)
				}
				return applied, res, nil
			}
			switch {
			case mergeEdit:
				editor := strings.TrimSpace(mergeEditor)
				if editor == "" {
					editor = detectEditorFn()
				}
				if editor == "" {
					return wrapConfigError(errors.New(i18n.T("sub.merge_editor.no_editor")))
				}
				original, err := readMerge()
				if err != nil {
					return wrapConfigError(err)
				}
				draft := original
				if mergeGlobal {
					_, activeUID, _ := svc.ListProfiles()
					if normalized, nErr := service.NormalizeMergeDraft(original, activeUID); nErr == nil {
						draft = normalized
					}
				}
				tmpDir, err := os.MkdirTemp("", "mihosh-merge-")
				if err != nil {
					return wrapGeneralError(err)
				}
				defer func() { _ = os.RemoveAll(tmpDir) }()
				tmpPath := filepath.Join(tmpDir, "merge.yaml")
				if err := os.WriteFile(tmpPath, draft, 0600); err != nil {
					return wrapGeneralError(err)
				}
				if err := runEditorFn(editor, tmpPath); err != nil {
					return wrapGeneralError(err)
				}
				updated, err := os.ReadFile(tmpPath)
				if err != nil {
					return wrapGeneralError(err)
				}
				changed := !bytes.Equal(draft, updated) && !bytes.Equal(original, updated)
				var applied bool
				if changed {
					current, err := readMerge()
					if err != nil {
						return wrapConfigError(err)
					}
					if !bytes.Equal(current, original) {
						return wrapConfigError(errors.New(i18n.T("sub.merge_editor.changed")))
					}
					before, _ := service.ReadMihomoOverridesFrom(original)
					after, err := service.ReadMihomoOverridesFrom(updated)
					if err != nil {
						return wrapConfigError(err)
					}
					if err := writeMerge(updated); err != nil {
						return wrapConfigError(err)
					}
					cleared := service.ClearedOverrideKeys(before, after)
					var applyErr error
					applied, _, applyErr = applyIfNeeded(cleared)
					if applyErr != nil {
						return applyErr
					}
				}
				if format == outputFormatJSON {
					payload := map[string]any{"global": mergeGlobal, "saved": changed, "applied": applied}
					if !mergeGlobal {
						payload["uid"] = uid
					}
					return writeJSON(cmd.OutOrStdout(), payload)
				}
				if applied {
					_, err = fmt.Fprintln(cmd.OutOrStdout(), i18n.T("cli.sub.merge_applied"))
				} else if mergeGlobal {
					_, err = fmt.Fprintln(cmd.OutOrStdout(), i18n.T("cli.sub.merge_global_saved"))
				} else {
					_, err = fmt.Fprintln(cmd.OutOrStdout(), i18n.Tf("cli.sub.merge_saved", uid))
				}
				return err
			case mergeClear:
				beforeBytes, _ := readMerge()
				before, _ := service.ReadMihomoOverridesFrom(beforeBytes)
				if err := writeMerge(nil); err != nil {
					return wrapConfigError(err)
				}
				cleared := service.ClearedOverrideKeys(before, nil)
				applied, _, applyErr := applyIfNeeded(cleared)
				if applyErr != nil {
					return applyErr
				}
				if format == outputFormatJSON {
					payload := map[string]any{"cleared": true}
					if mergeGlobal {
						payload["global"] = true
					} else {
						payload["uid"] = uid
					}
					if applied {
						payload["applied"] = true
					}
					return writeJSON(cmd.OutOrStdout(), payload)
				}
				if mergeGlobal {
					_, err = fmt.Fprintln(cmd.OutOrStdout(), i18n.T("cli.sub.merge_global_cleared"))
				} else {
					_, err = fmt.Fprintln(cmd.OutOrStdout(), i18n.Tf("cli.sub.merge_cleared", uid))
				}
				return err
			case strings.TrimSpace(mergeFile) != "":
				const maxMergeBytes = 1 << 20
				data, readErr := os.ReadFile(mergeFile)
				if readErr != nil {
					return wrapConfigError(readErr)
				}
				if len(data) > maxMergeBytes {
					return wrapParameterError(errors.New("merge file too large"))
				}
				beforeBytes, _ := readMerge()
				before, _ := service.ReadMihomoOverridesFrom(beforeBytes)
				after, _ := service.ReadMihomoOverridesFrom(data)
				if err := writeMerge(data); err != nil {
					return wrapConfigError(err)
				}
				cleared := service.ClearedOverrideKeys(before, after)
				applied, _, applyErr := applyIfNeeded(cleared)
				if applyErr != nil {
					return applyErr
				}
				if format == outputFormatJSON {
					payload := map[string]any{"saved": true}
					if mergeGlobal {
						payload["global"] = true
					} else {
						payload["uid"] = uid
					}
					if applied {
						payload["applied"] = true
					}
					return writeJSON(cmd.OutOrStdout(), payload)
				}
				if mergeGlobal {
					_, err = fmt.Fprintln(cmd.OutOrStdout(), i18n.T("cli.sub.merge_global_saved"))
				} else {
					_, err = fmt.Fprintln(cmd.OutOrStdout(), i18n.Tf("cli.sub.merge_saved", uid))
				}
				return err
			default:
				data, err := readMerge()
				if err != nil {
					return wrapConfigError(err)
				}
				if format == outputFormatJSON {
					payload := map[string]any{"merge": string(data)}
					if mergeGlobal {
						payload["global"] = true
					} else {
						payload["uid"] = uid
					}
					return writeJSON(cmd.OutOrStdout(), payload)
				}
				if len(data) == 0 && !mergeShow {
					if mergeGlobal {
						_, err = fmt.Fprintln(cmd.OutOrStdout(), i18n.T("cli.sub.merge_global_empty"))
					} else {
						_, err = fmt.Fprintln(cmd.OutOrStdout(), i18n.T("cli.sub.merge_empty"))
					}
					return err
				}
				_, err = fmt.Fprint(cmd.OutOrStdout(), string(data))
				return err
			}
		},
	}
	mergeCmd.Flags().StringVar(&mergeFile, "file", "", "")
	mergeCmd.Flags().BoolVar(&mergeClear, "clear", false, "")
	mergeCmd.Flags().BoolVar(&mergeShow, "show", false, "")
	mergeCmd.Flags().BoolVar(&mergeGlobal, "global", false, "")
	mergeCmd.Flags().BoolVar(&mergeEdit, "edit", false, "")
	mergeCmd.Flags().StringVar(&mergeEditor, "editor", "", "")
	mergeCmd.Flags().BoolVar(&mergeApply, "apply", false, "")
	sub.AddCommand(mergeCmd)

	var viewActivated bool
	viewCmd := &cobra.Command{
		Use:  "view <name-or-id>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			svc := service.NewProfileService(nil)
			uid, err := lookupSubscription(svc, args[0])
			if err != nil {
				return err
			}
			data, err := service.ReadRawFile(uid)
			if err != nil {
				return wrapConfigError(err)
			}
			var mergeWarning string
			if viewActivated {
				generated, err := service.GenerateSourcePreviewForUID(uid, data)
				if err != nil {
					return wrapConfigError(err)
				}
				data = generated.Data
				if generated.MergeErr != nil {
					mergeWarning = generated.MergeErr.Error()
				}
			}
			if format == outputFormatJSON {
				payload := map[string]any{"uid": uid, "activated": viewActivated, "content": string(data)}
				if mergeWarning != "" {
					payload["merge_warning"] = mergeWarning
				}
				return writeJSON(cmd.OutOrStdout(), payload)
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), string(data))
			return err
		},
	}
	viewCmd.Flags().BoolVar(&viewActivated, "activated", false, "")
	sub.AddCommand(viewCmd)

	var diffIgnoreIndent, diffIgnoreWhitespace, diffIgnoreFormat, diffIgnorePunct bool
	diffCmd := &cobra.Command{
		Use:  "diff <name-or-id>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			svc := service.NewProfileService(nil)
			uid, err := lookupSubscription(svc, args[0])
			if err != nil {
				return err
			}
			opts := applyDiffFlagOverrides(cmd, service.LoadFileDiffOptions(),
				diffIgnoreIndent, diffIgnoreWhitespace, diffIgnoreFormat, diffIgnorePunct)
			rows, mergeWarn := service.DiffRawWithPreview(uid, opts)
			if rows == nil && mergeWarn != nil {
				return wrapConfigError(mergeWarn)
			}
			return renderDiffRows(cmd.OutOrStdout(), format, rows, mergeWarn)
		},
	}
	diffCmd.Flags().BoolVar(&diffIgnoreIndent, "ignore-indent", false, "")
	diffCmd.Flags().BoolVar(&diffIgnoreWhitespace, "ignore-whitespace", false, "")
	diffCmd.Flags().BoolVar(&diffIgnoreFormat, "ignore-format", false, "")
	diffCmd.Flags().BoolVar(&diffIgnorePunct, "ignore-punctuation", false, "")
	sub.AddCommand(diffCmd)

	var historyGlobal bool
	historyCmd := &cobra.Command{
		Use:  "history [name-or-id]",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			if (historyGlobal && len(args) != 0) || (!historyGlobal && len(args) != 1) {
				return wrapParameterError(errors.New(i18n.T("cli.sub.err_history_args")))
			}
			svc := service.NewProfileService(nil)
			var snaps []service.Snapshot
			if historyGlobal {
				snaps, err = svc.ListMergeSnapshots()
			} else {
				uid, lookupErr := lookupSubscription(svc, args[0])
				if lookupErr != nil {
					return lookupErr
				}
				snaps, err = svc.ListRawSnapshots(uid)
			}
			if err != nil {
				return wrapConfigError(err)
			}
			if format == outputFormatJSON {
				if snaps == nil {
					snaps = []service.Snapshot{}
				}
				return writeJSON(cmd.OutOrStdout(), map[string]any{"snapshots": snaps})
			}
			if len(snaps) == 0 {
				_, err = fmt.Fprintln(cmd.OutOrStdout(), i18n.T("cli.sub.history_empty"))
				return err
			}
			rows := make([][]string, 0, len(snaps))
			for _, s := range snaps {
				sha := s.SHA256
				if len(sha) > 12 {
					sha = sha[:12]
				}
				rows = append(rows, []string{s.ID, s.CreatedAt.Format(time.RFC3339), strconv.FormatInt(s.Size, 10), sha})
			}
			return writeSubscriptionOutput(cmd.OutOrStdout(), format, snaps, []string{"ID", "CREATED_AT", "SIZE", "SHA256"}, rows)
		},
	}
	historyCmd.Flags().BoolVar(&historyGlobal, "global", false, "")
	sub.AddCommand(historyCmd)

	var rollbackGlobal, rollbackDiff bool
	rollbackCmd := &cobra.Command{
		Use:  "rollback [name-or-id] <snapshot-id>",
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output)
			if err != nil {
				return wrapParameterError(err)
			}
			var kind service.SnapshotKind
			var uid, snapID string
			if rollbackGlobal {
				if len(args) != 1 {
					return wrapParameterError(errors.New(i18n.T("cli.sub.err_rollback_args")))
				}
				kind, snapID = service.SnapshotMerge, strings.TrimSpace(args[0])
			} else {
				if len(args) != 2 {
					return wrapParameterError(errors.New(i18n.T("cli.sub.err_rollback_args")))
				}
				kind, snapID = service.SnapshotRaw, strings.TrimSpace(args[1])
			}
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(errors.New(i18n.T("cli.sub.err_load")))
			}
			var svc *service.ProfileService
			if rollbackDiff {
				svc = service.NewProfileService(nil)
			} else {
				client, err := loadClientWithError(cfg)
				if err != nil {
					return wrapParameterError(err)
				}
				svc = service.NewProfileService(client)
			}
			if !rollbackGlobal {
				uid, err = lookupSubscription(svc, args[0])
				if err != nil {
					return err
				}
			}
			if rollbackDiff {
				rows, err := svc.DiffSnapshotWithCurrent(kind, uid, snapID, service.LoadFileDiffOptions())
				if err != nil {
					return wrapConfigError(err)
				}
				return renderDiffRows(cmd.OutOrStdout(), format, rows, nil)
			}
			res, err := svc.RollbackSnapshot(kind, uid, snapID)
			if err != nil {
				return wrapGeneralError(err)
			}
			if format == outputFormatJSON {
				payload := map[string]any{"snapshot_id": snapID, "kind": string(kind), "rolled_back": true}
				if uid != "" {
					payload["uid"] = uid
				}
				if res != nil {
					payload["affects_active"] = res.AffectsActive
					payload["core_applied"] = res.CoreApplied
					payload["restarted"] = res.Restarted
					payload["needs_restart"] = res.NeedsRestart
				}
				return writeJSON(cmd.OutOrStdout(), payload)
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), i18n.Tf("sub.history.rollback_done", snapID))
			return err
		},
	}
	rollbackCmd.Flags().BoolVar(&rollbackGlobal, "global", false, "")
	rollbackCmd.Flags().BoolVar(&rollbackDiff, "diff", false, "")
	sub.AddCommand(rollbackCmd)

	return sub
}

func applyDiffFlagOverrides(cmd *cobra.Command, base service.FileDiffOptions, indent, ws, formatChars, punct bool) service.FileDiffOptions {
	setFlag := func(name string, val bool, bit service.FileDiffOptions) {
		if !cmd.Flags().Changed(name) {
			return
		}
		if val {
			base |= bit
		} else {
			base &^= bit
		}
	}
	setFlag("ignore-indent", indent, service.DiffIgnoreIndent)
	setFlag("ignore-whitespace", ws, service.DiffIgnoreWhitespace)
	setFlag("ignore-format", formatChars, service.DiffIgnoreFormatCharacters)
	setFlag("ignore-punctuation", punct, service.DiffIgnorePunctuation)
	return base
}

func renderDiffRows(w io.Writer, format outputFormat, rows []service.FileDiffRow, mergeWarn error) error {
	if format == outputFormatJSON {
		out := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			out = append(out, map[string]any{"before": r.Before, "after": r.After, "changed": r.Changed})
		}
		payload := map[string]any{"rows": out}
		if mergeWarn != nil {
			payload["merge_warning"] = mergeWarn.Error()
		}
		return writeJSON(w, payload)
	}
	changed := 0
	for i, r := range rows {
		if !r.Changed {
			continue
		}
		changed++
		if format == outputFormatTable {
			_, _ = fmt.Fprintf(w, "%d\t- %s\t+ %s\n", i+1, r.Before, r.After)
		} else {
			if r.Before != "" {
				_, _ = fmt.Fprintf(w, "- %s\n", r.Before)
			}
			if r.After != "" {
				_, _ = fmt.Fprintf(w, "+ %s\n", r.After)
			}
		}
	}
	if changed == 0 {
		_, err := fmt.Fprintln(w, "no differences")
		return err
	}
	return nil
}

// A configuration error takes priority over transport failures, then cancellation.
func subscriptionBatchError(batch service.BatchUpdateResult) error {
	if batch.Failed == 0 {
		return nil
	}
	summary := errors.New(i18n.Tf("cli.sub.err_update", batch.Failed))
	network := false
	for _, item := range batch.Items {
		switch item.Reason {
		case "file_required", "credentials_required":
			return wrapConfigError(errors.New(i18n.T("sync.restore." + item.Reason)))
		case "local_file":
			return wrapConfigError(errors.New(i18n.T("profile.fetcher.err_read_local")))
		case "config":
			return wrapConfigError(summary)
		case "network":
			network = true
		}
	}
	if network {
		return wrapNetworkError(summary)
	}
	return wrapGeneralError(summary)
}

func lookupSubscription(svc *service.ProfileService, selector string) (string, error) {
	profiles, _, err := svc.ListProfiles()
	if err != nil {
		return "", wrapConfigError(errors.New(i18n.T("cli.sub.err_load")))
	}
	selector = strings.TrimSpace(selector)
	var namedUID string
	var nameMatches int
	for _, p := range profiles {
		if p.UID == selector {
			return p.UID, nil
		}
		if strings.EqualFold(strings.TrimSpace(p.Name), selector) {
			namedUID = p.UID
			nameMatches++
		}
	}
	if nameMatches > 1 {
		return "", wrapParameterError(errors.New(i18n.T("cli.sub.err_ambiguous")))
	}
	if namedUID == "" {
		return "", wrapParameterError(errors.New(i18n.T("cli.sub.err_not_found")))
	}
	return namedUID, nil
}

func subscriptionSource(input io.Reader, args []string, stdin bool) (service.SubSource, error) {
	const sourceLimit = 16 << 10
	var text string
	if stdin {
		data, err := io.ReadAll(io.LimitReader(input, sourceLimit+1))
		if err != nil || len(data) > sourceLimit {
			return service.SubSource{}, errors.New(i18n.T("cli.sub.err_stdin"))
		}
		text = string(data)
	} else {
		text = args[0]
	}
	text = strings.TrimSpace(text)
	if text == "" || strings.ContainsRune(text, '\x00') {
		return service.SubSource{}, errors.New(i18n.T("cli.sub.err_source"))
	}
	kind := service.ParseSourceKind(text)
	if kind != service.SourceRemote && service.HasSupportedProxyURI(text) {
		return service.SubSource{Kind: service.SourceLocal, Path: text}, nil
	}
	if strings.ContainsAny(text, "\r\n") || (stdin && kind != service.SourceRemote) ||
		(kind == service.SourceLocal && strings.Contains(text, "://")) {
		return service.SubSource{}, errors.New(i18n.T("cli.sub.err_source"))
	}
	if kind == service.SourceLocal {
		path, err := filepath.Abs(text)
		if err != nil {
			return service.SubSource{}, errors.New(i18n.T("cli.sub.err_source"))
		}
		return service.SubSource{Kind: kind, Path: path}, nil
	}
	parsed, err := url.ParseRequestURI(text)
	if err != nil || parsed.Hostname() == "" {
		return service.SubSource{}, errors.New(i18n.T("cli.sub.err_source"))
	}
	return service.SubSource{Kind: kind, URL: text}, nil
}

func subscriptionLabel(text string) string {
	return strings.Join(strings.Fields(ansi.Strip(text)), " ")
}

func formatCLIHealthLabel(h *service.SubscriptionHealth) string {
	if h == nil {
		return "-"
	}
	var flags []string
	if h.Expired {
		flags = append(flags, "expired")
	} else if h.ExpiringSoon {
		flags = append(flags, "expiring_soon")
	}
	if h.QuotaExhausted {
		flags = append(flags, "quota_exhausted")
	} else if h.QuotaLow {
		flags = append(flags, "quota_low")
	}
	if len(flags) == 0 {
		return "ok"
	}
	return strings.Join(flags, ",")
}

func formatSubscriptionTime(value int64) string {
	if value <= 0 {
		return "-"
	}
	return strconv.FormatInt(value, 10)
}

func writeSubscriptionOutput(w io.Writer, format outputFormat, data any, columns []string, rows [][]string) error {
	if format == outputFormatJSON {
		return writeJSON(w, data)
	}
	var flush func() error
	if format == outputFormatTable {
		tw := newTabWriter(w)
		w, flush = tw, tw.Flush
		if _, err := fmt.Fprintln(w, strings.Join(columns, "\t")); err != nil {
			return err
		}
	}
	for _, row := range rows {
		if _, err := fmt.Fprintln(w, strings.Join(row, "\t")); err != nil {
			return err
		}
	}
	if flush != nil {
		return flush()
	}
	return nil
}
