package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/stretchr/testify/require"
)

func TestClientReadOnlyAllowsViewsAndBlocksMutations(t *testing.T) {
	i18n.Init()
	var nonGetCalls atomic.Int32
	var getCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			nonGetCalls.Add(1)
			http.Error(w, "write forbidden", http.StatusForbidden)
			return
		}
		getCalls.Add(1)
		switch r.URL.Path {
		case "/version":
			_, _ = w.Write([]byte(`{"version":"1.19.0"}`))
		case "/configs":
			_, _ = w.Write([]byte(`{"mode":"rule"}`))
		case "/proxies":
			_, _ = w.Write([]byte(`{"proxies":{"Proxy":{"type":"Selector","all":["DIRECT"],"now":"DIRECT"}}}`))
		case "/rules":
			_, _ = w.Write([]byte(`{"rules":[]}`))
		case "/connections":
			_, _ = w.Write([]byte(`{"connections":[]}`))
		case "/memory":
			_, _ = w.Write([]byte(`{"inuse":128}`))
		case "/providers/proxies", "/providers/rules":
			_, _ = w.Write([]byte(`{"providers":{}}`))
		default:
			nonGetCalls.Add(1)
			http.Error(w, "unexpected read path: "+r.URL.Path, http.StatusForbidden)
		}
	}))
	defer server.Close()

	client := NewClient(config.MihomoEndpoint{ExternalController: server.URL, Secret: "s3cr3t"}, 1000)
	client.UpdateTarget(server.URL, "s3cr3t", true)
	require.True(t, client.ReadOnly())
	require.True(t, client.Snapshot().ReadOnly())

	ver, err := client.GetVersionContext(context.Background())
	require.NoError(t, err)
	require.Equal(t, "1.19.0", ver.Version)
	_, err = client.GetConfigs()
	require.NoError(t, err)
	_, err = client.GetProxies()
	require.NoError(t, err)
	_, err = client.GetRules()
	require.NoError(t, err)
	_, err = client.GetConnections()
	require.NoError(t, err)
	_, err = client.GetMemory()
	require.NoError(t, err)
	_, err = client.GetProviders(model.ProxyProvider)
	require.NoError(t, err)
	_, err = client.GetProviders(model.RuleProvider)
	require.NoError(t, err)
	require.Equal(t, int32(8), getCalls.Load())

	// Blocked write and probe endpoints must fail before sending any HTTP traffic.
	require.ErrorIs(t, client.SelectProxy("Proxy", "DIRECT"), ErrReadOnlyController)
	require.ErrorIs(t, client.UpdateConfig(model.UpdateConfigRequest{Mode: "global"}), ErrReadOnlyController)
	require.ErrorIs(t, client.PatchConfig(map[string]any{"allow-lan": true}), ErrReadOnlyController)
	require.ErrorIs(t, client.CloseConnection("c1"), ErrReadOnlyController)
	require.ErrorIs(t, client.CloseAllConnections(), ErrReadOnlyController)
	require.ErrorIs(t, client.ReloadConfig(""), ErrReadOnlyController)
	require.ErrorIs(t, client.ReloadConfigsAPI(), ErrReadOnlyController)
	require.ErrorIs(t, client.RestartCore(), ErrReadOnlyController)
	require.ErrorIs(t, client.FlushDNSCache(), ErrReadOnlyController)
	require.ErrorIs(t, client.FlushFakeIP(), ErrReadOnlyController)
	require.ErrorIs(t, client.UpdateGeoData(), ErrReadOnlyController)
	require.ErrorIs(t, client.UpgradeCore(""), ErrReadOnlyController)
	require.ErrorIs(t, client.RefreshProvider(model.ProxyProvider, "p1"), ErrReadOnlyController)
	require.ErrorIs(t, client.CheckProxyProvider("p1"), ErrReadOnlyController)
	_, err = client.TestProxyDelay("DIRECT", "http://example.com", 1000)
	require.ErrorIs(t, err, ErrReadOnlyController)
	require.ErrorIs(t, client.TestGroupDelay("Proxy", "http://example.com", 1000), ErrReadOnlyController)
	_, err = client.QueryDNS("example.com", "A")
	require.ErrorIs(t, err, ErrReadOnlyController)
	require.Zero(t, nonGetCalls.Load())

	// Restoring writable target re-enables mutations.
	client.UpdateTarget(server.URL, "s3cr3t", false)
	require.False(t, client.ReadOnly())
	err = client.SelectProxy("Proxy", "DIRECT")
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrReadOnlyController)
	require.Equal(t, int32(1), nonGetCalls.Load())
}
