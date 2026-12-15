package service

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
)

func managedConfigFile(t *testing.T, contents string) string {
	t.Helper()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	cfg := config.DefaultConfig
	cfg.Core.Mode = "managed"
	if err := config.Save(&cfg); err != nil {
		t.Fatal(err)
	}
	path, err := config.ManagedMihomoConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestConfigReadUsesFileValues(t *testing.T) {
	managedConfigFile(t, "external-controller: 127.0.0.1:9191\nsecret: from-file\nmixed-port: 7891\nallow-lan: true\nlog-level: debug\n")
	result, target := NewConfigService().ReadMihomoConfig()
	if result.ExternalController != "127.0.0.1:9191" || result.Secret != "from-file" || result.MixedPort != 7891 || !result.AllowLan || result.LogLevel != "debug" {
		t.Fatalf("unexpected file configuration: %+v", result)
	}
	if target.Endpoint.ExternalController != result.ExternalController || target.ConfigPath == "" {
		t.Fatalf("configuration and target are inconsistent: %+v", target)
	}
}

func TestConfigReadRetainsDefaultFallback(t *testing.T) {
	path := managedConfigFile(t, "")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	result, _ := NewConfigService().ReadMihomoConfig()
	if result == nil || result.ExternalController != config.DefaultMihomoEndpoint.ExternalController || result.MixedPort != config.DefaultMihomoEndpoint.MixedPort {
		t.Fatalf("default fallback changed: %+v", result)
	}
}

func TestConfigSaveWriteAndApplyOutcomes(t *testing.T) {
	failure := errors.New("injected failure")
	for _, tc := range []struct {
		name                          string
		pathErr, writeErr, restartErr error
		status                        int
		nilClient                     bool
		writeOK, applied, wantErr     bool
		order                         []string
	}{
		{"path failure", failure, nil, nil, 204, false, false, false, true, []string{"path"}},
		{"write failure", nil, failure, nil, 204, false, false, false, true, []string{"path", "write"}},
		{"reload success skips service restart", nil, nil, nil, 204, false, true, true, false, []string{"path", "write", "reload"}},
		{"fallback restart success after reload failure", nil, nil, nil, 500, false, true, true, false, []string{"path", "write", "reload", "restart"}},
		{"all apply methods fail", nil, nil, failure, 500, false, true, false, true, []string{"path", "write", "reload", "restart"}},
		{"offline file-only save skips service restart", nil, nil, failure, 204, true, true, false, false, []string{"path", "write"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
			events := make(chan string, 4)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				events <- "reload"
				if r.Method != http.MethodPut || r.URL.Path != "/configs" || r.URL.Query().Get("force") != "true" {
					t.Errorf("unexpected apply request: %s %s", r.Method, r.URL)
				}
				w.WriteHeader(tc.status)
			}))
			defer server.Close()
			client := api.NewClient(config.MihomoEndpoint{ExternalController: server.URL}, 1000)
			if tc.nilClient {
				client = nil
			}
			s := NewConfigService()
			s.mihomoConfigPath = func() (string, error) { events <- "path"; return "config.yaml", tc.pathErr }
			s.writeMihomoField = func(path, key string, value interface{}) error {
				events <- "write"
				if path != "config.yaml" || key != "mixed-port" || value != 7891 {
					t.Errorf("write arguments changed: %s %s %v", path, key, value)
				}
				return tc.writeErr
			}
			s.restartMihomo = func() error { events <- "restart"; return tc.restartErr }
			result := s.SaveMihomoConfigField(client, "mixed-port", 7891)
			if result.WriteOK != tc.writeOK || result.Applied != tc.applied || (result.Err != nil) != tc.wantErr {
				t.Fatalf("unexpected outcome: %+v", result)
			}
			var order []string
			for len(events) > 0 {
				order = append(order, <-events)
			}
			if !reflect.DeepEqual(order, tc.order) {
				t.Fatalf("side effects=%v, want %v", order, tc.order)
			}
			if (tc.pathErr != nil || tc.writeErr != nil) && !errors.Is(result.Err, failure) {
				t.Fatal("write/path error lost its cause")
			}
		})
	}
}

