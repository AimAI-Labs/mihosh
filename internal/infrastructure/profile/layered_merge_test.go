package profile

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLayeredPerSubscriptionMergePriority(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())

	uid := "sub-layer-1"
	raw := []byte("mixed-port: 7890\nlog-level: info\nipv6: false\nproxies:\n  - name: p1\n")
	require.NoError(t, WriteRaw(uid, raw))

	globalMerge := []byte("log-level: warning\nunified-delay: true\ntun:\n  enable: true\n")
	require.NoError(t, WriteMerge(globalMerge))

	subMerge := []byte("unified-delay: false\ntcp-concurrent: true\ndns:\n  enable: true\n")
	require.NoError(t, WriteProfileMerge(uid, subMerge))

	readBack, err := ReadProfileMerge(uid)
	require.NoError(t, err)
	assert.Contains(t, string(readBack), "tcp-concurrent: true")

	gen, err := GenerateForUID(uid, "")
	require.NoError(t, err)
	out := string(gen.Data)
	// Per-sub overrides global override; global override still applies when not overridden.
	assert.Contains(t, out, "log-level: warning")
	assert.Contains(t, out, "unified-delay: false")
	assert.Contains(t, out, "tcp-concurrent: true")
	assert.Contains(t, out, "enable: true")

	// Clearing per-sub merge falls back to global merge cleanly.
	require.NoError(t, WriteProfileMerge(uid, nil))
	readAfterClear, err := ReadProfileMerge(uid)
	require.NoError(t, err)
	assert.Nil(t, readAfterClear)

	genFallback, err := GenerateForUID(uid, "")
	require.NoError(t, err)
	assert.Contains(t, string(genFallback.Data), "unified-delay: true")
}

func TestExtendedCoreOverridesEncodeAndDecode(t *testing.T) {
	overrides := map[string]string{
		"log-level":         "debug",
		"unified-delay":     "true",
		"tcp-concurrent":    "true",
		"ipv6":              "false",
		"find-process-mode": "strict",
		"tun.enable":        "true",
		"dns.enable":        "false",
	}
	encoded, err := EncodeMihomoOverrides(nil, overrides)
	require.NoError(t, err)

	decoded, err := ReadMihomoOverridesFrom(encoded)
	require.NoError(t, err)
	assert.Equal(t, overrides, decoded)

	require.Error(t, ValidateMihomoOverride("find-process-mode", "bad"))
	require.Error(t, ValidateMihomoOverride("tun.enable", "maybe"))
}
