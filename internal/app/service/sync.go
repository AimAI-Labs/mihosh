package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	syncinfra "github.com/AimAI-Labs/mihosh/internal/infrastructure/sync"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/x/ansi"
)

const (
	// EnvSyncDSN allows supplying a cloud sync DSN (PostgreSQL or WebDAV URL) via environment variable.
	EnvSyncDSN = "MIHOSH_SYNC_DSN"
	// EnvSyncWebDAVURL allows supplying a WebDAV cloud sync URL via environment variable.
	EnvSyncWebDAVURL = "MIHOSH_SYNC_WEBDAV_URL"
	// EnvSyncPGDSN allows supplying PostgreSQL DSN via environment variable.
	EnvSyncPGDSN = "MIHOSH_SYNC_PG_DSN"
	// EnvSyncKey allows supplying sync profile key via environment variable.
	EnvSyncKey = "MIHOSH_SYNC_KEY"
)

// SyncExportResult summarizes a local archive export operation.
type SyncExportResult struct {
	Path          string    `json:"path"`
	SizeBytes     int       `json:"size_bytes"`
	ContentSHA256 string    `json:"content_sha256"`
	Redacted      bool      `json:"redacted"`
	RedactedCount int       `json:"redacted_count"`
	SubsCount     int       `json:"subs_count"`
	Files         []string  `json:"files"`
	ExportedAt    time.Time `json:"exported_at"`
}

// SyncRestoreResult summarizes restoring a bundle (from local archive or PG cloud pull).
type SyncRestoreResult struct {
	Source           string                     `json:"source"`
	ProfileKey       string                     `json:"profile_key,omitempty"`
	Device           string                     `json:"device,omitempty"`
	SubsCount        int                        `json:"subs_count"`
	RestoredMerge    bool                       `json:"restored_merge"`
	RestoredRules    bool                       `json:"restored_rules"`
	RestoredChains   bool                       `json:"restored_chains"`
	PreservedSecrets int                        `json:"preserved_secrets"`
	Redacted         bool                       `json:"redacted"`
	Revision         int64                      `json:"revision,omitempty"`
	BackupPath       string                     `json:"backup_path,omitempty"`
	Subscriptions    []SyncRestoredSubscription `json:"subscriptions"`
	CoreNeedsApply   bool                       `json:"core_needs_apply"`
}

