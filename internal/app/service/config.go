package service

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
)

// ErrInvalidConfigValue is returned when a configuration key or value fails validation.
var ErrInvalidConfigValue = errors.New("invalid configuration value")

// ConfigService 配置管理服务
type ConfigService struct {
	mihomoConfigPath  func() (string, error)
	localExternalPath func() (string, error)
	writeMihomoField  func(string, string, interface{}) error
	restartMihomo     func() error
}

// MihomoConfigSaveResult separates persisted data from runtime application.
type MihomoConfigSaveResult struct {
	WriteOK bool
	Applied bool
	Err     error
}

// NewConfigService 创建配置服务
func NewConfigService() *ConfigService {
	return &ConfigService{
		mihomoConfigPath:  config.GetMihomoConfigPathForWrite,
		localExternalPath: config.GetMihomoConfigPath,
		writeMihomoField:  config.WriteMihomoField,
		restartMihomo:     config.RestartMihomoService,
	}
}

// LoadConfig 加载配置
func (s *ConfigService) LoadConfig() (*config.Config, error) {
	return config.Load()
}

// SaveTopNavBrand 保存导航栏右侧的显示偏好。
func (s *ConfigService) SaveTopNavBrand(show bool) error {
	return config.Update(func(cfg *config.Config) error {
		cfg.ShowTopNavBrand = show
		return nil
	})
}

// SaveStatusBarMetrics persists the order of the selected status bar metrics.
func (s *ConfigService) SaveStatusBarMetrics(metrics []string) error {
	return config.Update(func(cfg *config.Config) error {
		cfg.StatusBarMetrics = slices.Clone(metrics)
		return nil
	})
}

// SetDeviceAlias assigns or removes a human-readable alias for a LAN source IP.
func (s *ConfigService) SetDeviceAlias(ip, alias string) (map[string]string, error) {
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid IP address %q", ErrInvalidConfigValue, ip)
	}
	canonical := addr.String()
	cleanAlias := strings.TrimSpace(alias)
	if strings.ContainsFunc(cleanAlias, unicode.IsControl) {
		return nil, fmt.Errorf("%w: device alias cannot contain control characters", ErrInvalidConfigValue)
	}
	var snapshot map[string]string
	err = config.Update(func(cfg *config.Config) error {
		if cleanAlias == "" {
			delete(cfg.DeviceAliases, canonical)
			if len(cfg.DeviceAliases) == 0 {
				cfg.DeviceAliases = nil
			}
		} else {
			if cfg.DeviceAliases == nil {
				cfg.DeviceAliases = make(map[string]string)
			}
			cfg.DeviceAliases[canonical] = cleanAlias
		}
		snapshot = maps.Clone(cfg.DeviceAliases)
		return nil
	})
	return snapshot, err
}

// DeleteDeviceAlias removes any saved alias for the given LAN source IP.
func (s *ConfigService) DeleteDeviceAlias(ip string) (map[string]string, error) {
	return s.SetDeviceAlias(ip, "")
}

