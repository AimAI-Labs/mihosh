package service

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	syncinfra "github.com/AimAI-Labs/mihosh/internal/infrastructure/sync"
	"github.com/stretchr/testify/require"
)

type memorySyncStore struct {
	mu      sync.Mutex
	snaps   map[string]syncinfra.Snapshot
	history map[string]map[int64]syncinfra.Snapshot
}

func newMemorySyncStore() *memorySyncStore {
	return &memorySyncStore{snaps: make(map[string]syncinfra.Snapshot), history: make(map[string]map[int64]syncinfra.Snapshot)}
}

func (m *memorySyncStore) Push(_ context.Context, snap syncinfra.Snapshot, expected syncinfra.Revision) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := syncinfra.NormalizeProfileKey(snap.Meta.ProfileKey)
	previous, exists := m.snaps[key]
	if expected != (syncinfra.Revision{Number: previous.Meta.Revision, SHA256: previous.Meta.SHA256}) {
		return syncinfra.ErrRevisionConflict
	}
	if exists {
		if m.history[key] == nil {
			m.history[key] = make(map[int64]syncinfra.Snapshot)
		}
		m.history[key][previous.Meta.Revision] = previous
	}
	snap.Meta.ProfileKey = key
	snap.Meta.Revision = expected.Number + 1
	m.snaps[key] = snap
	return nil
}

func (m *memorySyncStore) PullRevision(_ context.Context, profileKey string, revision int64) (syncinfra.Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	snap, ok := m.history[syncinfra.NormalizeProfileKey(profileKey)][revision]
	if !ok {
		return syncinfra.Snapshot{}, syncinfra.ErrSnapshotNotFound
	}
	return snap, nil
}

func (m *memorySyncStore) Pull(_ context.Context, profileKey string) (syncinfra.Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := syncinfra.NormalizeProfileKey(profileKey)
	snap, ok := m.snaps[key]
	if !ok {
		return syncinfra.Snapshot{}, syncinfra.ErrSnapshotNotFound
	}
	return snap, nil
}

func (m *memorySyncStore) Status(_ context.Context, profileKey string) (syncinfra.SnapshotMeta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := syncinfra.NormalizeProfileKey(profileKey)
	snap, ok := m.snaps[key]
	if !ok {
		return syncinfra.SnapshotMeta{}, syncinfra.ErrSnapshotNotFound
	}
	return snap.Meta, nil
}

func (m *memorySyncStore) Close() error { return nil }

func TestRestoreBundleRejectsInvalidRulesWithoutReplacingAnyFile(t *testing.T) {
	root := t.TempDir()
	seedSyncDevice(t, root)
	svc := NewSyncService()
	beforeConfig, beforeFiles, err := config.ReadProfileFiles()
	require.NoError(t, err)
	bundle, err := svc.CollectLocalBundle(false)
	require.NoError(t, err)
	bundle.MergeYAML = []byte("log-level: debug\n")
	bundle.RuleEdits = []byte("legacy:\n  mixed-port: 7890\n")
	bundle.Config.Preferences.Language = "en-US"
	archive := filepath.Join(t.TempDir(), "invalid-rules.tar.gz")
	_, err = syncinfra.WriteArchiveFile(archive, bundle)
	require.ErrorIs(t, err, syncinfra.ErrInvalidArchive)
	result, err := svc.RestoreBundle(bundle, archive, "")
	require.ErrorContains(t, err, "validate rule-edits.yaml")
	require.False(t, result.RestoredMerge)
	afterConfig, afterFiles, err := config.ReadProfileFiles()
	require.NoError(t, err)
	require.Equal(t, beforeConfig, afterConfig)
	require.Equal(t, beforeFiles, afterFiles)
}

