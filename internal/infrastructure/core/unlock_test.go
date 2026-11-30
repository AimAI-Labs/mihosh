package core

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/stretchr/testify/require"
)

func TestUnlockListenerAddress(t *testing.T) {
	i, address := unlockListenerAddress(`level=info msg="HTTP[mihosh-1] proxy listening at: 127.0.0.1:31842"`, "mihosh-", 2)
	require.Equal(t, 1, i)
	require.Equal(t, "127.0.0.1:31842", address)
	for _, line := range []string{
		`HTTP[mihosh-1] proxy listening at: 0.0.0.0:31842`,
		`HTTP[mihosh-1] proxy listening at: 127.0.0.1:0`,
		`HTTP[mihosh-2] proxy listening at: 127.0.0.1:31842`,
	} {
		i, _ := unlockListenerAddress(line, "mihosh-", 2)
		require.Equal(t, -1, i)
	}
}

func TestUnlockProxiesUseSelectedNodes(t *testing.T) {
	binary := os.Getenv("MIHOSH_UNLOCK_TEST_BINARY")
	if binary == "" {
		t.Skip("set MIHOSH_UNLOCK_TEST_BINARY to a local Mihomo executable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// The temporary process must ignore overrides from the parent environment.
	t.Setenv("CLASH_CONFIG_STRING", "invalid")
	upstream := func(body string) string {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodConnect || r.Host != "test.invalid:80" {
				t.Errorf("unexpected proxy request: %s %s", r.Method, r.Host)
				http.Error(w, "unexpected request", http.StatusBadRequest)
				return
			}
			conn, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = conn.Close() }()
			_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
			_, _ = rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
			_ = rw.Flush()
			req, err := http.ReadRequest(rw.Reader)
			if err != nil {
				t.Error(err)
				return
			}
			_ = req.Body.Close()
			_, _ = fmt.Fprintf(rw, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(body), body)
			_ = rw.Flush()
		}))
		t.Cleanup(server.Close)
		return strings.TrimPrefix(server.URL, "http://127.0.0.1:")
	}
	localPort, providerPort := upstream("local"), upstream("provider")
	dir := t.TempDir()
	providerFile := "cached.yaml"
	require.NoError(t, os.WriteFile(filepath.Join(dir, providerFile), []byte(fmt.Sprintf(
		"proxies:\n- {name: 'provider B', type: http, server: 127.0.0.1, port: %s}\n- {name: 'provider (A) `', type: http, server: 127.0.0.1, port: %s}\n", localPort, providerPort,
	)), 0600))
	active := map[string]any{
		"proxies": []any{map[string]any{"name": "fixed", "type": "http", "server": "127.0.0.1", "port": localPort}},
		"proxy-providers": map[string]any{"cached": map[string]any{
			"type": "http", "path": providerFile, "url": "https://unused.invalid/private", "interval": 30,
		}},
	}
	proxies, err := StartUnlockProxies(ctx, binary, dir, active, []model.UnlockNode{
		{Name: "fixed"}, {Name: "provider (A) `", Provider: "cached"},
	})
	require.NoError(t, err)
	require.Len(t, proxies, 2)
	var addresses []string
	for i, proxy := range proxies {
		endpoint, err := url.Parse(proxy)
		require.NoError(t, err)
		addresses = append(addresses, endpoint.Host)
		transport := &http.Transport{Proxy: http.ProxyURL(endpoint)}
		defer transport.CloseIdleConnections()
		client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
		resp, err := client.Get("http://test.invalid/probe")
		require.NoError(t, err)
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		require.Equal(t, []string{"local", "provider"}[i], string(body))
	}
	cancel()
	for _, address := range addresses {
		require.Eventually(t, func() bool {
			conn, err := net.DialTimeout("tcp", address, 50*time.Millisecond)
			if err != nil {
				return true
			}
			_ = conn.Close()
			return false
		}, time.Second, 10*time.Millisecond)
	}
}