type SyncRestoredSubscription struct {
	UID    string `json:"uid"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

func (s SyncRestoredSubscription) DisplayName() string {
	if name := strings.Join(strings.Fields(ansi.Strip(s.Name)), " "); name != "" {
		return name
	}
	return s.UID
}

func (s SyncRestoredSubscription) StatusLabel() string { return i18n.T("sync.restore." + s.Status) }

func (r SyncRestoreResult) DetailLines() []string {
	var details []string
	if r.CoreNeedsApply {
		details = append(details, i18n.T("sync.restore.core_needs_apply"))
	}
	for _, sub := range r.Subscriptions {
		details = append(details, i18n.Tf("sync.restore.subscription", sub.DisplayName(), sub.StatusLabel()))
	}
	return details
}

// SyncPushResult summarizes a PostgreSQL cloud push operation.
type SyncPushResult struct {
	ProfileKey    string    `json:"profile_key"`
	Revision      int64     `json:"revision"`
	DSN           string    `json:"dsn"`
	SizeBytes     int       `json:"size_bytes"`
	PayloadSHA256 string    `json:"payload_sha256"`
	ContentSHA256 string    `json:"content_sha256"`
	Redacted      bool      `json:"redacted"`
	RedactedCount int       `json:"redacted_count"`
	SubsCount     int       `json:"subs_count"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// SyncStatusResult summarizes local vs remote PostgreSQL sync state.
type SyncStatusResult struct {
	ProfileKey     string    `json:"profile_key"`
	DSN            string    `json:"dsn"`
	State          string    `json:"state"` // "in_sync", "diverged", "remote_empty"
	LocalSHA256    string    `json:"local_sha256"`
	RemoteSHA256   string    `json:"remote_sha256,omitempty"`
	RemoteRevision int64     `json:"remote_revision,omitempty"`
	RemoteDevice   string    `json:"remote_device,omitempty"`
	RemoteVersion  string    `json:"remote_version,omitempty"`
	RemoteSize     int       `json:"remote_size_bytes,omitempty"`
	RemoteRedacted bool      `json:"remote_redacted,omitempty"`
	RemoteUpdated  time.Time `json:"remote_updated_at,omitempty"`
}

// SyncService orchestrates local archive backup/restore and cloud sync (PostgreSQL or WebDAV).
type SyncService struct {
	openStore func(ctx context.Context, dsn string) (syncinfra.Store, error)
}

// NewSyncService creates a SyncService supporting PostgreSQL and WebDAV backends.
func NewSyncService() *SyncService {
	return &SyncService{
		openStore: syncinfra.OpenStore,
	}
}

// DefaultArchivePath returns a timestamped .tar.gz path under ~/.mihosh/backups/.
func (s *SyncService) DefaultArchivePath() (string, error) {
	dir, err := config.GetConfigDir()
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("mihosh-backup-%s.tar.gz", time.Now().Format("20060102-150405"))
	return filepath.Join(dir, "backups", name), nil
}

// ResolveSettings resolves the sync DSN (PostgreSQL or WebDAV URL) and profile key using priority:
// explicit override -> environment variables -> saved config.yaml -> default key.
func (s *SyncService) ResolveSettings(dsnOverride, keyOverride string) (dsn, profileKey string) {
	cfg, err := config.Load()
	if err != nil || cfg == nil {
		c := config.DefaultConfig
		cfg = &c
	}

	dsn = strings.TrimSpace(dsnOverride)
	for _, envKey := range []string{EnvSyncDSN, EnvSyncWebDAVURL, EnvSyncPGDSN} {
		if dsn != "" {
			break
		}
		dsn = strings.TrimSpace(os.Getenv(envKey))
	}
	if dsn == "" {
		dsn = strings.TrimSpace(cfg.Sync.DSN)
	}

	profileKey = strings.TrimSpace(keyOverride)
	if profileKey == "" {
		profileKey = strings.TrimSpace(os.Getenv(EnvSyncKey))
	}
	if profileKey == "" {
		profileKey = strings.TrimSpace(cfg.Sync.ProfileKey)
	}
	profileKey = syncinfra.NormalizeProfileKey(profileKey)
	return dsn, profileKey
}

// SaveSettings persists PostgreSQL DSN and profile key into Mihosh's local config.yaml.
func (s *SyncService) SaveSettings(dsn, profileKey string) error {
	dsn = strings.TrimSpace(dsn)
	profileKey = syncinfra.NormalizeProfileKey(profileKey)
	return config.Update(func(cfg *config.Config) error {
		cfg.Sync.DSN = dsn
		cfg.Sync.ProfileKey = profileKey
		return nil
	})
}

// CollectLocalBundle gathers local preferences, subscription metadata, merge.yaml,
// rule-edits.yaml, and chain-edits.yaml into a portable Bundle.
func (s *SyncService) CollectLocalBundle(redact bool) (syncinfra.Bundle, error) {
	cfg, files, err := config.ReadProfileFiles()
	if err != nil {
		return syncinfra.Bundle{}, err
	}
	return syncinfra.BuildBundle(cfg, files.Merge, files.Rules, files.Chains, redact)
}

func readOptionalSyncFile(pathFn func() (string, error)) ([]byte, error) {
	p, err := pathFn()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return data, nil
}

// ExportArchive writes a local .tar.gz (or .zip) backup archive atomically.
func (s *SyncService) ExportArchive(targetPath string, redact bool) (SyncExportResult, error) {
	if strings.TrimSpace(targetPath) == "" {
		var err error
		targetPath, err = s.DefaultArchivePath()
		if err != nil {
			return SyncExportResult{}, err
		}
	}
	bundle, err := s.CollectLocalBundle(redact)
	if err != nil {
		return SyncExportResult{}, err
	}
	contentSHA, err := syncinfra.ContentSHA256(bundle)
	if err != nil {
		return SyncExportResult{}, err
	}
	size, err := syncinfra.WriteArchiveFile(targetPath, bundle)
	if err != nil {
		return SyncExportResult{}, err
	}
	return SyncExportResult{
		Path:          targetPath,
		SizeBytes:     size,
		ContentSHA256: contentSHA,
		Redacted:      bundle.Manifest.Redacted,
		RedactedCount: bundle.Manifest.RedactedCount,
		SubsCount:     len(bundle.Config.Subs),
		Files:         bundle.Manifest.Files,
		ExportedAt:    bundle.Manifest.ExportedAt,
	}, nil
}

// ImportArchive validates and atomically restores a local .tar.gz or .zip archive.
func (s *SyncService) ImportArchive(sourcePath string) (SyncRestoreResult, error) {
	bundle, err := syncinfra.ReadArchiveFile(sourcePath)
	if err != nil {
		return SyncRestoreResult{}, err
	}
	return s.RestoreBundle(bundle, sourcePath, "")
}

// RestoreBundle applies a decoded Bundle to the local Mihosh configuration directory
// using atomic writes and preserving local secrets whenever incoming fields are redacted.
func (s *SyncService) RestoreBundle(bundle syncinfra.Bundle, source, profileKey string) (SyncRestoreResult, error) {
	return s.restoreBundle(bundle, source, profileKey, "", syncinfra.Revision{}, 0)
}

func (s *SyncService) restoreBundle(bundle syncinfra.Bundle, source, profileKey, destination string, head syncinfra.Revision, revision int64) (SyncRestoreResult, error) {
	res := SyncRestoreResult{
		Source:     source,
		ProfileKey: profileKey,
		Device:     bundle.Manifest.Device,
		SubsCount:  len(bundle.Config.Subs),
		Redacted:   bundle.Manifest.Redacted,
		Revision:   revision,
	}

	var files config.ProfileFiles
	var removed []profile.Profile
	var localSources []profile.Profile
	var subscriptions []SyncRestoredSubscription
	var coreNeedsApply bool
	err := config.RestoreProfileFiles(func(cfg *config.Config) (config.ProfileFiles, error) {
		// Keep a private archive of the local values before replacing metadata.
		local, err := collectSyncRestoreBackup(cfg)
		if err != nil {
			return config.ProfileFiles{}, err
		}
		files, res.PreservedSecrets, err = prepareSyncProfileFiles(bundle)
		if err != nil {
			return config.ProfileFiles{}, err
		}
		// Host-specific core and sync settings stay local.
		prefs := bundle.Config.Preferences
		if prefs.Language != "" && prefs.Language != "auto" && prefs.Language != "zh-CN" && prefs.Language != "en-US" {
			return config.ProfileFiles{}, fmt.Errorf("invalid language preference: %q", prefs.Language)
		}
		if prefs.Theme != "" && !model.IsValidTheme(prefs.Theme) {
			return config.ProfileFiles{}, fmt.Errorf("invalid theme preference: %q", prefs.Theme)
		}
		if prefs.BorderStyle != "" && prefs.BorderStyle != "rounded" && prefs.BorderStyle != "square" {
			return config.ProfileFiles{}, fmt.Errorf("invalid border_style preference: %q", prefs.BorderStyle)
		}
		if prefs.TestURL != "" && !syncinfra.ContainsRedacted(prefs.TestURL) {
			cfg.TestURL = prefs.TestURL
		}
		if prefs.Timeout > 0 {
			cfg.Timeout = prefs.Timeout
		}
		if prefs.Language != "" {
			cfg.Language = prefs.Language
		}
		if prefs.AutoRefreshInterval >= 0 {
			cfg.AutoRefreshInterval = prefs.AutoRefreshInterval
		}
		if prefs.Theme != "" {
			cfg.Theme = prefs.Theme
		}
		if prefs.BorderStyle != "" {
			cfg.BorderStyle = prefs.BorderStyle
		}
		cfg.FileDiffOptions = nil
		if prefs.FileDiffOptions != nil {
			opts := *prefs.FileDiffOptions
			cfg.FileDiffOptions = &opts
		}
		if len(prefs.DeviceAliases) > 0 {
			cfg.DeviceAliases = maps.Clone(prefs.DeviceAliases)
		} else {
			cfg.DeviceAliases = nil
		}
		cfg.PinnedGroups = append([]string(nil), prefs.PinnedGroups...)
		cfg.HiddenGroups = append([]string(nil), prefs.HiddenGroups...)
		cfg.SiteTests = append([]model.SiteTestConfig(nil), prefs.SiteTests...)
		cfg.CustomUnlockProbes = append([]model.CustomUnlockProbe(nil), prefs.CustomUnlockProbes...)
		cfg.AutoDisconnect = prefs.AutoDisconnect
		if len(prefs.GroupTestURLs) > 0 {
			cfg.GroupTestURLs = maps.Clone(prefs.GroupTestURLs)
		} else {
			cfg.GroupTestURLs = nil
		}
		cfg.ProxyBypass = append([]string(nil), prefs.ProxyBypass...)

		// Index existing local subs by UID so redacted remote URLs & local absolute paths are preserved.
		existingByUID := make(map[string]profile.Profile, len(cfg.Subs))
		for _, sub := range cfg.Subs {
			existingByUID[sub.UID] = sub
		}

		restoredSubs := make([]profile.Profile, 0, len(bundle.Config.Subs))
		validUIDs := make(map[string]struct{}, len(bundle.Config.Subs))
		for _, incoming := range bundle.Config.Subs {
			if err := validateSyncSubUID(incoming.UID); err != nil {
				return config.ProfileFiles{}, err
			}
			if _, dup := validUIDs[incoming.UID]; dup {
				return config.ProfileFiles{}, fmt.Errorf("duplicate subscription UID in bundle: %q", incoming.UID)
			}
			mergedSub := incoming
			mergedSub.Update = profile.UpdateState{}
			if local, ok := existingByUID[incoming.UID]; ok {
				if syncinfra.MatchesRedactedSubscriptionURL(local.Source.URL, mergedSub.Source.URL) {
					mergedSub.Source.URL = local.Source.URL
					res.PreservedSecrets++
				}
				if mergedSub.Source.Kind == profile.SourceLocal && local.Source.Kind == profile.SourceLocal &&
					filepath.IsAbs(local.Source.Path) && mergedSub.Source.Path == filepath.Base(local.Source.Path) {
					mergedSub.Source.Path = local.Source.Path
				}
				if !mergedSub.Source.SameOrigin(local.Source) {
					if err := profile.BindLegacyRawSource(local); err != nil {
						return config.ProfileFiles{}, err
					}
					mergedSub.UpdatedAt = 0
				} else {
					mergedSub.Update = local.Update
					if mergedSub.Usage == nil && local.Usage != nil {
						u := *local.Usage
						mergedSub.Usage = &u
					}
				}
			}
			restoredSubs = append(restoredSubs, mergedSub)
			validUIDs[mergedSub.UID] = struct{}{}
		}
		for _, previous := range cfg.Subs {
			if previous.Source.Kind == profile.SourceLocal {
				localSources = append(localSources, previous)
			}
			if _, retained := validUIDs[previous.UID]; !retained && previous.Source.Kind == profile.SourceRemote {
				removed = append(removed, previous)
			}
		}
		previousActive := activeProfile(cfg)
		cfg.Subs = restoredSubs
		cfg.ActiveSub = ""
		if _, exists := validUIDs[bundle.Config.ActiveSub]; exists {
			cfg.ActiveSub = bundle.Config.ActiveSub
		}
		subscriptions = make([]SyncRestoredSubscription, 0, len(restoredSubs))
		for _, sub := range restoredSubs {
			subscriptions = append(subscriptions, SyncRestoredSubscription{UID: sub.UID, Name: sub.Name, Status: restoredSubscriptionStatus(sub)})
		}
		currentActive := activeProfile(cfg)
		coreNeedsApply = currentActive.UID != previousActive.UID ||
			(currentActive.UID != "" && (!currentActive.Source.SameOrigin(previousActive.Source) || currentActive.Update.Apply == profile.ApplyWaiting || currentActive.Update.Apply == profile.ApplyFailed)) ||
			!bytes.Equal(local.MergeYAML, files.Merge) || !bytes.Equal(local.RuleEdits, files.Rules) || !bytes.Equal(local.ChainEdits, files.Chains)
		root, err := config.GetConfigDir()
		if err != nil {
			return config.ProfileFiles{}, err
		}
		res.BackupPath = filepath.Join(root, "backups", "sync-before-restore.tar.gz")
		if _, err := syncinfra.WriteArchiveFile(res.BackupPath, local); err != nil {
			return config.ProfileFiles{}, fmt.Errorf("back up local configuration before sync restore: %w", err)
		}
		if destination != "" {
			rememberSyncRevision(cfg, destination, head)
		}
		return files, nil
	})
	if err != nil {
		res.PreservedSecrets = 0
		return res, fmt.Errorf("restore configuration bundle: %w", err)
	}
	res.RestoredMerge = files.Merge != nil
	res.RestoredRules = files.Rules != nil
	res.RestoredChains = files.Chains != nil
	res.Subscriptions = subscriptions
	res.CoreNeedsApply = coreNeedsApply
	// Recheck ownership under the config lock after a successful commit. Local
	// subscriptions can have their only source inside the raw directory.
	if len(removed) > 0 {
		_ = config.WithLockedConfig(func(cfg *config.Config) error {
			protected := append(append([]profile.Profile(nil), cfg.Subs...), localSources...)
			for _, sub := range removed {
				if validateSyncSubUID(sub.UID) == nil && profile.CanRemoveProfileDir(protected, sub.UID) {
					_ = profile.DeleteProfileDir(sub.UID)
				}
			}
			return nil
		})
	}
	return res, nil
}

func restoredSubscriptionStatus(sub profile.Profile) string {
	if status := sub.Source.RequiredSourceStatus(); status != "" {
		return status
	}
	if sub.Source.Kind == profile.SourceLocal {
		if info, err := os.Stat(sub.Source.Path); err == nil && info.Mode().IsRegular() {
			return "available"
		}
	}
	if sub.Update.PendingCandidateAt() != 0 {
		if candidate, err := profile.ReadPendingUpdate(sub); err == nil && len(candidate) > 0 {
			return "validation_required"
		}
	}
	if _, err := profile.ReadRawForProfile(sub); err == nil {
		if sub.Source.Kind == profile.SourceLocal {
			return "cached_only"
		}
		return "available"
	}
	if sub.Source.Kind == profile.SourceLocal {
		return "file_required"
	}
	return "download_required"
}

func collectSyncRestoreBackup(cfg *config.Config) (syncinfra.Bundle, error) {
	merge, err := readOptionalSyncFile(profile.MergePath)
	if err != nil {
		return syncinfra.Bundle{}, err
	}
	rules, err := readOptionalSyncFile(profile.RuleEditsPath)
	if err != nil {
		return syncinfra.Bundle{}, err
	}
	chains, err := readOptionalSyncFile(profile.ChainEditsPath)
	if err != nil {
		return syncinfra.Bundle{}, err
	}
	return syncinfra.BuildBundle(cfg, merge, rules, chains, false)
}

func syncDestination(dsn, key string) string {
	return syncinfra.PayloadSHA256([]byte(dsn + "\x00" + key))
}

func rememberSyncRevision(cfg *config.Config, destination string, revision syncinfra.Revision) {
	if cfg.SyncRevisions == nil {
		cfg.SyncRevisions = make(map[string]config.SyncRevision)
	}
	cfg.SyncRevisions[destination] = config.SyncRevision{Number: revision.Number, SHA256: revision.SHA256}
	cfg.Sync.LastSyncAt = time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)
}

