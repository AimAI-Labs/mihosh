package core

import (
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	tea "github.com/charmbracelet/bubbletea"
)

type actionItem struct {
	key, action string
}

var tabs = []string{"advanced", "versions", "advanced", "geo", "mihomo"}
var tabOrder = []int{0, 1, 4}

func (s State) isAdvancedPage() bool  { return s.tab == 0 || s.tab == 2 }
func (s State) isDownloadsPage() bool { return s.tab == 1 || s.tab == 3 }

func (s State) primaryAction() actionItem {
	switch {
	case s.Status.Mode != "managed" && s.connected:
		return actionItem{"u", "external"}
	case s.Status.Mode != "managed" || s.Status.Version == "":
		return actionItem{"o", "setup"}
	case !s.Status.Running:
		return actionItem{"s", "start"}
	default:
		return actionItem{"f", "details"}
	}
}

func (s State) actions() []actionItem {
	switch s.tab {
	case 1:
		return []actionItem{{"v", "check"}, {"g", "upgrade"}, {"b", "rollback"}, {"t", "version"}, {"i", "install"}, {"a", "activate"}, {"l", "import"}}
	case 3:
		items := make([]actionItem, len(s.geoFiles))
		for i := range items {
			items[i] = actionItem{"enter", "geo-update"}
		}
		return items
	}
	run, proxy, maintenance := s.advancedActions()
	return append(append(run, proxy...), maintenance...)
}

func (s State) advancedActions() (running, proxy, maintenance []actionItem) {
	primary := s.primaryAction()
	running = []actionItem{primary}
	if s.connectionChecked && !s.connected {
		running = append(running, actionItem{"d", "doctor"})
	} else {
		maintenance = append(maintenance, actionItem{"d", "doctor"})
	}
	run := actionItem{"s", "start"}
	if s.Status.Running {
		run = actionItem{"x", "stop"}
	}
	others := []actionItem{{"o", "setup"}, {"u", "external"}}
	if s.Status.Mode == "managed" && s.Status.Version != "" {
		others = []actionItem{run}
		if s.Status.Running {
			others = append(others, actionItem{"z", "restart"})
		}
		others = append(others, actionItem{"u", "external"})
	}
	others = append(others, actionItem{"h", "service"}, actionItem{"f", "details"})
	for _, item := range others {
		if item.action != primary.action {
			running = append(running, item)
		}
	}
	proxy = []actionItem{{"y", "system-proxy"}}
	if s.Status.Mode == "managed" {
		proxy = append(proxy, actionItem{"n", "tun"})
	}
	proxy = append(proxy, actionItem{"w", "shell-proxy"})
	if s.Status.Mode == "managed" || s.Status.RecoveryPending {
		maintenance = append(maintenance, actionItem{"c", "recover"})
	}
	if s.Status.Mode == "managed" {
		maintenance = append(maintenance, actionItem{"B", "basic-config"})
	} else {
		maintenance = append(maintenance, actionItem{"m", "configure"})
	}
	if s.connected {
		maintenance = append(maintenance, actionItem{"R", "api:reload"}, actionItem{"D", "api:flush_dns"}, actionItem{"F", "api:flush_fakeip"})
		if s.Status.Mode != "managed" {
			maintenance = append(maintenance,
				actionItem{"Z", "api:restart"},
				actionItem{"A", "api:upgrade_auto"},
				actionItem{"U", "api:upgrade_release"},
				actionItem{"P", "api:upgrade_alpha"},
				actionItem{"G", "api:update_geo"},
			)
		}
	}
	return running, proxy, maintenance
}

func (s State) switchValue(action string) (bool, bool) {
	switch action {
	case "system-proxy":
		return s.Status.SystemProxy, true
	case "tun":
		return s.Status.TUN, true
	case "shell-proxy":
		return s.Status.ShellProxy, true
	default:
		return false, false
	}
}

func (s State) switchUnavailable(action string) string {
	if action != "system-proxy" && action != "tun" {
		return ""
	}
	if s.Status.Mode != "managed" {
		return "core.switch.managed_only"
	}
	if action == "system-proxy" {
		if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
			return "core.switch.gnome_only"
		}
		return ""
	}
	if runtime.GOOS != "linux" {
		return "core.switch.linux_only"
	}
	return ""
}

func (s State) setSwitchAction(action string, target bool) (State, tea.Cmd) {
	current, ok := s.switchValue(action)
	if !ok || target == current || s.busy() || s.switchUnavailable(action) != "" {
		return s, nil
	}
	s.args = []string{strconv.FormatBool(target)}
	return s.begin(action)
}

func (s State) toggleSwitch(action string) (State, tea.Cmd) {
	current, ok := s.switchValue(action)
	if !ok {
		return s, nil
	}
	return s.setSwitchAction(action, !current)
}

func (s State) choose(action string) (State, tea.Cmd) {
	switch action {
	case "doctor":
		return s.openDoctor()
	case "geo-update":
		if s.selected < 0 || s.selected >= len(s.geoFiles) || !s.geoFiles[s.selected].Updatable {
			return s, nil
		}
		return s.editForm(action)
	case "system-proxy", "tun", "shell-proxy":
		return s.toggleSwitch(action)
	case "service":
		return s.openServiceStatus()
	case "network", "version", "import", "external", "details", "configure", "recover", "basic-config", "stop", "restart":
		return s.editForm(action)
	default:
		if strings.HasPrefix(action, "api:") {
			return s.editForm(action)
		}
		return s.begin(action)
	}
}

func (s State) selectTab(tab int) State {
	s.menuClicks = common.DoubleClickDetector[string]{}
	s.serviceSelection = serviceStatusSelection{}
	s.editor = s.editor.CancelEdit()
	s.tab = (tab + len(tabs)) % len(tabs)
	s.selected, s.scroll, s.serviceScroll = 0, 0, 0
	s.serviceFocus, s.pendingServiceFocus, s.serviceActionIdx = false, false, 0
	s.followSelection = true
	if s.tab == 1 {
		index, _ := s.releaseIndex(s.Release.Tag)
		s = s.selectRelease(index)
	}
	return s
}

func (s State) stepTab(delta int) (State, tea.Cmd) {
	active := s.tab
	if s.isDownloadsPage() {
		active = 1
	}
	index := max(0, slices.Index(tabOrder, active))
	return s.openTab(tabOrder[(index+delta+len(tabOrder))%len(tabOrder)])
}

func (s State) runCoreAPIAction(id string) (State, tea.Cmd) {
	if s.busy() || !s.connected {
		return s, nil
	}
	var cmd tea.Cmd
	s.editor, cmd = s.editor.RunCoreAction(id)
	return s, cmd
}
