package service

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/host"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/gorilla/websocket"
)

const doctorProbeTimeout = 2 * time.Second

const DoctorProbeURL = "https://www.gstatic.com/generate_204"

type DoctorStatus string

const (
	DoctorStatusOK   DoctorStatus = "ok"
	DoctorStatusWarn DoctorStatus = "warn"
	DoctorStatusFail DoctorStatus = "fail"
)

type DoctorCheck struct {
	Name    string       `json:"name"`
	Status  DoctorStatus `json:"status"`
	Message string       `json:"message"`
	Target  string       `json:"target,omitempty"`
	Hint    string       `json:"hint,omitempty"`
}

type DoctorReport struct {
	Status   DoctorStatus  `json:"status"`
	Healthy  bool          `json:"healthy"`
	Failed   int           `json:"failed"`
	Warnings int           `json:"warnings"`
	Checks   []DoctorCheck `json:"checks"`
}

func RunDoctorChecks(ctx context.Context, cfg *config.Config, endpoint config.MihomoEndpoint) DoctorReport {
	return buildDoctorSummary(runDoctorChecks(ctx, cfg, endpoint, EndpointProxyURL(endpoint)))
}

func runDoctorChecks(ctx context.Context, cfg *config.Config, endpoint config.MihomoEndpoint, proxyURL string) []DoctorCheck {
	checks := []DoctorCheck{
		checkMihoshConfig(),
		checkMihomoConfig(),
		checkExternalController(endpoint.ExternalController),
		checkSecret(endpoint.Secret),
		checkProxyAddress(ctx, proxyURL),
		checkMihomoReachable(ctx, cfg, endpoint),
		checkWebSocketAvailable(ctx, endpoint),
	}
	return checks
}

func (s *CoreService) Diagnose(ctx context.Context, probe bool) DoctorReport {
	cfg, err := loadCoreConfig()
	if err != nil {
		return buildDoctorSummary([]DoctorCheck{{Name: "mihosh_config", Status: DoctorStatusFail, Message: i18n.T("cli.doctor.err_load_config"), Hint: i18n.T("cli.doctor.hint_config_dir")}})
	}
	endpoint := config.ResolveMihomoTarget(cfg).Endpoint
	return s.DiagnoseEndpoint(ctx, cfg, endpoint, false, probe)
}

// DiagnoseEndpoint runs Mihomo health diagnostics against endpoint.
// When remote is true, local filesystem config and host runtime checks are skipped.
func (s *CoreService) DiagnoseEndpoint(ctx context.Context, cfg *config.Config, endpoint config.MihomoEndpoint, remote, probe bool) DoctorReport {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if cfg == nil {
		defaults := config.DefaultConfig
		cfg = &defaults
	}
	proxyURL := EndpointProxyURL(endpoint)
	var checks []DoctorCheck
	if remote {
		checks = []DoctorCheck{
			checkMihoshConfig(),
			{Name: "mihomo_config", Status: DoctorStatusOK, Message: i18n.T("doctor.remote_config"), Target: endpoint.ExternalController},
			checkExternalController(endpoint.ExternalController),
			checkSecret(endpoint.Secret),
			checkProxyAddress(ctx, proxyURL),
			checkMihomoReachable(ctx, cfg, endpoint),
			checkWebSocketAvailable(ctx, endpoint),
		}
	} else {
		checks = runDoctorChecks(ctx, cfg, endpoint, proxyURL)
		checks = append(checks, s.checkDoctorRuntime(ctx, cfg, endpoint)...)
	}
	if probe {
		checks = append(checks, checkDoctorEgress(ctx, proxyURL, DoctorProbeURL))
	}
	return buildDoctorSummary(checks)
}

