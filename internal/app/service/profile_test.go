package service

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// isolateMihomoDiscovery 用空的 ps/systemctl 屏蔽宿主机环境，避免自动发现命中
// 开发机上真实运行的 mihomo，使测试只依赖临时 HOME（Windows 不走进程发现）。
func isolateMihomoDiscovery(t *testing.T) {
	t.Helper()
	binDir := t.TempDir()
	for _, name := range []string{"ps", "systemctl", "sudo"} {
		require.NoError(t, os.WriteFile(filepath.Join(binDir, name), []byte("#!/bin/sh\nexit 1\n"), 0755))
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// newIsolatedService 创建隔离 HOME 与 viper 的 ProfileService。
// 返回服务与配置目录（供测试写入原始订阅文件）。
func newIsolatedService(t *testing.T) *ProfileService {
	t.Helper()
	viper.Reset()
	t.Cleanup(viper.Reset)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("APPDATA", "") // 防 Windows 下搜到真实系统的 mihomo 目录
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")
	isolateMihomoDiscovery(t)

	// 预置一份最小 mihosh 配置文件，使 config.Load 可用。
	dir, err := config.GetConfigDir()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(dir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("test_url: http://example.com\n"), 0644))

	// 预置 mihomo 配置文件，防止 Activate 时找不到路径报错
	mihomoDir := filepath.Join(tmpHome, ".config", "mihomo")
	require.NoError(t, os.MkdirAll(mihomoDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(mihomoDir, "config.yaml"), []byte(""), 0644))

	return NewProfileService(nil)
}

func TestProfileService_AddAndList(t *testing.T) {
	s := newIsolatedService(t)

	p, err := s.AddProfile("订阅A", profile.SubSource{Kind: profile.SourceRemote, URL: "https://x.io/a"})
	require.NoError(t, err)
	assert.NotEmpty(t, p.UID)
	assert.Equal(t, "订阅A", p.Name)

	_, err = s.AddProfile("订阅B", profile.SubSource{Kind: profile.SourceLocal, Path: "/p/b.yaml"})
	require.NoError(t, err)

	subs, active, err := s.ListProfiles()
	require.NoError(t, err)
	assert.Len(t, subs, 2)
	assert.Empty(t, active, "新建订阅不应自动激活")
}

func TestProfileService_AddRejectsEmpty(t *testing.T) {
	s := newIsolatedService(t)

	_, err := s.AddProfile("", profile.SubSource{Kind: profile.SourceRemote, URL: "https://x.io"})
	require.Error(t, err)

	_, err = s.AddProfile("名", profile.SubSource{Kind: profile.SourceRemote, URL: "  "})
	require.Error(t, err)
}

func TestProfileService_RejectsDuplicateNames(t *testing.T) {
	i18n.Init()
	s := newIsolatedService(t)
	source := profile.SubSource{Kind: profile.SourceLocal, Path: "/p/a.yaml"}
	first, err := s.AddProfile("Alpha", source)
	require.NoError(t, err)
	otherSource := profile.SubSource{Kind: profile.SourceLocal, Path: "/p/b.yaml"}
	_, err = s.AddProfile("  alpha ", otherSource)
	require.EqualError(t, err, i18n.T("sub.err.duplicate_name"))
	second, err := s.AddProfile("Beta", source)
	require.NoError(t, err)
	require.EqualError(t, s.RenameProfile(second.UID, "ALPHA"), i18n.T("sub.err.duplicate_name"))
	require.EqualError(t, s.EditProfile(second.UID, " Alpha ", otherSource), i18n.T("sub.err.duplicate_name"))
	list, _, err := s.ListProfiles()
	require.NoError(t, err)
	require.Equal(t, []profile.Profile{first, second}, list)
}

func TestProfileService_CanEditExistingDuplicate(t *testing.T) {
	s := newIsolatedService(t)
	cfg, err := config.Load()
	require.NoError(t, err)
	source := profile.SubSource{Kind: profile.SourceLocal, Path: "/p/a.yaml"}
	cfg.Subs = []profile.Profile{
		{UID: "legacy1", Name: "Alpha", Source: source},
		{UID: "legacy2", Name: "Alpha", Source: source},
	}
	require.NoError(t, config.Save(cfg))
	otherSource := profile.SubSource{Kind: profile.SourceLocal, Path: "/p/b.yaml"}
	require.NoError(t, s.EditProfile("legacy2", "Alpha", otherSource))
	require.NoError(t, s.RenameProfile("legacy2", "Beta"))
	list, _, err := s.ListProfiles()
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.Equal(t, cfg.Subs[0], list[0])
	require.Equal(t, "Beta", list[1].Name)
	require.Equal(t, otherSource, list[1].Source)
}

func TestProfileService_Delete(t *testing.T) {
	s := newIsolatedService(t)

	p, err := s.AddProfile("待删", profile.SubSource{Kind: profile.SourceLocal, Path: "/p/x.yaml"})
	require.NoError(t, err)
	require.NoError(t, s.DeleteProfile(p.UID))

	subs, _, err := s.ListProfiles()
	require.NoError(t, err)
	assert.Empty(t, subs)
}

func TestProfileService_DeleteMissing(t *testing.T) {
	s := newIsolatedService(t)
	err := s.DeleteProfile("nope")
	assert.ErrorIs(t, err, ErrSubNotFound)
}

func TestProfileService_DeleteActiveClearsActiveSub(t *testing.T) {
	s := newIsolatedService(t)

	p, err := s.AddProfile("激活项", profile.SubSource{Kind: profile.SourceLocal, Path: "/p/a.yaml"})
	require.NoError(t, err)
	require.NoError(t, s.SetActiveSub(p.UID))

	_, active, err := s.ListProfiles()
	require.NoError(t, err)
	assert.Equal(t, p.UID, active)

	require.NoError(t, s.DeleteProfile(p.UID))
	_, active, err = s.ListProfiles()
	require.NoError(t, err)
	assert.Empty(t, active, "删除激活项后应清空 active_sub")
}

func TestProfileService_SetActiveSubValidation(t *testing.T) {
	s := newIsolatedService(t)

	// 设置不存在的 UID 应报错
	err := s.SetActiveSub("ghost")
	assert.ErrorIs(t, err, ErrSubNotFound)

	// 取消激活（空字符串）不报错
	require.NoError(t, s.SetActiveSub(""))
}

func TestProfileService_Rename(t *testing.T) {
	s := newIsolatedService(t)

	p, err := s.AddProfile("旧名", profile.SubSource{Kind: profile.SourceLocal, Path: "/p/a.yaml"})
	require.NoError(t, err)
	require.NoError(t, s.RenameProfile(p.UID, "新名"))

	got, err := s.findProfile(p.UID)
	require.NoError(t, err)
	assert.Equal(t, "新名", got.Name)

	// 空名拒绝
	err = s.RenameProfile(p.UID, "  ")
	require.Error(t, err)
}

func TestProfileService_EditProfile(t *testing.T) {
	s := newIsolatedService(t)

	p, err := s.AddProfile("原订阅", profile.SubSource{Kind: profile.SourceLocal, Path: "/old/path.yaml"})
	require.NoError(t, err)

	// 编辑名称 + 来源（local → remote）
	require.NoError(t, s.EditProfile(p.UID, "新订阅", profile.SubSource{Kind: profile.SourceRemote, URL: "https://new.io/sub"}))

	got, err := s.findProfile(p.UID)
	require.NoError(t, err)
	assert.Equal(t, "新订阅", got.Name)
	assert.Equal(t, profile.SourceRemote, got.Source.Kind)
	assert.Equal(t, "https://new.io/sub", got.Source.URL)

	// 来源 Kind 规范化：传入 remote URL（Kind 已正确）应原样保留
	require.NoError(t, s.EditProfile(p.UID, "X", profile.SubSource{Kind: profile.SourceRemote, URL: "https://auto.io/sub"}))
	got, err = s.findProfile(p.UID)
	require.NoError(t, err)
	assert.Equal(t, profile.SourceRemote, got.Source.Kind)
	assert.Equal(t, "https://auto.io/sub", got.Source.URL)

	// 空名拒绝
	err = s.EditProfile(p.UID, "  ", profile.SubSource{Kind: profile.SourceRemote, URL: "https://x.io/s"})
	require.Error(t, err)

	// 空来源拒绝
	err = s.EditProfile(p.UID, "ok", profile.SubSource{Kind: profile.SourceLocal, Path: "  "})
	require.Error(t, err)

	// 不存在的 UID 报错
	err = s.EditProfile("ghost", "ok", profile.SubSource{Kind: profile.SourceLocal, Path: "/p/x.yaml"})
	assert.ErrorIs(t, err, ErrSubNotFound)
}

func TestProfileService_FetchLocal(t *testing.T) {
	s := newIsolatedService(t)

	// 准备本地源文件
	srcDir := t.TempDir()
	srcPath := filepath.Join(srcDir, "sub.yaml")
	require.NoError(t, os.WriteFile(srcPath, []byte("mode: rule\nproxies: []\n"), 0644))

	p, err := s.AddProfile("本地", profile.SubSource{Kind: profile.SourceLocal, Path: srcPath})
	require.NoError(t, err)
	require.NoError(t, s.FetchProfile(p.UID))

	// UpdatedAt 应被刷新
	got, err := s.findProfile(p.UID)
	require.NoError(t, err)
	assert.NotZero(t, got.UpdatedAt)
}

func TestProfileServiceKeepsLastGoodSubscriptionUsage(t *testing.T) {
	s := newIsolatedService(t)
	var mode atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load() {
		case 0:
			w.Header().Add("X-Amz-Meta-Subscription-Userinfo", "upload=512; download=1024")
			w.Header().Add("X-Amz-Meta-Subscription-Userinfo", "total=8192; expire=2000000000")
		case 1:
			w.Header().Set("Subscription-Userinfo", "upload=6000; total=8192")
			_, _ = w.Write([]byte("invalid configuration"))
			return
		}
		_, _ = w.Write([]byte("mode: rule\nproxies: []\n"))
	}))
	defer server.Close()

	p, err := s.AddProfile("Remote", profile.SubSource{Kind: profile.SourceRemote, URL: server.URL})
	require.NoError(t, err)
	require.NoError(t, s.FetchProfile(p.UID))
	loaded, err := s.findProfile(p.UID)
	require.NoError(t, err)
	upload, download := int64(512), int64(1024)
	require.Equal(t, &profile.SubscriptionUsage{
		UsedBytes: 1536, TotalBytes: 8192, ExpiresAt: 2000000000,
		UploadBytes: &upload, DownloadBytes: &download,
	}, loaded.Usage)

	mode.Store(1)
	require.Error(t, s.FetchProfile(p.UID))
	afterFailure, err := s.findProfile(p.UID)
	require.NoError(t, err)
	require.Equal(t, loaded.Usage, afterFailure.Usage)
	require.Equal(t, loaded.UpdatedAt, afterFailure.UpdatedAt)

	mode.Store(2)
	require.NoError(t, s.FetchProfile(p.UID))
	withoutHeader, err := s.findProfile(p.UID)
	require.NoError(t, err)
	require.Equal(t, loaded.Usage, withoutHeader.Usage)
}

