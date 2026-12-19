package service

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	domainrules "github.com/AimAI-Labs/mihosh/internal/domain/rules"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
)

// TraceRequest specifies inputs for a full-path routing X-ray trace.
type TraceRequest struct {
	Target     string
	RecordType string
	Port       string
	Process    string
	Probe      bool
	Timeout    int
}

// TraceHop describes one node or policy group hop along the selected outbound chain.
type TraceHop struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Now      string `json:"now,omitempty"`
	Fixed    string `json:"fixed,omitempty"`
	Dialer   string `json:"dialer,omitempty"`
	UDP      bool   `json:"udp,omitempty"`
	Delay    int    `json:"delay,omitempty"`
	DelayErr string `json:"delay_err,omitempty"`
}

// TraceLatencySummary summarizes recorded delay samples for the leaf proxy node.
type TraceLatencySummary struct {
	Latest   int    `json:"latest,omitempty"`
	Min      int    `json:"min,omitempty"`
	Avg      int    `json:"avg,omitempty"`
	Max      int    `json:"max,omitempty"`
	Samples  int    `json:"samples"`
	Timeouts int    `json:"timeouts"`
	LastErr  string `json:"last_err,omitempty"`
}

// TraceProbeResult records an optional active proxied HTTP/TLS probe and exit IP lookup.
type TraceProbeResult struct {
	URL        string `json:"url"`
	StatusCode int    `json:"status_code,omitempty"`
	TLSVersion string `json:"tls_version,omitempty"`
	DurationMs int64  `json:"duration_ms,omitempty"`
	ExitIP     string `json:"exit_ip,omitempty"`
	Country    string `json:"country,omitempty"`
	City       string `json:"city,omitempty"`
	Org        string `json:"org,omitempty"`
	Err        string `json:"err,omitempty"`
}

// TraceReport aggregates DNS, rule match, recursive policy chain, dialer-proxy hops,
// recorded latency stats, and optional active probe details for a target.
type TraceReport struct {
	Target      string                  `json:"target"`
	Host        string                  `json:"host,omitempty"`
	IP          string                  `json:"ip,omitempty"`
	Port        string                  `json:"port,omitempty"`
	Process     string                  `json:"process,omitempty"`
	DNS         *model.DNSQueryResponse `json:"dns,omitempty"`
	DNSErr      string                  `json:"dns_err,omitempty"`
	Match       domainrules.MatchResult `json:"match"`
	RulesErr    string                  `json:"rules_err,omitempty"`
	Chain       []TraceHop              `json:"chain,omitempty"`
	DialerChain []string                `json:"dialer_chain,omitempty"`
	LeafNode    string                  `json:"leaf_node,omitempty"`
	LeafLatency *TraceLatencySummary    `json:"leaf_latency,omitempty"`
	Cyclic      bool                    `json:"cyclic,omitempty"`
	Probe       *TraceProbeResult       `json:"probe,omitempty"`
}

