package service

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDoctorSeparatesControllerAuthenticationAndHTTPProxyFailure(t *testing.T) {
	i18n.Init()
	const secret = "sensitive-fixture"
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer "+secret, r.Header.Get("Authorization"))
		http.Error(w, "https://sub.example/"+secret, http.StatusUnauthorized)
	}))
	defer controller.Close()
	var requests atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "http://probe.example/health", r.URL.String())
		http.Error(w, secret, http.StatusBadGateway)
	}))
	defer proxy.Close()

	endpoint := config.MihomoEndpoint{ExternalController: controller.URL, Secret: secret}
	checks := runDoctorChecks(t.Context(), nil, endpoint, proxy.URL)
	byName := make(map[string]DoctorCheck, len(checks))
	for _, check := range checks {
		byName[check.Name] = check
		assert.NotContains(t, fmt.Sprint(check), secret)
	}
	assert.Equal(t, DoctorStatusOK, byName["proxy"].Status)
	assert.Equal(t, i18n.T("doctor.auth_failed"), byName["mihomo_api"].Message)
	assert.Equal(t, i18n.T("doctor.auth_failed"), byName["websocket"].Message)
	assert.Zero(t, requests.Load())

	egress := checkDoctorEgress(t.Context(), proxy.URL, "http://probe.example/health")
	assert.Equal(t, int32(1), requests.Load())
	assert.Equal(t, DoctorStatusFail, egress.Status)
	assert.Equal(t, i18n.Tf("doctor.http_status", http.StatusBadGateway), egress.Message)
	assert.NotContains(t, fmt.Sprint(egress), secret)

	controller.Close()
	apiCheck := checkMihomoReachable(t.Context(), nil, endpoint)
	assert.Equal(t, DoctorStatusFail, apiCheck.Status)
	assert.Equal(t, i18n.T("doctor.api_unreachable"), apiCheck.Message)
}

func TestDoctorSummaryFailsWhenAnyCheckFails(t *testing.T) {
	results := []DoctorCheck{
		{Name: "external_controller", Status: DoctorStatusOK, Message: "valid"},
		{Name: "mihomo", Status: DoctorStatusFail, Message: "connection refused"},
		{Name: "secret", Status: DoctorStatusWarn, Message: "not configured"},
	}

	summary := buildDoctorSummary(results)

	assert.Equal(t, DoctorStatusFail, summary.Status)
	assert.False(t, summary.Healthy)
	assert.Equal(t, 1, summary.Failed)
	assert.Equal(t, 1, summary.Warnings)
}

func TestDoctorSummaryWarnsWhenOnlyWarningsExist(t *testing.T) {
	results := []DoctorCheck{
		{Name: "external_controller", Status: DoctorStatusOK, Message: "valid"},
		{Name: "secret", Status: DoctorStatusWarn, Message: "not configured"},
	}

	summary := buildDoctorSummary(results)

	assert.Equal(t, DoctorStatusWarn, summary.Status)
	assert.True(t, summary.Healthy)
	assert.Equal(t, 0, summary.Failed)
	assert.Equal(t, 1, summary.Warnings)
}

func TestValidateDoctorHTTPURL(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		wantErr bool
	}{
		{name: "valid http", raw: "http://127.0.0.1:9090"},
		{name: "valid https", raw: "https://example.com"},
		{name: "missing scheme", raw: "127.0.0.1:9090", wantErr: true},
		{name: "unsupported scheme", raw: "socks5://127.0.0.1:7890", wantErr: true},
		{name: "missing host", raw: "http://", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateDoctorHTTPURL(tt.raw)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestDoctorWebSocketNormalizesWildcardAndUsesAuthorization(t *testing.T) {
	const secret = "fixture"
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil || host != "127.0.0.1" {
			t.Errorf("websocket controller host = %q, want 127.0.0.1", r.Host)
		}
		if r.URL.Path != "/traffic" || r.URL.RawQuery != "" {
			t.Error("doctor must probe the traffic stream without query parameters")
		}
		if r.Header.Get("Authorization") != "Bearer "+secret {
			t.Error("missing bearer authorization")
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		_ = conn.Close()
	}))
	defer server.Close()

	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	require.NoError(t, err)
	for _, host := range []string{"0.0.0.0", "::", ""} {
		addr := net.JoinHostPort(host, port)
		for _, raw := range []string{addr, "http://" + addr} {
			result := checkWebSocketAvailable(t.Context(), config.MihomoEndpoint{ExternalController: raw, Secret: secret})
			require.Equal(t, DoctorStatusOK, result.Status, result.Message)
		}
	}
}
