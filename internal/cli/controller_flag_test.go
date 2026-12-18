package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/stretchr/testify/require"
)

func TestCLIControllerFlagTargetsSavedControllerAndEnforcesAccess(t *testing.T) {
	i18n.Init()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	t.Cleanup(func() {
		controllerFlag = ""
		rootCmd.SetArgs(nil)
	})

	var modePatches atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer remote-sec" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/configs":
			_, _ = w.Write([]byte(`{"mode":"rule","mixed-port":7890}`))
		case r.Method == http.MethodGet && r.URL.Path == "/connections":
			_, _ = w.Write([]byte(`{"connections":[{"id":"c1","uploadSpeed":10,"downloadSpeed":20}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/memory":
			_, _ = w.Write([]byte(`{"inuse":2048,"oslimit":4096}`))
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			_, _ = w.Write([]byte(`{"proxies":{"Proxy":{"name":"Proxy","type":"Selector","all":["DIRECT"],"now":"DIRECT"}}}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/configs":
			modePatches.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	_, err := service.SaveControllerEntry("", service.SavedController{
		Name:    "nas-ro",
		Address: srv.URL,
		Secret:  "remote-sec",
	})
	require.NoError(t, err)
	_, err = service.SaveControllerEntry("", service.SavedController{
		Name:    "router-rw",
		Address: srv.URL,
		Secret:  "remote-sec",
		Access:  string(service.ControllerAccessRuntimeControl),
	})
	require.NoError(t, err)

	// 1. Read-only saved controller succeeds for status, fails for mode mutation.
	stdoutBytes, err := captureOSStdout(t, func() error {
		rootCmd.SetArgs([]string{"-c", "nas-ro", "status", "-o", "json"})
		return rootCmd.Execute()
	})
	require.NoError(t, err)
	var statusPayload map[string]any
	require.NoError(t, json.Unmarshal(stdoutBytes, &statusPayload))
	require.Equal(t, "rule", statusPayload["mode"])
	require.Equal(t, float64(1), statusPayload["active_connections"])

	rootCmd.SetArgs([]string{"--controller", "nas-ro", "mode", "global"})
	err = rootCmd.Execute()
	require.Error(t, err)
	require.Zero(t, modePatches.Load())

	// 2. Runtime-control saved controller permits mode mutation.
	_, err = captureOSStdout(t, func() error {
		rootCmd.SetArgs([]string{"-c", "router-rw", "mode", "global"})
		return rootCmd.Execute()
	})
	require.NoError(t, err)
	require.Equal(t, int32(1), modePatches.Load())

	// 3. Unknown controller alias fails clearly across commands.
	rootCmd.SetArgs([]string{"-c", "does-not-exist", "status"})
	err = rootCmd.Execute()
	require.Error(t, err)
	require.Equal(t, exitCodeParameter, exitCodeForError(err))

	for _, args := range [][]string{
		{"-c", "does-not-exist", "doctor"},
		{"-c", "does-not-exist", "unlock"},
		{"-c", "does-not-exist", "sub", "activate", "any"},
	} {
		rootCmd.SetArgs(args)
		err = rootCmd.Execute()
		require.Error(t, err, "args=%v", args)
		require.Equal(t, exitCodeParameter, exitCodeForError(err), "args=%v", args)
	}

	// 4. resolveCommandEndpoint uses saved controller host and remote mixed-port.
	srvWithPort := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/configs" {
			_, _ = w.Write([]byte(`{"mode":"rule","mixed-port":18080}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srvWithPort.Close()
	_, err = service.SaveControllerEntry("", service.SavedController{
		Name:    "remote-port",
		Address: srvWithPort.URL,
	})
	require.NoError(t, err)
	controllerFlag = "remote-port"
	ep, err := resolveCommandEndpoint(nil, nil)
	require.NoError(t, err)
	require.Equal(t, srvWithPort.URL, ep.ExternalController)
	require.Equal(t, 18080, ep.MixedPort)
}

func captureOSStdout(t *testing.T, fn func() error) ([]byte, error) {
	t.Helper()
	orig := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w
	defer func() { os.Stdout = orig }()

	runErr := fn()
	_ = w.Close()
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	_ = r.Close()
	return buf.Bytes(), runErr
}
