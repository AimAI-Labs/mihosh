package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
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