func seedSyncDevice(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("MIHOSH_CONFIG_DIR", dir)
	cfg := config.DefaultConfig
	cfg.TestURL = "https://cp.cloudflare.com/generate_204"
	cfg.Timeout = 3500
	cfg.Language = "zh-CN"
	cfg.Theme = "nord"
	cfg.BorderStyle = "square"
	cfg.AutoRefreshInterval = 12
	cfg.Core.ExternalSecret = "local-core-secret"
	cfg.Sync = config.SyncConfig{
		DSN:        "postgres://u:supersecret@db.internal:5432/mihosh",
		ProfileKey: "workstation",
	}
	cfg.ActiveSub = "uid-main"
	cfg.Subs = []profile.Profile{{
		UID:  "uid-main",
		Name: "Main Airport",
		Source: profile.SubSource{
			Kind:           profile.SourceRemote,
			URL:            "https://sub.example.com/get?token=myrealsecret&flag=meta",
			UseProxy:       true,
			UserAgent:      "mihosh/test",
			UpdateInterval: 360,
		},
	}}
	require.NoError(t, config.Save(&cfg))
	require.NoError(t, profile.WriteMerge([]byte("mixed-port: 7890\nsecret: my-controller-secret\nlog-level: warning\n")))

	rulePath, err := profile.RuleEditsPath()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(rulePath, []byte("edits:\n  - rule: DOMAIN,example.org,DIRECT\n"), 0600))

	require.NoError(t, profile.WriteChainEdits(profile.ChainEdits{
		Chains: []profile.ProxyChain{{
			Group:   "PROXY",
			Nodes:   []string{"HK-1", "US-2"},
			Enabled: true,
		}},
	}))
}

func TestSyncServiceExportImportAndPreserveRedactedSecrets(t *testing.T) {
	deviceA := t.TempDir()
	deviceB := t.TempDir()
	archivePath := filepath.Join(t.TempDir(), "mihosh-sync.tar.gz")

	seedSyncDevice(t, deviceA)
	svc := NewSyncService()

	// Export from Device A with automatic redaction.
	exp, err := svc.ExportArchive(archivePath, true)
	require.NoError(t, err)
	require.True(t, exp.Redacted)
	require.GreaterOrEqual(t, exp.RedactedCount, 2)
	require.Equal(t, 1, exp.SubsCount)

	// Import onto fresh Device B.
	t.Setenv("MIHOSH_CONFIG_DIR", deviceB)
	restoredB, err := svc.ImportArchive(archivePath)
	require.NoError(t, err)
	require.True(t, restoredB.RestoredMerge)
	require.True(t, restoredB.RestoredRules)
	require.True(t, restoredB.RestoredChains)
	require.Equal(t, 1, restoredB.SubsCount)

	cfgB, err := config.Load()
	require.NoError(t, err)
	require.Equal(t, "nord", cfgB.Theme)
	require.Equal(t, "square", cfgB.BorderStyle)
	require.Equal(t, 3500, cfgB.Timeout)
	require.Equal(t, "uid-main", cfgB.ActiveSub)
	require.Empty(t, cfgB.Core.ExternalSecret)
	require.Empty(t, cfgB.Sync.DSN)
	require.Contains(t, cfgB.Subs[0].Source.URL, syncinfra.RedactedPlaceholder)
	require.NotContains(t, cfgB.Subs[0].Source.URL, "myrealsecret")

	mergeB, err := profile.ReadMerge()
	require.NoError(t, err)
	require.Contains(t, string(mergeB), syncinfra.RedactedPlaceholder)
	require.NotContains(t, string(mergeB), "my-controller-secret")

	chainsB, err := profile.ReadChainEdits()
	require.NoError(t, err)
	ch, ok := chainsB.GroupChain("PROXY")
	require.True(t, ok)
	require.Equal(t, []string{"HK-1", "US-2"}, ch.Nodes)

	// Re-importing the redacted archive back onto Device A must preserve Device A's real secrets.
	t.Setenv("MIHOSH_CONFIG_DIR", deviceA)
	restoredA, err := svc.ImportArchive(archivePath)
	require.NoError(t, err)
	require.GreaterOrEqual(t, restoredA.PreservedSecrets, 2)

	cfgA, err := config.Load()
	require.NoError(t, err)
	require.Equal(t, "https://sub.example.com/get?token=myrealsecret&flag=meta", cfgA.Subs[0].Source.URL)
	require.Equal(t, "local-core-secret", cfgA.Core.ExternalSecret)
	require.Equal(t, "postgres://u:supersecret@db.internal:5432/mihosh", cfgA.Sync.DSN)

	mergeA, err := profile.ReadMerge()
	require.NoError(t, err)
	require.Contains(t, string(mergeA), "my-controller-secret")
}

