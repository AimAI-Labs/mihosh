package controllers

import (
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
)

func TestRenamingCurrentControllerKeepsItsSessionAndDeletionGuard(t *testing.T) {
	for _, tc := range []struct {
		name   string
		secret string
	}{
		{"rename", "old-fixture"},
		{"rename and secret", "new-fixture"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
			current := service.SavedController{Name: "Old", Address: "http://127.0.0.1:9090", Secret: "old-fixture"}
			_, err := service.SaveControllerEntry("", current)
			require.NoError(t, err)
			s, list := (State{Current: current}).Show()
			s = s.Listed(list().(messages.ControllersListedMsg))
			s, _ = s.edit(current)
			s.editor.fields[0].SetValue("Renamed")
			s.editor.fields[2].SetValue(tc.secret)
			s, save := s.save()
			s, _ = s.Key(tea.KeyMsg{Type: tea.KeyEsc})
			s = s.Listed(save().(messages.ControllersListedMsg))
			require.Equal(t, "Renamed", s.Current.Name)
			require.Equal(t, current.Secret, s.Current.Secret)
			require.Equal(t, 1, s.selected)
			s, remove := s.removeSelected()
			require.Nil(t, remove)
			s, pick := s.pick()
			if tc.secret != current.Secret {
				require.NotNil(t, pick)
				require.Equal(t, "new-fixture", pick().(messages.ControllerPickedMsg).Entry.Secret)
			} else {
				require.Nil(t, pick)
				require.False(t, s.Open)
			}
		})
	}
}
