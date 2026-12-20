package service

// profile.go — 订阅管理业务逻辑。
//
// ProfileService 负责订阅元数据变更（config.yaml 的 subs/active_sub）、
// 拉取（profile.Fetch）、覆写编辑（profile.WriteMerge）、以及激活流程
// （生成 → 备份 → 写入 mihomo 配置 → 热重载核心）。
//
// 设计要点：
//   - 本服务不返回 tea.Cmd（保持与 ProxyService/ConfigService 一致的纯服务风格）；
//     tea.Cmd 封装放在 features/sub/commands.go。
//   - Activate 流程用 sync.Mutex 串行化，避免两次切换交叉写文件。
//   - 元数据持久化委托 config 包（subs/active_sub 字段）。

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
)

// ErrSubNotFound 表示给定 UID 的订阅不存在。
var ErrSubNotFound = errors.New("订阅不存在")

// ErrMihomoPathMissing 表示无法解析 mihomo 配置路径（激活所需）。
var ErrMihomoPathMissing = errors.New("未找到 mihomo 配置文件路径")

type duplicateProfileNameError struct{}

func (duplicateProfileNameError) Error() string { return i18n.T("sub.err.duplicate_name") }

var ErrDuplicateProfileName error = duplicateProfileNameError{}

// ProfileService 订阅管理服务。
type ProfileService struct {
	core         *CoreService
	client       *api.Client
	mu           sync.Mutex // Activate 流程串行化
	fetchSemOnce sync.Once
	fetchSem     chan struct{}
	applied      *confirmedProfileApply
}

// NewProfileService 创建订阅管理服务。
// client 用于激活后的核心热重载；为 nil 时激活流程会在重载阶段报错。
func NewProfileService(client *api.Client, cores ...*CoreService) *ProfileService {
	s := &ProfileService{client: client}
	if len(cores) > 0 {
		s.core = cores[0]
	}
	return s
}

// ListProfiles 返回当前所有订阅元数据与激活 UID。
func (s *ProfileService) ListProfiles() ([]profile.Profile, string, error) {
	cfg, err := config.Load()
	if errors.Is(err, config.ErrConfigNotFound) {
		return []profile.Profile{}, "", nil
	} else if err != nil {
		return nil, "", err
	}
	if cfg.Subs == nil {
		return []profile.Profile{}, cfg.ActiveSub, nil
	}
	return cfg.Subs, cfg.ActiveSub, nil
}

func normalizeProfileSource(src profile.SubSource) (profile.SubSource, error) {
	src.URL = trimSpace(src.URL)
	src.Path = trimSpace(src.Path)
	src.UserAgent = trimSpace(src.UserAgent)
	value := src.Display()
	src.Kind = profile.ParseSourceKind(value)
	if src.Kind == profile.SourceLocal {
		path, err := filepath.Abs(value)
		if err != nil {
			return src, err
		}
		src.Path, src.URL = path, ""
	} else {
		src.URL, src.Path = value, ""
	}
	if src.Kind != profile.SourceRemote {
		src.UseProxy = false
		src.UserAgent = ""
		src.InsecureSkipVerify = false
		src.UpdateInterval = 0
	} else if src.UpdateInterval < 0 {
		src.UpdateInterval = 0
	}

	return src, nil
}

// AddProfile 新增订阅：生成 UID + 创建 profile 目录 + 写入元数据。
// 若来源不是 http(s):// 且包含受支持的代理分享 URI，则直接转换为本地托管订阅。
func (s *ProfileService) AddProfile(name string, src profile.SubSource) (profile.Profile, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return profile.Profile{}, errors.New("订阅名称不能为空")
	}
	display := trimSpace(src.Display())
	if display == "" {
		return profile.Profile{}, errors.New("订阅来源不能为空")
	}
	if profile.ParseSourceKind(display) != profile.SourceRemote && profile.HasSupportedProxyURI(display) {
		return s.AddProfileFromURI(name, display)
	}
	src, err := normalizeProfileSource(src)
	if err != nil {
		return profile.Profile{}, err
	}
	return saveNewProfile(profile.Profile{Name: name, Source: src}, nil, false, nil)
}

