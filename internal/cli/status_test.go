package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildStatusSnapshotAggregatesConnectionSpeeds(t *testing.T) {
	conns := model.ConnectionsResponse{
		Connections: []model.Connection{
			{UploadSpeed: 100, DownloadSpeed: 200},
			{UploadSpeed: 300, DownloadSpeed: 400},
		},
	}
	mem := model.MemoryResponse{Inuse: 1024, OSLimit: 2048}
	proxies := map[string]model.Proxy{
		"GLOBAL": {Name: "GLOBAL", Now: "Proxy", All: []string{"Proxy"}},
		"Proxy":  {Name: "Proxy", Now: "HK", All: []string{"HK"}},
		"HK":     {Name: "HK"},
	}

	got := buildStatusSnapshot("rule", conns, mem, proxies)

	assert.Equal(t, "rule", got.Mode)
	assert.Equal(t, 2, got.ActiveConnections)
	assert.Equal(t, int64(400), got.UploadSpeed)
	assert.Equal(t, int64(600), got.DownloadSpeed)
	assert.Equal(t, int64(1024), got.MemoryInuse)
	assert.Equal(t, int64(2048), got.MemoryOSLimit)
	require.Len(t, got.SelectedGroups, 2)
	assert.Equal(t, statusSelectedGroup{Name: "GLOBAL", Current: "Proxy", Leaf: "HK"}, got.SelectedGroups[0])
	assert.Equal(t, statusSelectedGroup{Name: "Proxy", Current: "HK", Leaf: "HK"}, got.SelectedGroups[1])
}

func TestResolveSelectedGroupsSkipsMissingGroupsAndAvoidsLoops(t *testing.T) {
	proxies := map[string]model.Proxy{
		"GLOBAL": {Name: "GLOBAL", Now: "Proxy", All: []string{"Proxy"}},
		"Proxy":  {Name: "Proxy", Now: "GLOBAL", All: []string{"GLOBAL"}},
	}

	got := resolveSelectedGroups(proxies)

	require.Len(t, got, 2)
	assert.Equal(t, statusSelectedGroup{Name: "GLOBAL", Current: "Proxy"}, got[0])
	assert.Equal(t, statusSelectedGroup{Name: "Proxy", Current: "GLOBAL"}, got[1])
}

func TestRenderStatusJSON(t *testing.T) {
	snapshot := statusSnapshot{
		Mode:              "global",
		ActiveConnections: 1,
		UploadSpeed:       512,
		DownloadSpeed:     1024,
		MemoryInuse:       2048,
		MemoryOSLimit:     4096,
		SelectedGroups: []statusSelectedGroup{
			{Name: "GLOBAL", Current: "Proxy", Leaf: "HK"},
		},
	}

	var out bytes.Buffer
	err := renderStatus(&out, snapshot, outputFormatJSON)
	require.NoError(t, err)

	var got map[string]interface{}
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	assert.Equal(t, "global", got["mode"])
	assert.Equal(t, float64(1), got["active_connections"])
	assert.Equal(t, float64(512), got["upload_speed"])
	assert.Equal(t, float64(1024), got["download_speed"])
	assert.Equal(t, float64(2048), got["memory_inuse"])
	assert.Equal(t, float64(4096), got["memory_oslimit"])
	assert.Contains(t, out.String(), `"selected_groups"`)
	assert.Contains(t, out.String(), `"leaf": "HK"`)
}

func TestRenderStatusPlainAndTable(t *testing.T) {
	snapshot := statusSnapshot{
		Mode:              "direct",
		ActiveConnections: 3,
		UploadSpeed:       1024,
		DownloadSpeed:     2048,
		MemoryInuse:       4096,
		MemoryOSLimit:     8192,
		SelectedGroups: []statusSelectedGroup{
			{Name: "GLOBAL", Current: "Proxy", Leaf: "HK"},
		},
	}

	i18n.Init()

	for _, tt := range []struct {
		name     string
		format   outputFormat
		contains []string
	}{
		{
			name:   "plain",
			format: outputFormatPlain,
			contains: []string{
				i18n.T("cli.status.label_mode") + ": direct",
				i18n.T("cli.status.label_active_conns") + ": 3",
				i18n.T("cli.status.label_upload_speed") + ": 1.0 KB/s",
				i18n.T("cli.status.label_download_speed") + ": 2.0 KB/s",
				i18n.T("cli.status.label_memory") + ": 4.0 KB / 8.0 KB",
				"GLOBAL: Proxy -> HK",
			},
		},
		{
			name:   "table",
			format: outputFormatTable,
			contains: []string{
				"KEY",
				"MODE",
				"ACTIVE_CONNECTIONS",
				"UPLOAD_SPEED",
				"1.0 KB/s",
				"GLOBAL",
				"Proxy -> HK",
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			err := renderStatus(&out, snapshot, tt.format)
			require.NoError(t, err)
			output := out.String()
			for _, want := range tt.contains {
				assert.True(t, strings.Contains(output, want), "expected %q in %q", want, output)
			}
		})
	}
}