func TestSyncRestoreReportsAvailabilityOnSameAndNewDevice(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)
	const raw = "proxies: []\n"
	local := profile.Profile{UID: "local", Name: "Local", Source: profile.SubSource{Kind: profile.SourceLocal, Path: filepath.Join(root, "local-profile.yaml")}}
	require.NoError(t, os.WriteFile(local.Source.Path, []byte(raw), 0600))
	remote := profile.Profile{UID: "remote", Name: "Remote", Source: profile.SubSource{Kind: profile.SourceRemote, URL: "https://example.invalid/fixture-key"}}
	remote.Update.Fetch = profile.FetchReady
	remote.Update.Apply = profile.ApplyApplied
	require.NoError(t, profile.WriteRawForSource(remote, []byte(raw)))
	cfg := config.DefaultConfig
	cfg.Subs = []profile.Profile{remote, local}
	cfg.ActiveSub = remote.UID
	require.NoError(t, config.Save(&cfg))
	svc := NewSyncService()
	archive := filepath.Join(t.TempDir(), "restore.tar.gz")
	_, err := svc.ExportArchive(archive, true)
	require.NoError(t, err)
	res, err := svc.ImportArchive(archive)
	require.NoError(t, err)
	require.False(t, res.CoreNeedsApply)
	require.Equal(t, []SyncRestoredSubscription{{"remote", "Remote", "available"}, {"local", "Local", "available"}}, res.Subscriptions)
	require.Equal(t, 1, res.PreservedSecrets)

	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	res, err = svc.ImportArchive(archive)
	require.NoError(t, err)
	require.True(t, res.CoreNeedsApply)
	require.Equal(t, []SyncRestoredSubscription{{"remote", "Remote", "credentials_required"}, {"local", "Local", "file_required"}}, res.Subscriptions)
	require.Zero(t, res.PreservedSecrets)
	require.NotContains(t, res.DetailLines(), remote.Source.URL)
}

func TestSyncExportAndPushRedactAllOverlayFiles(t *testing.T) {
	root := t.TempDir()
	seedSyncDevice(t, root)
	const privateURL = "https://marker@sample.invalid/private?fixture=marker"
	require.NoError(t, config.Update(func(cfg *config.Config) error { cfg.TestURL = privateURL; return nil }))
	merge := []byte("# merge-comment-credential\nexternal-ui: &shared alias-credential\nsecret: *shared\n")
	rules := []byte("# rules-comment-credential\nunknown: dropped-rule-metadata\nlist: &list ['DOMAIN,fixture.test,https://example.invalid/ru1']\nlegacy:\n  prepend-rules: *list\nedits:\n  - rule: 'DOMAIN,fixture.test,https://example.invalid/ru2'\n")
	chains := []byte("# chains-comment-credential\nunknown: dropped-chain-metadata\nchains:\n  - group: 'https://example.invalid/cha1'\n    nodes: ['https://example.invalid/cha2', DIRECT]\n    enabled: true\n")
	for name, content := range map[string][]byte{"merge.yaml": merge, "rule-edits.yaml": rules, "chain-edits.yaml": chains} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), content, 0600))
	}
	store := newMemorySyncStore()
	svc := NewSyncService()
	svc.openStore = func(context.Context, string) (syncinfra.Store, error) { return store, nil }
	archive := filepath.Join(t.TempDir(), "default.tar.gz")
	_, err := svc.ExportArchive(archive, true)
	require.NoError(t, err)
	fromArchive, err := syncinfra.ReadArchiveFile(archive)
	require.NoError(t, err)
	_, err = svc.Push(t.Context(), "fixture", "default", true)
	require.NoError(t, err)
	snapshot, err := store.Pull(t.Context(), "default")
	require.NoError(t, err)
	fromPush, err := syncinfra.DecodeTarGz(snapshot.Payload)
	require.NoError(t, err)
	require.Empty(t, fromArchive.Config.Preferences.TestURL)
	require.Empty(t, fromPush.Config.Preferences.TestURL)
	require.Equal(t, fromArchive.MergeYAML, fromPush.MergeYAML)
	require.Equal(t, fromArchive.RuleEdits, fromPush.RuleEdits)
	require.Equal(t, fromArchive.ChainEdits, fromPush.ChainEdits)
	for _, overlay := range [][]byte{fromArchive.MergeYAML, fromArchive.RuleEdits, fromArchive.ChainEdits} {
		require.Contains(t, string(overlay), syncinfra.RedactedPlaceholder)
		for _, credential := range []string{"-credential", "dropped-", "/ru1", "/ru2", "/cha1", "/cha2"} {
			require.NotContains(t, string(overlay), credential)
		}
	}
	_, err = svc.ImportArchive(archive)
	require.NoError(t, err)
	restored, files, err := config.ReadProfileFiles()
	require.NoError(t, err)
	require.Equal(t, privateURL, restored.TestURL)
	require.Contains(t, string(files.Merge), "alias-credential")
	require.Contains(t, string(files.Rules), "/ru1")
	require.Contains(t, string(files.Rules), "/ru2")
	require.Contains(t, string(files.Chains), "/cha1")
	require.Contains(t, string(files.Chains), "/cha2")

	// The explicit unredacted archive remains an exact copy of all three overlays.
	for name, content := range map[string][]byte{"merge.yaml": merge, "rule-edits.yaml": rules, "chain-edits.yaml": chains} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), content, 0600))
	}
	_, err = svc.ExportArchive(archive, false)
	require.NoError(t, err)
	raw, err := syncinfra.ReadArchiveFile(archive)
	require.NoError(t, err)
	require.Equal(t, merge, raw.MergeYAML)
	require.Equal(t, rules, raw.RuleEdits)
	require.Equal(t, chains, raw.ChainEdits)
}

