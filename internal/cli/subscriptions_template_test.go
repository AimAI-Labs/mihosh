package cli

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSubscriptionAddTemplateCLI(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	defer i18n.SetLanguageOverride("auto")

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)

	cmd := newSubscriptionCommand()
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"add", "--template", "-o", "json", "LocalTpl"})
	require.NoError(t, cmd.Execute())

	var payload map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &payload))
	assert.Equal(t, "LocalTpl", payload["name"])
	assert.Equal(t, "added", payload["stage"])
	assert.NotEmpty(t, payload["uid"])

	// Mutually exclusive with source arg and --stdin.
	bad := newSubscriptionCommand()
	bad.SetArgs([]string{"add", "--template", "Dup", "https://example.com/sub"})
	assert.Error(t, bad.Execute())

	badStdin := newSubscriptionCommand()
	badStdin.SetArgs([]string{"add", "--template", "--stdin", "Dup"})
	assert.Error(t, badStdin.Execute())
}