func TestConfigManagedFirstWriteSkipsSudoAndPreservesFileOnReloadFailure(t *testing.T) {
	path := managedConfigFile(t, "")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "offline", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	s := NewConfigService()
	s.restartMihomo = func() error { t.Fatal("managed mode should not invoke system service restart"); return nil }
	client := api.NewClient(config.MihomoEndpoint{ExternalController: server.URL}, 1000)
	result := s.SaveMihomoConfigField(client, "allow-lan", true)
	if !result.WriteOK || result.Applied || result.Err == nil {
		t.Fatalf("partial save lost its write fact: %+v", result)
	}
	data, err := config.ReadMihomoYAML(path)
	if err != nil || data["allow-lan"] != true {
		t.Fatalf("first write was not preserved: %v, %v", data, err)
	}
}

func TestConfigReloadRetainsAPIOnlyPolicy(t *testing.T) {
	for _, status := range []int{http.StatusNoContent, http.StatusServiceUnavailable} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
		client := api.NewClient(config.MihomoEndpoint{ExternalController: server.URL}, 1000)
		s := NewConfigService()
		s.restartMihomo = func() error { t.Fatal("CLI reload attempted a service restart"); return nil }
		s.writeMihomoField = func(string, string, interface{}) error { t.Fatal("reload attempted another write"); return nil }
		result := s.ReloadMihomoConfig(client, "already-edited.yaml")
		server.Close()
		if !result.WriteOK || result.Applied != (status == http.StatusNoContent) || (result.Err == nil) != result.Applied {
			t.Fatalf("unexpected API-only outcome: %+v", result)
		}
	}
}

func TestConfigSetThemeValidation(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	s := NewConfigService()
	if err := s.SetConfigValue("theme", "dracula"); err != nil {
		t.Fatalf("valid theme rejected: %v", err)
	}
	cfg, err := s.LoadConfig()
	if err != nil || cfg.Theme != "dracula" {
		t.Fatalf("persisted theme = %q, err = %v", cfg.Theme, err)
	}
	if err := s.SetConfigValue("theme", "not-a-theme"); err == nil {
		t.Fatal("invalid theme was unexpectedly accepted")
	}
}

func TestConfigServiceDeviceAliasesCRUD(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	s := NewConfigService()

	if _, err := s.SetDeviceAlias("not-an-ip", "MacBook"); err == nil {
		t.Fatal("expected invalid IP error")
	}
	if _, err := s.SetDeviceAlias("192.168.1.10", "Bad\nName"); err == nil {
		t.Fatal("expected control character error")
	}

	aliases, err := s.SetDeviceAlias(" 192.168.1.10 ", " MacBook ")
	if err != nil {
		t.Fatalf("SetDeviceAlias failed: %v", err)
	}
	want1 := map[string]string{"192.168.1.10": "MacBook"}
	if !reflect.DeepEqual(want1, aliases) {
		t.Fatalf("aliases = %v, want %v", aliases, want1)
	}

	if err := s.SetConfigValue("device_alias", "192.168.1.20=AppleTV"); err != nil {
		t.Fatalf("SetConfigValue device_alias failed: %v", err)
	}
	cfg, err := s.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	want2 := map[string]string{
		"192.168.1.10": "MacBook",
		"192.168.1.20": "AppleTV",
	}
	if !reflect.DeepEqual(want2, cfg.DeviceAliases) {
		t.Fatalf("DeviceAliases = %v, want %v", cfg.DeviceAliases, want2)
	}

	aliases, err = s.DeleteDeviceAlias("192.168.1.10")
	if err != nil {
		t.Fatalf("DeleteDeviceAlias failed: %v", err)
	}
	want3 := map[string]string{"192.168.1.20": "AppleTV"}
	if !reflect.DeepEqual(want3, aliases) {
		t.Fatalf("aliases after delete = %v, want %v", aliases, want3)
	}
}