// AddProfileFromURI converts plaintext or base64 proxy share URIs into a managed local profile.
func (s *ProfileService) AddProfileFromURI(name, uriText string) (profile.Profile, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return profile.Profile{}, errors.New("订阅名称不能为空")
	}
	yamlData, ok, err := profile.TryConvertV2Ray([]byte(uriText))
	if !ok {
		return profile.Profile{}, errors.New("未识别到受支持的代理 URI")
	}
	if err != nil {
		return profile.Profile{}, err
	}
	p := profile.Profile{
		Name:      name,
		UpdatedAt: time.Now().Unix(),
		Source:    profile.SubSource{Kind: profile.SourceLocal},
	}
	return saveNewProfile(p, yamlData, true, nil)
}

// AddProfileFromTemplate creates a new managed local profile from the built-in Mihomo starter template.
func (s *ProfileService) AddProfileFromTemplate(name string) (profile.Profile, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return profile.Profile{}, errors.New("订阅名称不能为空")
	}
	p := profile.Profile{
		Name:      name,
		UpdatedAt: time.Now().Unix(),
		Source:    profile.SubSource{Kind: profile.SourceLocal},
	}
	return saveNewProfile(p, profile.StarterProfileTemplate(), true, nil)
}

func saveNewProfile(p profile.Profile, raw []byte, useRawAsSource bool, validate func(*config.Config) error) (profile.Profile, error) {
	var reserved string
	err := config.Update(func(cfg *config.Config) error {
		if validate != nil {
			if err := validate(cfg); err != nil {
				return err
			}
		}
		if err := validateUniqueProfileName(cfg.Subs, p.Name); err != nil {
			return err
		}
		uid, path, err := reserveProfileUID(cfg.Subs, newUID)
		if err != nil {
			return err
		}
		reserved = uid
		p.UID = uid
		if useRawAsSource {
			p.Source.Path = path
		}
		if raw != nil {
			if err := profile.WriteRawForSource(p, raw); err != nil {
				return err
			}
		}
		cfg.Subs = append(cfg.Subs, p)
		return nil
	})
	if err != nil {
		if reserved != "" {
			err = errors.Join(err, profile.DeleteProfileDir(reserved))
		}
		return profile.Profile{}, err
	}
	return p, nil
}

func reserveProfileUID(existing []profile.Profile, generate func() (string, error)) (string, string, error) {
	for range 16 {
		uid, err := generate()
		if err != nil {
			return "", "", fmt.Errorf("生成订阅 ID 失败: %w", err)
		}
		collision := false
		for _, current := range existing {
			if strings.EqualFold(current.UID, uid) {
				collision = true
				break
			}
		}
		if collision {
			continue
		}
		path, err := profile.ReserveRawPath(uid)
		if os.IsExist(err) {
			continue
		}
		return uid, path, err
	}
	return "", "", errors.New("unable to reserve a unique subscription ID")
}

// DeleteProfile 移除订阅元数据，回收没有其他引用的原始文件和历史。
// 若删除的是当前激活订阅，同时清空 active_sub。
func (s *ProfileService) DeleteProfile(uid string) error {
	if err := config.Update(func(cfg *config.Config) error {
		before := len(cfg.Subs)
		filtered := cfg.Subs[:0]
		for _, p := range cfg.Subs {
			if p.UID != uid {
				filtered = append(filtered, p)
			}
		}
		if len(filtered) == before {
			return ErrSubNotFound
		}
		cfg.Subs = filtered
		if cfg.ActiveSub == uid {
			cfg.ActiveSub = ""
		}
		return nil
	}); err != nil {
		return err
	}
	return config.WithLockedConfig(func(cfg *config.Config) error {
		if !profile.CanRemoveProfileDir(cfg.Subs, uid) {
			return nil
		}
		return profile.DeleteProfileDir(uid)
	})
}

// RenameProfile 重命名订阅。
func (s *ProfileService) RenameProfile(uid, newName string) error {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return errors.New("订阅名称不能为空")
	}
	return s.mutateProfile(uid, newName, nil)
}

// EditProfile 编辑订阅元数据（名称 + 来源），就地校验并持久化。
// 校验逻辑与 AddProfile 对齐：名称非空、来源非空，并按内容规范化 Kind。
func (s *ProfileService) EditProfile(uid, name string, src profile.SubSource) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("订阅名称不能为空")
	}
	if trimSpace(src.Display()) == "" {
		return errors.New("订阅来源不能为空")
	}
	src, err := normalizeProfileSource(src)
	if err != nil {
		return err
	}
	return s.mutateProfile(uid, name, func(p *profile.Profile) error {
		if !p.Source.SameOrigin(src) {
			if err := profile.BindLegacyRawSource(*p); err != nil {
				return err
			}
			p.UpdatedAt = 0
			p.Usage = nil
			p.Update = profile.UpdateState{}
		}
		p.Source = src
		return nil
	})
}

