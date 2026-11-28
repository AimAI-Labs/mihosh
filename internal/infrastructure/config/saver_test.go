package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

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
