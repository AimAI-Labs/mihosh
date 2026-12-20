package tui

import (
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/preferences"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/sub"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func (m Model) applySubEvent(msg tea.Msg) (Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case messages.SubsLoadedMsg:
		m.subState = m.subState.ApplySubs(msg.Subs, msg.Active)
		if m.currentPage == layout.PageSub && !m.usingSavedController() {
			return m, m.subState.StartUpdateAnim(), true
		}
		return m, nil, true

	case messages.SubAddDoneMsg:
		// 新增成功：刷新列表 + 提示，并自动触发首次更新
		m.publishNotice(i18n.T("sub.added_toast"), messages.NoticeSuccess)
		m.subState = m.subState.SetUpdating(msg.UID)
		cmds := []tea.Cmd{tea.Sequence(
			sub.FetchSubs(m.profileSvc),
			sub.UpdateSubCmd(m.wsCtx, m.profileSvc, msg.UID),
		)}
		if m.currentPage == layout.PageSub && !m.usingSavedController() {
			cmds = append(cmds, m.subState.StartUpdateAnim())
		}
		return m, tea.Batch(cmds...), true

	case messages.SubAddErrorMsg:
		m.publishError(msg.Err)
		return m, nil, true

	case messages.SubDeleteDoneMsg:
		m.subState, _ = m.subState.Update(msg)
		if msg.Err != nil {
			m.publishError(msg.Err)
		} else {
			m.publishNotice(i18n.T("sub.deleted_toast"), messages.NoticeSuccess)
		}
		return m, sub.FetchSubs(m.profileSvc), true

	case messages.SubFetchDoneMsg:
		m.subState = m.subState.ClearUpdating(msg.Result.UID)
		key, level := "sub.updated_toast", messages.NoticeSuccess
		if msg.Result.Stage == service.ProfileFetchPending {
			key, level = "sub.update.pending", messages.NoticeWarning
		}
		text := subscriptionUpdateNoticeText(i18n.T(key), msg.UseProxy)
		if delta := subscriptionDiffLabel(msg.Result.Diff); delta != "" {
			text += " (" + delta + ")"
		}
		var details []string
		if alerts := subscriptionHealthAlerts(msg.Result.Health); len(alerts) > 0 {
			level = messages.NoticeWarning
			text += " · " + alerts[0]
			details = alerts
		}
		m.notice.Publish(messages.NoticeMsg{Text: text, Detail: strings.Join(details, "\n"), Level: level})
		return m, sub.FetchSubs(m.profileSvc), true

	case messages.SubFetchErrorMsg:
		if msg.Err != nil {
			notice := errorNotice(msg.Err)
			notice.Text = subscriptionUpdateNoticeText(notice.Text, msg.UseProxy)
			m.notice.Publish(notice)
		}
		m.subState = m.subState.ClearUpdating(msg.UID)
		return m, sub.FetchSubs(m.profileSvc), true

	case messages.SubAutoUpdateTickMsg:
		if m.subState.BatchUpdating() {
			return m, subAutoUpdateTick(), true
		}
		m.subState = m.subState.SetBatchUpdating()
		cmds := []tea.Cmd{subAutoUpdateTick(), sub.AutoUpdateDueSubsCmd(m.wsCtx, m.profileSvc)}
		if m.currentPage == layout.PageSub && !m.usingSavedController() {
			cmds = append(cmds, m.subState.StartUpdateAnim())
		}
		return m, tea.Batch(cmds...), true

	case messages.SubUpdateAnimTickMsg:
		var cmd tea.Cmd
		m.subState, cmd = m.subState.AdvanceUpdateAnim(m.currentPage == layout.PageSub && !m.usingSavedController())
		return m, cmd, true

	case messages.SubBatchFetchDoneMsg:
		m.subState = m.subState.ClearBatchUpdating()
		if msg.Err != nil {
			if !msg.Auto {
				m.publishError(msg.Err)
			}
			return m, nil, true
		}
		if msg.Total == 0 {
			if !msg.Auto {
				m.publishNotice(i18n.T("sub.batch_empty"), messages.NoticeInfo)
			}
			return m, nil, true
		}
		m.notice.Publish(subscriptionBatchNotice(msg))
		return m, sub.FetchSubs(m.profileSvc), true

	case messages.SubActivatedMsg:
		if msg.Err != nil {
			detail := msg.Err.Error()
			m.notice.Publish(messages.NoticeMsg{Text: detail, Detail: detail, Level: messages.NoticeError})
			if msg.CoreApplied && m.connectionReady && !msg.Restarted {
				return m, m.refreshOnConnect(), true
			}
			return m, sub.FetchSubs(m.profileSvc), true
		}
		cmd := m.finishSubConfigApply(msg.MergeErr, msg.CoreApplied, msg.Restarted, msg.NeedsRestart, msg.Remote,
			i18n.T("sub.activated_toast"), i18n.T("sub.activated_merge_warn_toast"))
		return m, cmd, true

	case messages.SubMergeSavedMsg:
		m.publishNotice(i18n.T("sub.merge_saved_toast"), messages.NoticeSuccess)
		return m, nil, true

	case messages.SubMergeSaveErrorMsg:
		m.publishError(msg.Err)
		return m, nil, true

	case messages.SubEditDoneMsg:
		m.publishNotice(i18n.T("sub.edited_toast"), messages.NoticeSuccess)
		return m, sub.FetchSubs(m.profileSvc), true

	case messages.SubEditErrorMsg:
		m.publishError(msg.Err)
		return m, nil, true

	case messages.SubSourceCopiedMsg:
		if msg.Success {
			m.publishNotice(i18n.T("sub.copy_source_done"), messages.NoticeSuccess)
		} else {
			m.publishNotice(i18n.T("sub.copy_source_error"), messages.NoticeError)
		}
		return m, nil, true

	case messages.SubDiffSavedMsg:
		var cmd tea.Cmd
		m.subState, cmd = m.subState.Update(msg)
		if msg.Err != nil {
			m.publishError(msg.Err)
		}
		return m, cmd, true
	case messages.SubFileLoadedMsg:
		m.subState, _ = m.subState.Update(msg)
		return m, nil, true

	case messages.SubFileViewerClosedMsg:
		m.subState, _ = m.subState.Update(msg)
		return m, func() tea.Msg { return tea.EnableMouseCellMotion() }, true

	case messages.SubHistoryLoadedMsg, messages.SubHistoryDiffMsg:
		m.subState, _ = m.subState.Update(msg)
		return m, nil, true

	case messages.SubRollbackDoneMsg:
		cmds := []tea.Cmd{sub.FetchSubs(m.profileSvc), preferences.FetchMihomoOverrides(m.configSvc)}
		if msg.Err != nil {
			if msg.ConfigWritten && !msg.CoreApplied {
				m.publishNotice(i18n.T("sub.err.activation_reload_written")+" · "+msg.Err.Error(), messages.NoticeError)
			} else {
				m.publishError(msg.Err)
			}
			if msg.Restarted {
				cmds = append(cmds, m.requestCoreTarget(coreTargetReconnect, coreTargetOptions{}))
			} else if msg.CoreApplied && m.connectionReady {
				cmds = append(cmds, m.refreshOnConnect())
			}
		} else if !msg.AffectsActive {
			m.publishNotice(i18n.Tf("sub.history.rollback_done", msg.SnapshotID), messages.NoticeSuccess)
		} else {
			cmd := m.finishSubConfigApply(msg.MergeErr, msg.CoreApplied, msg.Restarted, msg.NeedsRestart, msg.Remote,
				i18n.Tf("sub.history.rollback_done", msg.SnapshotID), i18n.Tf("sub.history.rollback_warn", msg.SnapshotID))
			cmds = append(cmds, cmd)
		}
		return m, tea.Batch(cmds...), true

	case messages.MergeEditFinishedMsg:
		// 外部编辑器结束：tea.ExecProcess 期间会 ReleaseTerminal（禁用鼠标），
		// 但 RestoreTerminal 不恢复鼠标模式（Bubble Tea v1.3.10 缺陷），需显式重新启用。
		reenableMouse := func() tea.Msg { return tea.EnableMouseCellMotion() }
		if msg.Err != nil {
			m.publishError(msg.Err)
			return m, tea.Batch(reenableMouse, preferences.FetchMihomoOverrides(m.configSvc)), true
		}
		if !msg.Changed {
			return m, reenableMouse, true
		}
		m.clearErrorNotice()
		activeUID := m.subState.ActiveUID()
		if activeUID != "" && (msg.UID == "" || msg.UID == activeUID) {
			m.publishNotice(i18n.T("settings.toast.mihomo_override_applying"), messages.NoticeInfo)
			return m, tea.Batch(reenableMouse, sub.ApplyActiveMergeCmd(m.profileSvc, activeUID, msg.ClearedOverrides)), true
		}
		m.publishNotice(i18n.T("sub.merge_saved_toast"), messages.NoticeSuccess)
		return m, tea.Batch(reenableMouse, preferences.FetchMihomoOverrides(m.configSvc)), true

	case messages.SubMergeAppliedMsg:
		// 覆写编辑后触发的重载流程结束（仅激活订阅会走到此分支）。
		if msg.Err != nil {
			m.publishError(msg.Err)
			return m, preferences.FetchMihomoOverrides(m.configSvc), true
		}
		cmd := m.finishSubConfigApply(msg.MergeErr, msg.CoreApplied, msg.Restarted, msg.NeedsRestart, msg.Remote,
			i18n.T("sub.merge_applied_toast"), i18n.T("sub.merge_applied_warn_toast"))
		return m, tea.Batch(cmd, preferences.FetchMihomoOverrides(m.configSvc)), true

	case messages.LocalSubImportedMsg:
		// 首次启动自动导入本地订阅完成（成功时刷新列表，失败时静默忽略）
		if msg.Profile != nil && msg.Err == nil {
			return m, sub.FetchSubs(m.profileSvc), true
		}
		return m, nil, true
	}

	return m, nil, false
}