// SetActiveSub 设置激活订阅 UID（仅改元数据，不触发生成/重载）。
// 传空字符串表示取消激活。
func (s *ProfileService) SetActiveSub(uid string) error {
	if uid != "" {
		exists, err := s.uidExists(uid)
		if err != nil {
			return err
		}
		if !exists {
			return ErrSubNotFound
		}
	}
	return s.persistMutation(func(cfg *config.Config) {
		cfg.ActiveSub = uid
	})
}

// FetchProfile 拉取订阅原始配置并刷新 UpdatedAt。
func (s *ProfileService) FetchProfile(uid string) error {
	return s.FetchProfileContext(context.Background(), uid)
}

func (s *ProfileService) FetchProfileContext(ctx context.Context, uid string) error {
	_, err := s.UpdateProfile(ctx, uid)
	return err
}

type ProfileUpdateResult struct {
	Reason string                           `json:"reason,omitempty"`
	UID    string                           `json:"uid"`
	Name   string                           `json:"name"`
	Stage  string                           `json:"stage"`
	Diff   *profile.SubscriptionDiffSummary `json:"diff,omitempty"`
	Health *profile.SubscriptionHealth      `json:"health,omitempty"`
}

func (s *ProfileService) acquireFetchSlot(ctx context.Context) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.fetchSemOnce.Do(func() {
		limit := max(1, min(model.TestConcurrency, 4))
		s.fetchSem = make(chan struct{}, limit)
	})
	select {
	case s.fetchSem <- struct{}{}:
		return func() { <-s.fetchSem }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *ProfileService) UpdateProfile(ctx context.Context, uid string) (ProfileUpdateResult, error) {
	return s.UpdateProfileWithProxy(ctx, uid, nil)
}

// UpdateProfileWithProxy optionally overrides the proxy setting for this download.
func (s *ProfileService) UpdateProfileWithProxy(ctx context.Context, uid string, useProxy *bool) (ProfileUpdateResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	result := ProfileUpdateResult{UID: uid, Stage: "unavailable", Reason: "config"}
	release, err := s.acquireFetchSlot(ctx)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			result.Stage = "canceled"
			result.Reason = "canceled"
		}
		return result, err
	}
	defer release()
	cfg, err := config.Load()
	if err != nil {
		return result, err
	}
	p, err := profileByUID(cfg, uid)
	if err != nil {
		return result, err
	}
	if useProxy != nil {
		p.Source.UseProxy = *useProxy
	}
	result.Name = p.Name
	result.Reason = ""
	var usage *profile.SubscriptionUsage
	result.Stage, result.Diff, usage, err = fetchSubscription(ctx, cfg, p)
	result.Health = profile.EvaluateSubscriptionHealth(usage, time.Now())
	if err != nil {
		switch {
		case result.Stage == "canceled":
			result.Reason = "canceled"
		case result.Stage == "file_required" || result.Stage == "credentials_required":
			result.Reason = result.Stage
		case result.Stage != profile.FetchDownloadFailed:
			result.Reason = "config"
		case p.Source.Kind == profile.SourceLocal:
			result.Reason = "local_file"
		default:
			result.Reason = "network"
		}
	}
	return result, err
}

// EndpointProxyURL uses the controller host. Forward both ports to loopback for a local tunnel.
func EndpointProxyURL(endpoint config.MihomoEndpoint) string {
	local := config.MixedPortToProxyURL(endpoint.MixedPort)
	controller, err := url.Parse(api.ControllerHTTPURL(endpoint.ExternalController))
	if err != nil {
		return local
	}
	host := controller.Hostname()
	ip := net.ParseIP(host)
	if host == "" || strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") || ip.IsLoopback() || ip.IsUnspecified() {
		return local
	}
	return (&url.URL{Scheme: "http", Host: net.JoinHostPort(host, strconv.Itoa(endpoint.MixedPort))}).String()
}

