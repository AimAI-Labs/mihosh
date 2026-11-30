package providers

import (
	"errors"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
)

func TestProviderPanelKeepsPreviousRowsOnFailure(t *testing.T) {
	i18n.Init()
	s, cmd := (State{}).Show(nil, model.ProxyProvider, "local cache")
	require.NotNil(t, cmd)
	stamp := time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)
	s = s.Complete(messages.ProviderResultMsg{
		Kind: model.ProxyProvider, ID: s.id, Action: "list",
		Items: []model.Provider{
			{Name: "built-in", Vehicle: "Compatible"},
			{Name: "local cache", Vehicle: "File", Count: 10, UpdatedAt: stamp},
			{Name: "subscription", Vehicle: "HTTP", Count: 20},
		},
	})
	require.Equal(t, 1, s.selected)
	s, cmd = s.Input(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	require.NotNil(t, cmd)
	s = s.Complete(messages.ProviderResultMsg{
		Kind: model.ProxyProvider, ID: s.id, Action: "update", Name: "local cache", ActionErr: errors.New("offline"),
	})
	require.Equal(t, stamp, s.items[1].UpdatedAt)
	require.Contains(t, s.Overlay("", 80, 24), i18n.T("providers.update_failed"))
	s, _ = s.Input(tea.KeyMsg{Type: tea.KeyUp})
	_, cmd = s.Input(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	require.Nil(t, cmd)

	s, _ = s.Input(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	s = s.Complete(messages.ProviderResultMsg{Kind: model.ProxyProvider, ID: s.id, ListErr: errors.New("offline")})
	require.Len(t, s.items, 3)
	require.Contains(t, s.Overlay("", 80, 24), i18n.T("providers.unreadable"))
}

func TestProviderPanelDistinguishesUnsupportedAndEmpty(t *testing.T) {
	for _, tc := range []struct {
		err error
		key string
	}{
		{nil, "providers.empty"},
		{service.ErrProvidersUnsupported, "providers.unsupported"},
	} {
		s, _ := (State{}).Show(nil, model.RuleProvider, "")
		s = s.Complete(messages.ProviderResultMsg{Kind: model.RuleProvider, ID: s.id, ListErr: tc.err})
		require.Contains(t, s.Overlay("", 80, 24), i18n.T(tc.key))
		require.Len(t, s.Hints(), 3)
	}
}
