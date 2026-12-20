package service

import (
	"context"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFetchServiceLogsAndTailLines(t *testing.T) {
	assert.Equal(t, "c\nd", tailLines("a\nb\nc\nd\n", 2))
	assert.Equal(t, "a\nb", tailLines("a\r\nb\r\n", 5))

	if runtime.GOOS != "linux" {
		t.Skip("journalctl command runner test targets Linux")
	}
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	orig := runServiceLogCmdFn
	t.Cleanup(func() { runServiceLogCmdFn = orig })

	var capturedName string
	var capturedArgs []string
	runServiceLogCmdFn = func(_ context.Context, name string, args ...string) ([]byte, error) {
		capturedName = name
		capturedArgs = args
		return []byte("line1\nline2\n"), nil
	}

	out, err := FetchServiceLogs(t.Context(), false, "mihomo", 50)
	require.NoError(t, err)
	assert.Equal(t, "line1\nline2", out)
	assert.Equal(t, "journalctl", capturedName)
	assert.Equal(t, []string{"-u", "mihomo.service", "-n", "50", "--no-pager"}, capturedArgs)

	out, err = FetchServiceLogs(t.Context(), true, "", 0)
	require.NoError(t, err)
	assert.Equal(t, "line1\nline2", out)
	assert.Contains(t, capturedArgs, "--user")
	assert.Contains(t, capturedArgs, "200")
}
