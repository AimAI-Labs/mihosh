package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/stretchr/testify/require"
)

func TestSavedControllersCRUDAndValidation(t *testing.T) {
	i18n.Init()
	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)

	entries, err := ListSavedControllers()
	require.NoError(t, err)
	require.Empty(t, entries)

	// Invalid names and addresses are rejected.
	_, err = SaveControllerEntry("", SavedController{Name: "   ", Address: "127.0.0.1:9090"})
	require.Error(t, err)
	_, err = SaveControllerEntry("", SavedController{Name: "bad\nname", Address: "127.0.0.1:9090"})
	require.Error(t, err)
	_, err = SaveControllerEntry("", SavedController{Name: "bad-addr", Address: "ftp://127.0.0.1:9090"})
	require.Error(t, err)
	_, err = SaveControllerEntry("", SavedController{Name: "bad-query", Address: "http://127.0.0.1:9090?x=1"})
	require.Error(t, err)

	// Add two entries and verify sorting, normalization, and permissions.
	entries, err = SaveControllerEntry("", SavedController{Name: " Zeta ", Address: "10.0.0.2:9090/", Secret: " sec-z "})
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "Zeta", entries[0].Name)
	require.Equal(t, "http://10.0.0.2:9090", entries[0].Address)
	require.Equal(t, "sec-z", entries[0].Secret)

	entries, err = SaveControllerEntry("", SavedController{Name: "alpha", Address: "https://router.lan:9443/api/", Secret: "sec-a"})
	require.NoError(t, err)
	require.Len(t, entries, 2)
	require.Equal(t, []string{"alpha", "Zeta"}, []string{entries[0].Name, entries[1].Name})

	// Duplicate alias (case-insensitive) is rejected on add and rename.
	_, err = SaveControllerEntry("", SavedController{Name: "ALPHA", Address: "10.0.0.3:9090"})
	require.Error(t, err)
	_, err = SaveControllerEntry("Zeta", SavedController{Name: "Alpha", Address: "10.0.0.2:9090"})
	require.Error(t, err)

	// Unix socket and SSH tunnel addresses are validated and preserved.
	entries, err = SaveControllerEntry("", SavedController{Name: "local-sock", Address: "unix:///run/mihomo/api.sock"})
	require.NoError(t, err)
	entries, err = SaveControllerEntry("", SavedController{Name: "ssh-vps", Address: "ssh://ops@vps.lan:2222/127.0.0.1:9090"})
	require.NoError(t, err)
	require.Len(t, entries, 4)

	_, err = SaveControllerEntry("", SavedController{Name: "ssh-inject", Address: "ssh://-oProxyCommand=id/127.0.0.1:9090"})
	require.Error(t, err)
	entries, err = DeleteController("local-sock")
	require.NoError(t, err)
	entries, err = DeleteController("ssh-vps")
	require.NoError(t, err)
	require.Len(t, entries, 2)

	// Rename + update existing entry.
	entries, err = SaveControllerEntry("Zeta", SavedController{Name: "Beta", Address: "10.0.0.20:9091", Secret: "sec-b"})
	require.NoError(t, err)
	require.Equal(t, []string{"alpha", "Beta"}, []string{entries[0].Name, entries[1].Name})
	require.Equal(t, "http://10.0.0.20:9091", entries[1].Address)

	// Upsert helper updates in place.
	entries, err = SaveController(SavedController{Name: "beta", Address: "10.0.0.21:9091", Secret: "sec-b2"})
	require.NoError(t, err)
	require.Len(t, entries, 2)
	require.Equal(t, "beta", entries[1].Name)

	// Delete entry.
	entries, err = DeleteController("ALPHA")
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "beta", entries[0].Name)

	// Check 0600 file permissions on Unix.
	ctrlPath := filepath.Join(root, "controllers.json")
	if runtime.GOOS != "windows" {
		info, statErr := os.Stat(ctrlPath)
		require.NoError(t, statErr)
		require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	}

	// Invalid JSON returns localized error.
	require.NoError(t, os.WriteFile(ctrlPath, []byte("{bad json"), 0600))
	_, err = ListSavedControllers()
	require.Error(t, err)
	require.Equal(t, i18n.T("controllers.invalid_file"), err.Error())
}

func TestSavedControllerAccessAndResolve(t *testing.T) {
	i18n.Init()
	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)

	// Invalid access rejected.
	_, err := SaveControllerEntry("", SavedController{Name: "bad", Address: "10.0.0.1:9090", Access: "admin"})
	require.Error(t, err)

	// Default access is read-only.
	entries, err := SaveControllerEntry("", SavedController{Name: "nas", Address: "10.0.0.1:9090"})
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.False(t, entries[0].AllowsRuntimeControl())
	require.Equal(t, ControllerAccessReadOnly, entries[0].AccessMode())

	// Explicit runtime-control persists and resolves case-insensitively.
	entries, err = SaveControllerEntry("", SavedController{Name: "Router", Address: "10.0.0.2:9090", Access: "runtime-control"})
	require.NoError(t, err)
	require.Len(t, entries, 2)

	resolved, err := ResolveSavedController("router")
	require.NoError(t, err)
	require.Equal(t, "Router", resolved.Name)
	require.True(t, resolved.AllowsRuntimeControl())
	require.Equal(t, ControllerAccessRuntimeControl, resolved.AccessMode())

	_, err = ResolveSavedController("missing")
	require.Error(t, err)
}

func TestCheckControllerSuccessAuthAndUnreachable(t *testing.T) {
	i18n.Init()
	const secret = "super-secret-token"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/configs":
			_, _ = w.Write([]byte(`{"mode":"rule"}`))
		case "/version":
			_, _ = w.Write([]byte(`{"version":"v1.19.1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	ver, err := CheckController(context.Background(), MihomoEndpoint{ExternalController: server.URL, Secret: secret})
	require.NoError(t, err)
	require.Equal(t, "v1.19.1", ver)

	_, err = CheckController(context.Background(), MihomoEndpoint{ExternalController: server.URL, Secret: "wrong-secret"})
	require.ErrorIs(t, err, ErrControllerAuth)
	require.NotContains(t, err.Error(), "wrong-secret")

	// Closed server yields unreachable without leaking secret.
	server.Close()
	_, err = CheckController(context.Background(), MihomoEndpoint{ExternalController: server.URL, Secret: secret})
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrControllerAuth)
	require.NotContains(t, err.Error(), secret)
}
