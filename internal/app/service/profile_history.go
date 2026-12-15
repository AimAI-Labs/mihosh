package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
)

// ListRawSnapshots returns saved historical snapshots of a subscription's raw.yaml (newest first).
func (s *ProfileService) ListRawSnapshots(uid string) ([]profile.Snapshot, error) {
	return profile.ListSnapshots(profile.SnapshotRaw, uid)
}

// ListMergeSnapshots returns saved historical snapshots of global merge.yaml (newest first).
func (s *ProfileService) ListMergeSnapshots() ([]profile.Snapshot, error) {
	return profile.ListSnapshots(profile.SnapshotMerge, "")
}

// DiffSnapshotWithCurrent computes a line-level diff between a historical snapshot and the current file.
func (s *ProfileService) DiffSnapshotWithCurrent(kind profile.SnapshotKind, uid, snapshotID string, opts profile.FileDiffOptions) ([]profile.FileDiffRow, error) {
	before, err := profile.ReadSnapshot(kind, uid, snapshotID)
	if err != nil {
		return nil, err
	}
	var after []byte
	switch kind {
	case profile.SnapshotRaw:
		after, err = profile.ReadRawFile(uid)
		if err != nil {
			return nil, err
		}
	case profile.SnapshotMerge:
		after, err = profile.ReadMerge()
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported snapshot kind: %q", kind)
	}
	return profile.DiffSnapshot(string(before), string(after), opts), nil
}

// RollbackSnapshot restores a historical raw.yaml or merge.yaml snapshot and re-applies
// the active configuration when affected.
func (s *ProfileService) RollbackSnapshot(kind profile.SnapshotKind, uid, snapshotID string) (*ActivateResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch kind {
	case profile.SnapshotRaw:
		return s.rollbackRawSnapshot(uid, snapshotID)
	case profile.SnapshotMerge:
		cfg, err := loadCoreConfig()
		if err != nil {
			return nil, err
		}
		active := activeProfile(cfg).UID != ""
		if active && cfg.Core.Mode != "managed" && s.client == nil {
			return nil, errors.New(i18n.T("sub.err.activation_no_client"))
		}
		res := NewConfigService().applyMergeMutation(context.Background(), s.core, s.client, mergeMutation{snapshotID: &snapshotID})
		return &ActivateResult{
			AffectsActive: active,
			BackupName:    res.BackupName,
			Restarted:     res.Restarted,
			NeedsRestart:  res.NeedsRestart,
			Remote:        res.Remote,
			ConfigWritten: res.WriteOK && !res.Remote,
			CoreApplied:   res.Applied,
			ActiveSaved:   active && res.Err == nil,
		}, res.Err
	default:
		return nil, fmt.Errorf("unsupported snapshot kind: %q", kind)
	}
}

func (s *ProfileService) rollbackRawSnapshot(uid, snapshotID string) (*ActivateResult, error) {
	var before profile.Profile
	var restore func() error
	var active bool
	err := config.Update(func(cfg *config.Config) error {
		var err error
		before, err = profileByUID(cfg, uid)
		if err != nil {
			return err
		}
		active = cfg.ActiveSub == uid
		restore, err = profile.RestoreRawSnapshot(before, snapshotID)
		if err != nil {
			return err
		}
		current, err := subscriptionForMutation(cfg, before)
		if err != nil {
			return err
		}
		current.Update.Fetch = profile.FetchReady
		current.Update.PendingAt = 0
		current.Update.Apply = profile.ApplyWaiting
		current.Update.WaitingConfigDigest = ""
		return nil
	})
	if errors.Is(err, profile.ErrStaleRaw) {
		return nil, errors.New(i18n.T("sub.err.snapshot_source_changed"))
	}
	if err != nil {
		if restore != nil {
			err = errors.Join(err, config.WithLockedConfig(func(*config.Config) error { return restore() }))
		}
		return nil, err
	}
	if !active {
		return &ActivateResult{}, nil
	}
	result, err := s.activateLocked(uid, nil)
	result.AffectsActive = true
	if err != nil {
		restoreErr := config.Update(func(cfg *config.Config) error {
			current, readErr := subscriptionForMutation(cfg, before)
			if readErr != nil {
				return readErr
			}
			if current.Update.AttemptAt != before.Update.AttemptAt {
				return profile.ErrStaleRaw
			}
			if err := restore(); err != nil {
				return err
			}
			current.Update = before.Update
			return nil
		})
		return &result, errors.Join(err, restoreErr)
	}
	return &result, nil
}
