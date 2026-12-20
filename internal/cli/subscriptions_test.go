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
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/configs" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)
	cfg := config.DefaultConfig
	cfg.Core.ExternalController = server.URL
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
	var rejectApply, failCommit atomic.Bool
	root := os.Getenv("MIHOSH_CONFIG_DIR")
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
			if failCommit.Load() {
				if err := os.WriteFile(filepath.Join(root, "config.yaml"), []byte("invalid: [\n"), 0600); err != nil {
					t.Error(err)
				}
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
	original, err := os.ReadFile(filepath.Join(root, "config.yaml"))
	require.NoError(t, err)
	failCommit.Store(true)
	out, code, err = run("", "activate", added["uid"], "-o", "json")
	require.Error(t, err)
	require.Equal(t, exitCodeGeneral, code)
	var partial map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &partial))
	require.Equal(t, true, partial["core_applied"])
	require.Equal(t, false, partial["active_saved"])
	require.Equal(t, true, partial["remote"])
	failCommit.Store(false)
	require.NoError(t, os.WriteFile(filepath.Join(root, "config.yaml"), original, 0600))
	out, _, err = run("", "activate", added["uid"], "-o", "json")
	require.NoError(t, err)
	require.Contains(t, out, "applied")
	var activation map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &activation))
	for _, key := range []string{"core_applied", "active_saved", "remote"} {
		require.Equal(t, true, activation[key])
	}
	require.Equal(t, false, activation["config_written"])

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
	require.Equal(t, "network", update.Items[1].Reason)
	_, _, err = run("", "add", "missing", filepath.Join(t.TempDir(), "missing.yaml"))
	require.NoError(t, err)
	for _, format := range []string{"json", "plain", "table"} {
		out, code, err = run("", "update", "missing", "-o", format)
		require.Equal(t, exitCodeConfig, code)
		require.ErrorContains(t, err, i18n.T("profile.fetcher.err_read_local"))
		if format == "json" {
			require.Contains(t, out, "local_file")
		}
	}
	update.Items = append(update.Items, service.ProfileUpdateResult{Reason: "config"})
	require.Equal(t, exitCodeConfig, exitCodeForError(subscriptionBatchError(update)))

	mergeFile := filepath.Join(t.TempDir(), "sub-merge.yaml")
	require.NoError(t, os.WriteFile(mergeFile, []byte("log-level: debug\n"), 0600))
	out, code, err = run("", "merge", "Work", "--file", mergeFile, "-o", "json")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)
	var mergeSaved map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &mergeSaved))
	require.Equal(t, added["uid"], mergeSaved["uid"])
	require.Equal(t, true, mergeSaved["saved"])

	out, code, err = run("", "merge", "Work", "--show")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)
	require.Equal(t, "log-level: debug\n", out)

	out, code, err = run("", "merge", "Work", "--clear", "-o", "json")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)
	var mergeCleared map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &mergeCleared))
	require.Equal(t, true, mergeCleared["cleared"])

	out, code, err = run("", "merge", "Work")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)
	require.Contains(t, out, i18n.T("cli.sub.merge_empty"))
}

func TestSubscriptionCLIEditDeleteGlobalMergeViewDiffHistoryRollback(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	t.Cleanup(func() { i18n.SetLanguageOverride("auto") })
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/configs" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.NotFound(w, r)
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
		if err != nil {
			return output.String(), exitCodeForError(err), err
		}
		return output.String(), exitCodeOK, nil
	}

	// Add remote with metadata flags
	out, code, err := run("", "add", "RemoteOne", "https://example.com/sub.yaml",
		"--use-proxy", "--user-agent", "mihosh-test", "--skip-tls-verify", "--interval", "60", "-o", "json")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)
	var added map[string]string
	require.NoError(t, json.Unmarshal([]byte(out), &added))
	loaded, err := config.Load()
	require.NoError(t, err)
	require.Len(t, loaded.Subs, 1)
	require.True(t, loaded.Subs[0].Source.UseProxy)
	require.Equal(t, "mihosh-test", loaded.Subs[0].Source.UserAgent)
	require.True(t, loaded.Subs[0].Source.InsecureSkipVerify)
	require.Equal(t, 60, loaded.Subs[0].Source.UpdateInterval)

	// Edit metadata
	_, code, err = run("", "edit", "RemoteOne", "--name", "Renamed", "--interval", "120", "--use-proxy=false", "-o", "json")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)
	loaded, err = config.Load()
	require.NoError(t, err)
	require.Equal(t, "Renamed", loaded.Subs[0].Name)
	require.Equal(t, 120, loaded.Subs[0].Source.UpdateInterval)
	require.False(t, loaded.Subs[0].Source.UseProxy)

	// Conflicting update route flags
	_, code, err = run("", "update", "Renamed", "--proxy", "--direct")
	require.Error(t, err)
	require.Equal(t, exitCodeParameter, code)

	// Add from template, view, diff, and global merge
	_, code, err = run("", "add", "Tpl", "--template", "-o", "json")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)

	globalMerge := filepath.Join(t.TempDir(), "global-merge.yaml")
	require.NoError(t, os.WriteFile(globalMerge, []byte("log-level: debug\n"), 0600))
	out, code, err = run("", "merge", "--global", "--file", globalMerge, "-o", "json")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)
	require.Contains(t, out, `"global": true`)

	// Second write creates history snapshot of global merge
	require.NoError(t, os.WriteFile(globalMerge, []byte("log-level: error\n"), 0600))
	_, code, err = run("", "merge", "--global", "--file", globalMerge, "-o", "json")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)

	out, code, err = run("", "view", "Tpl", "--activated")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)
	require.Contains(t, out, "log-level: error")

	out, code, err = run("", "diff", "Tpl", "-o", "json")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)
	require.Contains(t, out, "log-level: error")

	out, code, err = run("", "history", "--global", "-o", "json")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)
	var hist struct {
		Snapshots []service.Snapshot `json:"snapshots"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &hist))
	require.NotEmpty(t, hist.Snapshots)

	// Rollback preview (--diff) then actual rollback
	_, code, err = run("", "rollback", "--global", hist.Snapshots[0].ID, "--diff")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)

	_, code, err = run("", "rollback", "--global", hist.Snapshots[0].ID, "-o", "json")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)
	gotMerge, err := service.ReadMerge()
	require.NoError(t, err)
	require.Equal(t, "log-level: debug\n", string(gotMerge))

	// Delete subscription
	_, code, err = run("", "delete", "Renamed", "-o", "json")
	require.NoError(t, err)
	require.Equal(t, exitCodeOK, code)
	loaded, err = config.Load()
	require.NoError(t, err)
	require.Len(t, loaded.Subs, 1)
	require.Equal(t, "Tpl", loaded.Subs[0].Name)
}
