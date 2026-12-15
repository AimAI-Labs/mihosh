package sub

import (
	"os"
	"os/exec"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	"github.com/stretchr/testify/require"
)

func TestMergeEditorValidatesBeforeReplacingOriginal(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh is unavailable")
	}
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	original := []byte("allow-lan: true\nmode: rule\n")
	require.NoError(t, profile.WriteMerge(original))
	editor := mergeEditor{command: []string{sh, "-c", `printf '%s\n' 'prepend-rules: []' > "$1"`, "editor"}}
	require.ErrorContains(t, editor.Run(), "prepend-rules")
	require.False(t, editor.changed)
	editor.command[2] = "exit 0"
	require.NoError(t, editor.Run())
	require.False(t, editor.changed)
	saved, err := profile.ReadMerge()
	require.NoError(t, err)
	require.Equal(t, original, saved)

	editor.command[2] = `printf '%s\n' 'mode: global' > "$1"`
	require.NoError(t, editor.Run())
	require.True(t, editor.changed)
	require.Equal(t, []string{"allow-lan"}, editor.cleared)
	saved, err = profile.ReadMerge()
	require.NoError(t, err)
	require.Equal(t, "mode: global\n", string(saved))
}

func TestUnchangedNormalizedDraftKeepsLegacyMerge(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh unavailable")
	}
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	path, err := profile.MergePath()
	require.NoError(t, err)
	original := []byte("prepend-rules: [MATCH]\nmode: rule\n")
	require.NoError(t, os.WriteFile(path, original, 0600))
	editor := mergeEditor{command: []string{sh, "-c", "! grep -q prepend-rules \"$1\"", "editor"}}
	require.NoError(t, editor.Run())
	require.False(t, editor.changed)
	saved, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, original, saved)
}
