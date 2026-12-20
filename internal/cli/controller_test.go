package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBatch4ControllerCRUDAndSyncConfig(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	t.Cleanup(func() { i18n.SetLanguageOverride("auto") })
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/configs":
			_, _ = w.Write([]byte(`{"mode":"rule"}`))
		case "/version":
			_, _ = w.Write([]byte(`{"version":"v1.19.0"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	runCtrl := func(args ...string) (string, error) {
		var out bytes.Buffer
		c := newControllerCommand()
		c.SetOut(&out)
		c.SetArgs(args)
		err := c.ExecuteContext(t.Context())
		return out.String(), err
	}

	_, err := runCtrl("add", "lab", srv.URL, "--secret", "super-secret-token", "--access", "read-only", "-o", "json")
	require.NoError(t, err)

	out, err := runCtrl("list", "-o", "json")
	require.NoError(t, err)
	assert.NotContains(t, out, "super-secret-token")
	var listResp struct {
		Controllers []controllerOutput `json:"controllers"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &listResp))
	require.Len(t, listResp.Controllers, 1)
	assert.True(t, listResp.Controllers[0].HasSecret)
	assert.Equal(t, "read-only", listResp.Controllers[0].Access)

	_, err = runCtrl("access", "lab", "runtime-control", "-o", "json")
	require.NoError(t, err)
	_, err = runCtrl("edit", "lab", "--new-name", "home", "-o", "json")
	require.NoError(t, err)

	out, err = runCtrl("check", "home", "-o", "json")
	require.NoError(t, err)
	assert.Contains(t, out, "v1.19.0")

	_, err = runCtrl("delete", "home", "-o", "json")
	require.NoError(t, err)
	entries, err := service.ListSavedControllers()
	require.NoError(t, err)
	assert.Empty(t, entries)

	// sync config
	runSync := func(args ...string) (string, error) {
		var out bytes.Buffer
		c := newSyncCommand()
		c.SetOut(&out)
		c.SetArgs(args)
		err := c.ExecuteContext(t.Context())
		return out.String(), err
	}
	out, err = runSync("config", "--dsn", "postgres://user:pass@127.0.0.1:5432/mihosh", "--key", "laptop", "-o", "json")
	require.NoError(t, err)
	assert.NotContains(t, out, ":pass@")
	assert.Contains(t, out, "laptop")
	out, err = runSync("config", "--clear-dsn", "-o", "json")
	require.NoError(t, err)
	assert.Contains(t, out, `"dsn": ""`)
}
