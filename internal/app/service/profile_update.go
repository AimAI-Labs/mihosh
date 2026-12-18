package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	coreinfra "github.com/AimAI-Labs/mihosh/internal/infrastructure/core"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/host"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"gopkg.in/yaml.v3"
)

// SourceRequiredError contains only the action code, never the source URL.
type SourceRequiredError string

func (e SourceRequiredError) Error() string { return i18n.T("sync.restore." + string(e)) }

var errProfileValidationUnavailable = errors.New("subscription validation unavailable")

func downloadSubscription(ctx context.Context, p profile.Profile) ([]byte, *profile.SubscriptionUsage, error) {
	var opts profile.DownloadOptions
	if p.Source.UseProxy {
		opts.ProxyURL = EndpointProxyURL(config.ResolveMihomoEndpoint())
	}
	return profile.DownloadWithOptions(ctx, p.Source, opts)
}

func fetchSubscription(ctx context.Context, cfg *config.Config, p profile.Profile) (string, *profile.SubscriptionDiffSummary, *profile.SubscriptionUsage, error) {
	if status := p.Source.RequiredSourceStatus(); status != "" {
		return status, nil, nil, SourceRequiredError(status)
	}
	started := time.Now()
	raw, usage, err := downloadSubscription(ctx, p)
	stage := profile.FetchReady
	if err != nil {
		stage = profile.FetchDownloadFailed
	} else if err = preflightSubscription(ctx, cfg, p.UID, raw); errors.Is(err, errProfileValidationUnavailable) {
		stage, err = profile.FetchPending, nil
	} else if err != nil {
		stage = profile.FetchValidationFailed
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return "canceled", nil, nil, ctx.Err()
	}
	var diff *profile.SubscriptionDiffSummary
	var effectiveUsage *profile.SubscriptionUsage
	commitErr := config.UpdateSubscription("", func(latest *config.Config) ([]profile.RawFileUpdate, error) {
		current, err := subscriptionForMutation(latest, p)
		if err != nil {
			return nil, err
		}
		if current.Update.AttemptAt >= started.UnixNano() {
			return nil, errors.New(i18n.T("sub.update.superseded"))
		}
		current.Update.PendingAt = current.Update.PendingCandidateAt()
		var files []profile.RawFileUpdate
		switch stage {
		case profile.FetchPending:
			existing, _ := profile.ReadRawFile(current.UID)
			diff = profile.SummarizeSubscriptionDiff(existing, raw)
			file, err := profile.PreparePendingUpdate(*current, started.UnixNano(), raw)
			if err != nil {
				return nil, err
			}
			files = append(files, file)
			current.Update.PendingAt = started.UnixNano()
			current.Update.Apply = profile.ApplyWaiting
			current.Update.WaitingConfigDigest = ""
		case profile.FetchReady:
			existing, _ := profile.ReadRawFile(current.UID)
			diff = profile.SummarizeSubscriptionDiff(existing, raw)
			files, err = profile.PrepareRawUpdate(*current, raw)
			if err != nil {
				return nil, err
			}
			if !bytes.Equal(existing, raw) || current.Update.Apply == "" {
				current.Update.Apply = profile.ApplyWaiting
				current.Update.WaitingConfigDigest = ""
			}
			current.Update.PendingAt = 0
		}
		current.Update.Fetch = stage
		current.Update.AttemptAt = started.UnixNano()
		if stage == profile.FetchReady || stage == profile.FetchPending {
			current.UpdatedAt = started.Unix()
			if diff != nil {
				current.Update.LastDiff = diff
			}
			if usage != nil {
				current.Usage = usage
			}
		}
		effectiveUsage = current.Usage
		return files, nil
	})
	if commitErr != nil {
		return "unavailable", nil, nil, errors.Join(err, commitErr)
	}
	return stage, diff, effectiveUsage, err
}

func preflightSubscription(ctx context.Context, cfg *config.Config, uid string, raw []byte) error {
	var source yaml.Node
	if err := yaml.Unmarshal(raw, &source); err != nil {
		return err
	}
	managed := cfg.Core.Mode == "managed"
	target := config.ResolveMihomoTarget(cfg)
	snapshot, err := profile.GenerateFromSnapshotForUID(uid, &source, target.ConfigPath, nil, managed)
	if err != nil {
		return err
	}
	data := snapshot.Data
	var binary string
	if managed {
		root, err := config.GetConfigDir()
		if err != nil {
			return err
		}
		data, err = managedCandidateData(cfg, root, data)
		if err != nil {
			return err
		}
		binary, err = coreinfra.BinaryPath(root, cfg.Core.Version, runtime.GOOS)
		if err != nil {
			return errProfileValidationUnavailable
		}
	} else {
		binary = host.LocalCoreExecutable(target.Endpoint.ExternalController)
	}
	if target.ConfigPath == "" || binary == "" {
		return errProfileValidationUnavailable
	}
	if info, err := os.Stat(binary); err != nil || !info.Mode().IsRegular() {
		return errProfileValidationUnavailable
	}
	err = withValidationCandidate(target.ConfigPath, data, func(candidate string) error {
		if managed {
			// A background download does not provision GEO files. Explicit
			// activation can prepare missing data through the normal core flow.
			return validateWithGeoData(ctx, binary, target.ConfigPath, candidate, data,
				func(context.Context, string, string) error { return errProfileValidationUnavailable })
		}
		return validateManagedProfile(ctx, binary, target.ConfigPath, candidate, data, nil)
	})
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
		return errProfileValidationUnavailable
	}
	return err
}

