package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBatch2SelectModeDisconnectAndFastest(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	t.Cleanup(func() { i18n.SetLanguageOverride("auto") })
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())

	var closedAll, closedOne atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			_, _ = w.Write([]byte(`{"proxies":{
				"Proxy":{"name":"Proxy","type":"Selector","all":["Slow","Fast"],"now":"Slow"},
				"Slow":{"name":"Slow","type":"Shadowsocks","history":[{"delay":240}]},
				"Fast":{"name":"Fast","type":"Shadowsocks","history":[{"delay":35}]}
			}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/proxies/Proxy":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPatch && r.URL.Path == "/configs":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/connections":
			_, _ = w.Write([]byte(`{"connections":[
				{"id":"c1","chains":["Proxy","Slow"],"metadata":{"network":"tcp","process":"curl","sourceIP":"127.0.0.1"}},
				{"id":"c2","chains":["DIRECT"],"metadata":{"network":"udp","process":"dns","sourceIP":"10.0.0.2"}}
			]}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/connections":
			closedAll.Add(1)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && r.URL.Path == "/connections/c1":
			closedOne.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := config.DefaultConfig
	cfg.Core.ExternalController = srv.URL
	cfg.AutoDisconnect = "group"
	require.NoError(t, config.Save(&cfg))

	// select --fastest picks Fast (35ms) and closes matching group connection c1
	var out bytes.Buffer
	cmd := newSelectCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--fastest", "Proxy", "-o", "json"})
	require.NoError(t, cmd.Execute())
	var sel map[string]string
	require.NoError(t, json.Unmarshal(out.Bytes(), &sel))
	assert.Equal(t, "Fast", sel["proxy"])
	assert.Equal(t, "35", sel["delay"])
	assert.Equal(t, "1", sel["closed"])
	assert.Equal(t, int32(1), closedOne.Load())

	// --no-disconnect skips closing
	closedOne.Store(0)
	cmd = newSelectCommand()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs([]string{"--no-disconnect", "Proxy", "Fast"})
	require.NoError(t, cmd.Execute())
	assert.Equal(t, int32(0), closedOne.Load())

	// mode with auto_disconnect=all closes all
	cfg.AutoDisconnect = "all"
	require.NoError(t, config.Save(&cfg))
	out.Reset()
	cmd = newModeCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"global", "-o", "json"})
	require.NoError(t, cmd.Execute())
	assert.Equal(t, int32(1), closedAll.Load())
	assert.Contains(t, out.String(), `"closed": "2"`)

	// connections close with --process filter
	closedOne.Store(0)
	out.Reset()
	closeCmd := newConnectionsCloseCommand()
	closeCmd.SetOut(&out)
	closeCmd.SetArgs([]string{"--process", "curl", "-o", "json"})
	require.NoError(t, closeCmd.Execute())
	assert.Equal(t, int32(1), closedOne.Load())
	assert.Contains(t, out.String(), `"closed": 1`)
}

func TestBatch2GroupChainSiteAndDoctor(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	t.Cleanup(func() { i18n.SetLanguageOverride("auto") })
	dir := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", dir)

	// Group prefs
	var out bytes.Buffer
	g := newGroupCommand()
	g.SetOut(&out)
	g.SetArgs([]string{"pin", "Proxy"})
	require.NoError(t, g.Execute())
	g = newGroupCommand()
	g.SetOut(&out)
	g.SetArgs([]string{"hide", "Ads"})
	require.NoError(t, g.Execute())
	g = newGroupCommand()
	g.SetOut(&out)
	g.SetArgs([]string{"test-url", "Proxy", "https://example.com/204"})
	require.NoError(t, g.Execute())
	out.Reset()
	g = newGroupCommand()
	g.SetOut(&out)
	g.SetArgs([]string{"list", "-o", "json"})
	require.NoError(t, g.Execute())
	assert.Contains(t, out.String(), "Proxy")
	assert.Contains(t, out.String(), "Ads")
	assert.Contains(t, out.String(), "https://example.com/204")

	// Site CRUD
	s := newSiteCommand()
	s.SetOut(&bytes.Buffer{})
	s.SetArgs([]string{"add", "MySite", "https://example.com"})
	require.NoError(t, s.Execute())
	out.Reset()
	s = newSiteCommand()
	s.SetOut(&out)
	s.SetArgs([]string{"list", "-o", "json"})
	require.NoError(t, s.Execute())
	assert.Contains(t, out.String(), "MySite")
	s = newSiteCommand()
	s.SetOut(&bytes.Buffer{})
	s.SetArgs([]string{"delete", "MySite"})
	require.NoError(t, s.Execute())
	s = newSiteCommand()
	s.SetOut(&bytes.Buffer{})
	s.SetArgs([]string{"reset"})
	require.NoError(t, s.Execute())

	// Chain list & set/clear via remote active sub
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/configs":
			w.WriteHeader(http.StatusNoContent)
		case "/proxies/Proxy":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	cfg := config.DefaultConfig
	cfg.Core.ExternalController = srv.URL
	require.NoError(t, config.Save(&cfg))
	rawPath := filepath.Join(dir, "chain-sub.yaml")
	require.NoError(t, os.WriteFile(rawPath, []byte("proxies:\n  - name: A\n    type: ss\n  - name: B\n    type: ss\nproxy-groups:\n  - name: Proxy\n    type: select\n    proxies: [A, B]\nrules:\n  - MATCH,Proxy\n"), 0600))
	ps := service.NewProfileService(nil)
	p, err := ps.AddProfile("ChainSub", service.SubSource{Kind: service.SourceLocal, Path: rawPath})
	require.NoError(t, err)
	require.NoError(t, ps.FetchProfile(p.UID))
	require.NoError(t, ps.SetActiveSub(p.UID))

	out.Reset()
	ch := newChainCommand()
	ch.SetOut(&out)
	ch.SetArgs([]string{"list", "-o", "json"})
	require.NoError(t, ch.Execute())
	assert.Contains(t, out.String(), `"chains": []`)

	// Doctor remote check
	coreSvc := service.NewCoreService()
	defer coreSvc.Close()
	rep := coreSvc.DiagnoseEndpoint(t.Context(), &cfg, config.MihomoEndpoint{ExternalController: srv.URL}, true, false)
	require.NotEmpty(t, rep.Checks)
	foundRemoteConfig := false
	for _, c := range rep.Checks {
		if c.Name == "mihomo_config" && c.Target == srv.URL {
			foundRemoteConfig = true
		}
		assert.NotEqual(t, "managed_service", c.Name)
	}
	assert.True(t, foundRemoteConfig)
}

func TestBatch2SelectUnlockNodesValidation(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	t.Cleanup(func() { i18n.SetLanguageOverride("auto") })
	nodes := []struct{ Name string }{{"HK"}, {"JP"}}
	_ = nodes
	got, err := selectUnlockNodes(nil, "all")
	assert.Nil(t, got)
	assert.Error(t, err)
}
