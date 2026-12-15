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