func validateSyncSubUID(uid string) error {
	if uid == "" || uid == "." || uid == ".." || strings.ContainsAny(uid, `/\`) || !filepath.IsLocal(uid) {
		return fmt.Errorf("invalid subscription UID in bundle: %q", uid)
	}
	return nil
}

func prepareSyncProfileFiles(bundle syncinfra.Bundle) (config.ProfileFiles, int, error) {
	var files config.ProfileFiles
	var keptEdits int
	if len(bytes.TrimSpace(bundle.RuleEdits)) > 0 {
		if _, err := profile.DecodeRuleEdits(bundle.RuleEdits); err != nil {
			return files, 0, fmt.Errorf("validate rule-edits.yaml: %w", err)
		}
		files.Rules = bundle.RuleEdits
		if bundle.Manifest.Redacted {
			previous, err := readOptionalSyncFile(profile.RuleEditsPath)
			if err != nil {
				return files, 0, err
			}
			updated, kept, err := syncinfra.RestoreRedactedEdits(files.Rules, previous)
			if err != nil {
				return files, 0, fmt.Errorf("restore rule-edits.yaml: %w", err)
			}
			files.Rules, keptEdits = updated, kept
		}
	} else {
		files.RemoveRules = true
	}
	if len(bytes.TrimSpace(bundle.ChainEdits)) > 0 {
		if _, err := profile.DecodeChainEdits(bundle.ChainEdits); err != nil {
			return files, 0, fmt.Errorf("validate chain-edits.yaml: %w", err)
		}
		files.Chains = bundle.ChainEdits
		if bundle.Manifest.Redacted {
			previous, err := readOptionalSyncFile(profile.ChainEditsPath)
			if err != nil {
				return files, 0, err
			}
			updated, kept, err := syncinfra.RestoreRedactedEdits(files.Chains, previous)
			if err != nil {
				return files, 0, fmt.Errorf("restore chain-edits.yaml: %w", err)
			}
			files.Chains = updated
			keptEdits += kept
		}
	} else {
		files.RemoveChains = true
	}
	if len(bytes.TrimSpace(bundle.MergeYAML)) == 0 {
		files.RemoveMerge = true
		return files, keptEdits, nil
	}
	previous, err := readOptionalSyncFile(profile.MergePath)
	if err != nil {
		return files, 0, err
	}
	merged, preserved, err := syncinfra.RestoreRedactedYAML(bundle.MergeYAML, previous)
	if err != nil {
		return files, 0, fmt.Errorf("restore merge.yaml: %w", err)
	}
	if err := profile.ValidateMergeWrite(merged); err != nil {
		return files, 0, fmt.Errorf("validate merge.yaml: %w", err)
	}
	if err := profile.BackupMergeBeforeRestore(previous, merged); err != nil {
		return files, 0, err
	}
	files.Merge = merged
	return files, preserved + keptEdits, nil
}

// Push uploads a compressed (and by default redacted) local snapshot to PostgreSQL.
func (s *SyncService) Push(ctx context.Context, dsnOverride, keyOverride string, redact bool) (SyncPushResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	dsn, key := s.ResolveSettings(dsnOverride, keyOverride)
	if dsn == "" {
		return SyncPushResult{}, errors.New("sync DSN is not configured (pass --dsn, set MIHOSH_SYNC_DSN / MIHOSH_SYNC_WEBDAV_URL / MIHOSH_SYNC_PG_DSN, or configure in Settings)")
	}
	destination := syncDestination(dsn, key)
	cfg, files, err := config.ReadProfileFiles()
	if err != nil {
		return SyncPushResult{}, err
	}
	expected := cfg.SyncRevisions[destination]
	bundle, err := syncinfra.BuildBundle(cfg, files.Merge, files.Rules, files.Chains, redact)
	if err != nil {
		return SyncPushResult{}, err
	}
	contentSHA, err := syncinfra.ContentSHA256(bundle)
	if err != nil {
		return SyncPushResult{}, err
	}
	payload, err := syncinfra.EncodeTarGz(bundle)
	if err != nil {
		return SyncPushResult{}, err
	}

	store, err := s.openStore(ctx, dsn)
	if err != nil {
		return SyncPushResult{}, err
	}
	defer func() { _ = store.Close() }()

	now := time.Now().UTC().Truncate(time.Second)
	snap := syncinfra.Snapshot{
		Meta: syncinfra.SnapshotMeta{
			ProfileKey: key,
			Revision:   expected.Number + 1,
			SHA256:     syncinfra.PayloadSHA256(payload),
			ContentSHA: contentSHA,
			Device:     bundle.Manifest.Device,
			AppVersion: bundle.Manifest.AppVersion,
			Redacted:   bundle.Manifest.Redacted,
			SizeBytes:  len(payload),
			UpdatedAt:  now,
		},
		Payload: payload,
	}
	if err := store.Push(ctx, snap, syncinfra.Revision{Number: expected.Number, SHA256: expected.SHA256}); err != nil {
		return SyncPushResult{}, err
	}
	saveErr := config.Update(func(cfg *config.Config) error {
		if cfg.SyncRevisions[destination] == expected {
			rememberSyncRevision(cfg, destination, syncinfra.Revision{Number: snap.Meta.Revision, SHA256: snap.Meta.SHA256})
		}
		return nil
	})
	result := SyncPushResult{
		ProfileKey:    key,
		Revision:      snap.Meta.Revision,
		DSN:           syncinfra.RedactDSN(dsn),
		SizeBytes:     len(payload),
		PayloadSHA256: snap.Meta.SHA256,
		ContentSHA256: contentSHA,
		Redacted:      bundle.Manifest.Redacted,
		RedactedCount: bundle.Manifest.RedactedCount,
		SubsCount:     len(bundle.Config.Subs),
		UpdatedAt:     now,
	}
	if saveErr != nil {
		return result, fmt.Errorf("pushed snapshot but could not save its local revision: %w", saveErr)
	}
	return result, nil
}

// Pull downloads the latest snapshot for profileKey from PostgreSQL and restores it locally.
func (s *SyncService) Pull(ctx context.Context, dsnOverride, keyOverride string) (SyncRestoreResult, error) {
	return s.PullRevision(ctx, dsnOverride, keyOverride, 0)
}

func (s *SyncService) PullRevision(ctx context.Context, dsnOverride, keyOverride string, revision int64) (SyncRestoreResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	dsn, key := s.ResolveSettings(dsnOverride, keyOverride)
	if dsn == "" {
		return SyncRestoreResult{}, errors.New("sync DSN is not configured (pass --dsn, set MIHOSH_SYNC_DSN / MIHOSH_SYNC_WEBDAV_URL / MIHOSH_SYNC_PG_DSN, or configure in Settings)")
	}
	store, err := s.openStore(ctx, dsn)
	if err != nil {
		return SyncRestoreResult{}, err
	}
	defer func() { _ = store.Close() }()

	snap, err := store.Pull(ctx, key)
	if err != nil {
		return SyncRestoreResult{}, err
	}
	head := syncinfra.Revision{Number: snap.Meta.Revision, SHA256: snap.Meta.SHA256}
	if revision > 0 && revision != head.Number {
		snap, err = store.PullRevision(ctx, key, revision)
		if err != nil {
			return SyncRestoreResult{}, err
		}
	}
	bundle, err := syncinfra.DecodeArchive(snap.Payload)
	if err != nil {
		return SyncRestoreResult{}, err
	}
	return s.restoreBundle(bundle, syncinfra.RedactDSN(dsn), key, syncDestination(dsn, key), head, snap.Meta.Revision)
}

// Status compares the local bundle content hash against the remote PostgreSQL snapshot.
func (s *SyncService) Status(ctx context.Context, dsnOverride, keyOverride string) (SyncStatusResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	dsn, key := s.ResolveSettings(dsnOverride, keyOverride)
	if dsn == "" {
		return SyncStatusResult{}, errors.New("sync DSN is not configured (pass --dsn, set MIHOSH_SYNC_DSN / MIHOSH_SYNC_WEBDAV_URL / MIHOSH_SYNC_PG_DSN, or configure in Settings)")
	}
	store, err := s.openStore(ctx, dsn)
	if err != nil {
		return SyncStatusResult{}, err
	}
	defer func() { _ = store.Close() }()

	meta, err := store.Status(ctx, key)
	if errors.Is(err, syncinfra.ErrSnapshotNotFound) {
		localBundle, bErr := s.CollectLocalBundle(true)
		if bErr != nil {
			return SyncStatusResult{}, bErr
		}
		localSHA, hErr := syncinfra.ContentSHA256(localBundle)
		if hErr != nil {
			return SyncStatusResult{}, hErr
		}
		return SyncStatusResult{
			ProfileKey:  key,
			DSN:         syncinfra.RedactDSN(dsn),
			State:       "remote_empty",
			LocalSHA256: localSHA,
		}, nil
	}
	if err != nil {
		return SyncStatusResult{}, err
	}

	localBundle, err := s.CollectLocalBundle(meta.Redacted)
	if err != nil {
		return SyncStatusResult{}, err
	}
	localSHA, err := syncinfra.ContentSHA256(localBundle)
	if err != nil {
		return SyncStatusResult{}, err
	}

	remoteHash := meta.ContentSHA
	if remoteHash == "" {
		remoteHash = meta.SHA256
	}
	matches := meta.ContentSHA == localSHA
	if !matches && meta.ContentSHA != "" {
		// Older clients included the local shell hook in snapshot content hashes.
		localBundle.Config.Preferences.ShellProxy = true
		legacySHA, err := syncinfra.ContentSHA256(localBundle)
		if err != nil {
			return SyncStatusResult{}, err
		}
		matches = meta.ContentSHA == legacySHA
	}
	state := "diverged"
	if matches {
		state = "in_sync"
	}
	return SyncStatusResult{
		ProfileKey:     key,
		DSN:            syncinfra.RedactDSN(dsn),
		State:          state,
		LocalSHA256:    localSHA,
		RemoteSHA256:   remoteHash,
		RemoteRevision: meta.Revision,
		RemoteDevice:   meta.Device,
		RemoteVersion:  meta.AppVersion,
		RemoteSize:     meta.SizeBytes,
		RemoteRedacted: meta.Redacted,
		RemoteUpdated:  meta.UpdatedAt,
	}, nil
}