func (s *CoreService) checkDoctorRuntime(ctx context.Context, cfg *config.Config, endpoint config.MihomoEndpoint) []DoctorCheck {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	checks := make([]DoctorCheck, 0, 3)
	proxy := DoctorCheck{Name: "system_proxy", Status: DoctorStatusWarn, Hint: i18n.T("doctor.hint.system_proxy")}
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		proxy.Message = i18n.T("doctor.platform_unavailable")
	} else if current, err := s.network.ReadProxy(ctx); err != nil {
		proxy.Message = i18n.T("doctor.desktop_unavailable")
	} else if reflect.DeepEqual(current, s.network.ProxyTarget(endpoint.MixedPort)) {
		proxy.Status, proxy.Message, proxy.Hint = DoctorStatusOK, i18n.T("doctor.on"), ""
	} else if cfg.Core.SystemProxy {
		proxy.Message = i18n.T("doctor.proxy_mismatch")
	} else {
		proxy.Status, proxy.Message = DoctorStatusOK, i18n.T("doctor.proxy_other")
	}
	checks = append(checks, proxy)
	if cfg.Core.Mode != "managed" {
		return checks
	}

	service := DoctorCheck{Name: "managed_service", Status: DoctorStatusWarn, Hint: i18n.T("doctor.hint.managed_service")}
	tun := DoctorCheck{Name: "tun", Status: DoctorStatusWarn, Hint: i18n.T("doctor.hint.tun")}
	root, err := config.GetConfigDir()
	switch {
	case runtime.GOOS != "linux" && runtime.GOOS != "darwin":
		service.Message, tun.Message = i18n.T("doctor.platform_unavailable"), i18n.T("doctor.platform_unavailable")
	case err != nil:
		service.Message, tun.Message = i18n.T("cli.doctor.err_load_config"), i18n.T("cli.doctor.err_load_config")
	default:
		s.mu.Lock()
		manager := s.serviceManager(root)
		s.mu.Unlock()
		state, err := manager.Status(ctx)
		switch {
		case err != nil:
			service.Message = i18n.T("doctor.systemd_unavailable")
		case state.Running:
			service.Status, service.Message, service.Hint = DoctorStatusOK, i18n.T("doctor.on"), ""
		case cfg.Core.Runtime == "service":
			service.Status, service.Message = DoctorStatusFail, i18n.T("doctor.service_stopped")
		default:
			service.Status, service.Message, service.Hint = DoctorStatusOK, i18n.T("doctor.session_mode"), ""
		}
		if runtime.GOOS != "linux" {
			tun.Message = i18n.T("doctor.platform_unavailable")
		} else {
			switch _, err := s.network.CaptureTUN(ctx, host.TUNIdentity(root)); {
			case err == nil:
				tun.Status, tun.Message, tun.Hint = DoctorStatusOK, i18n.T("doctor.on"), ""
			case cfg.Core.TUN:
				tun.Message = i18n.T("doctor.tun_missing")
			default:
				tun.Status, tun.Message, tun.Hint = DoctorStatusOK, i18n.T("doctor.off"), ""
			}
		}
	}
	return append(checks, service, tun)
}

func checkDoctorEgress(ctx context.Context, proxyURL, target string) DoctorCheck {
	check := DoctorCheck{Name: "proxy_http", Status: DoctorStatusFail, Message: i18n.T("doctor.egress_failed"), Hint: i18n.T("doctor.hint.proxy_http")}
	proxy, err := NormalizeProxyURL(proxyURL)
	if err != nil {
		return check
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxy)
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return check
	}
	resp, err := client.Do(req)
	if err != nil {
		return check
	}
	defer func() { _ = resp.Body.Close() }()
	check.Message = i18n.Tf("doctor.http_status", resp.StatusCode)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		check.Status, check.Hint = DoctorStatusOK, ""
	}
	return check
}

