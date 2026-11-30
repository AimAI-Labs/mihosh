package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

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
	var accept atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sub":
			requests.Add(1)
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

	_, err = svc.Activate(p.UID)
	require.Error(t, err)
	state, err := svc.findProfile(p.UID)
	require.NoError(t, err)
	require.Equal(t, profile.FetchPending, state.Update.Fetch)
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
	require.Equal(t, profile.FetchReady, state.Update.Fetch)
	require.Equal(t, profile.ApplyApplied, state.Update.Apply)
	got, err = profile.ReadRawFile(p.UID)
	require.NoError(t, err)
	require.Equal(t, candidate, string(got))
	require.Equal(t, int32(1), requests.Load(), "activation must use the already downloaded candidate")
	require.Equal(t, int32(2), applies.Load())
}
