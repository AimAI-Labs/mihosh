package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/core"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSavePreservesCommentsAndMappingOrder(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)
	path := filepath.Join(root, "config.yaml")
	const original = "# app header\ntheme: nord # selected theme\ncustom-key: keep # local metadata\ncore:\n  # existing core flag\n  tun: false\ntimeout: 5000 # request budget\n"
	require.NoError(t, os.WriteFile(path, []byte(original), 0600))

	require.NoError(t, Update(func(cfg *Config) error {
		cfg.Timeout = 7000
		return nil
	}))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	got := string(data)
	for _, comment := range []string{"# app header", "# selected theme", "# local metadata", "# existing core flag", "# request budget"} {
		require.Contains(t, got, comment)
	}
	last := -1
	for _, key := range []string{"theme:", "custom-key:", "core:", "timeout:"} {
		next := strings.Index(got, key)
		require.Greater(t, next, last, "original key order changed")
		last = next
	}
	require.Contains(t, got, "timeout: 7000")
	require.Contains(t, got, "custom-key: keep")
}

func TestSaveCreatesPrivateConfigDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission bits are unavailable")
	}
	root := filepath.Join(t.TempDir(), "new-config")
	t.Setenv("MIHOSH_CONFIG_DIR", root)
	cfg := DefaultConfig
	require.NoError(t, Save(&cfg))
	dir, err := os.Stat(root)
	require.NoError(t, err)
	require.Zero(t, dir.Mode().Perm()&0077)
}

// TestSavePersistsTestURL 验证 test_url 经 Save→磁盘后保持完整。
// （取代已删除的 TestSavePersistsProxyAddress：proxy_address 已迁移至 mihomo 配置文件。）
func TestSavePersistsTestURL(t *testing.T) {
	t.Cleanup(func() {
		viper.Reset()
	})
	viper.Reset()

	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("USERPROFILE", tempHome)
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")

	cfg := &Config{
		TestURL: "http://www.gstatic.com/generate_204",
		Timeout: 5000,
	}

	err := Save(cfg)
	require.NoError(t, err, "Save() returned error")

	configFile := filepath.Join(tempHome, ".mihosh", "config.yaml")
	reader := viper.New()
	reader.SetConfigFile(configFile)
	reader.SetConfigType("yaml")

	err = reader.ReadInConfig()
	require.NoError(t, err, "ReadInConfig() returned error")

	got := reader.GetString("test_url")
	assert.Equal(t, cfg.TestURL, got, "test_url not persisted")
}

func TestSavePersistsLanguage(t *testing.T) {
	t.Cleanup(func() {
		viper.Reset()
	})
	viper.Reset()

	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("USERPROFILE", tempHome)
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")

	cfg := &Config{
		TestURL:  "http://www.gstatic.com/generate_204",
		Timeout:  5000,
		Language: "en-US",
	}

	err := Save(cfg)
	require.NoError(t, err, "Save() returned error")

	configFile := filepath.Join(tempHome, ".mihosh", "config.yaml")
	reader := viper.New()
	reader.SetConfigFile(configFile)
	reader.SetConfigType("yaml")

	err = reader.ReadInConfig()
	require.NoError(t, err, "ReadInConfig() returned error")

	got := reader.GetString("language")
	assert.Equal(t, cfg.Language, got, "language not persisted")
}

func TestSavePersistsAutoRefreshInterval(t *testing.T) {
	t.Cleanup(func() {
		viper.Reset()
	})
	viper.Reset()

	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("USERPROFILE", tempHome)
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")

	cfg := &Config{
		TestURL:             "http://www.gstatic.com/generate_204",
		Timeout:             5000,
		Language:            "en-US",
		AutoRefreshInterval: 9,
	}

	err := Save(cfg)
	require.NoError(t, err, "Save() returned error")

	configFile := filepath.Join(tempHome, ".mihosh", "config.yaml")
	reader := viper.New()
	reader.SetConfigFile(configFile)
	reader.SetConfigType("yaml")

	err = reader.ReadInConfig()
	require.NoError(t, err, "ReadInConfig() returned error")

	got := reader.GetInt("auto_refresh_interval")
	assert.Equal(t, cfg.AutoRefreshInterval, got, "auto_refresh_interval not persisted")
}

func TestSavePreservesCoreAcceleratorStates(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", dir)
	configFile := filepath.Join(dir, "config.yaml")

	// 1. nil Accelerators omits the key so DefaultAccelerators() remains active.
	cfg := DefaultConfig
	require.NoError(t, Save(&cfg))
	raw, err := os.ReadFile(configFile)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "accelerators:")
	loaded, err := Load()
	require.NoError(t, err)
	require.Nil(t, loaded.Core.Accelerators)

	// 2. Non-nil empty slice persists `accelerators: []` to explicitly disable accelerators.
	cfg.Core.Accelerators = []core.Accelerator{}
	require.NoError(t, Save(&cfg))
	loaded, err = Load()
	require.NoError(t, err)
	require.NotNil(t, loaded.Core.Accelerators)
	require.Empty(t, loaded.Core.Accelerators)

	// 3. Custom list preserves URL and capability flags.
	cfg.Core.Accelerators = []core.Accelerator{{URL: "https://mirror.example", Metadata: true, Asset: true}}
	require.NoError(t, Save(&cfg))
	loaded, err = Load()
	require.NoError(t, err)
	require.Len(t, loaded.Core.Accelerators, 1)
	require.Equal(t, "https://mirror.example", loaded.Core.Accelerators[0].URL)
	require.True(t, loaded.Core.Accelerators[0].Metadata)
	require.True(t, loaded.Core.Accelerators[0].Asset)

	// 4. Resetting back to nil removes the key from existing config.yaml.
	cfg.Core.Accelerators = nil
	require.NoError(t, Save(&cfg))
	loaded, err = Load()
	require.NoError(t, err)
	require.Nil(t, loaded.Core.Accelerators)
}

