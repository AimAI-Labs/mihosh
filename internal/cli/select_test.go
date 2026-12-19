package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
)

func TestSelectUnfixCommand(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	defer i18n.SetLanguageOverride("auto")

	var gotMethod, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.EscapedPath()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	if err := config.Save(&config.Config{
		Core: config.CoreConfig{
			Mode:               "external",
			ExternalController: srv.URL,
		},
		TestURL: "http://www.gstatic.com/generate_204",
		Timeout: 2000,
	}); err != nil {
		t.Fatalf("save config: %v", err)
	}

	cmd := newSelectCommand()
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"--unfix", "-o", "json", "Auto"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("select --unfix failed: %v", err)
	}
	if gotMethod != http.MethodDelete || gotPath != "/proxies/Auto" {
		t.Fatalf("unexpected HTTP call: %s %s", gotMethod, gotPath)
	}
	var payload map[string]string
	if err := json.Unmarshal(buf.Bytes(), &payload); err != nil {
		t.Fatalf("invalid json output %q: %v", buf.String(), err)
	}
	if payload["group"] != "Auto" || payload["unfixed"] != "true" {
		t.Fatalf("unexpected payload: %#v", payload)
	}

	// Arg validation errors.
	bad := newSelectCommand()
	bad.SetArgs([]string{"--unfix", "Auto", "HK-01"})
	if err := bad.Execute(); err == nil {
		t.Fatal("expected error when passing two args with --unfix")
	}

	missing := newSelectCommand()
	missing.SetArgs([]string{"Auto"})
	if err := missing.Execute(); err == nil {
		t.Fatal("expected error when passing one arg without --unfix")
	}
}