// BatchUpdateResult summarizes a concurrent batch update of remote subscriptions.
type BatchUpdateResult struct {
	Total   int                   `json:"total"`
	Updated int                   `json:"updated"`
	Pending int                   `json:"pending"`
	Failed  int                   `json:"failed"`
	Items   []ProfileUpdateResult `json:"items"`
}

// BatchUpdateRemoteProfiles fetches the specified remote profiles reusing UpdateProfile
// with bounded concurrency.
func (s *ProfileService) BatchUpdateRemoteProfiles(ctx context.Context, uids []string) BatchUpdateResult {
	return s.BatchUpdateRemoteProfilesWithProxy(ctx, uids, nil)
}

// BatchUpdateRemoteProfilesWithProxy fetches the specified profiles with an optional
// per-request proxy override using bounded concurrency.
func (s *ProfileService) BatchUpdateRemoteProfilesWithProxy(ctx context.Context, uids []string, useProxy *bool) BatchUpdateResult {
	if ctx == nil {
		ctx = context.Background()
	}
	res := BatchUpdateResult{Total: len(uids), Items: make([]ProfileUpdateResult, len(uids))}
	for i, uid := range uids {
		res.Items[i] = ProfileUpdateResult{UID: uid, Stage: "canceled", Reason: "canceled"}
	}
	if len(uids) == 0 {
		return res
	}
	limit := min(model.TestConcurrency, 4)
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(limit, len(uids)) {
		wg.Go(func() {
			for index := range jobs {
				if ctx.Err() != nil {
					return
				}
				item, _ := s.UpdateProfileWithProxy(ctx, uids[index], useProxy)
				res.Items[index] = item
			}
		})
	}
dispatch:
	for i := range uids {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break dispatch
		}
	}
	close(jobs)
	wg.Wait()
	for _, item := range res.Items {
		switch item.Stage {
		case profile.FetchReady:
			res.Updated++
		case profile.FetchPending:
			res.Updated++
			res.Pending++
		default:
			res.Failed++
		}
	}
	return res
}

// UpdateAllRemoteProfiles updates every configured remote subscription.
func (s *ProfileService) UpdateAllRemoteProfiles(ctx context.Context) (BatchUpdateResult, error) {
	return s.UpdateAllRemoteProfilesWithProxy(ctx, nil)
}

// UpdateAllRemoteProfilesWithProxy updates every configured remote subscription with an
// optional per-request proxy override.
func (s *ProfileService) UpdateAllRemoteProfilesWithProxy(ctx context.Context, useProxy *bool) (BatchUpdateResult, error) {
	subs, _, err := s.ListProfiles()
	if err != nil {
		return BatchUpdateResult{}, err
	}
	var uids []string
	for _, p := range subs {
		if p.Source.Kind == profile.SourceRemote {
			uids = append(uids, p.UID)
		}
	}
	return s.BatchUpdateRemoteProfilesWithProxy(ctx, uids, useProxy), nil
}

// UpdateDueRemoteProfiles checks and updates remote subscriptions whose configured
// auto-update interval has elapsed as of now.
func (s *ProfileService) UpdateDueRemoteProfiles(ctx context.Context, now time.Time) (BatchUpdateResult, error) {
	subs, _, err := s.ListProfiles()
	if err != nil {
		return BatchUpdateResult{}, err
	}
	var uids []string
	for _, p := range subs {
		if p.IsDueForUpdate(now) {
			uids = append(uids, p.UID)
		}
	}
	return s.BatchUpdateRemoteProfiles(ctx, uids), nil
}

// LoadMerge 读取全局 merge.yaml 内容（不存在返回 nil）。
func (s *ProfileService) LoadMerge() ([]byte, error) {
	return profile.ReadMerge()
}

// SaveMerge 写入全局 merge.yaml（语法校验在 profile.WriteMerge 内）。
func (s *ProfileService) SaveMerge(content []byte) error {
	return profile.WriteMerge(content)
}

// ActivateResult 激活流程的结果。
type ActivateResult struct {
	AffectsActive bool   // 回滚涉及激活订阅
	BackupName    string // 产生的备份文件名（首次生成时为空）
	MergeErr      error  // merge.yaml 解析错误（非致命，已降级忽略覆写）
	Restarted     bool   // external-controller 或 secret 变更后已重启内核
	NeedsRestart  bool   // 外部/远程内核需要手动重启才能应用控制器地址或密钥变更
	Remote        bool   // 仅通过远程控制器内存重载应用（未写入远端磁盘）
	ConfigWritten bool   // 本地目标已包含生成的配置
	CoreApplied   bool   // 内核确认重载，或已用新配置启动
	ActiveSaved   bool   // 激活 UID 已持久化
}

