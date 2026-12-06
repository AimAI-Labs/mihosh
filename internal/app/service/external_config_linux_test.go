package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	"github.com/stretchr/testify/require"
)

func TestExternalCandidateWaitsForRestartReadiness(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ready   bool
		timeout time.Duration
	}{
		{"ready after restart", true, 5 * time.Second},
		{"restart returns before failed startup", false, time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("MIHOSH_CONFIG_DIR", filepath.Join(root, "mihosh"))
			t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
			runtimeConfig := filepath.Join(root, "core.yaml")
			restartLog := filepath.Join(root, "restarts")
			t.Setenv("MIHOSH_TEST_RUNTIME_CONFIG", runtimeConfig)
			t.Setenv("MIHOSH_TEST_RESTART_LOG", restartLog)
			require.NoError(t, os.WriteFile(filepath.Join(root, "systemctl"), []byte(
				"#!/bin/sh\nprintf 'ExecStart=/opt/mihomo -f \"%s\"\n' \"$MIHOSH_TEST_RUNTIME_CONFIG\"\n"), 0700))
			require.NoError(t, os.WriteFile(filepath.Join(root, "sudo"), []byte(
				"#!/bin/sh\n[ \"$*\" = '-n systemctl restart mihomo' ] || exit 1\nprintf 'restart\n' >> \"$MIHOSH_TEST_RESTART_LOG\"\n"), 0700))

			var probes atomic.Int32
			const secret = "new-fixture"
			next := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/version" || r.Header.Get("Authorization") != "Bearer "+secret {
					http.Error(w, "unexpected request", http.StatusUnauthorized)
					return
				}
				if _, err := os.Stat(restartLog); err != nil || probes.Add(1) == 1 || !tc.ready {
					http.Error(w, "not ready", http.StatusServiceUnavailable)
					return
				}
				_, _ = io.WriteString(w, `{"version":"fixture"}`)
			}))
			t.Cleanup(next.Close)
			const oldController = "127.0.0.1:1"
			const previous = "external-controller: " + oldController + "\nsecret: old-fixture\nproxies: []\nrules: ['MATCH,DIRECT']\n"
			const candidate = "proxies: []\nrules: ['MATCH,REJECT']\n"
			require.NoError(t, os.WriteFile(runtimeConfig, []byte(previous), 0600))
			source := filepath.Join(root, "source.yaml")
			require.NoError(t, os.WriteFile(source, []byte(candidate), 0600))
			cfg := config.DefaultConfig
			require.NoError(t, config.Save(&cfg))
			require.NoError(t, profile.WriteMerge([]byte(fmt.Sprintf("external-controller: %s\nsecret: %s\n", strings.TrimPrefix(next.URL, "http://"), secret))))
			svc := NewProfileService(api.NewClient(config.MihomoEndpoint{ExternalController: oldController, Secret: "old-fixture"}, 500))
			p, err := svc.AddProfile("source", profile.SubSource{Kind: profile.SourceLocal, Path: source})
			require.NoError(t, err)
			require.NoError(t, profile.WriteRawForSource(p, []byte(previous)))
			fetched, err := svc.UpdateProfile(t.Context(), p.UID)
			require.NoError(t, err)
			require.Equal(t, profile.FetchPending, fetched.Stage)

			ctx, cancel := context.WithTimeout(t.Context(), tc.timeout)
			defer cancel()
			svc.core = &CoreService{lifetime: ctx}
			result, err := svc.Activate(p.UID)
			if tc.ready {
				require.NoError(t, err)
				require.True(t, result.CoreApplied && result.Restarted && result.ActiveSaved)
				require.GreaterOrEqual(t, probes.Load(), int32(2))
			} else {
				require.ErrorIs(t, err, context.DeadlineExceeded)
				require.False(t, result.CoreApplied || result.ConfigWritten || result.ActiveSaved)
			}
			raw, err := profile.ReadRawFile(p.UID)
			require.NoError(t, err)
			restarts, err := os.ReadFile(restartLog)
			require.NoError(t, err)
			state, err := svc.findProfile(p.UID)
			require.NoError(t, err)
			if tc.ready {
				require.Equal(t, candidate, string(raw))
				require.Equal(t, "restart\n", string(restarts))
				require.Equal(t, profile.ApplyApplied, state.Update.Apply)
			} else {
				require.Equal(t, previous, string(raw))
				require.Equal(t, "restart\nrestart\n", string(restarts))
				require.Equal(t, profile.ApplyFailed, state.Update.Apply)
				restored, err := os.ReadFile(runtimeConfig)
				require.NoError(t, err)
				require.Equal(t, previous, string(restored))
				pending, err := profile.ReadPendingUpdate(state)
				require.NoError(t, err)
				require.Equal(t, candidate, string(pending))
			}
		})
	}
}
