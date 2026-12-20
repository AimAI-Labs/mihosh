package cli

import (
	"bytes"
	"testing"

	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBatch3CoreMaintenanceAndDNSFlush(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	t.Cleanup(func() { i18n.SetLanguageOverride("auto") })
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())

	runCore := func(args ...string) (string, error) {
		var out bytes.Buffer
		c := newCoreCommand()
		c.SetOut(&out)
		c.SetArgs(args)
		err := c.ExecuteContext(t.Context())
		return out.String(), err
	}

	out, err := runCore("shell-proxy", "status", "-o", "json")
	require.NoError(t, err)
	assert.Contains(t, out, `"enabled": "false"`)

	// core delete without --version returns parameter error
	_, err = runCore("delete")
	require.Equal(t, exitCodeParameter, exitCodeForError(err))
}
