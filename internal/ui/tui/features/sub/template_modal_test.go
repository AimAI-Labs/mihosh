package sub

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSubTemplateModalFlow(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	defer i18n.SetLanguageOverride("auto")

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)

	s := NewState(service.NewProfileService(nil))

	// 'T' opens template modal and captures input.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'T'}})
	require.True(t, s.template.open)
	assert.True(t, s.Querying())
	assert.True(t, s.InputCapture().Modal)
	assert.Contains(t, RenderSubPage(s.ToPageState(90, 26)), "New Local Profile from Template")

	// Empty Enter shows validation error without closing.
	s, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	assert.Nil(t, cmd)
	assert.True(t, s.template.open)
	assert.NotEmpty(t, s.template.errText)

	// Type name and submit.
	for _, r := range "my-tpl" {
		s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	s, cmd = s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	msg, ok := cmd().(templateCreatedMsg)
	require.True(t, ok)
	require.NoError(t, msg.err)
	assert.Equal(t, "my-tpl", msg.name)

	s, _ = s.Update(msg)
	assert.False(t, s.template.open)

	// Esc closes cleanly.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'T'}})
	require.True(t, s.template.open)
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEsc})
	assert.False(t, s.template.open)
}