func TestRenderStatusWidgetsAndCompact(t *testing.T) {
	i18n.Init()
	snap := buildStatusSnapshot(
		"rule",
		model.ConnectionsResponse{Connections: []model.Connection{{UploadSpeed: 512, DownloadSpeed: 2048}}},
		model.MemoryResponse{Inuse: 4096, OSLimit: 8192},
		map[string]model.Proxy{
			"Proxy": {Name: "Proxy", Now: "HK-01", All: []string{"HK-01"}},
			"HK-01": {Name: "HK-01", History: []model.Delay{{Delay: 0}, {Delay: 42}}},
		},
	)
	require.Equal(t, "HK-01", snap.ActiveNode)
	require.Equal(t, 42, snap.ActiveDelay)

	var out bytes.Buffer
	require.NoError(t, renderStatusWidget(&out, snap, statusWidgetTmux, false))
	require.Contains(t, out.String(), "#[fg=cyan]Rule#[default] · HK-01 42ms")
	require.Contains(t, out.String(), "↑512 B/s ↓2.0 KB/s")

	out.Reset()
	require.NoError(t, renderStatusWidget(&out, snap, statusWidgetTmux, true))
	require.Equal(t, "#[fg=cyan]Rule#[default] · HK-01 42ms\n", out.String())

	out.Reset()
	require.NoError(t, renderStatusWidget(&out, snap, statusWidgetStarship, false))
	require.Equal(t, "Rule·HK-01(42ms) ↓2.0 KB/s\n", out.String())

	out.Reset()
	require.NoError(t, renderStatusWidget(&out, snap, statusWidgetStarship, true))
	require.Equal(t, "Rule·HK-01(42ms)\n", out.String())

	out.Reset()
	require.NoError(t, renderStatusWidget(&out, snap, statusWidgetWaybar, false))
	var waybar map[string]string
	require.NoError(t, json.Unmarshal(out.Bytes(), &waybar))
	require.Equal(t, "rule", waybar["class"])
	require.Equal(t, "rule", waybar["alt"])
	require.Contains(t, waybar["text"], "Rule · HK-01 42ms")
	require.Contains(t, waybar["tooltip"], "Connections: 1")

	_, err := parseStatusWidgetFormat("invalid")
	require.Error(t, err)
}

func TestCLIStatusWidgetCacheTTL(t *testing.T) {
	i18n.Init()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	t.Cleanup(func() {
		statusFormat = ""
		statusCompact = false
		statusCacheTTL = 0
		rootCmd.SetOut(nil)
		rootCmd.SetArgs(nil)
	})

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/configs":
			_, _ = w.Write([]byte(`{"mode":"rule"}`))
		case "/connections":
			_, _ = w.Write([]byte(`{"connections":[{"id":"c1","uploadSpeed":100,"downloadSpeed":200}]}`))
		case "/memory":
			_, _ = w.Write([]byte(`{"inuse":1024,"oslimit":2048}`))
		case "/proxies":
			_, _ = w.Write([]byte(`{"proxies":{"Proxy":{"name":"Proxy","type":"Selector","all":["SG-1"],"now":"SG-1"},"SG-1":{"name":"SG-1","history":[{"delay":33}]}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := config.DefaultConfig
	cfg.Core.Mode = "external"
	cfg.Core.ExternalController = srv.URL
	require.NoError(t, config.Save(&cfg))

	var out bytes.Buffer
	rootCmd.SetOut(&out)

	// First run populates cache (4 endpoints).
	rootCmd.SetArgs([]string{"status", "--format", "starship", "--compact", "--cache-ttl", "5s"})
	require.NoError(t, rootCmd.Execute())
	require.Equal(t, "Rule·SG-1(33ms)\n", out.String())
	require.Equal(t, int32(4), calls.Load())

	// Second run within TTL hits cache without network requests.
	out.Reset()
	rootCmd.SetArgs([]string{"status", "--format", "starship", "--compact", "--cache-ttl", "5s"})
	require.NoError(t, rootCmd.Execute())
	require.Equal(t, "Rule·SG-1(33ms)\n", out.String())
	require.Equal(t, int32(4), calls.Load())

	// Expired cache key triggers fresh fetch.
	now := time.Now()
	_, ok := readStatusCache(statusCacheKey("", srv.URL), 10*time.Millisecond, now.Add(time.Second))
	require.False(t, ok)
}
