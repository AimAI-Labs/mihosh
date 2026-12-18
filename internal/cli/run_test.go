package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCLIRunInjectsEnvSwitchesNodeAndRestores(t *testing.T) {
	i18n.Init()
	var selections []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			_, _ = w.Write([]byte(`{"proxies":{"Proxy":{"name":"Proxy","type":"Selector","now":"HK-01","all":["HK-01","JP-01"]}}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/proxies/Proxy":
			var body struct {
				Name string `json:"name"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			selections = append(selections, body.Name)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	_, err := service.SaveControllerEntry("", service.SavedController{
		Name:    "run-test",
		Address: srv.URL,
		Access:  string(service.ControllerAccessRuntimeControl),
	})
	require.NoError(t, err)
	controllerFlag = "run-test"
	t.Cleanup(func() {
		controllerFlag = ""
		rootCmd.SetArgs(nil)
	})

	var out bytes.Buffer
	cmd := newRunCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--proxy", "http://127.0.0.1:7890", "--group", "Proxy", "--node", "JP-01", "--", "sh", "-c", `printf '%s|%s' "$HTTPS_PROXY" "$NO_PROXY"`})
	require.NoError(t, cmd.Execute())

	assert.Equal(t, "http://127.0.0.1:7890|localhost,127.0.0.1,::1", out.String())
	assert.Equal(t, []string{"JP-01", "HK-01"}, selections)
}

func TestCLIRunUsesControllerProxyAndRestoresNodeOnSIGTERM(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGTERM signal delivery test is Unix-specific")
	}
	i18n.Init()
	var mu sync.Mutex
	var selections []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/configs":
			_, _ = w.Write([]byte(`{"mode":"rule","mixed-port":17890}`))
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			_, _ = w.Write([]byte(`{"proxies":{"Proxy":{"name":"Proxy","type":"Selector","now":"HK-01","all":["HK-01","JP-01"]}}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/proxies/Proxy":
			var body struct {
				Name string `json:"name"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			mu.Lock()
			selections = append(selections, body.Name)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	_, err := service.SaveControllerEntry("", service.SavedController{
		Name:    "run-sig",
		Address: srv.URL,
		Access:  string(service.ControllerAccessRuntimeControl),
	})
	require.NoError(t, err)
	controllerFlag = "run-sig"
	t.Cleanup(func() {
		controllerFlag = ""
		rootCmd.SetArgs(nil)
	})

	// 1. Without --proxy, -c resolves remote MixedPort.
	var out bytes.Buffer
	cmd := newRunCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--", "sh", "-c", `printf '%s' "$HTTPS_PROXY"`})
	require.NoError(t, cmd.Execute())
	require.Equal(t, "http://127.0.0.1:17890", out.String())

	// 2. Sending SIGTERM while child is running forwards signal and restores prevNode.
	cmd = newRunCommand()
	cmd.SetArgs([]string{"--group", "Proxy", "--node", "JP-01", "--", "sh", "-c", "sleep 30"})
	errCh := make(chan error, 1)
	go func() {
		errCh <- cmd.Execute()
	}()
	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(selections) >= 1 && selections[0] == "JP-01"
	}, 3*time.Second, 20*time.Millisecond)

	p, err := os.FindProcess(os.Getpid())
	require.NoError(t, err)
	require.NoError(t, p.Signal(syscall.SIGTERM))

	select {
	case runErr := <-errCh:
		require.Error(t, runErr)
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for run command to exit after SIGTERM")
	}
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, []string{"JP-01", "HK-01"}, selections)
}