func TestSaveAndLoadDeviceAliasesDottedIP(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)

	cfg := DefaultConfig
	cfg.DeviceAliases = map[string]string{
		"192.168.1.10": "Living Room TV",
		"10.0.0.5":     "NAS",
	}
	require.NoError(t, Save(&cfg))

	loaded, err := Load()
	require.NoError(t, err)
	require.Equal(t, cfg.DeviceAliases, loaded.DeviceAliases)

	// Deleting aliases clears device_aliases cleanly on an existing config.yaml.
	cfg.DeviceAliases = map[string]string{}
	require.NoError(t, Save(&cfg))

	loaded, err = Load()
	require.NoError(t, err)
	require.Empty(t, loaded.DeviceAliases)
}

func TestSaveAndLoadGroupPrefsRoundTrip(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)

	cfg := DefaultConfig
	cfg.PinnedGroups = []string{"Proxy", "Stream"}
	cfg.HiddenGroups = []string{"Domestic"}
	require.NoError(t, Save(&cfg))

	loaded, err := Load()
	require.NoError(t, err)
	require.Equal(t, []string{"Proxy", "Stream"}, loaded.PinnedGroups)
	require.Equal(t, []string{"Domestic"}, loaded.HiddenGroups)

	// Clearing both removes stale entries from existing config.yaml.
	cfg.PinnedGroups = nil
	cfg.HiddenGroups = nil
	require.NoError(t, Save(&cfg))

	loaded, err = Load()
	require.NoError(t, err)
	require.Empty(t, loaded.PinnedGroups)
	require.Empty(t, loaded.HiddenGroups)
}

func TestSaveAndLoadCustomProbesRoundTrip(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)

	cfg := DefaultConfig
	cfg.SiteTests = []model.SiteTestConfig{
		{Name: "OpenAI", URL: "https://api.openai.com", Icon: "✿"},
		{Name: "GitHub", URL: "https://github.com"},
	}
	cfg.CustomUnlockProbes = []model.CustomUnlockProbe{
		{Name: "CustomAPI", URL: "https://example.com/status", ExpectStatus: 200, MatchText: "ok"},
	}
	require.NoError(t, Save(&cfg))

	loaded, err := Load()
	require.NoError(t, err)
	require.Equal(t, cfg.SiteTests, loaded.SiteTests)
	require.Equal(t, cfg.CustomUnlockProbes, loaded.CustomUnlockProbes)

	cfg.SiteTests = nil
	cfg.CustomUnlockProbes = nil
	require.NoError(t, Save(&cfg))

	loaded, err = Load()
	require.NoError(t, err)
	require.Empty(t, loaded.SiteTests)
	require.Empty(t, loaded.CustomUnlockProbes)
}

func TestSaveAndLoadAutoDisconnectAndGroupTestURLs(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)

	cfg := DefaultConfig
	cfg.AutoDisconnect = "group"
	cfg.GroupTestURLs = map[string]string{
		"🚀 AI.Group": "https://api.openai.com/v1/models",
		"Streaming":  "https://www.netflix.com",
	}
	require.NoError(t, Save(&cfg))

	loaded, err := Load()
	require.NoError(t, err)
	require.Equal(t, "group", loaded.AutoDisconnect)
	require.Equal(t, cfg.GroupTestURLs, loaded.GroupTestURLs)

	// Clearing resets both cleanly.
	cfg.AutoDisconnect = "none"
	cfg.GroupTestURLs = nil
	require.NoError(t, Save(&cfg))

	loaded, err = Load()
	require.NoError(t, err)
	require.Empty(t, loaded.AutoDisconnect)
	require.Empty(t, loaded.GroupTestURLs)
}

func TestSavePreservesCaseDistinctUserMapKeys(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)

	cfg := DefaultConfig
	cfg.GroupTestURLs = map[string]string{
		"US": "https://a.example",
	}
	cfg.DeviceAliases = map[string]string{
		"HostA": "Desktop",
	}
	require.NoError(t, Save(&cfg))

	cfg.GroupTestURLs = map[string]string{
		"US": "https://a.example",
		"us": "https://b.example",
	}
	cfg.DeviceAliases = map[string]string{
		"hosta": "Laptop",
	}
	require.NoError(t, Save(&cfg))

	loaded, err := Load()
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		"US": "https://a.example",
		"us": "https://b.example",
	}, loaded.GroupTestURLs)
	require.Equal(t, map[string]string{
		"hosta": "Laptop",
	}, loaded.DeviceAliases)
}

func TestSaveAndLoadProxyBypassRoundTrip(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)

	cfg := DefaultConfig
	cfg.ProxyBypass = []string{"localhost", "127.0.0.1", "10.0.0.0/8", ".corp.internal"}
	require.NoError(t, Save(&cfg))

	loaded, err := Load()
	require.NoError(t, err)
	require.Equal(t, cfg.ProxyBypass, loaded.ProxyBypass)

	cfg.ProxyBypass = nil
	require.NoError(t, Save(&cfg))

	loaded, err = Load()
	require.NoError(t, err)
	require.Empty(t, loaded.ProxyBypass)
}
