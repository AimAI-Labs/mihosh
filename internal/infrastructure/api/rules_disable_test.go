package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDisableRulesPayloadAndErrors(t *testing.T) {
	var gotMethod string
	var gotPath string
	var gotBody map[string]bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	client := NewClient(config.MihomoEndpoint{ExternalController: srv.URL}, 2000)
	require.NoError(t, client.DisableRules(map[int]bool{0: true, 4: false}))
	assert.Equal(t, http.MethodPatch, gotMethod)
	assert.Equal(t, "/rules/disable", gotPath)
	assert.Equal(t, map[string]bool{"0": true, "4": false}, gotBody)

	// Runtime-control access permits PATCH /rules/disable while read-only blocks it.
	client.UpdateAccess(srv.URL, "", ControllerAccessRuntimeControl)
	require.NoError(t, client.DisableRules(map[int]bool{1: true}))

	client.UpdateAccess(srv.URL, "", ControllerAccessReadOnly)
	require.ErrorIs(t, client.DisableRules(map[int]bool{1: true}), ErrReadOnlyController)

	// Older kernels returning 404/405 map to ErrRuleDisableUnsupported.
	unsupportedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer unsupportedSrv.Close()
	oldClient := NewClient(config.MihomoEndpoint{ExternalController: unsupportedSrv.URL}, 2000)
	err := oldClient.DisableRules(map[int]bool{0: true})
	require.ErrorIs(t, err, ErrRuleDisableUnsupported)
}
