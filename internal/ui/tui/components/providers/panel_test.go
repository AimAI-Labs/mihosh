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
	"github.com/charmbracelet/x/ansi"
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

func TestProviderPanelUsesGlobalBorderedTitleAndAccurateMouseHits(t *testing.T) {
	i18n.Init()
	for _, withErr := range []bool{false, true} {
		s, _ := (State{}).Show(nil, model.ProxyProvider, "")
		var listErr error
		if withErr {
			listErr = errors.New("stale warning")
		}
		s = s.Complete(messages.ProviderResultMsg{
			Kind: model.ProxyProvider, ID: s.id, Action: "list",
			Items: []model.Provider{
				{Name: "alpha", Vehicle: "HTTP", Count: 5},
				{Name: "beta", Vehicle: "File", Count: 8},
				{Name: "gamma", Vehicle: "HTTP", Count: 12},
			},
		})
		if withErr {
			s.loadErr = listErr
		}
		overlay := ansi.Strip(s.Overlay("", 80, 24))
		require.Contains(t, overlay, "╭─ "+i18n.T("providers.proxies")+" ")

		popup, _, listTop := s.layout(80, 24)
		left, top, _, _ := popup.Bounds()
		for idx := range s.items {
			s, _ = s.Input(messages.PageMouseClickMsg{X: left + 3, Y: top + listTop + idx, Width: 80, Height: 24})
			require.Equal(t, idx, s.selected)
		}
		s, _ = s.Input(messages.PageMouseClickMsg{X: max(0, left-1), Y: top, Width: 80, Height: 24})
		require.False(t, s.Open)
	}
}