func normalizeGroupNames(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, name := range names {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// SetPinnedGroups persists pinned policy group names in config.yaml.
func (s *ConfigService) SetPinnedGroups(groups []string) error {
	clean := normalizeGroupNames(groups)
	return config.Update(func(cfg *config.Config) error {
		cfg.PinnedGroups = clean
		return nil
	})
}

// SetHiddenGroups persists hidden policy group names in config.yaml.
func (s *ConfigService) SetHiddenGroups(groups []string) error {
	clean := normalizeGroupNames(groups)
	return config.Update(func(cfg *config.Config) error {
		cfg.HiddenGroups = clean
		return nil
	})
}

// UpdateGroupPrefs persists both pinned and hidden policy group lists atomically.
func (s *ConfigService) UpdateGroupPrefs(pinned, hidden []string) error {
	cleanPinned := normalizeGroupNames(pinned)
	cleanHidden := normalizeGroupNames(hidden)
	return config.Update(func(cfg *config.Config) error {
		cfg.PinnedGroups = cleanPinned
		cfg.HiddenGroups = cleanHidden
		return nil
	})
}

func validateHTTPProbeURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsFunc(trimmed, unicode.IsControl) {
		return "", fmt.Errorf("%w: probe URL must be non-empty without control characters", ErrInvalidConfigValue)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("%w: invalid HTTP(S) probe URL %q", ErrInvalidConfigValue, raw)
	}
	return trimmed, nil
}

// SetSiteTests validates and persists custom connection latency test sites in config.yaml.
func (s *ConfigService) SetSiteTests(sites []model.SiteTestConfig) error {
	clean := make([]model.SiteTestConfig, 0, len(sites))
	for _, site := range sites {
		name := strings.TrimSpace(site.Name)
		if name == "" || strings.ContainsFunc(name, unicode.IsControl) {
			return fmt.Errorf("%w: site name cannot be empty", ErrInvalidConfigValue)
		}
		targetURL, err := validateHTTPProbeURL(site.URL)
		if err != nil {
			return err
		}
		clean = append(clean, model.SiteTestConfig{
			Name: name,
			URL:  targetURL,
			Icon: strings.TrimSpace(site.Icon),
		})
	}
	if len(clean) == 0 {
		clean = nil
	}
	return config.Update(func(cfg *config.Config) error {
		cfg.SiteTests = clean
		return nil
	})
}

// SetCustomUnlockProbes validates and persists custom unlock endpoints in config.yaml.
func (s *ConfigService) SetCustomUnlockProbes(probes []model.CustomUnlockProbe) error {
	clean := make([]model.CustomUnlockProbe, 0, len(probes))
	for _, probe := range probes {
		name := strings.TrimSpace(probe.Name)
		if name == "" || strings.ContainsFunc(name, unicode.IsControl) {
			return fmt.Errorf("%w: custom unlock probe name cannot be empty", ErrInvalidConfigValue)
		}
		targetURL, err := validateHTTPProbeURL(probe.URL)
		if err != nil {
			return err
		}
		if probe.ExpectStatus < 0 || probe.ExpectStatus > 599 {
			return fmt.Errorf("%w: invalid expected HTTP status %d", ErrInvalidConfigValue, probe.ExpectStatus)
		}
		clean = append(clean, model.CustomUnlockProbe{
			Name:         name,
			URL:          targetURL,
			ExpectStatus: probe.ExpectStatus,
			MatchText:    strings.TrimSpace(probe.MatchText),
		})
	}
	if len(clean) == 0 {
		clean = nil
	}
	return config.Update(func(cfg *config.Config) error {
		cfg.CustomUnlockProbes = clean
		return nil
	})
}

// NormalizeAutoDisconnect validates and canonicalizes auto_disconnect_on_switch values ("none", "group", "all").
func NormalizeAutoDisconnect(mode string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "none":
		return "none", nil
	case "group":
		return "group", nil
	case "all":
		return "all", nil
	default:
		return "", fmt.Errorf("%w: auto_disconnect_on_switch must be none, group, or all", ErrInvalidConfigValue)
	}
}

// SetAutoDisconnect validates and persists the auto_disconnect_on_switch strategy.
func (s *ConfigService) SetAutoDisconnect(mode string) error {
	normalized, err := NormalizeAutoDisconnect(mode)
	if err != nil {
		return err
	}
	return config.Update(func(cfg *config.Config) error {
		if normalized == "none" {
			cfg.AutoDisconnect = ""
		} else {
			cfg.AutoDisconnect = normalized
		}
		return nil
	})
}

// DefaultProxyBypass defines the baseline NO_PROXY destinations.
var DefaultProxyBypass = []string{"localhost", "127.0.0.1", "::1"}

// EffectiveProxyBypass returns the custom proxy_bypass entries, or DefaultProxyBypass when unset.
func EffectiveProxyBypass(cfg *config.Config) []string {
	if cfg != nil && len(cfg.ProxyBypass) > 0 {
		clean := normalizeGroupNames(cfg.ProxyBypass)
		if len(clean) > 0 {
			return clean
		}
	}
	return slices.Clone(DefaultProxyBypass)
}

// EffectiveProxyBypassString returns a comma-joined NO_PROXY string from config or defaults.
func EffectiveProxyBypassString(cfg *config.Config) string {
	return strings.Join(EffectiveProxyBypass(cfg), ",")
}

