package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
)

func TestUnfixProxy(t *testing.T) {
	var gotMethod, gotPath string
	status := http.StatusNoContent
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.EscapedPath()
		w.WriteHeader(status)
	}))
	defer srv.Close()

	client := NewClient(config.MihomoEndpoint{ExternalController: srv.URL}, 2000)

	if err := client.UnfixProxy("Auto Group"); err != nil {
		t.Fatalf("UnfixProxy failed: %v", err)
	}
	if gotMethod != http.MethodDelete || gotPath != "/proxies/Auto%20Group" {
		t.Fatalf("unexpected request: %s %s", gotMethod, gotPath)
	}

	for _, code := range []int{http.StatusNotFound, http.StatusMethodNotAllowed} {
		status = code
		err := client.UnfixProxy("Auto")
		if !errors.Is(err, ErrUnfixUnsupported) {
			t.Fatalf("status %d: expected ErrUnfixUnsupported, got %v", code, err)
		}
	}

	// Empty name rejected client-side.
	if err := client.UnfixProxy("  "); err == nil {
		t.Fatal("expected error for empty group name")
	}

	// Read-only blocks DELETE /proxies/{group}.
	status = http.StatusNoContent
	client.UpdateAccess(srv.URL, "", ControllerAccessReadOnly)
	if err := client.UnfixProxy("Auto"); !errors.Is(err, ErrReadOnlyController) {
		t.Fatalf("read-only: expected ErrReadOnlyController, got %v", err)
	}

	// Runtime-control allows DELETE /proxies/{group}.
	client.UpdateAccess(srv.URL, "", ControllerAccessRuntimeControl)
	if err := client.UnfixProxy("Auto"); err != nil {
		t.Fatalf("runtime-control: expected success, got %v", err)
	}
}