func subscriptionUpdateNoticeText(text string, useProxy *bool) string {
	if useProxy == nil {
		return text
	}
	route := "sub.update_route.direct"
	if *useProxy {
		route = "sub.update_route.proxy"
	}
	return i18n.T(route) + " · " + text
}

func subscriptionDiffLabel(diff *service.SubscriptionDiffSummary) string {
	if diff == nil || !diff.HasDelta() {
		return ""
	}
	return i18n.Tf("sub.diff.nodes", diff.AddedNodes, diff.RemovedNodes)
}

func subscriptionHealthAlerts(health *service.SubscriptionHealth) []string {
	if health == nil || !health.HasAlert() {
		return nil
	}
	var alerts []string
	if health.Expired {
		alerts = append(alerts, i18n.T("sub.health.expired"))
	} else if health.ExpiringSoon {
		alerts = append(alerts, i18n.Tf("sub.health.expiring_soon", health.DaysLeft))
	}
	if health.QuotaExhausted {
		alerts = append(alerts, i18n.T("sub.health.quota_exhausted"))
	} else if health.QuotaLow {
		alerts = append(alerts, i18n.Tf("sub.health.quota_low", health.UsedPercent))
	}
	return alerts
}

func subscriptionBatchNotice(msg messages.SubBatchFetchDoneMsg) messages.NoticeMsg {
	level := messages.NoticeSuccess
	prefix := "sub.batch_done"
	if msg.Auto {
		prefix = "sub.auto_updated"
	}
	text := i18n.Tf(prefix, msg.Updated)
	var details []string
	if msg.Failed > 0 || msg.Pending > 0 {
		level = messages.NoticeWarning
		text = i18n.Tf("sub.update.batch", msg.Updated-msg.Pending, msg.Pending, msg.Failed)
	}
	for _, item := range msg.Items {
		name := strings.Join(strings.Fields(ansi.Strip(item.Name)), " ")
		if name == "" {
			name = item.UID
		}
		if item.Stage != service.ProfileFetchReady {
			key := "sub.update." + item.Stage
			if item.Stage == "file_required" || item.Stage == "credentials_required" {
				key = "sync.restore." + item.Stage
			}
			details = append(details, name+" · "+i18n.T(key))
			continue
		}
		var parts []string
		if delta := subscriptionDiffLabel(item.Diff); delta != "" {
			parts = append(parts, delta)
		}
		if alerts := subscriptionHealthAlerts(item.Health); len(alerts) > 0 {
			level = messages.NoticeWarning
			parts = append(parts, strings.Join(alerts, ", "))
		}
		if len(parts) > 0 {
			details = append(details, name+" · "+strings.Join(parts, " · "))
		}
	}
	return messages.NoticeMsg{Text: text, Detail: strings.Join(details, "\n"), Level: level}
}

func (m *Model) finishSubConfigApply(mergeErr error, applied, restarted, needsRestart, remote bool, success, warning string) tea.Cmd {
	m.clearErrorNotice()
	text, level := success, messages.NoticeSuccess
	if restarted || needsRestart || remote || !applied {
		result := messages.MihomoOverridesSavedMsg{Applied: applied, Restarted: restarted, NeedsRestart: needsRestart, Remote: remote}
		text, level = i18n.T(mihomoOverrideNotice(result)), overrideNoticeLevel(applied, needsRestart)
	}
	if mergeErr != nil {
		if text != success {
			warning += " · " + text
		}
		text, level = warning, messages.NoticeWarning
	}
	m.publishNotice(text, level)
	if !applied && !restarted {
		return sub.FetchSubs(m.profileSvc)
	}
	if !remote {
		cmd := m.syncAppliedCore(restarted, needsRestart, true)
		if restarted {
			return tea.Batch(cmd, sub.FetchSubs(m.profileSvc), m.coreState.Refresh())
		}
		return cmd
	}
	return m.refreshOnConnect()
}
