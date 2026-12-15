package sub

// commands.go — 把 ProfileService 的纯方法包装为 tea.Cmd。
//
// 保持 service 层不依赖 bubbletea（与 ProxyService/ConfigService 一致），
// 所有 tea.Cmd 在此封装，返回 messages.Sub* 消息。

import (
	"context"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
)

// FetchSubs 从配置加载订阅列表与激活 UID。
func FetchSubs(svc *service.ProfileService) tea.Cmd {
	return func() tea.Msg {
		if svc == nil {
			return messages.SubsLoadedMsg{Subs: []service.Profile{}, Active: ""}
		}
		subs, active, err := svc.ListProfiles()
		if err != nil {
			return messages.ErrMsg{Err: err}
		}
		return messages.SubsLoadedMsg{Subs: subs, Active: active}
	}
}

func RefreshSubs(svc *service.ProfileService) tea.Cmd {
	if svc == nil {
		return FetchSubs(svc)
	}
	return func() tea.Msg {
		if err := svc.ImportRawDirectory(); err != nil {
			return tea.Batch(FetchSubs(svc), func() tea.Msg { return messages.ErrMsg{Err: err} })()
		}
		return FetchSubs(svc)()
	}
}

// AddSubCmd 新增订阅。
func AddSubCmd(svc *service.ProfileService, name string, src service.SubSource) tea.Cmd {
	return func() tea.Msg {
		if svc == nil {
			return messages.SubAddErrorMsg{Err: errNoService}
		}
		p, err := svc.AddProfile(name, src)
		if err != nil {
			return messages.SubAddErrorMsg{Err: err}
		}
		return messages.SubAddDoneMsg{UID: p.UID}
	}
}

// EditSubCmd 编辑订阅元数据（名称 + 来源）。
func EditSubCmd(svc *service.ProfileService, uid, name string, src service.SubSource) tea.Cmd {
	return func() tea.Msg {
		if svc == nil {
			return messages.SubEditErrorMsg{UID: uid, Err: errNoService}
		}
		if err := svc.EditProfile(uid, name, src); err != nil {
			return messages.SubEditErrorMsg{UID: uid, Err: err}
		}
		return messages.SubEditDoneMsg{UID: uid}
	}
}

func deleteSubCmd(svc *service.ProfileService, uid string) tea.Cmd {
	return func() tea.Msg {
		if svc == nil {
			return messages.SubDeleteDoneMsg{UID: uid, Err: errNoService}
		}
		return messages.SubDeleteDoneMsg{UID: uid, Err: svc.DeleteProfile(uid)}
	}
}

// UpdateSubCmd 拉取/更新某订阅的原始配置。
func UpdateSubCmd(ctx context.Context, svc *service.ProfileService, uid string) tea.Cmd {
	return updateSubCmd(ctx, svc, uid, nil)
}

func updateSubCmd(ctx context.Context, svc *service.ProfileService, uid string, useProxy *bool) tea.Cmd {
	return func() tea.Msg {
		if svc == nil {
			return messages.SubFetchErrorMsg{UID: uid, Err: errNoService, UseProxy: useProxy}
		}
		result, err := svc.UpdateProfileWithProxy(ctx, uid, useProxy)
		if err != nil {
			return messages.SubFetchErrorMsg{UID: uid, Err: err, UseProxy: useProxy}
		}
		return messages.SubFetchDoneMsg{Result: result, UseProxy: useProxy}
	}
}

// UpdateAllRemoteSubsCmd 一键批量更新全部远程订阅。
func UpdateAllRemoteSubsCmd(ctx context.Context, svc *service.ProfileService) tea.Cmd {
	return func() tea.Msg {
		if svc == nil {
			return messages.SubBatchFetchDoneMsg{Err: errNoService}
		}
		res, err := svc.UpdateAllRemoteProfiles(ctx)
		return messages.SubBatchFetchDoneMsg{
			Total:   res.Total,
			Updated: res.Updated,
			Pending: res.Pending,
			Failed:  res.Failed,
			Items:   res.Items,
			Err:     err,
		}
	}
}

// UpdateRemoteSubsCmd updates the given subset of remote subscription UIDs concurrently.
func UpdateRemoteSubsCmd(ctx context.Context, svc *service.ProfileService, uids []string) tea.Cmd {
	targets := append([]string(nil), uids...)
	return func() tea.Msg {
		if svc == nil {
			return messages.SubBatchFetchDoneMsg{Err: errNoService}
		}
		res := svc.BatchUpdateRemoteProfiles(ctx, targets)
		return messages.SubBatchFetchDoneMsg{
			Total:   res.Total,
			Updated: res.Updated,
			Pending: res.Pending,
			Failed:  res.Failed,
			Items:   res.Items,
		}
	}
}

// AutoUpdateDueSubsCmd 检查并更新所有达到定时自动更新周期的远程订阅。
func AutoUpdateDueSubsCmd(ctx context.Context, svc *service.ProfileService) tea.Cmd {
	return func() tea.Msg {
		if svc == nil {
			return messages.SubBatchFetchDoneMsg{Auto: true}
		}
		res, err := svc.UpdateDueRemoteProfiles(ctx, time.Now())
		return messages.SubBatchFetchDoneMsg{
			Total:   res.Total,
			Updated: res.Updated,
			Pending: res.Pending,
			Failed:  res.Failed,
			Items:   res.Items,
			Auto:    true,
			Err:     err,
		}
	}
}

// ActivateSubCmd 激活订阅（生成 → 备份 → 写入 → 重载）。
func ActivateSubCmd(svc *service.ProfileService, uid string) tea.Cmd {
	return func() tea.Msg {
		if svc == nil {
			return messages.SubActivatedMsg{UID: uid, Err: errNoService}
		}
		res, err := svc.Activate(uid)
		return messages.SubActivatedMsg{
			UID:          uid,
			Err:          err,
			BackupName:   res.BackupName,
			MergeErr:     res.MergeErr,
			Restarted:    res.Restarted,
			NeedsRestart: res.NeedsRestart,
			Remote:       res.Remote,
			CoreApplied:  res.CoreApplied,
		}
	}
}

// ApplyActiveMergeCmd 复用 Activate 流程做覆写编辑后的重载
// （生成 → 备份 → 写入 → 热重载核心；配置未变更时跳过）。
// 与 ActivateSubCmd 的唯一差别：返回 SubMergeAppliedMsg 以走专属 toast 文案。
func ApplyActiveMergeCmd(svc *service.ProfileService, uid string, cleared []string) tea.Cmd {
	return func() tea.Msg {
		if svc == nil {
			return messages.SubMergeAppliedMsg{
				UID: uid,
				Err: errNoService,
			}
		}
		res, err := svc.ApplyActiveMerge(uid, cleared)
		if err != nil {
			return messages.SubMergeAppliedMsg{
				UID: uid,
				Err: err,
			}
		}
		return messages.SubMergeAppliedMsg{
			UID:          uid,
			BackupName:   res.BackupName,
			MergeErr:     res.MergeErr,
			Restarted:    res.Restarted,
			NeedsRestart: res.NeedsRestart,
			Remote:       res.Remote,
			CoreApplied:  res.CoreApplied,
		}
	}
}

var errNoService = errNoServiceErr{}

type errNoServiceErr struct{}

func (errNoServiceErr) Error() string { return i18n.T("sub.service_unavailable") }