func TestConfigServiceGroupPrefsCRUD(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", tempHome)

	if err := os.WriteFile(filepath.Join(tempHome, "config.yaml"), []byte("test_url: http://www.gstatic.com/generate_204\n"), 0600); err != nil {
		t.Fatalf("seed config.yaml: %v", err)
	}

	s := NewConfigService()
	if err := s.SetPinnedGroups([]string{" Proxy ", "", "Proxy", "Stream"}); err != nil {
		t.Fatalf("SetPinnedGroups failed: %v", err)
	}
	if err := s.SetHiddenGroups([]string{"Domestic", " Domestic "}); err != nil {
		t.Fatalf("SetHiddenGroups failed: %v", err)
	}

	cfg, err := s.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if !reflect.DeepEqual([]string{"Proxy", "Stream"}, cfg.PinnedGroups) {
		t.Fatalf("PinnedGroups = %v, want [Proxy Stream]", cfg.PinnedGroups)
	}
	if !reflect.DeepEqual([]string{"Domestic"}, cfg.HiddenGroups) {
		t.Fatalf("HiddenGroups = %v, want [Domestic]", cfg.HiddenGroups)
	}

	if err := s.UpdateGroupPrefs(nil, []string{"Fallback"}); err != nil {
		t.Fatalf("UpdateGroupPrefs failed: %v", err)
	}
	cfg, err = s.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig after update failed: %v", err)
	}
	if len(cfg.PinnedGroups) != 0 {
		t.Fatalf("expected empty PinnedGroups, got %v", cfg.PinnedGroups)
	}
	if !reflect.DeepEqual([]string{"Fallback"}, cfg.HiddenGroups) {
		t.Fatalf("HiddenGroups after update = %v, want [Fallback]", cfg.HiddenGroups)
	}
}

func TestConfigServiceAutoDisconnectAndGroupTestURLs(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", tempHome)
	if err := os.WriteFile(filepath.Join(tempHome, "config.yaml"), []byte("test_url: http://www.gstatic.com/generate_204\n"), 0600); err != nil {
		t.Fatalf("seed config.yaml: %v", err)
	}

	s := NewConfigService()
	if err := s.SetAutoDisconnect("invalid"); err == nil {
		t.Fatal("expected error for invalid auto_disconnect_on_switch")
	}
	if err := s.SetAutoDisconnect("group"); err != nil {
		t.Fatalf("SetAutoDisconnect failed: %v", err)
	}
	if err := s.SetConfigValue("auto_disconnect_on_switch", "all"); err != nil {
		t.Fatalf("SetConfigValue auto_disconnect_on_switch failed: %v", err)
	}

	if err := s.SetGroupTestURL("AI", "not-a-url"); err == nil {
		t.Fatal("expected error for invalid group test URL")
	}
	if err := s.SetGroupTestURL("AI", "https://api.openai.com/v1/models"); err != nil {
		t.Fatalf("SetGroupTestURL failed: %v", err)
	}

	cfg, err := s.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if cfg.AutoDisconnect != "all" {
		t.Fatalf("AutoDisconnect = %q, want all", cfg.AutoDisconnect)
	}
	if cfg.GroupTestURLs["AI"] != "https://api.openai.com/v1/models" {
		t.Fatalf("GroupTestURLs = %v, want AI entry", cfg.GroupTestURLs)
	}

	if err := s.SetGroupTestURL("AI", ""); err != nil {
		t.Fatalf("clear GroupTestURL failed: %v", err)
	}
	cfg, err = s.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig after clear failed: %v", err)
	}
	if len(cfg.GroupTestURLs) != 0 {
		t.Fatalf("expected empty GroupTestURLs, got %v", cfg.GroupTestURLs)
	}

	if err := s.SetProxyBypass([]string{"localhost", "10.0.0.0/8", ".internal"}); err != nil {
		t.Fatalf("SetProxyBypass failed: %v", err)
	}
	cfg, err = s.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if got := EffectiveProxyBypassString(cfg); got != "localhost,10.0.0.0/8,.internal" {
		t.Fatalf("EffectiveProxyBypassString = %q, want localhost,10.0.0.0/8,.internal", got)
	}
	if err := s.SetProxyBypass(nil); err != nil {
		t.Fatalf("clear ProxyBypass failed: %v", err)
	}
	cfg, _ = s.LoadConfig()
	if got := EffectiveProxyBypassString(cfg); got != "localhost,127.0.0.1,::1" {
		t.Fatalf("default EffectiveProxyBypassString = %q", got)
	}
}