func TestSyncServicePostgresPushStatusPull(t *testing.T) {
	store := newMemorySyncStore()
	svc := &SyncService{
		openStore: func(context.Context, string) (syncinfra.Store, error) {
			return store, nil
		},
	}

	deviceA := t.TempDir()
	deviceB := t.TempDir()
	seedSyncDevice(t, deviceA)

	// Initially remote is empty.
	stEmpty, err := svc.Status(context.Background(), "", "")
	require.NoError(t, err)
	require.Equal(t, "remote_empty", stEmpty.State)
	require.Equal(t, "workstation", stEmpty.ProfileKey)
	require.NotContains(t, stEmpty.DSN, "supersecret")

	// Push from Device A.
	pushed, err := svc.Push(context.Background(), "", "", true)
	require.NoError(t, err)
	require.True(t, pushed.Redacted)
	require.Equal(t, "workstation", pushed.ProfileKey)
	require.NotContains(t, pushed.DSN, "supersecret")

	// Status immediately after push is in_sync.
	stInSync, err := svc.Status(context.Background(), "", "")
	require.NoError(t, err)
	require.Equal(t, "in_sync", stInSync.State)

	// Mutating local theme makes status diverged.
	require.NoError(t, config.Update(func(cfg *config.Config) error {
		cfg.Theme = "gruvbox"
		return nil
	}))
	stDiv, err := svc.Status(context.Background(), "", "")
	require.NoError(t, err)
	require.Equal(t, "diverged", stDiv.State)

	// Pull on Device B restores everything from PostgreSQL snapshot.
	t.Setenv("MIHOSH_CONFIG_DIR", deviceB)
	pulled, err := svc.Pull(context.Background(), "postgres://u:supersecret@db.internal:5432/mihosh", "workstation")
	require.NoError(t, err)
	require.Equal(t, "workstation", pulled.ProfileKey)
	require.True(t, pulled.RestoredMerge)
	require.True(t, pulled.RestoredRules)
	require.True(t, pulled.RestoredChains)

	cfgB, err := config.Load()
	require.NoError(t, err)
	require.Equal(t, "nord", cfgB.Theme)
	require.NotEmpty(t, cfgB.Sync.LastSyncAt)
}

