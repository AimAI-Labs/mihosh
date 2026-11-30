package sub

import (
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	tea "github.com/charmbracelet/bubbletea"
)

func copySourceCmd(value string) tea.Cmd {
	return func() tea.Msg {
		return messages.SubSourceCopiedMsg{Success: common.WriteClipboard(strings.TrimSpace(value))}
	}
}
