package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/stretchr/testify/require"
)

func TestSubscriptionCLIResolvesLocalSourceWhenAdded(t *testing.T) {
	i18n.Init()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	addDir, updateDir := t.TempDir(), t.TempDir()
	const original = "proxies: []\nrules: ['MATCH,DIRECT']\n"
	require.NoError(t, os.WriteFile(filepath.Join(addDir, "source.yaml"), []byte(original), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(updateDir, "source.yaml"), []byte("proxies: []\nrules: ['MATCH,REJECT']\n"), 0600))
	cfg := config.DefaultConfig
	cfg.Core.ExternalController = "http://127.0.0.1:1"
	require.NoError(t, config.Save(&cfg))
	run := func(args ...string) {
		t.Helper()
		cmd := newSubscriptionCommand()
		cmd.SetOut(io.Discard)
		cmd.SetArgs(args)
		require.NoError(t, cmd.ExecuteContext(t.Context()))
	}
	t.Chdir(addDir)
	run("add", "Work", "./source.yaml")
	t.Chdir(updateDir)
	run("update", "Work")

	loaded, err := config.Load()
	require.NoError(t, err)
	require.Len(t, loaded.Subs, 1)
	p := loaded.Subs[0]
	require.Equal(t, filepath.Join(addDir, "source.yaml"), p.Source.Path)
	pending, err := profile.ReadPendingUpdate(p)
	require.NoError(t, err)
	require.Equal(t, original, string(pending))
}

func TestSubscriptionCLIWorkflow(t *testing.T) {
	i18n.Init()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	const secret = "private-feed-fixture"
	var rejectApply atomic.Bool
	rejectApply.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed":
			if r.URL.Query().Get("key") != secret {
				t.Error("subscription URL was truncated")
			}
			_, _ = io.WriteString(w, "proxies: []\nrules: ['MATCH,DIRECT']\n")
		case "/invalid":
			http.Error(w, secret, http.StatusBadGateway)
		case "/configs":
			if r.Method != http.MethodPut {
				t.Errorf("activation method = %s", r.Method)
			}
			if rejectApply.Load() {
				http.Error(w, secret, http.StatusBadRequest)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	cfg := config.DefaultConfig
	cfg.Core.ExternalController = server.URL
	require.NoError(t, config.Save(&cfg))

	run := func(input string, args ...string) (string, int, error) {
		t.Helper()
		var output bytes.Buffer
		cmd := newSubscriptionCommand()
		cmd.SetIn(strings.NewReader(input))
		cmd.SetOut(&output)
		cmd.SetErr(&output)
		cmd.SetArgs(args)
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		err := cmd.ExecuteContext(t.Context())
		require.NotContains(t, output.String(), secret)
		if err != nil {
			require.NotContains(t, err.Error(), secret)
			return output.String(), exitCodeForError(err), err
		}
		return output.String(), exitCodeOK, nil
	}
	feed := server.URL + "/feed?key=" + secret
	out, code, err := run(feed+"\n", "add", "Work", "--stdin", "-o", "json")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)
	var added map[string]string
	require.NoError(t, json.Unmarshal([]byte(out), &added))
	require.NotEmpty(t, added["uid"])
	_, code, err = run(feed, "add", "work", "--stdin")
	require.ErrorContains(t, err, i18n.T("sub.err.duplicate_name"))
	require.Equal(t, exitCodeConfig, code)

	out, code, err = run("", "update", "Work", "-o", "json")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)
	var update service.BatchUpdateResult
	require.NoError(t, json.Unmarshal([]byte(out), &update))
	require.Len(t, update.Items, 1)
	require.Equal(t, service.ProfileFetchPending, update.Items[0].Stage)

	_, code, err = run("", "activate", added["uid"], "-o", "json")
	require.Error(t, err)
	require.Equal(t, exitCodeGeneral, code)
	rejectApply.Store(false)
	out, _, err = run("", "activate", added["uid"], "-o", "json")
	require.NoError(t, err)
	require.Contains(t, out, "applied")

	out, _, err = run("", "list", "-o", "json")
	require.NoError(t, err)
	var profiles []subscriptionOutput
	require.NoError(t, json.Unmarshal([]byte(out), &profiles))
	require.Len(t, profiles, 1)
	require.True(t, profiles[0].Active)
	require.Equal(t, service.ProfileApplyApplied, profiles[0].ApplyStatus)
	out, _, err = run("", "list", "-o", "table")
	require.NoError(t, err)
	require.Contains(t, out, "LAST_SUCCESS")

	_, _, err = run("", "add", "Broken", server.URL+"/invalid")
	require.NoError(t, err)
	out, code, err = run("", "update", "--all", "-o", "json")
	require.Error(t, err)
	require.Equal(t, exitCodeNetwork, code)
	require.NoError(t, json.Unmarshal([]byte(out), &update))
	require.Equal(t, 1, update.Failed)
	require.Len(t, update.Items, 2)
	require.Equal(t, "Broken", update.Items[1].Name)
	require.Equal(t, "download_failed", update.Items[1].Stage)
}