func TestSyncPushRejectsStaleDeviceAndRestoresArchivedRevision(t *testing.T) {
	store := newMemorySyncStore()
	svc := &SyncService{openStore: func(context.Context, string) (syncinfra.Store, error) { return store, nil }}
	deviceA, deviceB := t.TempDir(), t.TempDir()
	seedSyncDevice(t, deviceA)
	const dsn, key = "postgres://fixture@db.example.test/db", "review"
	first, err := svc.Push(t.Context(), dsn, key, true)
	require.NoError(t, err)
	require.EqualValues(t, 1, first.Revision)

	t.Setenv("MIHOSH_CONFIG_DIR", deviceB)
	_, err = svc.Push(t.Context(), dsn, key, true)
	require.ErrorIs(t, err, syncinfra.ErrRevisionConflict)
	_, err = svc.Pull(t.Context(), dsn, key)
	require.NoError(t, err)

	t.Setenv("MIHOSH_CONFIG_DIR", deviceA)
	require.NoError(t, config.Update(func(cfg *config.Config) error { cfg.Theme = "gruvbox"; return nil }))
	second, err := svc.Push(t.Context(), dsn, key, true)
	require.NoError(t, err)
	require.EqualValues(t, 2, second.Revision)

	t.Setenv("MIHOSH_CONFIG_DIR", deviceB)
	_, err = svc.Push(t.Context(), dsn, key, true)
	require.ErrorIs(t, err, syncinfra.ErrRevisionConflict)
	_, err = svc.Pull(t.Context(), dsn, key)
	require.NoError(t, err)
	restored, err := svc.PullRevision(t.Context(), dsn, key, first.Revision)
	require.NoError(t, err)
	require.Equal(t, first.Revision, restored.Revision)
	require.Len(t, restored.Subscriptions, 1)
	require.Equal(t, "credentials_required", restored.Subscriptions[0].Status)
	backup, err := syncinfra.ReadArchiveFile(restored.BackupPath)
	require.NoError(t, err)
	require.Equal(t, "gruvbox", backup.Config.Preferences.Theme)
	cfg, err := config.Load()
	require.NoError(t, err)
	require.Equal(t, "nord", cfg.Theme)
}

func TestSyncRestoreCollectsRemovedRemoteCacheAndKeepsLocalSource(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	require.NoError(t, profile.WriteRaw("old-remote", []byte("proxies: []\n")))
	require.NoError(t, profile.WriteRaw("local-only", []byte("proxies: []\n")))
	remotePath, err := profile.RawPath("old-remote")
	require.NoError(t, err)
	localPath, err := profile.RawPath("local-only")
	require.NoError(t, err)
	cfg := config.DefaultConfig
	cfg.Subs = []profile.Profile{
		{UID: "old-remote", Source: profile.SubSource{Kind: profile.SourceRemote, URL: "https://sub.example.test/private"}},
		{UID: "local-only", Source: profile.SubSource{Kind: profile.SourceLocal, Path: localPath}},
	}
	require.NoError(t, config.Save(&cfg))

	incoming, err := syncinfra.BuildBundle(&config.DefaultConfig, nil, nil, nil, true)
	require.NoError(t, err)
	res, err := NewSyncService().RestoreBundle(incoming, "test", "")
	require.NoError(t, err)
	require.NoFileExists(t, remotePath)
	require.FileExists(t, localPath)
	backup, err := syncinfra.ReadArchiveFile(res.BackupPath)
	require.NoError(t, err)
	require.Equal(t, cfg.Subs, backup.Config.Subs)
}

func TestSyncStatusMatchesUnredactedRemoteAndValidatesBundle(t *testing.T) {
	store := newMemorySyncStore()
	svc := &SyncService{
		openStore: func(context.Context, string) (syncinfra.Store, error) {
			return store, nil
		},
	}

	deviceA := t.TempDir()
	seedSyncDevice(t, deviceA)

	// Push unredacted snapshot; Status must compare against unredacted local bundle.
	pushed, err := svc.Push(context.Background(), "", "", false)
	require.NoError(t, err)
	require.False(t, pushed.Redacted)

	st, err := svc.Status(context.Background(), "", "")
	require.NoError(t, err)
	require.Equal(t, "in_sync", st.State)

	// RestoreBundle must reject path-traversal UIDs and invalid preference enums.
	badUIDBundle, err := svc.CollectLocalBundle(true)
	require.NoError(t, err)
	badUIDBundle.Config.Subs[0].UID = "../escape"
	_, err = svc.RestoreBundle(badUIDBundle, "test", "")
	require.ErrorContains(t, err, "invalid subscription UID")

	badThemeBundle, err := svc.CollectLocalBundle(true)
	require.NoError(t, err)
	badThemeBundle.Config.Preferences.Theme = "nonexistent-theme"
	_, err = svc.RestoreBundle(badThemeBundle, "test", "")
	require.ErrorContains(t, err, "invalid theme")

	// Restoring a bundle without merge/rule-edits/chain-edits clears stale local overlays.
	cleanBundle, err := svc.CollectLocalBundle(true)
	require.NoError(t, err)
	cleanBundle.MergeYAML = nil
	cleanBundle.RuleEdits = nil
	cleanBundle.ChainEdits = nil
	_, err = svc.RestoreBundle(cleanBundle, "test", "")
	require.NoError(t, err)
	mergePath, _ := profile.MergePath()
	_, statErr := os.Stat(mergePath)
	require.True(t, os.IsNotExist(statErr), "omitted merge.yaml should be removed on restore")
}