// SetProxyBypass validates and persists custom NO_PROXY bypass rules (empty resets to defaults).
func (s *ConfigService) SetProxyBypass(entries []string) error {
	clean := make([]string, 0, len(entries))
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" {
			continue
		}
		if strings.ContainsFunc(trimmed, unicode.IsControl) || strings.ContainsFunc(trimmed, unicode.IsSpace) {
			return fmt.Errorf("%w: proxy bypass entry %q cannot contain whitespace or control characters", ErrInvalidConfigValue, entry)
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		clean = append(clean, trimmed)
	}
	if len(clean) == 0 {
		clean = nil
	}
	return config.Update(func(cfg *config.Config) error {
		cfg.ProxyBypass = clean
		return nil
	})
}

// SetGroupTestURL assigns or clears (when testURL is empty) a per-group custom latency test URL.
func (s *ConfigService) SetGroupTestURL(group, testURL string) error {
	groupName := strings.TrimSpace(group)
	if groupName == "" {
		return fmt.Errorf("%w: policy group name cannot be empty", ErrInvalidConfigValue)
	}
	trimmedURL := strings.TrimSpace(testURL)
	if trimmedURL != "" {
		validated, err := validateHTTPProbeURL(trimmedURL)
		if err != nil {
			return err
		}
		trimmedURL = validated
	}
	return config.Update(func(cfg *config.Config) error {
		if trimmedURL == "" {
			delete(cfg.GroupTestURLs, groupName)
			if len(cfg.GroupTestURLs) == 0 {
				cfg.GroupTestURLs = nil
			}
			return nil
		}
		if cfg.GroupTestURLs == nil {
			cfg.GroupTestURLs = make(map[string]string)
		}
		cfg.GroupTestURLs[groupName] = trimmedURL
		return nil
	})
}

// SetConfigValue 设置单个配置项。
// 连接信息（external-controller/secret/mixed-port）已迁移至 mihomo 配置文件，
// 不再通过本方法管理；请用 TUI 的 Mihomo 标签页或 config edit 编辑 mihomo 配置。
func (s *ConfigService) SetConfigValue(key, value string) error {
	return config.Update(func(cfg *config.Config) error {
		switch key {
		case "test_url", "test-url":
			cfg.TestURL = value
		case "timeout":
			timeout, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil {
				return fmt.Errorf("%w: timeout 必须是数字: %v", ErrInvalidConfigValue, err)
			}
			if timeout <= 0 {
				return fmt.Errorf("%w: timeout 必须大于 0", ErrInvalidConfigValue)
			}
			cfg.Timeout = timeout
		case "language":
			if value != "auto" && value != "zh-CN" && value != "en-US" {
				return fmt.Errorf("%w: language 必须是 auto, zh-CN 或 en-US", ErrInvalidConfigValue)
			}
			cfg.Language = value
		case "auto_refresh_interval", "auto-refresh-interval":
			interval, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil {
				return fmt.Errorf("%w: auto_refresh_interval 必须是数字: %v", ErrInvalidConfigValue, err)
			}
			if interval < 0 {
				return fmt.Errorf("%w: auto_refresh_interval 不能小于 0", ErrInvalidConfigValue)
			}
			cfg.AutoRefreshInterval = interval
		case "theme":
			if !model.IsValidTheme(value) {
				return fmt.Errorf("%w: theme 必须是: %s", ErrInvalidConfigValue, strings.Join(model.ThemeNames(), ", "))
			}
			cfg.Theme = value
		case "border_style", "border-style":
			if value != "rounded" && value != "square" {
				return fmt.Errorf("%w: border-style must be rounded or square", ErrInvalidConfigValue)
			}
			cfg.BorderStyle = value
		case "device_alias", "device-alias":
			ip, alias, ok := strings.Cut(value, "=")
			if !ok {
				return fmt.Errorf("%w: device_alias must use <ip>=<alias>", ErrInvalidConfigValue)
			}
			addr, err := netip.ParseAddr(strings.TrimSpace(ip))
			if err != nil {
				return fmt.Errorf("%w: invalid IP address %q", ErrInvalidConfigValue, ip)
			}
			cleanAlias := strings.TrimSpace(alias)
			if strings.ContainsFunc(cleanAlias, unicode.IsControl) {
				return fmt.Errorf("%w: device alias cannot contain control characters", ErrInvalidConfigValue)
			}
			if cleanAlias == "" {
				delete(cfg.DeviceAliases, addr.String())
				if len(cfg.DeviceAliases) == 0 {
					cfg.DeviceAliases = nil
				}
			} else {
				if cfg.DeviceAliases == nil {
					cfg.DeviceAliases = make(map[string]string)
				}
				cfg.DeviceAliases[addr.String()] = cleanAlias
			}
		case "auto_disconnect_on_switch", "auto-disconnect-on-switch":
			normalized, err := NormalizeAutoDisconnect(value)
			if err != nil {
				return err
			}
			if normalized == "none" {
				cfg.AutoDisconnect = ""
			} else {
				cfg.AutoDisconnect = normalized
			}
		case "proxy_bypass", "proxy-bypass":
			if strings.TrimSpace(value) == "" {
				cfg.ProxyBypass = nil
			} else {
				parts := strings.Split(value, ",")
				clean := make([]string, 0, len(parts))
				for _, part := range parts {
					if trimmed := strings.TrimSpace(part); trimmed != "" {
						clean = append(clean, trimmed)
					}
				}
				cfg.ProxyBypass = clean
			}
		default:
			return fmt.Errorf("%w: 未知的配置项: %s (可用: test_url, timeout, language, auto_refresh_interval, theme, border_style, device_alias, auto_disconnect_on_switch, proxy_bypass)", ErrInvalidConfigValue, key)
		}

		return nil
	})
}

