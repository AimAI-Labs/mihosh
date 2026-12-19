package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
)

func TestTraceCommandOutputs(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	defer i18n.SetLanguageOverride("auto")

	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/dns/query":
			_ = json.NewEncoder(w).Encode(model.DNSQueryResponse{
				Status: 0,
				Answer: []model.DNSAnswer{{Name: "api.github.com.", Type: 1, TTL: 120, Data: "140.82.121.6"}},
			})
		case "/rules":
			_ = json.NewEncoder(w).Encode(model.RulesResponse{
				Rules: []model.Rule{
					{Type: "DOMAIN-SUFFIX", Payload: "github.com", Proxy: "Proxy"},
				},
			})
		case "/proxies":
			_ = json.NewEncoder(w).Encode(model.ProxiesResponse{
				Proxies: map[string]model.Proxy{
					"Proxy": {Name: "Proxy", Type: "Selector", Now: "SG-01", All: []string{"SG-01"}},
					"SG-01": {Name: "SG-01", Type: "VLESS", History: []model.Delay{{Delay: 48}}},
				},
			})
		}
	}))
	defer ctrl.Close()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	if err := config.Save(&config.Config{
		Core:    config.CoreConfig{Mode: "external", ExternalController: ctrl.URL},
		TestURL: "http://www.gstatic.com/generate_204",
		Timeout: 2000,
	}); err != nil {
		t.Fatalf("save config: %v", err)
	}

	// JSON output
	cmd := newTraceCommand()
	var jsonBuf bytes.Buffer
	cmd.SetOut(&jsonBuf)
	cmd.SetArgs([]string{"-o", "json", "api.github.com"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("trace json failed: %v", err)
	}
	var report service.TraceReport
	if err := json.Unmarshal(jsonBuf.Bytes(), &report); err != nil {
		t.Fatalf("invalid json %q: %v", jsonBuf.String(), err)
	}
	if !report.Match.Matched || report.LeafNode != "SG-01" {
		t.Fatalf("unexpected trace report: %+v", report)
	}

	// Plain & table output
	for _, format := range []string{"plain", "table"} {
		c := newTraceCommand()
		var buf bytes.Buffer
		c.SetOut(&buf)
		c.SetArgs([]string{"-o", format, "api.github.com"})
		if err := c.Execute(); err != nil {
			t.Fatalf("trace %s failed: %v", format, err)
		}
		if !strings.Contains(buf.String(), "SG-01") || !strings.Contains(buf.String(), "github.com") {
			t.Fatalf("unexpected %s output: %q", format, buf.String())
		}
	}

	// Empty target rejected
	bad := newTraceCommand()
	bad.SetArgs([]string{"   "})
	if err := bad.Execute(); err == nil {
		t.Fatal("expected error for blank target")
	}
}