func TestProfileService_MergeRoundTrip(t *testing.T) {
	s := newIsolatedService(t)

	_, err := s.AddProfile("合并测试", profile.SubSource{Kind: profile.SourceLocal, Path: "/p/a.yaml"})
	require.NoError(t, err)

	// 初始无 merge
	data, err := s.LoadMerge()
	require.NoError(t, err)
	assert.Nil(t, data)

	// 写入合法 merge
	merge := []byte("rules:\n  - DOMAIN,a.com,DIRECT\n")
	require.NoError(t, s.SaveMerge(merge))

	data, err = s.LoadMerge()
	require.NoError(t, err)
	assert.Equal(t, merge, data)

	// 非法 YAML 拒绝写盘
	err = s.SaveMerge([]byte("mode: {broken:\n"))
	require.Error(t, err)

	// 原内容未变
	data, err = s.LoadMerge()
	require.NoError(t, err)
	assert.Equal(t, merge, data)
}

func TestProfileService_ActivateMissingRaw(t *testing.T) {
	s := newIsolatedService(t)
	p, err := s.AddProfile("无raw", profile.SubSource{Kind: profile.SourceLocal, Path: "/p/a.yaml"})
	require.NoError(t, err)

	// 未 fetch 过 raw.yaml → 应返回 ErrRawNotFound
	_, err = s.Activate(p.UID)
	require.Error(t, err)
	assert.ErrorIs(t, err, profile.ErrRawNotFound)
}

