package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const (
	darwinKeyWebProxy          = "webproxy"
	darwinKeySecureWebProxy    = "securewebproxy"
	darwinKeySOCKSProxy        = "socksfirewallproxy"
	darwinKeyProxyBypassDomain = "proxybypassdomains"
)

var defaultDarwinBypassDomains = []string{"localhost", "127.0.0.1", "::1", "*.local"}

type darwinProxyEntry struct {
	Service string `json:"service"`
	Enabled bool   `json:"enabled"`
	Host    string `json:"host,omitempty"`
	Port    int    `json:"port,omitempty"`
}

type darwinBypassEntry struct {
	Service string   `json:"service"`
	Domains []string `json:"domains"`
}

// DarwinNetwork implements system proxy management on macOS via networksetup.
// All snapshots strictly use four fixed canonical keys so core_network.go recovery
// validation always succeeds across restarts even if active interfaces change.
type DarwinNetwork struct {
	mu       sync.Mutex
	services []string
	bypass   []string
	Run      Runner
}

func (n *DarwinNetwork) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if n.Run != nil {
		return n.Run(ctx, name, args...)
	}
	return Run(ctx, name, args...)
}

func (n *DarwinNetwork) listServices(ctx context.Context) ([]string, error) {
	out, err := n.run(ctx, "networksetup", "-listallnetworkservices")
	if err != nil {
		return nil, err
	}
	services := parseDarwinNetworkServices(string(out))
	n.mu.Lock()
	n.services = append([]string(nil), services...)
	n.mu.Unlock()
	return services, nil
}

func (n *DarwinNetwork) cachedServices() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.services...)
}

func (n *DarwinNetwork) targetBypass() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.bypass) > 0 {
		return append([]string(nil), n.bypass...)
	}
	return append([]string(nil), defaultDarwinBypassDomains...)
}

func parseDarwinNetworkServices(output string) []string {
	var out []string
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "An asterisk") || strings.HasPrefix(line, "*") {
			continue
		}
		out = append(out, line)
	}
	sort.Strings(out)
	return out
}

func parseDarwinProxyOutput(service, output string) darwinProxyEntry {
	entry := darwinProxyEntry{Service: service}
	for _, raw := range strings.Split(output, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(raw), ":")
		if !ok {
			continue
		}
		val := strings.TrimSpace(v)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "enabled":
			entry.Enabled = strings.EqualFold(val, "yes")
		case "server":
			entry.Host = val
		case "port":
			if p, err := strconv.Atoi(val); err == nil {
				entry.Port = p
			}
		}
	}
	return entry
}

func parseDarwinBypassOutput(service, output string) darwinBypassEntry {
	entry := darwinBypassEntry{Service: service, Domains: []string{}}
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "There aren't any bypass domains") {
			continue
		}
		entry.Domains = append(entry.Domains, line)
	}
	return entry
}

func marshalSettingJSON(v any) Setting {
	data, _ := json.Marshal(v)
	return Setting{Data: data, Exists: true}
}

// ReadProxy snapshots proxy settings across all active macOS network services
// into the four canonical keys.
func (n *DarwinNetwork) ReadProxy(ctx context.Context) (ProxySettings, error) {
	services, err := n.listServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("macOS networksetup unavailable: %w", err)
	}
	web := make([]darwinProxyEntry, 0, len(services))
	secure := make([]darwinProxyEntry, 0, len(services))
	socks := make([]darwinProxyEntry, 0, len(services))
	bypass := make([]darwinBypassEntry, 0, len(services))

	for _, svc := range services {
		if out, err := n.run(ctx, "networksetup", "-getwebproxy", svc); err != nil {
			return nil, err
		} else {
			web = append(web, parseDarwinProxyOutput(svc, string(out)))
		}
		if out, err := n.run(ctx, "networksetup", "-getsecurewebproxy", svc); err != nil {
			return nil, err
		} else {
			secure = append(secure, parseDarwinProxyOutput(svc, string(out)))
		}
		if out, err := n.run(ctx, "networksetup", "-getsocksfirewallproxy", svc); err != nil {
			return nil, err
		} else {
			socks = append(socks, parseDarwinProxyOutput(svc, string(out)))
		}
		if out, err := n.run(ctx, "networksetup", "-getproxybypassdomains", svc); err != nil {
			return nil, err
		} else {
			bypass = append(bypass, parseDarwinBypassOutput(svc, string(out)))
		}
	}

	return ProxySettings{
		darwinKeyWebProxy:          marshalSettingJSON(web),
		darwinKeySecureWebProxy:    marshalSettingJSON(secure),
		darwinKeySOCKSProxy:        marshalSettingJSON(socks),
		darwinKeyProxyBypassDomain: marshalSettingJSON(bypass),
	}, nil
}

