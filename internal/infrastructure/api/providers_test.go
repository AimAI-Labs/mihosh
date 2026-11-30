package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/stretchr/testify/require"
)

func TestProviderEndpoints(t *testing.T) {
	var mode atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/providers/proxies":
			_, _ = io.WriteString(w, `{"providers":{"HTTP group":{"vehicleType":"HTTP","proxies":[{},{}],"updatedAt":"2026-01-01T12:00:00Z"},"Cache":{"vehicleType":"File","proxies":[]}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/providers/rules":
			switch mode.Load() {
			case 2:
				http.NotFound(w, r)
			case 1:
				_, _ = io.WriteString(w, `{"providers":{}}`)
			default:
				_, _ = io.WriteString(w, `{"providers":{"Rules":{"vehicleType":"HTTP","ruleCount":9}}}`)
			}
		case r.Method == http.MethodPut && r.URL.EscapedPath() == "/providers/rules/team%2Fwork":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/providers/proxies/HTTP%20group/healthcheck":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	client := NewClient(config.MihomoEndpoint{ExternalController: server.URL}, 2000)

	proxies, err := client.GetProviders(model.ProxyProvider)
	require.NoError(t, err)
	require.Len(t, proxies, 2)
	require.Equal(t, "File", proxies[0].Vehicle)
	require.True(t, proxies[0].Refreshable())
	require.True(t, proxies[1].Refreshable())
	require.Equal(t, 2, proxies[1].Count)
	require.False(t, proxies[1].UpdatedAt.IsZero())
	rules, err := client.GetProviders(model.RuleProvider)
	require.NoError(t, err)
	require.Len(t, rules, 1)
	require.Equal(t, 9, rules[0].Count)
	require.NoError(t, client.RefreshProvider(model.RuleProvider, "team/work"))
	require.NoError(t, client.CheckProxyProvider("HTTP group"))

	mode.Store(1)
	rules, err = client.GetProviders(model.RuleProvider)
	require.NoError(t, err)
	require.Empty(t, rules)
	mode.Store(2)
	_, err = client.GetProviders(model.RuleProvider)
	require.ErrorIs(t, err, ErrProvidersUnsupported)
}
