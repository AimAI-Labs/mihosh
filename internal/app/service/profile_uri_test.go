package service

import (
	"os"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProfileServiceURIAndTemplate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)

	svc := NewProfileService(nil)

	// Plaintext URI auto-routed through AddProfile.
	uri := "hy2://secret@hy.example.com:443?sni=hy.example.com#my-hy2"
	pURI, err := svc.AddProfile("My URI Node", profile.SubSource{Kind: profile.SourceLocal, Path: uri})
	require.NoError(t, err)
	assert.Equal(t, profile.SourceLocal, pURI.Source.Kind)
	rawURI, err := os.ReadFile(pURI.Source.Path)
	require.NoError(t, err)
	assert.Contains(t, string(rawURI), "hysteria2")
	assert.Contains(t, string(rawURI), "my-hy2")

	// Built-in starter template profile.
	pTpl, err := svc.AddProfileFromTemplate("Starter")
	require.NoError(t, err)
	assert.Equal(t, profile.SourceLocal, pTpl.Source.Kind)
	rawTpl, err := os.ReadFile(pTpl.Source.Path)
	require.NoError(t, err)
	assert.Contains(t, string(rawTpl), "proxy-groups:")
	assert.Contains(t, string(rawTpl), "MATCH,Proxy")

	// Duplicate name is rejected.
	_, err = svc.AddProfileFromTemplate("starter")
	assert.ErrorIs(t, err, ErrDuplicateProfileName)
}
