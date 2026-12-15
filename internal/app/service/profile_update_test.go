package service

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	"github.com/stretchr/testify/require"
)

func TestPendingSubscriptionIsPublishedOnlyAfterRemoteActivation(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	const previous = "proxies: []\nrules: ['MATCH,DIRECT']\n"
	const candidate = "proxies: []\nrules: ['MATCH,REJECT']\n"
	var requests, applies atomic.Int32
	var accept, sourceUnavailable atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sub":
			requests.Add(1)
			if sourceUnavailable.Load() {
				http.Error(w, "source unavailable", http.StatusServiceUnavailable)
				return
			}
			_, _ = io.WriteString(w, candidate)
		case "/configs":
			applies.Add(1)
			body, err := io.ReadAll(r.Body)
			if err != nil || r.Method != http.MethodPut || !strings.Contains(string(body), "MATCH,REJECT") {
				t.Errorf("activation did not use the pending candidate")
			}
			if !accept.Load() {
				http.Error(w, "candidate rejected", http.StatusBadRequest)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	cfg := config.DefaultConfig
	cfg.Core.ExternalController = server.URL
	require.NoError(t, config.Save(&cfg))
	svc := NewProfileService(api.NewClient(config.MihomoEndpoint{ExternalController: server.URL}, 1500))
	p, err := svc.AddProfile("remote", profile.SubSource{URL: server.URL + "/sub"})
	require.NoError(t, err)
	require.NoError(t, profile.WriteRawForSource(p, []byte(previous)))

	updated, err := svc.UpdateProfile(t.Context(), p.UID)
	require.NoError(t, err)
	require.Equal(t, profile.FetchPending, updated.Stage)
	require.Zero(t, applies.Load())
	got, err := profile.ReadRawFile(p.UID)
	require.NoError(t, err)
	require.Equal(t, previous, string(got))

	// Simulate a candidate written by the older format, before PendingAt existed.
	require.NoError(t, config.Update(func(latest *config.Config) error {
		latest.Subs[0].Update.PendingAt = 0
		return nil
	}))
	sourceUnavailable.Store(true)
	failed, err := svc.UpdateProfile(t.Context(), p.UID)
	require.Error(t, err)
	require.Equal(t, profile.FetchDownloadFailed, failed.Stage)
	state, err := svc.findProfile(p.UID)
	require.NoError(t, err)
	require.Equal(t, profile.FetchDownloadFailed, state.Update.Fetch)
	require.Greater(t, state.Update.AttemptAt, state.Update.PendingCandidateAt())
	require.NotZero(t, state.Update.PendingCandidateAt())
	pending, err := profile.ReadPendingUpdate(state)
	require.NoError(t, err)
	require.Equal(t, candidate, string(pending))

	_, err = svc.Activate(p.UID)
	require.Error(t, err)
	state, err = svc.findProfile(p.UID)
	require.NoError(t, err)
	require.Equal(t, profile.FetchDownloadFailed, state.Update.Fetch)
	require.Equal(t, profile.ApplyFailed, state.Update.Apply)
	got, err = profile.ReadRawFile(p.UID)
	require.NoError(t, err)
	require.Equal(t, previous, string(got))

	accept.Store(true)
	result, err := svc.Activate(p.UID)
	require.NoError(t, err)
	require.True(t, result.CoreApplied)
	state, err = svc.findProfile(p.UID)
	require.NoError(t, err)
	require.Equal(t, profile.FetchDownloadFailed, state.Update.Fetch)
	require.Zero(t, state.Update.PendingCandidateAt())
	require.Equal(t, profile.ApplyApplied, state.Update.Apply)
	got, err = profile.ReadRawFile(p.UID)
	require.NoError(t, err)
	require.Equal(t, candidate, string(got))
	require.Equal(t, int32(2), requests.Load(), "activation must use the already downloaded candidate")
	require.Equal(t, int32(2), applies.Load())
}

func TestProfileActivationPreservesNewerDownload(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	p := profile.Profile{UID: "example", Source: profile.SubSource{Kind: profile.SourceRemote, URL: "https://example.invalid/sub"}}
	p.Update.AttemptAt = 1
	p.Update.Fetch = profile.FetchPending
	p.Update.Apply = profile.ApplyWaiting
	newer := p
	newer.Update.AttemptAt = 2
	newer.Update.Fetch = profile.FetchReady
	const downloaded = "proxies: [{name: newer}]\n"
	cfg := config.DefaultConfig
	cfg.Subs = []profile.Profile{newer}
	require.NoError(t, config.Save(&cfg))
	require.NoError(t, profile.WriteRawForSource(newer, []byte(downloaded)))

	snapshot := activationSnapshot{candidate: []byte("proxies: [{name: older}]\n")}
	require.NoError(t, commitProfileActivation(p, snapshot, true, "activation"))
	loaded, err := config.Load()
	require.NoError(t, err)
	require.Equal(t, p.UID, loaded.ActiveSub)
	require.Equal(t, newer.Update, loaded.Subs[0].Update)
	require.NoError(t, profile.VerifyRawSource(loaded.Subs[0]))
	raw, err := profile.ReadRawFile(p.UID)
	require.NoError(t, err)
	require.Equal(t, downloaded, string(raw))
}

func TestUpdateProfileRecordsDiffAndHealthAlerts(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	expires := time.Now().Add(24 * time.Hour).Unix()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Subscription-Userinfo", fmt.Sprintf("upload=50; download=900; total=1000; expire=%d", expires))
		_, _ = io.WriteString(w, "proxies:\n  - {name: HK-1, type: ss}\n  - {name: SG-1, type: ss}\n  - {name: JP-1, type: ss}\n")
	}))
	t.Cleanup(server.Close)

	svc := NewProfileService(nil)
	p, err := svc.AddProfile("sub-health", profile.SubSource{Kind: profile.SourceRemote, URL: server.URL + "/sub"})
	require.NoError(t, err)
	require.NoError(t, profile.WriteRawForSource(p, []byte("proxies:\n  - {name: HK-1, type: ss}\n  - {name: US-1, type: ss}\n")))

	res, err := svc.UpdateProfile(t.Context(), p.UID)
	require.NoError(t, err)
	require.NotNil(t, res.Diff)
	require.Equal(t, 2, res.Diff.AddedNodes)
	require.Equal(t, 1, res.Diff.RemovedNodes)
	require.Equal(t, 3, res.Diff.TotalNodes)
	require.NotNil(t, res.Health)
	require.True(t, res.Health.QuotaLow)
	require.True(t, res.Health.ExpiringSoon)

	saved, err := svc.findProfile(p.UID)
	require.NoError(t, err)
	require.NotNil(t, saved.Update.LastDiff)
	require.Equal(t, 2, saved.Update.LastDiff.AddedNodes)
	require.Equal(t, 1, saved.Update.LastDiff.RemovedNodes)
}
