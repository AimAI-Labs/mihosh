package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
)

func TestTraceRouteReadOnlyAndDynamicWarning(t *testing.T) {
	var externalHits atomic.Int32
	extSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		externalHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer extSrv.Close()

	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/dns/query":
			_ = json.NewEncoder(w).Encode(model.DNSQueryResponse{
				Status: 0,
				Answer: []model.DNSAnswer{{Name: "api.example.com.", Type: 1, TTL: 60, Data: "1.1.1.1"}},
			})
		case "/rules":
			_ = json.NewEncoder(w).Encode(model.RulesResponse{
				Rules: []model.Rule{
					{Type: "RULE-SET", Payload: "ads", Proxy: "REJECT"},
					{Type: "IP-CIDR", Payload: "1.1.1.0/24", Proxy: "Auto"},
				},
			})
		case "/proxies":
			_ = json.NewEncoder(w).Encode(model.ProxiesResponse{
				Proxies: map[string]model.Proxy{
					"Auto":  {Name: "Auto", Type: "URLTest", Now: "HK-01", Fixed: "HK-01", All: []string{"HK-01"}},
					"HK-01": {Name: "HK-01", Type: "Shadowsocks", UDP: true, History: []model.Delay{{Delay: 55}, {Delay: 75}}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ctrl.Close()

	client := api.NewClient(config.MihomoEndpoint{ExternalController: ctrl.URL}, 2000)
	chains := []profile.ProxyChain{
		{Group: "Auto", Nodes: []string{"Relay", "HK-01"}, Enabled: true},
	}

	report, err := TraceRoute(context.Background(), client, "", chains, TraceRequest{
		Target: "https://api.example.com/v1/test",
		Probe:  false,
	})
	if err != nil {
		t.Fatalf("TraceRoute failed: %v", err)
	}
	if externalHits.Load() != 0 {
		t.Fatalf("expected zero active external requests when Probe=false, got %d", externalHits.Load())
	}
	if report.Host != "api.example.com" || report.IP != "1.1.1.1" || report.Port != "443" {
		t.Fatalf("unexpected parsed/resolved target: host=%q ip=%q port=%q", report.Host, report.IP, report.Port)
	}
	if !report.Match.Matched || report.Match.Rule.Proxy != "Auto" {
		t.Fatalf("expected IP-CIDR rule matched via DNS IP feed-in, got %+v", report.Match)
	}
	if len(report.Match.SkippedDynamic) != 1 || report.Match.SkippedDynamic[0] != "RULE-SET" {
		t.Fatalf("expected RULE-SET dynamic warning, got %v", report.Match.SkippedDynamic)
	}
	if len(report.Chain) != 2 || report.Chain[0].Fixed != "HK-01" || report.Chain[1].Dialer != "Relay" {
		t.Fatalf("unexpected chain: %+v", report.Chain)
	}
	if len(report.DialerChain) != 2 || report.DialerChain[0] != "Relay" || report.DialerChain[1] != "HK-01" {
		t.Fatalf("unexpected dialer chain: %v", report.DialerChain)
	}
	if report.LeafLatency == nil || report.LeafLatency.Avg != 65 || report.LeafLatency.Latest != 75 {
		t.Fatalf("unexpected latency summary: %+v", report.LeafLatency)
	}
	if report.Probe != nil {
		t.Fatalf("expected nil Probe when Probe=false, got %+v", report.Probe)
	}
}

func TestTraceRouteCycleGuardAndActiveProbe(t *testing.T) {
	extSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer extSrv.Close()

	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/dns/query":
			_ = json.NewEncoder(w).Encode(model.DNSQueryResponse{Status: 0})
		case "/rules":
			_ = json.NewEncoder(w).Encode(model.RulesResponse{
				Rules: []model.Rule{{Type: "MATCH", Proxy: "LoopA"}},
			})
		case "/proxies":
			_ = json.NewEncoder(w).Encode(model.ProxiesResponse{
				Proxies: map[string]model.Proxy{
					"LoopA": {Name: "LoopA", Type: "Selector", Now: "LoopB", All: []string{"LoopB"}},
					"LoopB": {Name: "LoopB", Type: "Selector", Now: "LoopA", All: []string{"LoopA"}},
				},
			})
		}
	}))
	defer ctrl.Close()

	client := api.NewClient(config.MihomoEndpoint{ExternalController: ctrl.URL}, 2000)
	report, err := TraceRoute(context.Background(), client, "", nil, TraceRequest{
		Target:  extSrv.URL,
		Probe:   true,
		Timeout: 2000,
	})
	if err != nil {
		t.Fatalf("TraceRoute probe failed: %v", err)
	}
	if !report.Cyclic {
		t.Fatal("expected cycle guard to trigger on LoopA <-> LoopB")
	}
	if report.Probe == nil || report.Probe.StatusCode != http.StatusNoContent {
		t.Fatalf("expected active HTTP 204 probe result, got %+v", report.Probe)
	}
}
