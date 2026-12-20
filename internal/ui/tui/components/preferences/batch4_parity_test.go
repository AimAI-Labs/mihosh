package preferences

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
)

func TestBatch4SyncModalRedactAndPullRevision(t *testing.T) {
	i18n.Init()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	s := NewState(service.NewConfigService(), nil)
	s = s.OpenSyncModal()
	assert.False(t, s.syncModal.NoRedact)

	// Toggle redaction off with 'r'
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	assert.True(t, s.syncModal.NoRedact)

	// Move cursor to Pull (index 3) and press Enter -> enters syncModePullRevision
	s.syncModal.Cursor = 3
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	assert.Equal(t, syncModePullRevision, s.syncModal.Mode)
	assert.True(t, s.InputCapture().Active)
	assert.True(t, s.InputCapture().Modal)
	assert.True(t, s.InputCapture().Help)
	// Typing invalid revision keeps modal open with error
	s.syncModal.InputValue = "-1"
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	assert.True(t, s.syncModal.StatusErr)
	assert.Equal(t, syncModePullRevision, s.syncModal.Mode)
}