func checkMihoshConfig() DoctorCheck {
	dir, err := config.GetConfigDir()
	if err != nil {
		return DoctorCheck{Name: "mihosh_config", Status: DoctorStatusFail, Message: i18n.T("cli.doctor.err_load_config"), Target: "-", Hint: i18n.T("cli.doctor.hint_config_dir")}
	}
	path := filepath.Join(dir, "config.yaml")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return DoctorCheck{Name: "mihosh_config", Status: DoctorStatusWarn, Message: i18n.T("doctor.config_missing"), Target: path, Hint: i18n.T("cli.doctor.hint_config_missing")}
	}
	return DoctorCheck{Name: "mihosh_config", Status: DoctorStatusOK, Message: i18n.T("doctor.config_found"), Target: path}
}

func checkMihomoConfig() DoctorCheck {
	path, err := config.GetMihomoConfigPath()
	if errors.Is(err, config.ErrExternalConfig) {
		return DoctorCheck{Name: "mihomo_config", Status: DoctorStatusOK, Message: i18n.T("doctor.remote_config")}
	}
	if err != nil {
		return DoctorCheck{Name: "mihomo_config", Status: DoctorStatusWarn, Message: i18n.T("doctor.config_missing"), Target: "-", Hint: i18n.T("cli.doctor.hint_mihomo_config")}
	}
	return DoctorCheck{Name: "mihomo_config", Status: DoctorStatusOK, Message: i18n.T("doctor.config_discovered"), Target: path}
}

// checkExternalController 校验 external-controller 地址（原值，可能无 scheme）。
func checkExternalController(raw string) DoctorCheck {
	normalized := api.ControllerHTTPURL(raw)
	if err := validateDoctorHTTPURL(normalized); err != nil {
		return DoctorCheck{Name: "external_controller", Status: DoctorStatusFail, Message: i18n.T("doctor.invalid_controller"), Hint: i18n.T("cli.doctor.hint_controller")}
	}
	return DoctorCheck{Name: "external_controller", Status: DoctorStatusOK, Message: i18n.T("doctor.valid"), Target: raw}
}

func checkSecret(secret string) DoctorCheck {
	if strings.TrimSpace(secret) == "" {
		return DoctorCheck{Name: "secret", Status: DoctorStatusWarn, Message: i18n.T("doctor.secret_unset"), Hint: i18n.T("cli.doctor.hint_secret")}
	}
	return DoctorCheck{Name: "secret", Status: DoctorStatusOK, Message: i18n.T("doctor.secret_set")}
}

func checkProxyAddress(ctx context.Context, raw string) DoctorCheck {
	target := raw
	normalized, err := NormalizeProxyURL(raw)
	if err != nil {
		return DoctorCheck{Name: "proxy", Status: DoctorStatusFail, Message: i18n.T("doctor.invalid_proxy"), Hint: i18n.T("cli.doctor.hint_proxy_invalid")}
	}

	if err := dialDoctorTCP(ctx, normalized.Host); err != nil {
		return DoctorCheck{Name: "proxy", Status: DoctorStatusFail, Message: i18n.T("doctor.proxy_unreachable"), Target: target, Hint: i18n.T("cli.doctor.hint_proxy_unreachable")}
	}
	return DoctorCheck{Name: "proxy", Status: DoctorStatusOK, Message: i18n.T("doctor.reachable"), Target: target}
}

func checkMihomoReachable(ctx context.Context, cfg *config.Config, endpoint config.MihomoEndpoint) DoctorCheck {
	timeout := config.DefaultConfig.Timeout
	if cfg != nil && cfg.Timeout > 0 {
		timeout = cfg.Timeout
	}
	client := api.NewClient(endpoint, timeout)
	if _, err := client.GetConfigsContext(ctx); err != nil {
		result := DoctorCheck{Name: "mihomo_api", Status: DoctorStatusFail, Message: i18n.T("doctor.api_unreachable"), Target: endpoint.ExternalController, Hint: i18n.T("cli.doctor.hint_api_unreachable")}
		var apiErr *api.APIError
		if errors.As(err, &apiErr) {
			result.Message = i18n.Tf("doctor.http_status", apiErr.StatusCode)
			if apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden {
				result.Message, result.Hint = i18n.T("doctor.auth_failed"), i18n.T("doctor.hint.auth")
			}
		}
		return result
	}
	return DoctorCheck{Name: "mihomo_api", Status: DoctorStatusOK, Message: i18n.T("doctor.reachable"), Target: endpoint.ExternalController}
}