type profileApplyTarget struct {
	path       string
	digest     [sha256.Size]byte
	generation uint64
}

type confirmedProfileApply struct {
	target profileApplyTarget
	result ActivateResult
}

// Activate 激活订阅。若某一步失败，结果报告已完成的步骤供调用方提示及重试。
func (s *ProfileService) Activate(uid string) (ActivateResult, error) {
	return s.activate(uid, nil)
}

// ApplyActiveMerge 在编辑全局 merge.yaml 或激活订阅独立 merge.yaml 后重新生成并应用当前激活订阅。
func (s *ProfileService) ApplyActiveMerge(uid string, cleared []string) (ActivateResult, error) {
	return s.activate(uid, cleared)
}

// ApplyMergeIfActive applies the active subscription when targetUID is empty (global merge)
// or matches the currently active subscription UID.
func (s *ProfileService) ApplyMergeIfActive(targetUID string, cleared []string) (ActivateResult, bool, error) {
	_, activeUID, err := s.ListProfiles()
	if err != nil {
		return ActivateResult{}, false, err
	}
	if activeUID == "" || (targetUID != "" && targetUID != activeUID) {
		return ActivateResult{}, false, nil
	}
	res, err := s.ApplyActiveMerge(activeUID, cleared)
	return res, true, err
}

func (s *ProfileService) activate(uid string, cleared []string) (ActivateResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activateLocked(uid, cleared)
}

func (s *ProfileService) activateLocked(uid string, cleared []string) (result ActivateResult, activationErr error) {
	p, err := s.findProfile(uid)
	if err != nil {
		return ActivateResult{}, err
	}
	if status := p.Source.RequiredSourceStatus(); status != "" {
		return result, SourceRequiredError(status)
	}
	defer func() {
		if activationErr != nil {
			activationErr = errors.Join(activationErr, markProfileApplyFailure(p))
		}
	}()
	cfg, cfgErr := config.Load()
	if cfgErr == nil && cfg.Core.Mode == "managed" {
		if s.core != nil {
			return s.core.ApplyProfileCleared(context.Background(), uid, true, cleared)
		}
		runtime := NewCoreService()
		defer runtime.Close()
		return runtime.ApplyProfileCleared(context.Background(), uid, false, cleared)
	}

	if cfgErr != nil {
		return ActivateResult{}, cfgErr
	}
	return s.activateExternal(p, cfg, cleared)
}