// TraceRoute executes a read-only routing trace (DNS -> rules -> policy/dialer chain -> latency history).
// Active external HTTP probing only executes when req.Probe is true.
func TraceRoute(ctx context.Context, client *Client, proxyURL string, chains []profile.ProxyChain, req TraceRequest) (*TraceReport, error) {
	if client == nil {
		return nil, errors.New("controller client is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rawTarget := strings.TrimSpace(req.Target)
	if rawTarget == "" {
		return nil, errors.New("trace target is required")
	}

	probeURL, input := parseTraceInput(rawTarget)
	if p := strings.TrimSpace(req.Port); p != "" {
		input.Port = p
	}
	if proc := strings.TrimSpace(req.Process); proc != "" {
		input.Process = proc
	}
	qtype := strings.ToUpper(strings.TrimSpace(req.RecordType))
	if qtype == "" {
		qtype = "A"
	}

	report := &TraceReport{
		Target:  rawTarget,
		Host:    input.Host,
		IP:      input.IP,
		Port:    input.Port,
		Process: input.Process,
	}

	// 1. Query Mihomo DNS when a hostname is present.
	if input.Host != "" {
		dnsResp, err := client.QueryDNS(input.Host, qtype)
		if err != nil {
			report.DNSErr = err.Error()
		} else {
			report.DNS = dnsResp
			if input.IP == "" {
				for _, ans := range dnsResp.Answer {
					if addr, err := netip.ParseAddr(strings.TrimSpace(ans.Data)); err == nil {
						input.IP = addr.String()
						report.IP = input.IP
						break
					}
				}
			}
		}
	}

	// 2. Fetch runtime rules and evaluate sequentially (keeping SkippedDynamic intact).
	rulesResp, rulesErr := client.GetRules()
	if rulesErr != nil {
		report.RulesErr = rulesErr.Error()
	} else if rulesResp != nil {
		report.Match = domainrules.MatchRules(rulesResp.Rules, nil, input)
	}

	// 3. Fetch proxies and resolve recursive policy chain + configured dialer-proxy chain.
	proxies, proxyErr := client.GetProxiesContext(ctx)
	if proxyErr == nil && len(proxies) > 0 {
		dialers := buildDialerLookup(chains)
		root := ""
		if report.Match.Matched {
			root = report.Match.Rule.Proxy
		} else if _, ok := proxies["GLOBAL"]; ok {
			root = "GLOBAL"
		}
		if root != "" {
			report.Chain, report.DialerChain, report.LeafNode, report.Cyclic = resolveTraceChain(proxies, dialers, root)
			if leaf, ok := proxies[report.LeafNode]; ok {
				report.LeafLatency = summarizeProxyLatency(leaf.History)
			}
		}
	}

	// 4. Privacy gate: perform active proxied HTTP/TLS probe ONLY when explicitly requested.
	if req.Probe {
		targetURL := probeURL
		if targetURL == "" {
			if input.Host != "" {
				scheme := "https"
				if input.Port == "80" {
					scheme = "http"
				}
				hostPort := input.Host
				if input.Port != "" && input.Port != "443" && input.Port != "80" {
					hostPort = net.JoinHostPort(input.Host, input.Port)
				}
				targetURL = scheme + "://" + hostPort
			} else if input.IP != "" {
				scheme := "https"
				if input.Port == "80" {
					scheme = "http"
				}
				hostPort := input.IP
				if input.Port != "" {
					hostPort = net.JoinHostPort(input.IP, input.Port)
				} else if addr, err := netip.ParseAddr(input.IP); err == nil && addr.Is6() {
					hostPort = "[" + addr.String() + "]"
				}
				targetURL = scheme + "://" + hostPort
			}
		}
		report.Probe = runActiveTraceProbe(ctx, client, proxyURL, targetURL, req.Timeout)
	}

	return report, nil
}

func parseTraceInput(raw string) (probeURL string, input domainrules.MatchInput) {
	if strings.Contains(raw, "://") {
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			probeURL = raw
			hostPort := u.Hostname()
			if u.Port() != "" {
				hostPort = net.JoinHostPort(u.Hostname(), u.Port())
			}
			input = domainrules.ParseMatchTarget(hostPort)
			if input.Port == "" {
				switch strings.ToLower(u.Scheme) {
				case "https":
					input.Port = "443"
				case "http":
					input.Port = "80"
				}
			}
			return probeURL, input
		}
	}
	return "", domainrules.ParseMatchTarget(raw)
}

func buildDialerLookup(chains []profile.ProxyChain) map[string]string {
	dialers := make(map[string]string)
	for _, chain := range chains {
		if !chain.Enabled || len(chain.Nodes) < 2 {
			continue
		}
		for i := 1; i < len(chain.Nodes); i++ {
			if chain.Nodes[i] != "" && chain.Nodes[i-1] != "" {
				dialers[chain.Nodes[i]] = chain.Nodes[i-1]
			}
		}
	}
	return dialers
}

func resolveTraceChain(proxies map[string]model.Proxy, dialers map[string]string, root string) (hops []TraceHop, dialerChain []string, leaf string, cyclic bool) {
	visited := make(map[string]struct{})
	current := root
	for current != "" {
		if _, seen := visited[current]; seen {
			cyclic = true
			break
		}
		visited[current] = struct{}{}
		p, ok := proxies[current]
		if !ok {
			hops = append(hops, TraceHop{Name: current, Type: "Unknown"})
			leaf = current
			break
		}
		hop := TraceHop{
			Name:   current,
			Type:   p.Type,
			Now:    p.Now,
			Fixed:  p.Fixed,
			Dialer: dialers[current],
			UDP:    p.UDP,
		}
		if len(p.History) > 0 {
			last := p.History[len(p.History)-1]
			hop.Delay = last.Delay
			hop.DelayErr = last.Error
		}
		hops = append(hops, hop)
		leaf = current
		if p.Now == "" {
			break
		}
		current = p.Now
	}

	if leaf != "" && dialers[leaf] != "" {
		seenDialer := map[string]struct{}{leaf: {}}
		dialerChain = []string{leaf}
		for cur := dialers[leaf]; cur != ""; cur = dialers[cur] {
			if _, seen := seenDialer[cur]; seen {
				cyclic = true
				break
			}
			seenDialer[cur] = struct{}{}
			dialerChain = append([]string{cur}, dialerChain...)
		}
	}
	return hops, dialerChain, leaf, cyclic
}

func summarizeProxyLatency(history []model.Delay) *TraceLatencySummary {
	if len(history) == 0 {
		return nil
	}
	sum := 0
	summary := &TraceLatencySummary{}
	for _, entry := range history {
		if entry.Error != "" || entry.Delay <= 0 {
			summary.Timeouts++
			summary.LastErr = entry.Error
			continue
		}
		summary.Latest = entry.Delay
		summary.LastErr = ""
		if summary.Samples == 0 || entry.Delay < summary.Min {
			summary.Min = entry.Delay
		}
		if entry.Delay > summary.Max {
			summary.Max = entry.Delay
		}
		sum += entry.Delay
		summary.Samples++
	}
	if summary.Samples > 0 {
		summary.Avg = sum / summary.Samples
	}
	return summary
}

func runActiveTraceProbe(ctx context.Context, client *Client, proxyURL, targetURL string, timeoutMs int) *TraceProbeResult {
	res := &TraceProbeResult{URL: targetURL}
	if targetURL == "" {
		res.Err = "no HTTP probe URL derivable from target"
		return res
	}
	timeout := 5 * time.Second
	if timeoutMs > 0 {
		timeout = time.Duration(timeoutMs) * time.Millisecond
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	httpClient, err := client.NewHTTPClientWithProxy(proxyURL)
	if err != nil {
		res.Err = err.Error()
		return res
	}
	httpClient.Timeout = timeout
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	defer httpClient.CloseIdleConnections()

	req, err := http.NewRequestWithContext(probeCtx, http.MethodHead, targetURL, nil)
	if err != nil {
		res.Err = err.Error()
		return res
	}
	start := time.Now()
	resp, err := httpClient.Do(req)
	res.DurationMs = time.Since(start).Milliseconds()
	if err != nil {
		res.Err = err.Error()
		return res
	}
	_ = resp.Body.Close()
	res.StatusCode = resp.StatusCode
	if resp.TLS != nil {
		res.TLSVersion = tlsVersionLabel(resp.TLS.Version)
	}

	if ipInfo, err := FetchCurrentIPInfo(probeCtx, proxyURL); err == nil && ipInfo != nil {
		res.ExitIP = ipInfo.IP
		res.Country = ipInfo.Country
		res.City = ipInfo.City
		res.Org = ipInfo.Org
	}
	return res
}

func tlsVersionLabel(v uint16) string {
	switch v {
	case tls.VersionTLS13:
		return "TLS 1.3"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS11:
		return "TLS 1.1"
	case tls.VersionTLS10:
		return "TLS 1.0"
	default:
		return ""
	}
}
