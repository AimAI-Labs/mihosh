package service

import (
	"bytes"
	"context"
	"errors"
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

var errProfileValidationUnavailable = errors.New("subscription validation unavailable")

func downloadSubscription(ctx context.Context, p profile.Profile) ([]byte, *profile.SubscriptionUsage, error) {
	var opts profile.DownloadOptions
	if p.Source.UseProxy {
		opts.ProxyURL = subscriptionProxyURL(config.ResolveMihomoEndpoint())
	}
	return profile.DownloadWithOptions(ctx, p.Source, opts)
}

func fetchSubscription(ctx context.Context, cfg *config.Config, p profile.Profile) (string, error) {
	started := time.Now()
	raw, usage, err := downloadSubscription(ctx, p)
	stage := profile.FetchReady
	if err != nil {
		stage = profile.FetchDownloadFailed
	} else if err = preflightSubscription(ctx, cfg, raw); errors.Is(err, errProfileValidationUnavailable) {
		stage, err = profile.FetchPending, nil
	} else if err != nil {
		stage = profile.FetchValidationFailed
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return "canceled", ctx.Err()
	}
	commitErr := config.Update(func(latest *config.Config) error {
		current, err := subscriptionForMutation(latest, p)
		if err != nil {
			return err
		}
		if current.Update.AttemptAt >= started.UnixNano() {
			return errors.New(i18n.T("sub.update.superseded"))
		}
		switch stage {
		case profile.FetchPending:
			if err := profile.WritePendingUpdate(*current, started.UnixNano(), raw); err != nil {
				return err
			}
			current.Update.Apply = profile.ApplyWaiting
		case profile.FetchReady:
			existing, _ := profile.ReadRawFile(current.UID)
			if err := profile.WriteRawForSource(*current, raw); err != nil {
				return err
			}
			if !bytes.Equal(existing, raw) || current.Update.Apply == "" {
				current.Update.Apply = profile.ApplyWaiting
			}
		}
		current.Update.Fetch = stage
		current.Update.AttemptAt = started.UnixNano()
		if stage == profile.FetchReady || stage == profile.FetchPending {
			current.UpdatedAt = started.Unix()
			if usage != nil {
				current.Usage = usage
			}
		}
		return nil
	})
	if commitErr != nil {
		return "unavailable", errors.Join(err, commitErr)
	}
	return stage, err
}

func preflightSubscription(ctx context.Context, cfg *config.Config, raw []byte) error {
	var source yaml.Node
	if err := yaml.Unmarshal(raw, &source); err != nil {
		return err
	}
	managed := cfg.Core.Mode == "managed"
	target := config.ResolveMihomoTarget(cfg)
	snapshot, err := profile.GenerateFromSnapshot(&source, target.ConfigPath, nil, managed)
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
	raw       *yaml.Node
	candidate []byte
	usage     *profile.SubscriptionUsage
}

// snapshotForActivation pins the selected source without publishing new raw bytes.
func snapshotForActivation(ctx context.Context, p profile.Profile) (activationSnapshot, error) {
	candidate, err := profile.ReadPendingUpdate(p)
	if err != nil {
		return activationSnapshot{}, err
	}
	var usage *profile.SubscriptionUsage
	if len(candidate) == 0 {
		raw, err := profile.ReadRawForProfile(p)
		if err == nil {
			return activationSnapshot{raw: raw}, nil
		}
		if !errors.Is(err, profile.ErrRawNotFound) && !errors.Is(err, profile.ErrStaleRaw) {
			return activationSnapshot{}, err
		}
		var fetchErr error
		candidate, usage, fetchErr = downloadSubscription(ctx, p)
		if fetchErr != nil {
			if errors.Is(err, profile.ErrRawNotFound) && p.Source.Kind == profile.SourceLocal {
				return activationSnapshot{}, errors.Join(err, fetchErr)
			}
			return activationSnapshot{}, fetchErr
		}
	}
	var raw yaml.Node
	if err := yaml.Unmarshal(candidate, &raw); err != nil {
		return activationSnapshot{}, err
	}
	return activationSnapshot{raw: &raw, candidate: candidate, usage: usage}, nil
}

func recordProfileActivation(cfg *config.Config, p profile.Profile, snap activationSnapshot, applied bool) error {
	if p.UID == "" {
		return setActiveProfile(cfg, p)
	}
	current, err := subscriptionForMutation(cfg, p)
	if err != nil {
		return err
	}
	if current.Update.AttemptAt == p.Update.AttemptAt {
		if len(snap.candidate) > 0 {
			if err := profile.WriteRawForSource(*current, snap.candidate); err != nil {
				return err
			}
			current.Update.Fetch = profile.FetchReady
			if p.Update.Fetch != profile.FetchPending {
				current.Update.AttemptAt = time.Now().UnixNano()
				current.UpdatedAt = time.Now().Unix()
			}
			if snap.usage != nil {
				current.Usage = snap.usage
			}
		}
		current.Update.Apply = profile.ApplyWaiting
		if applied {
			current.Update.Apply = profile.ApplyApplied
		}
	}
	cfg.ActiveSub = p.UID
	return nil
}

func markProfileApplyFailure(p profile.Profile) error {
	return config.Update(func(cfg *config.Config) error {
		current, err := subscriptionForMutation(cfg, p)
		if err != nil {
			return err
		}
		if current.Update.AttemptAt == p.Update.AttemptAt {
			current.Update.Apply = profile.ApplyFailed
		}
		return nil
	})
}
