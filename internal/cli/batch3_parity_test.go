package cli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBatch3CoreMaintenanceAndDNSFlush(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	t.Cleanup(func() { i18n.SetLanguageOverride("auto") })
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())

	var geos atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /configs/geo":
			geos.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := config.DefaultConfig
	cfg.Core.ExternalController = srv.URL
	require.NoError(t, config.Save(&cfg))

	runCore := func(args ...string) (string, error) {
		var out bytes.Buffer
		c := newCoreCommand()
		c.SetOut(&out)
		c.SetArgs(args)
		err := c.ExecuteContext(t.Context())
		return out.String(), err
	}

	_, err := runCore("geo", "update", "--api", "-o", "json")
	require.NoError(t, err)
	assert.Equal(t, int32(1), geos.Load())

	out, err := runCore("shell-proxy", "status", "-o", "json")
	require.NoError(t, err)
	assert.Contains(t, out, `"enabled": "false"`)

	// core delete without --version returns parameter error
	_, err = runCore("delete")
	require.Equal(t, exitCodeParameter, exitCodeForError(err))
}
