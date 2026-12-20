package cli

import (
	"bytes"
	"encoding/json"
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

	var reloads, restarts, upgrades, geos, flushDNS, flushFakeIP atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "PUT /configs":
			reloads.Add(1)
			w.WriteHeader(http.StatusNoContent)
		case "POST /restart":
			restarts.Add(1)
			w.WriteHeader(http.StatusNoContent)
		case "POST /upgrade":
			upgrades.Add(1)
			w.WriteHeader(http.StatusNoContent)
		case "POST /configs/geo":
			geos.Add(1)
			w.WriteHeader(http.StatusNoContent)
		case "POST /cache/dns/flush":
			flushDNS.Add(1)
			w.WriteHeader(http.StatusNoContent)
		case "POST /cache/fakeip/flush":
			flushFakeIP.Add(1)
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

	_, err := runCore("reload", "-o", "json")
	require.NoError(t, err)
	assert.Equal(t, int32(1), reloads.Load())

	_, err = runCore("api-restart", "-o", "json")
	require.NoError(t, err)
	assert.Equal(t, int32(1), restarts.Load())

	_, err = runCore("api-upgrade", "--channel", "release", "-o", "json")
	require.NoError(t, err)
	assert.Equal(t, int32(1), upgrades.Load())

	_, err = runCore("geo", "update", "--api", "-o", "json")
	require.NoError(t, err)
	assert.Equal(t, int32(1), geos.Load())

	_, err = runCore("network", "set", "--route", "direct", "--timeout", "120", "-o", "json")
	require.NoError(t, err)
	out, err := runCore("network", "show", "-o", "json")
	require.NoError(t, err)
	var netOut map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &netOut))
	assert.Equal(t, "direct", netOut["route"])
	assert.Equal(t, float64(120), netOut["timeout_seconds"])

	out, err = runCore("shell-proxy", "status", "-o", "json")
	require.NoError(t, err)
	assert.Contains(t, out, `"enabled": "false"`)

	out, err = runCore("config", "show", "-o", "json")
	require.NoError(t, err)
	assert.Contains(t, out, "overrides")

	// core delete without --version returns parameter error
	_, err = runCore("delete")
	require.Equal(t, exitCodeParameter, exitCodeForError(err))

	// dns flush / --fakeip / --all
	dns := newDNSCommand()
	dns.SetOut(&bytes.Buffer{})
	dns.SetArgs([]string{"flush", "--all", "-o", "json"})
	require.NoError(t, dns.ExecuteContext(t.Context()))
	assert.Equal(t, int32(1), flushDNS.Load())
	assert.Equal(t, int32(1), flushFakeIP.Load())

	dns = newDNSCommand()
	dns.SetOut(&bytes.Buffer{})
	dns.SetArgs([]string{"flush", "--fakeip"})
	require.NoError(t, dns.ExecuteContext(t.Context()))
	assert.Equal(t, int32(2), flushFakeIP.Load())
}