func TestProfileServiceRetriesReloadUntilConfirmed(t *testing.T) {
	s := newIsolatedService(t)
	var reloads atomic.Int32
	attachProfileController(t, s, func(w http.ResponseWriter, r *http.Request) {
		if reloads.Add(1) == 1 {
			http.Error(w, "temporary reload failure", http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	p, err := s.AddProfile("reload test", profile.SubSource{Kind: profile.SourceLocal, Path: "/p/a.yaml"})
	require.NoError(t, err)
	require.NoError(t, profile.WriteRaw(p.UID, []byte("mode: rule\nproxies: []\n")))

	first, err := s.Activate(p.UID)
	require.ErrorContains(t, err, i18n.T("sub.err.activation_reload"))
	require.False(t, first.ConfigWritten)
	require.False(t, first.CoreApplied)
	require.False(t, first.ActiveSaved)
	cfg, err := config.Load()
	require.NoError(t, err)
	require.Empty(t, cfg.ActiveSub)

	second, err := s.Activate(p.UID)
	require.NoError(t, err)
	require.True(t, second.CoreApplied)
	require.True(t, second.ActiveSaved)
	require.NotEmpty(t, second.BackupName, "retry writes over the restored configuration")
	require.Equal(t, int32(2), reloads.Load())

	third, err := s.Activate(p.UID)
	require.NoError(t, err)
	require.True(t, third.ActiveSaved)
	require.Equal(t, int32(2), reloads.Load(), "confirmed configuration can skip another reload")
}

func TestProfileServiceRetriesOnlyFailedRemoteMetadata(t *testing.T) {
	s := newIsolatedService(t)
	p, err := s.AddProfile("metadata test", profile.SubSource{Kind: profile.SourceLocal, Path: "/p/a.yaml"})
	require.NoError(t, err)
	require.NoError(t, profile.WriteRaw(p.UID, []byte("mode: rule\nproxies: []\n")))
	root, err := config.GetConfigDir()
	require.NoError(t, err)
	metadata := filepath.Join(root, "config.yaml")
	var reloads atomic.Int32
	endpoint := attachProfileController(t, s, func(w http.ResponseWriter, r *http.Request) {
		if reloads.Add(1) == 1 {
			if err := os.WriteFile(metadata, []byte("invalid: [\n"), 0600); err != nil {
				t.Error(err)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	})
	require.NoError(t, config.Update(func(cfg *config.Config) error {
		cfg.Core.ExternalController = endpoint
		return nil
	}))
	original, err := os.ReadFile(metadata)
	require.NoError(t, err)

	first, err := s.Activate(p.UID)
	require.ErrorContains(t, err, i18n.T("sub.err.activation_metadata"))
	require.True(t, first.Remote)
	require.True(t, first.CoreApplied)
	require.False(t, first.ActiveSaved)
	require.False(t, first.ConfigWritten)
	require.NoError(t, os.WriteFile(metadata, original, 0600))

	second, err := s.Activate(p.UID)
	require.NoError(t, err)
	require.True(t, second.ActiveSaved)
	require.Equal(t, int32(1), reloads.Load())
	cfg, err := config.Load()
	require.NoError(t, err)
	require.Equal(t, p.UID, cfg.ActiveSub)
}

func attachProfileController(t *testing.T, s *ProfileService, handler http.HandlerFunc) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/configs" {
			t.Errorf("unexpected controller request %s %s", r.Method, r.URL)
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	s.client = api.NewClient(config.MihomoEndpoint{ExternalController: server.URL}, 2000)
	return server.URL
}

// TestProfileService_ActivateRewritesWhenConfigChanged 验证离线保存与待重启状态。
func TestProfileService_ActivateRewritesWhenConfigChanged(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", "")
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")
	isolateMihomoDiscovery(t)
	viper.Reset()
	t.Cleanup(viper.Reset)

	mihoshDir := filepath.Join(home, ".mihosh")
	require.NoError(t, os.MkdirAll(mihoshDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(mihoshDir, "config.yaml"),
		[]byte("test_url: http://example.com\n"), 0644))

	s := NewProfileService(nil)

	p, err := s.AddProfile("变更测试", profile.SubSource{Kind: profile.SourceLocal, Path: "/p/a.yaml"})
	require.NoError(t, err)
	require.NoError(t, profile.WriteRaw(p.UID, []byte("mode: rule\nproxies: []\n")))

	// mihomoPath 放一份与生成内容不同的旧配置。
	mihomoDir := filepath.Join(home, ".config", "mihomo")
	require.NoError(t, os.MkdirAll(mihomoDir, 0755))
	mihomoPath := filepath.Join(mihomoDir, "config.yaml")
	require.NoError(t, os.WriteFile(mihomoPath, []byte("mode: direct\n"), 0644))

	res, err := s.Activate(p.UID)
	require.NoError(t, err)
	require.True(t, res.ConfigWritten)
	require.True(t, res.NeedsRestart)
	require.True(t, res.ActiveSaved)
	require.False(t, res.CoreApplied)
	cfg, err := config.Load()
	require.NoError(t, err)
	require.Equal(t, p.UID, cfg.ActiveSub)
	require.Equal(t, profile.ApplyWaiting, cfg.Subs[0].Update.Apply)
}

// TestProfileService_ActivatePreservesManagedFields 验证：当订阅 S 与 merge M 都未提供
// mihomo 设置页托管的 5 个字段时，Activate 仍会从当前 O 中保留它们，避免被订阅覆盖丢失。
func TestProfileService_ActivatePreservesManagedFields(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", "")
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")
	isolateMihomoDiscovery(t)
	viper.Reset()
	t.Cleanup(viper.Reset)

	mihoshDir := filepath.Join(home, ".mihosh")
	require.NoError(t, os.MkdirAll(mihoshDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(mihoshDir, "config.yaml"),
		[]byte("test_url: http://example.com\n"), 0644))

	s := NewProfileService(nil)
	p, err := s.AddProfile("保留字段测试", profile.SubSource{Kind: profile.SourceLocal, Path: "/p/a.yaml"})
	require.NoError(t, err)

	// 订阅 S 不包含 5 个托管字段。
	require.NoError(t, profile.WriteRaw(p.UID, []byte(""+
		"mode: rule\n"+
		"proxies: []\n"+
		"proxy-groups: []\n")))

	// merge M 也不包含 5 个托管字段。
	require.NoError(t, profile.WriteMerge([]byte("rules:\n  - MATCH,DIRECT\n")))

	// 当前 O 已包含设置页托管字段，Activate 后应继续保留。
	mihomoDir := filepath.Join(home, ".config", "mihomo")
	require.NoError(t, os.MkdirAll(mihomoDir, 0755))
	mihomoPath := filepath.Join(mihomoDir, "config.yaml")
	require.NoError(t, os.WriteFile(mihomoPath, []byte(""+
		"external-controller: 127.0.0.1:9090\n"+
		"secret: abc123\n"+
		"mixed-port: 7890\n"+
		"allow-lan: true\n"+
		"log-level: debug\n"+
		"mode: global\n"), 0644))

	res, err := s.Activate(p.UID)
	require.NoError(t, err)
	require.True(t, res.NeedsRestart)

	written, err := os.ReadFile(mihomoPath)
	require.NoError(t, err)
	assert.Contains(t, string(written), "external-controller: 127.0.0.1:9090")
	assert.Contains(t, string(written), "secret: abc123")
	assert.Contains(t, string(written), "mixed-port: 7890")
	assert.Contains(t, string(written), "allow-lan: true")
	assert.Contains(t, string(written), "log-level: debug")
}

// TestProfileService_ActivateManagedFieldsOverrideSubscription 验证：即使订阅 S 自带
// 这 5 个字段，Activate 后也必须以当前 O 中的托管值为准，避免设置页值被订阅覆盖。
func TestProfileService_ActivateManagedFieldsOverrideSubscription(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", "")
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")
	isolateMihomoDiscovery(t)
	viper.Reset()
	t.Cleanup(viper.Reset)

	mihoshDir := filepath.Join(home, ".mihosh")
	require.NoError(t, os.MkdirAll(mihoshDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(mihoshDir, "config.yaml"),
		[]byte("test_url: http://example.com\n"), 0644))

	s := NewProfileService(nil)
	p, err := s.AddProfile("托管字段优先级测试", profile.SubSource{Kind: profile.SourceLocal, Path: "/p/a.yaml"})
	require.NoError(t, err)

	// 订阅 S 明确带了与当前 O 冲突的 5 个字段。
	require.NoError(t, profile.WriteRaw(p.UID, []byte(""+
		"mixed-port: 17890\n"+
		"allow-lan: false\n"+
		"log-level: debug\n"+
		"external-controller: 127.0.0.1:19090\n"+
		"secret: from-subscription\n"+
		"mode: rule\n"+
		"proxies: []\n")))

	mihomoDir := filepath.Join(home, ".config", "mihomo")
	require.NoError(t, os.MkdirAll(mihomoDir, 0755))
	mihomoPath := filepath.Join(mihomoDir, "config.yaml")
	require.NoError(t, os.WriteFile(mihomoPath, []byte(""+
		"mixed-port: 7890\n"+
		"allow-lan: true\n"+
		"log-level: info\n"+
		"external-controller: 0.0.0.0:9090\n"+
		"secret: xxxxx\n"+
		"mode: global\n"), 0644))

	res, err := s.Activate(p.UID)
	require.NoError(t, err)
	require.True(t, res.NeedsRestart)

	written, err := os.ReadFile(mihomoPath)
	require.NoError(t, err)
	got := string(written)
	assert.Contains(t, got, "mixed-port: 7890")
	assert.Contains(t, got, "allow-lan: true")
	assert.Contains(t, got, "log-level: info")
	assert.Contains(t, got, "external-controller: 0.0.0.0:9090")
	assert.Contains(t, got, "secret: xxxxx")
	assert.NotContains(t, got, "mixed-port: 17890")
	assert.NotContains(t, got, "allow-lan: false")
	assert.NotContains(t, got, "external-controller: 127.0.0.1:19090")
	assert.NotContains(t, got, "secret: from-subscription")
}

// TestNewUID verifies UID uniqueness and format.
func TestNewUID(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		uid, err := newUID()
		require.NoError(t, err)
		assert.Len(t, uid, 8, "UID 应为 8 字符 hex")
		assert.False(t, seen[uid], "UID 不应重复: %s", uid)
		seen[uid] = true
	}
}

func TestReserveProfileUIDSkipsMetadataAndExistingRawDirectory(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	require.NoError(t, profile.WriteRaw("cafebabe", []byte("proxies: []\n")))
	candidates := []string{"deadbeef", "cafebabe", "abc01234"}
	uid, path, err := reserveProfileUID([]profile.Profile{{UID: "DEADBEEF"}}, func() (string, error) {
		next := candidates[0]
		candidates = candidates[1:]
		return next, nil
	})
	require.NoError(t, err)
	require.Equal(t, "abc01234", uid)
	require.DirExists(t, filepath.Dir(path))
	old, err := profile.ReadRawFile("cafebabe")
	require.NoError(t, err)
	require.Equal(t, []byte("proxies: []\n"), old)
}

func TestProfileService_FirstStartup(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("APPDATA", "")
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")
	isolateMihomoDiscovery(t)

	// 预置 mihomo 配置文件，模拟本地存在运行中的 mihomo
	mihomoDir := filepath.Join(tmpHome, ".config", "mihomo")
	require.NoError(t, os.MkdirAll(mihomoDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(mihomoDir, "config.yaml"), []byte("port: 7890\n"), 0644))

	s := NewProfileService(nil)

	// 1. 在 mihosh 配置文件不存在时，ListProfiles 应正常返回空列表
	subs, active, err := s.ListProfiles()
	require.NoError(t, err)
	assert.Empty(t, subs)
	assert.Empty(t, active)

	// 2. 在 mihosh 配置文件不存在时，AutoImportLocalSub 应成功自动导入本地配置
	imported, err := s.AutoImportLocalSub()
	require.NoError(t, err)
	require.NotNil(t, imported)
	assert.Equal(t, "Local Config", imported.Name)

	// 3. 导入后应已生成 mihosh 配置文件且 ListProfiles 可查出
	subsAfter, _, err := s.ListProfiles()
	require.NoError(t, err)
	assert.Len(t, subsAfter, 1)
	assert.Equal(t, imported.UID, subsAfter[0].UID)
}

func TestSubscriptionProxyURLUsesControllerHostAndMixedPort(t *testing.T) {
	for _, trial := range []struct {
		controller, want string
	}{
		{"https://controller.example.test:9443", "http://controller.example.test:7888"},
		{"[2001:db8::1]:9090", "http://[2001:db8::1]:7888"},
		{":9090", "http://127.0.0.1:7888"},
		{"https://LOCALHOST.:9090", "http://127.0.0.1:7888"},
		{"https://0.0.0.0:9090", "http://127.0.0.1:7888"},
		{"http://[::1]:9090", "http://127.0.0.1:7888"},
	} {
		t.Run(trial.controller, func(t *testing.T) {
			require.Equal(t, trial.want, EndpointProxyURL(config.MihomoEndpoint{
				ExternalController: trial.controller,
				MixedPort:          7888,
			}))
		})
	}
}

func TestDeleteProfilePreservesReferencedSource(t *testing.T) {
	for _, kind := range []string{"raw", "profiles", "alias"} {
		t.Run(kind, func(t *testing.T) {
			s := newIsolatedService(t)
			a, err := s.AddProfile("A", profile.SubSource{Kind: profile.SourceLocal, Path: "unused"})
			require.NoError(t, err)
			dir, err := config.GetConfigDir()
			require.NoError(t, err)
			storage := kind
			if storage == "alias" {
				storage = "raw"
			}
			path := filepath.Join(dir, storage, a.UID, "raw.yaml")
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
			require.NoError(t, os.WriteFile(path, []byte("rules: [MATCH]\n"), 0600))
			if kind == "alias" {
				alias := filepath.Join(dir, "alias.yaml")
				if os.Symlink(path, alias) != nil {
					t.Skip("no symlinks")
				}
				path = alias
			}
			b, err := s.AddProfile("B", profile.SubSource{Kind: profile.SourceLocal, Path: path})
			require.NoError(t, err)
			require.NoError(t, s.DeleteProfile(a.UID))
			require.FileExists(t, path)
			require.NoError(t, s.FetchProfile(b.UID))
		})
	}
}

func TestProfileSourceBindingAndRequiredCredentials(t *testing.T) {
	s := newIsolatedService(t)
	a, b := t.TempDir(), t.TempDir()
	t.Chdir(a)
	local, err := s.AddProfile("file", profile.SubSource{Kind: profile.SourceLocal, Path: "./a.yaml"})
	require.NoError(t, err)
	require.Equal(t, filepath.Join(a, "a.yaml"), local.Source.Path)
	require.NoError(t, s.EditProfile(local.UID, "file", profile.SubSource{Kind: profile.SourceLocal, Path: "./b.yaml"}))
	require.NoError(t, os.WriteFile(filepath.Join(a, "b.yaml"), []byte("mode: rule\n"), 0600))
	t.Chdir(b)
	require.NoError(t, s.FetchProfile(local.UID))
	require.NoError(t, config.Update(func(cfg *config.Config) error { cfg.Subs[0].Source.Path = "b.yaml"; return nil }))
	require.NoError(t, os.WriteFile("b.yaml", []byte("mode: global\n"), 0600))
	require.Error(t, s.FetchProfile(local.UID))
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); _, _ = w.Write([]byte("mode: rule\n")) }))
	defer server.Close()
	src := profile.SubSource{URL: server.URL + "/" + profile.RedactedPlaceholder, UpdateInterval: 1}
	remote, err := s.AddProfile("remote", src)
	require.NoError(t, err)
	batch, err := s.UpdateDueRemoteProfiles(t.Context(), time.Now())
	require.NoError(t, err)
	require.Zero(t, batch.Total)
	item, err := s.UpdateProfile(t.Context(), remote.UID)
	require.Error(t, err)
	require.Equal(t, "credentials_required", item.Stage)
	_, err = s.Activate(remote.UID)
	require.Error(t, err)
	require.Zero(t, hits.Load())
	src.URL = server.URL
	require.NoError(t, s.EditProfile(remote.UID, "remote", src))
	batch, err = s.UpdateDueRemoteProfiles(t.Context(), time.Now())
	require.NoError(t, err)
	require.Equal(t, 1, batch.Updated)
	require.EqualValues(t, 1, hits.Load())
}