func (s *ProfileService) activateExternal(p profile.Profile, cfg *config.Config, cleared []string) (ActivateResult, error) {
	path, err := config.GetMihomoConfigPath()
	remote := errors.Is(err, config.ErrExternalConfig)
	if err != nil && !remote {
		return ActivateResult{}, ErrMihomoPathMissing
	}
	ctx := context.Background()
	if s.core != nil {
		ctx = s.core.lifetime
	}
	snapshot, err := snapshotForActivation(ctx, p)
	if err != nil {
		return ActivateResult{}, err
	}
	if !remote {
		resolved, unlock, err := lockExternalConfig(ctx, path)
		if err != nil {
			return ActivateResult{}, err
		}
		defer unlock()
		path = resolved
		latest, err := loadCoreConfig()
		if err != nil {
			return ActivateResult{}, err
		}
		if latest.Core.Mode == "managed" || latest.Core.ExternalController != "" {
			return ActivateResult{}, errors.New(i18n.T("sub.err.activation_target_changed"))
		}
	}
	generated, err := profile.GenerateFromSnapshotForUID(p.UID, snapshot.raw, path, cleared, false)
	if err != nil {
		return ActivateResult{}, err
	}
	result := ActivateResult{MergeErr: generated.MergeErr, Remote: remote}
	var client *api.Client
	var generation uint64
	if s.client != nil {
		client = s.client.Snapshot()
		generation = client.Generation()
	}
	target := profileApplyTarget{path: path, digest: sha256.Sum256(generated.Data), generation: generation}
	identityChanged := false
	unchanged := remote
	var written *externalConfigChange
	if client == nil && (remote || len(snapshot.candidate) > 0) {
		return result, errors.New(i18n.T("sub.err.activation_no_client"))
	}
	if remote {
		if overrides, err := profile.ReadMihomoOverrides(); err == nil {
			result.NeedsRestart = identityRequestedForRemote(overrides, cfg.Core.ExternalController, cfg.Core.ExternalSecret)
		}
	} else {
		existing, existed, err := readOptionalFile(path)
		if err != nil {
			return result, err
		}
		identityChanged = (existed || len(snapshot.candidate) > 0) && localControllerIdentityChanged(existing, generated.Data, client)
		unchanged = existed && bytes.Equal(existing, generated.Data)
		if !unchanged {
			s.applied = nil
			change := &externalConfigChange{path, existing, existed, generated.Data}
			backup, err := change.write()
			if err != nil {
				return result, fmt.Errorf("写入最终配置失败: %w", err)
			}
			result.BackupName = backup
			written = change
		}
		result.ConfigWritten = true
	}
	if unchanged && s.applied != nil && s.applied.target == target {
		result.CoreApplied = true
		result.Restarted = s.applied.result.Restarted && !s.applied.result.ActiveSaved
		result.NeedsRestart = s.applied.result.NeedsRestart
	} else {
		s.applied = nil
		var reloadErr error
		if remote {
			reloadErr = client.ReloadConfigPayload(generated.Data)
			result.CoreApplied = reloadErr == nil
		} else {
			var reload externalReloadResult
			reload, reloadErr = reloadExternalConfig(ctx, client, path, identityChanged, len(snapshot.candidate) == 0, config.RestartMihomoService)
			result.CoreApplied, result.Restarted, result.NeedsRestart = reload.applied, reload.restarted, reload.needsRestart
		}
		if reloadErr != nil {
			var apiErr *api.APIError
			if errors.As(reloadErr, &apiErr) {
				redacted := *apiErr
				redacted.Body = profileValidationOutput(apiErr.Body, generated.Data)
				reloadErr = &redacted
			}
			if written != nil {
				restoreErr := written.restore()
				result.ConfigWritten = restoreErr != nil
				reloadErr = errors.Join(reloadErr, restoreErr)
				if restoreErr == nil && result.Restarted {
					reloadErr = errors.Join(reloadErr, config.RestartMihomoService())
					result.Restarted = false
				}
			}
			key := "sub.err.activation_reload"
			if result.ConfigWritten {
				key = "sub.err.activation_reload_written"
			}
			return result, fmt.Errorf("%s: %w", i18n.T(key), reloadErr)
		}
	}
	if s.client != nil && s.client.Generation() != generation {
		return result, errors.New(i18n.T("sub.err.activation_target_changed"))
	}
	if result.CoreApplied {
		s.applied = &confirmedProfileApply{target: target, result: result}
	}
	if err := commitProfileActivation(p, snapshot, result.CoreApplied, ""); err != nil {
		return result, fmt.Errorf("%s: %w", i18n.T("sub.err.activation_metadata"), err)
	}
	result.ActiveSaved = true
	if remote || !result.CoreApplied {
		s.applied = nil
	} else {
		s.applied.result.ActiveSaved = true
	}
	return result, nil
}

// ===== 内部辅助 =====

// AutoImportLocalSub 首次启动时自动将当前运行的 mihomo 配置文件复制为本地订阅。
// 若已有 SourceLocal 类型的订阅，或无法解析 mihomo 配置路径，则静默跳过。
// 返回导入的 Profile（成功时）或 nil（跳过/失败时）。
func (s *ProfileService) AutoImportLocalSub() (*profile.Profile, error) {
	cfg, err := config.Load()
	if err != nil {
		if errors.Is(err, config.ErrConfigNotFound) {
			defaultCopy := config.DefaultConfig
			cfg = &defaultCopy
			cfg.Subs = []profile.Profile{}
			cfg.ActiveSub = ""
		} else {
			return nil, nil // 配置异常，静默跳过
		}
	}

	if cfg.Core.Mode == "managed" {
		return nil, nil
	}
	// 已有本地订阅，跳过
	for _, p := range cfg.Subs {
		if p.Source.Kind == profile.SourceLocal {
			return nil, nil
		}
	}

	// 解析 mihomo 运行配置路径（已通过 -d 参数优先解析）
	mihomoPath, err := config.GetMihomoConfigPath()
	if err != nil {
		return nil, nil // 无本地内核配置，静默跳过
	}

	// 读取 mihomo 配置文件内容
	data, err := os.ReadFile(mihomoPath)
	if err != nil || len(data) == 0 {
		return nil, nil // 文件不可读或为空，静默跳过
	}

	// 构建 Profile 元数据（Source.Path 指向复制后的 raw.yaml，而非原始 mihomo 配置路径）
	p, err := saveNewProfile(profile.Profile{
		Name:      i18nLocalSubName,
		Source:    profile.SubSource{Kind: profile.SourceLocal},
		UpdatedAt: time.Now().Unix(),
	}, data, true, nil)
	if err != nil {
		return nil, err
	}

	return &p, nil
}

