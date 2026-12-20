package preferences

import (
	"sort"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/dialog"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

type aliasModalMode int

const (
	aliasModeList aliasModalMode = iota
	aliasModeForm
)

type deviceAliasEntry struct {
	IP    string
	Alias string
}

// DeviceAliasModalState holds state for the Settings -> Device Aliases editor modal.
type DeviceAliasModalState struct {
	Open       bool
	Mode       aliasModalMode
	Cursor     int
	OriginalIP string
	Field      int // 0 = IP, 1 = Alias
	IPValue    string
	AliasValue string
	FormCursor int
	StatusText string
	StatusErr  bool
}

func sortedDeviceAliases(cfg *serviceConfigAliasView) []deviceAliasEntry {
	if cfg == nil || len(cfg.DeviceAliases) == 0 {
		return nil
	}
	out := make([]deviceAliasEntry, 0, len(cfg.DeviceAliases))
	for ip, alias := range cfg.DeviceAliases {
		out = append(out, deviceAliasEntry{IP: ip, Alias: alias})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IP < out[j].IP })
	return out
}

type serviceConfigAliasView struct {
	DeviceAliases map[string]string
}

func (s State) aliasEntries() []deviceAliasEntry {
	if s.Config == nil {
		return nil
	}
	return sortedDeviceAliases(&serviceConfigAliasView{DeviceAliases: s.Config.DeviceAliases})
}

// OpenDeviceAliasModal opens the device alias manager modal on the Mihosh settings tab.
func (s State) OpenDeviceAliasModal() State {
	s.deviceAliasModal = DeviceAliasModalState{
		Open: true,
		Mode: aliasModeList,
	}
	return s
}

func (s State) handleDeviceAliasKey(msg tea.KeyMsg) (State, tea.Cmd) {
	m := &s.deviceAliasModal
	if m.Mode == aliasModeForm {
		return s.handleDeviceAliasFormKey(msg)
	}
	entries := s.aliasEntries()
	switch {
	case key.Matches(msg, common.Keys.Escape), msg.String() == "q":
		s.deviceAliasModal = DeviceAliasModalState{}
		return s, nil
	case key.Matches(msg, common.Keys.Up):
		if m.Cursor > 0 {
			m.Cursor--
		}
	case key.Matches(msg, common.Keys.Down):
		if m.Cursor < len(entries)-1 {
			m.Cursor++
		}
	case msg.String() == "n":
		m.Mode = aliasModeForm
		m.OriginalIP = ""
		m.Field = 0
		m.IPValue = ""
		m.AliasValue = ""
		m.FormCursor = 0
		m.StatusText = ""
		m.StatusErr = false
	case msg.String() == "e", key.Matches(msg, common.Keys.Enter):
		if len(entries) == 0 {
			m.Mode = aliasModeForm
			m.OriginalIP = ""
			m.Field = 0
			m.IPValue = ""
			m.AliasValue = ""
			m.FormCursor = 0
			m.StatusText = ""
			m.StatusErr = false
			return s, nil
		}
		entry := entries[min(m.Cursor, len(entries)-1)]
		m.Mode = aliasModeForm
		m.OriginalIP = entry.IP
		m.Field = 1
		m.IPValue = entry.IP
		m.AliasValue = entry.Alias
		m.FormCursor = len([]rune(entry.Alias))
		m.StatusText = ""
		m.StatusErr = false
	case msg.String() == "d":
		if len(entries) == 0 || s.configSvc == nil {
			return s, nil
		}
		entry := entries[min(m.Cursor, len(entries)-1)]
		if _, err := s.configSvc.DeleteDeviceAlias(entry.IP); err != nil {
			m.StatusText = err.Error()
			m.StatusErr = true
			return s, nil
		}
		s.reloadConfig()
		m.StatusText = i18n.Tf("settings.alias.deleted", entry.IP)
		m.StatusErr = false
		if m.Cursor >= len(s.aliasEntries()) && m.Cursor > 0 {
			m.Cursor--
		}
		return s, noticeCmd(m.StatusText, messages.NoticeSuccess)
	}
	return s, nil
}

