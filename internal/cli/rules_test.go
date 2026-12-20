package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCLIRulesListMatchAndDisable(t *testing.T) {
	i18n.Init()
	var patched map[string]bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rules":
			_, _ = w.Write([]byte(`{"rules":[
				{"type":"DomainSuffix","payload":"github.com","proxy":"Proxy"},
				{"type":"Match","payload":"","proxy":"DIRECT"}
			]}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/rules/disable":
			require.NoError(t, json.NewDecoder(r.Body).Decode(&patched))
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	_, err := service.SaveControllerEntry("", service.SavedController{
		Name:    "rules-test",
		Address: srv.URL,
		Access:  string(service.ControllerAccessRuntimeControl),
	})
	require.NoError(t, err)
	controllerFlag = "rules-test"
	t.Cleanup(func() {
		controllerFlag = ""
		rootCmd.SetArgs(nil)
	})

	// Test match
	var out bytes.Buffer
	cmd := newRulesCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"match", "api.github.com", "--output", "json"})
	require.NoError(t, cmd.Execute())
	var matchOut ruleMatchOutput
	require.NoError(t, json.Unmarshal(out.Bytes(), &matchOut))
	assert.True(t, matchOut.Matched)
	assert.Equal(t, 0, matchOut.Index)
	require.NotNil(t, matchOut.Rule)
	assert.Equal(t, "Proxy", matchOut.Rule.Proxy)

	// Test disable
	out.Reset()
	cmd = newRulesCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"disable", "0"})
	require.NoError(t, cmd.Execute())
	assert.Equal(t, map[string]bool{"0": true}, patched)

	// Test list
	out.Reset()
	cmd = newRulesCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"list", "--output", "json"})
	require.NoError(t, cmd.Execute())
	var listOut ruleListOutput
	require.NoError(t, json.Unmarshal(out.Bytes(), &listOut))
	assert.Len(t, listOut.Rules, 2)
}

func TestCLIRulesEmptyJSONAndMalformedConfig(t *testing.T) {
	i18n.Init()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rules" {
			_, _ = w.Write([]byte(`{"rules":null}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	dir := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", dir)
	_, err := service.SaveControllerEntry("", service.SavedController{
		Name:    "rules-empty",
		Address: srv.URL,
	})
	require.NoError(t, err)
	controllerFlag = "rules-empty"
	t.Cleanup(func() {
		controllerFlag = ""
		rootCmd.SetArgs(nil)
	})

	var out bytes.Buffer
	cmd := newRulesCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"list", "--output", "json"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), `"rules": []`)

	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("language: [\n"), 0600))
	cmd = newRulesCommand()
	cmd.SetArgs([]string{"list"})
	err = cmd.Execute()
	require.Error(t, err)
	require.Equal(t, exitCodeConfig, exitCodeForError(err))
}

func TestCLIRulesAddEditDelete(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	t.Cleanup(func() { i18n.SetLanguageOverride("auto") })

	dir := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", dir)

	var reloaded atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rules":
			_, _ = w.Write([]byte(`{"rules":[
				{"type":"DomainSuffix","payload":"github.com","proxy":"Proxy"},
				{"type":"Match","payload":"","proxy":"DIRECT"}
			]}`))
		case r.Method == http.MethodPut && r.URL.Path == "/configs":
			reloaded.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := config.DefaultConfig
	cfg.Core.ExternalController = srv.URL
	require.NoError(t, config.Save(&cfg))

	// Without active subscription, remote rule edit returns config error
	cmd := newRulesCommand()
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	cmd.SetArgs([]string{"add", "DOMAIN-SUFFIX", "example.com", "DIRECT"})
	err := cmd.Execute()
	require.Equal(t, exitCodeConfig, exitCodeForError(err))

	// Create and activate a local subscription matching the mock /rules list so remote payload add/edit/delete work.
	rawSubPath := filepath.Join(dir, "rules-fixture.yaml")
	require.NoError(t, os.WriteFile(rawSubPath, []byte("proxies: []\nrules:\n  - DOMAIN-SUFFIX,github.com,Proxy\n  - MATCH,DIRECT\n"), 0600))
	svc := service.NewProfileService(api.NewClient(config.MihomoEndpoint{ExternalController: srv.URL}, 5000))
	sub, err := svc.AddProfile("RuleTest", service.SubSource{Kind: service.SourceLocal, Path: rawSubPath})
	require.NoError(t, err)
	require.NoError(t, svc.FetchProfile(sub.UID))
	_, err = svc.Activate(sub.UID)
	require.NoError(t, err)

	var out bytes.Buffer
	cmd = newRulesCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"add", "DOMAIN-SUFFIX", "example.com", "DIRECT", "--index", "1", "-o", "json"})
	require.NoError(t, cmd.Execute())
	var addOut ruleEditOutput
	require.NoError(t, json.Unmarshal(out.Bytes(), &addOut))
	assert.Equal(t, "add", addOut.Action)
	assert.Equal(t, "DOMAIN-SUFFIX,example.com,DIRECT", addOut.Rule)
	assert.True(t, addOut.WriteOK)
	assert.True(t, addOut.Applied)

	// Invalid payload returns parameter error
	cmd = newRulesCommand()
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	cmd.SetArgs([]string{"add", "IP-CIDR", "bad-cidr", "DIRECT"})
	err = cmd.Execute()
	require.Equal(t, exitCodeParameter, exitCodeForError(err))

	// Edit 0-based index 0 (github.com -> REJECT)
	out.Reset()
	cmd = newRulesCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"edit", "0", "--proxy", "REJECT", "-o", "json"})
	require.NoError(t, cmd.Execute())
	var editOut ruleEditOutput
	require.NoError(t, json.Unmarshal(out.Bytes(), &editOut))
	assert.Equal(t, "edit", editOut.Action)
	assert.Equal(t, "DOMAIN-SUFFIX,github.com,REJECT", editOut.Rule)
	assert.True(t, editOut.Applied)

	// Out-of-range index returns parameter error
	cmd = newRulesCommand()
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	cmd.SetArgs([]string{"delete", "9"})
	err = cmd.Execute()
	require.Equal(t, exitCodeParameter, exitCodeForError(err))

	// Delete 0-based index 1 (MATCH,DIRECT)
	out.Reset()
	cmd = newRulesCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"delete", "1", "-o", "json"})
	require.NoError(t, cmd.Execute())
	var delOut ruleEditOutput
	require.NoError(t, json.Unmarshal(out.Bytes(), &delOut))
	assert.Equal(t, "delete", delOut.Action)
	assert.Equal(t, "MATCH,DIRECT", delOut.Rule)
	assert.True(t, delOut.Applied)
	assert.GreaterOrEqual(t, reloaded.Load(), int32(3))
}
