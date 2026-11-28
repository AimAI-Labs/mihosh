package service

import (
	"os"
	"testing"
)

// Ignore a developer service root and host proxy variables; individual tests may explicitly set isolated values.
func TestMain(m *testing.M) {
	for _, key := range []string{
		"MIHOSH_CONFIG_DIR",
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
		"http_proxy", "https_proxy", "all_proxy", "no_proxy",
	} {
		_ = os.Unsetenv(key)
	}
	os.Exit(m.Run())
}
