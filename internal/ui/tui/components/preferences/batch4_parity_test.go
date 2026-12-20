package preferences

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func TestBatch4DeviceAliasModalAndUpdateCheckKey(t *testing.T) {
	i18n.Init()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	cfgSvc := service.NewConfigService()
	s := NewState(cfgSvc, nil)

	// 'c' emits CheckUpdateRequestedMsg
	_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	require.NotNil(t, cmd)
	_, ok := cmd().(messages.CheckUpdateRequestedMsg)
	assert.True(t, ok)

	// Open device alias modal, add 192.168.1.10 -> Laptop, then delete
	s = s.OpenDeviceAliasModal()
	assert.True(t, s.InputCapture().Modal)
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	assert.Equal(t, aliasModeForm, s.deviceAliasModal.Mode)
	s.deviceAliasModal.IPValue = "192.168.1.10"
	s.deviceAliasModal.AliasValue = "Laptop"
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	assert.Equal(t, aliasModeList, s.deviceAliasModal.Mode)
	require.NotNil(t, s.Config)
	assert.Equal(t, "Laptop", s.Config.DeviceAliases["192.168.1.10"])

	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	assert.Empty(t, s.Config.DeviceAliases)
}