func subscriptionForMutation(cfg *config.Config, p profile.Profile) (*profile.Profile, error) {
	for i := range cfg.Subs {
		current := &cfg.Subs[i]
		if current.UID == p.UID {
			if !current.Source.SameOrigin(p.Source) {
				return nil, errors.New(i18n.T("sub.err.source_changed"))
			}
			return current, nil
		}
	}
	return nil, ErrSubNotFound
}

type activationSnapshot struct {
	raw                 *yaml.Node
	candidate           []byte
	usage               *profile.SubscriptionUsage
	waitingConfigDigest string
}

// snapshotForActivation pins the selected source without publishing new raw bytes.
func snapshotForActivation(ctx context.Context, p profile.Profile) (activationSnapshot, error) {
	if status := p.Source.RequiredSourceStatus(); status != "" {
		return activationSnapshot{}, SourceRequiredError(status)
	}
	var snapshot activationSnapshot
	var rawErr error
	err := config.WithLockedConfig(func(cfg *config.Config) error {
		current, err := subscriptionForMutation(cfg, p)
		if err != nil {
			return err
		}
		if !sameActivationCandidate(p.Update, current.Update) {
			return errors.New(i18n.T("sub.update.superseded"))
		}
		snapshot.candidate, err = profile.ReadPendingUpdate(*current)
		if err != nil || len(snapshot.candidate) != 0 {
			return err
		}
		snapshot.raw, rawErr = profile.ReadRawForProfile(*current)
		if errors.Is(rawErr, profile.ErrRawNotFound) || errors.Is(rawErr, profile.ErrStaleRaw) {
			return nil
		}
		return rawErr
	})
	if err != nil {
		return activationSnapshot{}, err
	}
	if snapshot.raw != nil {
		return snapshot, nil
	}
	if len(snapshot.candidate) == 0 {
		snapshot.candidate, snapshot.usage, err = downloadSubscription(ctx, p)
		if err != nil {
			if errors.Is(rawErr, profile.ErrRawNotFound) && p.Source.Kind == profile.SourceLocal {
				return activationSnapshot{}, errors.Join(rawErr, err)
			}
			return activationSnapshot{}, err
		}
	}
	snapshot.raw = &yaml.Node{}
	if err := yaml.Unmarshal(snapshot.candidate, snapshot.raw); err != nil {
		return activationSnapshot{}, err
	}
	return snapshot, nil
}

func commitProfileActivation(p profile.Profile, snap activationSnapshot, applied bool, activationID string) error {
	return config.UpdateSubscription(activationID, func(cfg *config.Config) ([]profile.RawFileUpdate, error) {
		return recordProfileActivation(cfg, p, snap, applied)
	})
}

func recordProfileActivation(cfg *config.Config, p profile.Profile, snap activationSnapshot, applied bool) ([]profile.RawFileUpdate, error) {
	if p.UID == "" {
		return nil, setActiveProfile(cfg, p)
	}
	current, err := subscriptionForMutation(cfg, p)
	if err != nil {
		return nil, err
	}
	var files []profile.RawFileUpdate
	if sameActivationCandidate(p.Update, current.Update) {
		if len(snap.candidate) > 0 {
			files, err = profile.PrepareRawUpdate(*current, snap.candidate)
			if err != nil {
				return nil, err
			}
			if p.Update.PendingCandidateAt() == 0 {
				current.Update.Fetch = profile.FetchReady
				current.Update.AttemptAt = time.Now().UnixNano()
				current.UpdatedAt = time.Now().Unix()
			} else if current.Update.Fetch == profile.FetchPending {
				current.Update.Fetch = profile.FetchReady
			}
			current.Update.PendingAt = 0
			if snap.usage != nil {
				current.Usage = snap.usage
			}
		}
		current.Update.Apply = profile.ApplyWaiting
		current.Update.WaitingConfigDigest = snap.waitingConfigDigest
		if applied {
			current.Update.Apply = profile.ApplyApplied
		}
	}
	cfg.ActiveSub = p.UID
	return files, nil
}

func sameActivationCandidate(before, current profile.UpdateState) bool {
	if pending := before.PendingCandidateAt(); pending != 0 {
		return pending == current.PendingCandidateAt()
	}
	return before.AttemptAt == current.AttemptAt && current.PendingCandidateAt() == 0
}

func runtimeConfigDigest(raw []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func confirmManagedProfileStart(started profile.Profile, raw []byte) error {
	digest := started.Update.WaitingConfigDigest
	if started.UID == "" || started.Update.Apply != profile.ApplyWaiting || digest == "" || digest != runtimeConfigDigest(raw) {
		return nil
	}
	return config.Update(func(cfg *config.Config) error {
		if cfg.Core.Mode != "managed" || cfg.ActiveSub != started.UID {
			return nil
		}
		current, err := subscriptionForMutation(cfg, started)
		if err == nil && current.Update.Apply == profile.ApplyWaiting && current.Update.WaitingConfigDigest == digest &&
			current.Update.PendingCandidateAt() == 0 {
			current.Update.Apply = profile.ApplyApplied
			current.Update.WaitingConfigDigest = ""
		}
		return nil
	})
}

func markProfileApplyFailure(p profile.Profile) error {
	return config.Update(func(cfg *config.Config) error {
		current, err := subscriptionForMutation(cfg, p)
		if err != nil {
			return err
		}
		if sameActivationCandidate(p.Update, current.Update) {
			current.Update.Apply = profile.ApplyFailed
		}
		return nil
	})
}