func TestRestoreBundleClearsPortableStateAndKeepsLocalShellProxy(t *testing.T) {
	root := t.TempDir()
	seedSyncDevice(t, root)
	options := profile.DiffIgnoreWhitespace
	require.NoError(t, config.Update(func(cfg *config.Config) error {
		cfg.FileDiffOptions = &options
		cfg.DeviceAliases = map[string]string{"192.168.1.2": "Laptop"}
		cfg.ShellProxy = true
		return nil
	}))
	mergePath, err := profile.MergePath()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(mergePath, []byte("rules:\n  - MATCH,DIRECT\n"), 0600))
	rulePath, err := profile.RuleEditsPath()
	require.NoError(t, err)

	svc := NewSyncService()
	incoming, err := svc.CollectLocalBundle(false)
	require.NoError(t, err)
	exportedShellProxy := incoming.Config.Preferences.ShellProxy
	incoming.Config.ActiveSub = ""
	incoming.Config.Preferences.FileDiffOptions = nil
	incoming.Config.Preferences.DeviceAliases = nil
	incoming.Config.Preferences.ShellProxy = false
	incoming.MergeYAML = []byte("log-level: warning\n")
	incoming.RuleEdits = nil
	result, err := svc.RestoreBundle(incoming, "test", "")
	require.NoError(t, err)

	cfg, err := config.Load()
	require.NoError(t, err)
	require.Empty(t, cfg.ActiveSub)
	require.Nil(t, cfg.FileDiffOptions)
	require.Empty(t, cfg.DeviceAliases)
	require.True(t, cfg.ShellProxy)
	require.False(t, exportedShellProxy)
	require.False(t, result.RestoredRules)
	_, err = os.Stat(rulePath)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestSyncStatusMatchesLegacyShellProxyFlag(t *testing.T) {
	seedSyncDevice(t, t.TempDir())
	store := newMemorySyncStore()
	svc := &SyncService{openStore: func(context.Context, string) (syncinfra.Store, error) {
		return store, nil
	}}
	legacy, err := svc.CollectLocalBundle(true)
	require.NoError(t, err)
	legacy.Config.Preferences.ShellProxy = true
	hash, err := syncinfra.ContentSHA256(legacy)
	require.NoError(t, err)
	require.NoError(t, store.Push(context.Background(), syncinfra.Snapshot{Meta: syncinfra.SnapshotMeta{
		ProfileKey: "workstation", ContentSHA: hash, Redacted: true,
	}}, syncinfra.Revision{}))

	status, err := svc.Status(context.Background(), "", "")
	require.NoError(t, err)
	require.Equal(t, "in_sync", status.State)
}

func TestRestoreBundlePreservesCredentialsOnlyForMatchingSources(t *testing.T) {
	seedSyncDevice(t, t.TempDir())
	const localURL = "https://sub.example.com/get?flag=meta&token=local-secret"
	stablePath := filepath.Join(t.TempDir(), "same.yaml")
	oldPath := filepath.Join(t.TempDir(), "old.yaml")
	require.NoError(t, config.Update(func(cfg *config.Config) error {
		cfg.Subs = []profile.Profile{
			{UID: "same-url", Source: profile.SubSource{Kind: profile.SourceRemote, URL: localURL}},
			{UID: "changed-url", Source: profile.SubSource{Kind: profile.SourceRemote, URL: localURL}},
			{UID: "same-path", Source: profile.SubSource{Kind: profile.SourceLocal, Path: stablePath}},
			{UID: "changed-path", Source: profile.SubSource{Kind: profile.SourceLocal, Path: oldPath}},
		}
		return nil
	}))

	svc := NewSyncService()
	incoming, err := svc.CollectLocalBundle(true)
	require.NoError(t, err)
	newURL, redacted := syncinfra.RedactURL("https://new.example.com/v2?token=new-secret")
	require.True(t, redacted)
	incoming.Config.Subs[1].Source.URL = newURL
	incoming.Config.Subs[3].Source.Path = "new.yaml"
	_, err = svc.RestoreBundle(incoming, "test", "")
	require.NoError(t, err)

	cfg, err := config.Load()
	require.NoError(t, err)
	require.Len(t, cfg.Subs, 4)
	require.Equal(t, localURL, cfg.Subs[0].Source.URL)
	require.Equal(t, newURL, cfg.Subs[1].Source.URL)
	require.Equal(t, stablePath, cfg.Subs[2].Source.Path)
	require.Equal(t, "new.yaml", cfg.Subs[3].Source.Path)
}