func checkWebSocketAvailable(ctx context.Context, endpoint config.MihomoEndpoint) DoctorCheck {
	wsURL, err := buildDoctorWSURL(endpoint.ExternalController, "traffic")
	if err != nil {
		return DoctorCheck{Name: "websocket", Status: DoctorStatusFail, Message: i18n.T("doctor.invalid_controller"), Hint: i18n.T("cli.doctor.hint_ws_url")}
	}

	dialer := websocket.Dialer{HandshakeTimeout: doctorProbeTimeout}
	headers := make(http.Header)
	if endpoint.Secret != "" {
		headers.Set("Authorization", "Bearer "+endpoint.Secret)
	}
	conn, resp, err := dialer.DialContext(ctx, wsURL, headers)
	if resp != nil {
		defer func() { _ = resp.Body.Close() }()
	}
	if err != nil {
		result := DoctorCheck{Name: "websocket", Status: DoctorStatusFail, Message: i18n.T("doctor.ws_unreachable"), Target: endpoint.ExternalController, Hint: i18n.T("cli.doctor.hint_ws_handshake")}
		if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
			result.Message, result.Hint = i18n.T("doctor.auth_failed"), i18n.T("doctor.hint.auth")
		}
		return result
	}
	_ = conn.Close()
	return DoctorCheck{Name: "websocket", Status: DoctorStatusOK, Message: i18n.T("doctor.reachable"), Target: endpoint.ExternalController}
}

func buildDoctorSummary(checks []DoctorCheck) DoctorReport {
	report := DoctorReport{
		Status:  DoctorStatusOK,
		Healthy: true,
		Checks:  checks,
	}
	for _, check := range checks {
		switch check.Status {
		case DoctorStatusFail:
			report.Failed++
		case DoctorStatusWarn:
			report.Warnings++
		}
	}
	if report.Failed > 0 {
		report.Status = DoctorStatusFail
		report.Healthy = false
		return report
	}
	if report.Warnings > 0 {
		report.Status = DoctorStatusWarn
	}
	return report
}

func validateDoctorHTTPURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return err
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New(i18n.T("cli.doctor.err_controller_scheme"))
	}
	if parsed.Host == "" {
		return errors.New(i18n.T("cli.doctor.err_controller_host"))
	}
	return nil
}

func NormalizeProxyURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New(i18n.T("cli.doctor.err_proxy_missing"))
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "http://" + trimmed
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, err
	}
	switch parsed.Scheme {
	case "http", "https", "socks5":
	default:
		return nil, errors.New(i18n.T("cli.doctor.err_proxy_scheme"))
	}
	if parsed.Host == "" {
		return nil, errors.New(i18n.T("cli.doctor.err_proxy_host"))
	}
	if parsed.Port() == "" {
		return nil, errors.New(i18n.T("cli.doctor.err_proxy_port"))
	}
	return parsed, nil
}

func dialDoctorTCP(ctx context.Context, address string) error {
	ctx, cancel := context.WithTimeout(ctx, doctorProbeTimeout)
	defer cancel()

	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	return conn.Close()
}

func buildDoctorWSURL(baseURL, endpoint string) (string, error) {
	// external-controller 原值无 scheme，先补 http:// 再校验/转换。
	normalized := api.ControllerHTTPURL(baseURL)
	if err := validateDoctorHTTPURL(normalized); err != nil {
		return "", err
	}

	parsed, err := url.Parse(normalized)
	if err != nil {
		return "", err
	}
	if parsed.Scheme == "https" {
		parsed.Scheme = "wss"
	} else {
		parsed.Scheme = "ws"
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/" + endpoint
	return parsed.String(), nil
}
