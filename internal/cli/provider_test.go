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

func TestCLIProviderCommands(t *testing.T) {
	i18n.Init()
	var refreshed, checked bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/providers/proxies":
			_, _ = w.Write([]byte(`{"providers":{"Airport":{"vehicleType":"HTTP","proxies":[{"name":"HK-01"}]}}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/providers/rules":
			_, _ = w.Write([]byte(`{"providers":{"RejectList":{"vehicleType":"File","ruleCount":42}}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/providers/proxies/Airport":
			refreshed = true
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/providers/proxies/Airport/healthcheck":
			checked = true
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	_, err := service.SaveControllerEntry("", service.SavedController{
		Name:    "prov-test",
		Address: srv.URL,
		Access:  string(service.ControllerAccessRuntimeControl),
	})
	require.NoError(t, err)
	controllerFlag = "prov-test"
	t.Cleanup(func() {
		controllerFlag = ""
		rootCmd.SetArgs(nil)
	})

	var out bytes.Buffer
	cmd := newProviderCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"list", "--output", "json"})
	require.NoError(t, cmd.Execute())
	var listRes struct {
		Providers []providerOutputItem `json:"providers"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &listRes))
	assert.Len(t, listRes.Providers, 2)

	out.Reset()
	cmd = newProviderCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"refresh", "Airport"})
	require.NoError(t, cmd.Execute())
	assert.True(t, refreshed)

	out.Reset()
	cmd = newProviderCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"check", "Airport"})
	require.NoError(t, cmd.Execute())
	assert.True(t, checked)
}

func TestCLIProviderEmptyJSONAndMalformedConfig(t *testing.T) {
	i18n.Init()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/providers/proxies", "/providers/rules":
			_, _ = w.Write([]byte(`{"providers":{}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", dir)
	_, err := service.SaveControllerEntry("", service.SavedController{
		Name:    "prov-empty",
		Address: srv.URL,
	})
	require.NoError(t, err)
	controllerFlag = "prov-empty"
	t.Cleanup(func() {
		controllerFlag = ""
		rootCmd.SetArgs(nil)
	})

	var out bytes.Buffer
	cmd := newProviderCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"list", "--output", "json"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), `"providers": []`)

	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("language: [\n"), 0600))
	cmd = newProviderCommand()
	cmd.SetArgs([]string{"list"})
	err = cmd.Execute()
	require.Error(t, err)
	require.Equal(t, exitCodeConfig, exitCodeForError(err))
}