// ProxyTarget returns the target ProxySettings for localhost:port across cached services.
// All four canonical keys are always returned even when no services are cached.
func (n *DarwinNetwork) ProxyTarget(port int) ProxySettings {
	services := n.cachedServices()
	domains := n.targetBypass()
	web := make([]darwinProxyEntry, 0, len(services))
	secure := make([]darwinProxyEntry, 0, len(services))
	socks := make([]darwinProxyEntry, 0, len(services))
	bypass := make([]darwinBypassEntry, 0, len(services))
	for _, svc := range services {
		entry := darwinProxyEntry{Service: svc, Enabled: true, Host: "127.0.0.1", Port: port}
		web = append(web, entry)
		secure = append(secure, entry)
		socks = append(socks, entry)
		bypass = append(bypass, darwinBypassEntry{Service: svc, Domains: domains})
	}
	return ProxySettings{
		darwinKeyWebProxy:          marshalSettingJSON(web),
		darwinKeySecureWebProxy:    marshalSettingJSON(secure),
		darwinKeySOCKSProxy:        marshalSettingJSON(socks),
		darwinKeyProxyBypassDomain: marshalSettingJSON(bypass),
	}
}

// WriteProxy applies any present canonical keys using networksetup.
func (n *DarwinNetwork) WriteProxy(ctx context.Context, settings ProxySettings) error {
	proxySpecs := []struct {
		key      string
		setCmd   string
		stateCmd string
	}{
		{darwinKeyWebProxy, "-setwebproxy", "-setwebproxystate"},
		{darwinKeySecureWebProxy, "-setsecurewebproxy", "-setsecurewebproxystate"},
		{darwinKeySOCKSProxy, "-setsocksfirewallproxy", "-setsocksfirewallproxystate"},
	}
	for _, spec := range proxySpecs {
		s, ok := settings[spec.key]
		if !ok || !s.Exists {
			continue
		}
		var entries []darwinProxyEntry
		if err := json.Unmarshal(s.Data, &entries); err != nil {
			return fmt.Errorf("invalid darwin proxy setting %s: %w", spec.key, err)
		}
		for _, entry := range entries {
			if entry.Host != "" && entry.Port > 0 {
				if _, err := n.run(ctx, "networksetup", spec.setCmd, entry.Service, entry.Host, strconv.Itoa(entry.Port)); err != nil {
					return err
				}
			}
			state := "off"
			if entry.Enabled {
				state = "on"
			}
			if _, err := n.run(ctx, "networksetup", spec.stateCmd, entry.Service, state); err != nil {
				return err
			}
		}
	}
	if s, ok := settings[darwinKeyProxyBypassDomain]; ok && s.Exists {
		var entries []darwinBypassEntry
		if err := json.Unmarshal(s.Data, &entries); err != nil {
			return fmt.Errorf("invalid darwin bypass setting: %w", err)
		}
		for _, entry := range entries {
			args := []string{"-setproxybypassdomains", entry.Service}
			if len(entry.Domains) == 0 {
				args = append(args, "Empty")
			} else {
				args = append(args, entry.Domains...)
			}
			if _, err := n.run(ctx, "networksetup", args...); err != nil {
				return err
			}
		}
	}
	return nil
}

func (*DarwinNetwork) CheckTUN(context.Context, string, TUN) error {
	return errors.New("managed TUN mode currently requires Linux")
}

func (*DarwinNetwork) CaptureTUN(context.Context, TUN) (TUN, error) {
	return TUN{}, errors.New("managed TUN mode currently requires Linux")
}

func (*DarwinNetwork) CleanupTUN(context.Context, TUN) error {
	return errors.New("managed TUN mode currently requires Linux")
}