// i18nLocalSubName 本地订阅默认名称（硬编码，不依赖 i18n 初始化时序）。
const i18nLocalSubName = "Local Config"

// findProfile 按 UID 查找订阅元数据。
func (s *ProfileService) findProfile(uid string) (profile.Profile, error) {
	cfg, err := config.Load()
	if errors.Is(err, config.ErrConfigNotFound) {
		return profile.Profile{}, ErrSubNotFound
	} else if err != nil {
		return profile.Profile{}, err
	}
	return profileByUID(cfg, uid)
}

func profileByUID(cfg *config.Config, uid string) (profile.Profile, error) {
	for _, p := range cfg.Subs {
		if p.UID == uid {
			return p, nil
		}
	}
	return profile.Profile{}, ErrSubNotFound
}

func setActiveProfile(cfg *config.Config, p profile.Profile) error {
	if p.UID != "" {
		current, err := profileByUID(cfg, p.UID)
		if err != nil {
			return err
		}
		if !current.Source.SameOrigin(p.Source) {
			return errors.New(i18n.T("sub.err.source_changed"))
		}
	}
	cfg.ActiveSub = p.UID
	return nil
}

// uidExists 判断 UID 是否存在。
func (s *ProfileService) uidExists(uid string) (bool, error) {
	_, err := s.findProfile(uid)
	if errors.Is(err, ErrSubNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func validateUniqueProfileName(subs []profile.Profile, name string) error {
	for _, p := range subs {
		if strings.EqualFold(strings.TrimSpace(p.Name), name) {
			return ErrDuplicateProfileName
		}
	}
	return nil
}

// mutateProfile 修改单个订阅元数据后持久化。
func (s *ProfileService) mutateProfile(uid, name string, fn func(*profile.Profile) error) error {
	return config.Update(func(cfg *config.Config) error {
		for i := range cfg.Subs {
			p := &cfg.Subs[i]
			if p.UID != uid {
				continue
			}
			// Existing duplicate names must remain editable so users can resolve them.
			if !strings.EqualFold(strings.TrimSpace(p.Name), name) {
				if err := validateUniqueProfileName(cfg.Subs, name); err != nil {
					return err
				}
			}
			if fn != nil {
				if err := fn(p); err != nil {
					return err
				}
			}
			p.Name = name
			return nil
		}
		return ErrSubNotFound
	})
}

// persistMutation 加载配置、应用变更函数、保存。
// 保存采用读-改-写，调用方在 fn 内完成对 cfg 的就地修改。
func (s *ProfileService) persistMutation(fn func(*config.Config)) error {
	return config.Update(func(cfg *config.Config) error { fn(cfg); return nil })
}

// newUID 生成 8 字符 hex 订阅 ID（碰撞概率极低，足够本场景）。
func newUID() (string, error) {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// trimSpace 去除首尾空白。
func trimSpace(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t' || s[0] == '\n' || s[0] == '\r') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t' || s[len(s)-1] == '\n' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}

// ReadProfileMerge reads a subscription's per-profile merge.yaml (empty when unset).
func (s *ProfileService) ReadProfileMerge(uid string) ([]byte, error) {
	if _, err := s.findProfile(uid); err != nil {
		return nil, err
	}
	return profile.ReadProfileMerge(uid)
}

// SaveProfileMerge validates and persists (or removes when empty) a subscription's merge.yaml.
func (s *ProfileService) SaveProfileMerge(uid string, content []byte) error {
	if _, err := s.findProfile(uid); err != nil {
		return err
	}
	return profile.WriteProfileMerge(uid, content)
}