func (s State) handleDeviceAliasFormKey(msg tea.KeyMsg) (State, tea.Cmd) {
	m := &s.deviceAliasModal
	switch {
	case key.Matches(msg, common.Keys.Escape):
		m.Mode = aliasModeList
		m.StatusText = ""
		m.StatusErr = false
		return s, nil
	case msg.String() == "tab", msg.String() == "shift+tab", msg.Type == tea.KeyUp, msg.Type == tea.KeyDown:
		if m.Field == 0 {
			m.Field = 1
			m.FormCursor = len([]rune(m.AliasValue))
		} else {
			m.Field = 0
			m.FormCursor = len([]rune(m.IPValue))
		}
		return s, nil
	case key.Matches(msg, common.Keys.Enter):
		if s.configSvc == nil {
			m.StatusText = i18n.T("settings.toast.save_failed")
			m.StatusErr = true
			return s, nil
		}
		ip := strings.TrimSpace(m.IPValue)
		alias := strings.TrimSpace(m.AliasValue)
		if m.OriginalIP != "" && m.OriginalIP != ip {
			_, _ = s.configSvc.DeleteDeviceAlias(m.OriginalIP)
		}
		if _, err := s.configSvc.SetDeviceAlias(ip, alias); err != nil {
			m.StatusText = err.Error()
			m.StatusErr = true
			return s, nil
		}
		s.reloadConfig()
		m.Mode = aliasModeList
		m.StatusText = i18n.Tf("settings.alias.saved", ip)
		m.StatusErr = false
		return s, noticeCmd(m.StatusText, messages.NoticeSuccess)
	default:
		if m.Field == 0 {
			editTextInput(&m.IPValue, &m.FormCursor, msg)
		} else {
			editTextInput(&m.AliasValue, &m.FormCursor, msg)
		}
	}
	return s, nil
}

func (s State) handleDeviceAliasScroll(up bool) State {
	if s.deviceAliasModal.Mode != aliasModeList {
		return s
	}
	if up && s.deviceAliasModal.Cursor > 0 {
		s.deviceAliasModal.Cursor--
	} else if !up && s.deviceAliasModal.Cursor < len(s.aliasEntries())-1 {
		s.deviceAliasModal.Cursor++
	}
	return s
}

func (s State) handleDeviceAliasClick(x, y, width, height int) (State, tea.Cmd) {
	modal := buildDeviceAliasModal(s.ToPageState(s.Config), width, height)
	if modal.ClickOutside(x, y) {
		s.deviceAliasModal = DeviceAliasModalState{}
		return s, nil
	}
	if keyMsg, ok := modal.HitHint(x, y); ok {
		return s.handleDeviceAliasKey(keyMsg)
	}
	if row, ok := modal.BodyRowAt(x, y); ok {
		if s.deviceAliasModal.Mode == aliasModeList {
			entries := s.aliasEntries()
			if row >= 0 && row < len(entries) {
				s.deviceAliasModal.Cursor = row
				return s.handleDeviceAliasKey(tea.KeyMsg{Type: tea.KeyEnter})
			}
		} else if s.deviceAliasModal.Mode == aliasModeForm && row >= 0 && row < 4 {
			if row < 2 {
				s.deviceAliasModal.Field = 0
				s.deviceAliasModal.FormCursor = len([]rune(s.deviceAliasModal.IPValue))
			} else {
				s.deviceAliasModal.Field = 1
				s.deviceAliasModal.FormCursor = len([]rune(s.deviceAliasModal.AliasValue))
			}
		}
	}
	return s, nil
}

func (d deviceAliasDialog) Overlay(base string) string {
	return d.ModalLayout.Overlay(base)
}

type deviceAliasDialog struct {
	dialog.ModalLayout
}