// ReadMihomoConfig reads the managed fields from disk, retaining endpoint/default fallbacks.
func (s *ConfigService) ReadMihomoConfig() (*model.MihomoConfig, MihomoTarget) {
	cfg, _ := config.Load()
	target := config.ResolveMihomoTarget(cfg)
	endpoint := target.Endpoint
	return &model.MihomoConfig{
		ExternalController: endpoint.ExternalController,
		Secret:             endpoint.Secret,
		MixedPort:          endpoint.MixedPort,
		AllowLan:           target.AllowLan,
		LogLevel:           target.LogLevel,
	}, target
}

// SaveMihomoConfigField writes YAML, then hot-reloads via API before any service restart fallback.
func (s *ConfigService) SaveMihomoConfigField(client *api.Client, key string, value interface{}) MihomoConfigSaveResult {
	path, err := s.mihomoConfigPath()
	if err != nil {
		return MihomoConfigSaveResult{Err: err}
	}
	if err := s.writeMihomoField(path, key, value); err != nil {
		return MihomoConfigSaveResult{Err: fmt.Errorf("write yaml failed: %w", err)}
	}
	return s.applyMihomoConfig(client, path, true)
}

// ReloadMihomoConfig applies an already-written file using the CLI's API-only policy.
func (s *ConfigService) ReloadMihomoConfig(client *api.Client, path string) MihomoConfigSaveResult {
	return s.applyMihomoConfig(client, path, false)
}

func (s *ConfigService) isManagedCore() bool {
	cfg, err := config.Load()
	return err == nil && cfg.Core.Mode == "managed"
}

func (s *ConfigService) applyMihomoConfig(client *api.Client, path string, allowServiceFallback bool) MihomoConfigSaveResult {
	result := MihomoConfigSaveResult{WriteOK: true}
	// An offline save retains the existing file-only success semantics without invoking sudo.
	if client == nil {
		return result
	}
	reloadErr := client.ReloadConfig(path)
	if reloadErr == nil {
		result.Applied = true
		return result
	}
	managed := s.isManagedCore()
	if allowServiceFallback && !managed {
		restartErr := s.restartMihomo()
		if restartErr == nil {
			result.Applied = true
			return result
		}
		result.Err = fmt.Errorf("API reload and systemctl restart both failed: %w", errors.Join(reloadErr, restartErr))
		return result
	}
	result.Err = reloadErr
	return result
}