func TestIncompleteArchivePreservesLocalStateAndBackup(t *testing.T) {
	root := t.TempDir()
	seedSyncDevice(t, root)
	svc := NewSyncService()
	for name, body := range map[string]string{"merge.yaml": "mode: rule\n", "rule-edits.yaml": "edits: []\n", "chain-edits.yaml": "chains: []\n"} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0600))
	}
	before, files, err := config.ReadProfileFiles()
	require.NoError(t, err)
	bundle, err := svc.CollectLocalBundle(false)
	require.NoError(t, err)
	data, err := syncinfra.EncodeZip(bundle)
	require.NoError(t, err)
	source, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	backup := filepath.Join(root, "backups", "sync-before-restore.tar.gz")
	_, err = syncinfra.WriteArchiveFile(backup, bundle)
	require.NoError(t, err)
	original, err := os.ReadFile(backup)
	require.NoError(t, err)
	for _, skip := range []string{"merge.yaml", "rule-edits.yaml", "chain-edits.yaml"} {
		var damaged bytes.Buffer
		zw := zip.NewWriter(&damaged)
		for _, entry := range source.File {
			if entry.Name != skip {
				require.NoError(t, zw.Copy(entry))
			}
		}
		require.NoError(t, zw.Close())
		file := filepath.Join(t.TempDir(), "fixture.zip")
		require.NoError(t, os.WriteFile(file, damaged.Bytes(), 0600))
		_, err = svc.ImportArchive(file)
		require.ErrorIs(t, err, syncinfra.ErrInvalidArchive)
		after, got, err := config.ReadProfileFiles()
		require.NoError(t, err)
		require.Equal(t, before, after)
		require.Equal(t, files, got)
		saved, err := os.ReadFile(backup)
		require.NoError(t, err)
		require.Equal(t, original, saved)
	}
}

func TestSyncServiceWebDAVPushStatusAndPull(t *testing.T) {
	sourceRoot := t.TempDir()
	seedSyncDevice(t, sourceRoot)
	require.NoError(t, os.WriteFile(filepath.Join(sourceRoot, "merge.yaml"), []byte("log-level: debug\n"), 0600))

	var mu sync.Mutex
	files := make(map[string][]byte)
	etags := make(map[string]string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "davuser" || p != "davpass" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodOptions:
			w.WriteHeader(http.StatusOK)
		case "MKCOL":
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			data, exists := files[r.URL.Path]
			if !exists {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if etag := etags[r.URL.Path]; etag != "" {
				w.Header().Set("ETag", etag)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		case http.MethodPut:
			body, err := io.ReadAll(r.Body)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			files[r.URL.Path] = body
			etags[r.URL.Path] = `"rev-etag"`
			w.WriteHeader(http.StatusCreated)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	webdavURL := strings.Replace(srv.URL, "http://", "webdav://davuser:davpass@", 1) + "/sync-root"
	t.Setenv(EnvSyncWebDAVURL, webdavURL)
	t.Setenv(EnvSyncKey, "desk-a")

	svc := NewSyncService()
	pushRes, err := svc.Push(context.Background(), "", "", true)
	require.NoError(t, err)
	require.Equal(t, int64(1), pushRes.Revision)
	require.Equal(t, "desk-a", pushRes.ProfileKey)
	require.NotContains(t, pushRes.DSN, "davpass")

	statusRes, err := svc.Status(context.Background(), "", "")
	require.NoError(t, err)
	require.Equal(t, "in_sync", statusRes.State)
	require.Equal(t, int64(1), statusRes.RemoteRevision)

	targetRoot := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", targetRoot)
	pullRes, err := svc.Pull(context.Background(), "", "")
	require.NoError(t, err)
	require.Equal(t, int64(1), pullRes.Revision)
	require.True(t, pullRes.RestoredMerge)
	mergeData, err := os.ReadFile(filepath.Join(targetRoot, "merge.yaml"))
	require.NoError(t, err)
	require.Contains(t, string(mergeData), "log-level: debug")
}
