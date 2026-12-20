package core

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

var downloadRoutes = []string{"auto", "proxy", "accelerator", "direct"}

func (s State) downloadRouteIndex() int {
	return max(0, slices.Index(downloadRoutes, s.downloadRoute))
}

func (s State) editForm(kind string) (State, tea.Cmd) {
	if s.Editing {
		return s, nil
	}
	s.menuClicks = common.DoubleClickDetector[string]{}
	if !s.Busy {
		s.Err, s.task = nil, ""
	}
	s.formErr = nil
	s.dialogScroll, s.formFollowFocus = 0, true
	s.formSelection, s.formScroll = s.selected, s.scroll
	s.form, s.Editing, s.choice = kind, true, 0
	s.fields, s.args = nil, nil
	s.focus = 0
	if kind == "download-route" {
		s.choice = s.downloadRouteIndex()
		for _, route := range downloadRoutes {
			label := i18n.T("core.download_route." + route)
			if route != "auto" {
				label = i18n.Tf("core.download_route.preferred", label)
			}
			s.args = append(s.args, label)
		}
		return s, nil
	}
	if kind == "geo-update" {
		if s.selected >= 0 && s.selected < len(s.geoFiles) {
			s.args = []string{s.geoFiles[s.selected].Key}
		}
		return s, nil
	}
	if kind == "details" {
		s.formFollowFocus = false
		return s, nil
	}
	if isChoiceForm(kind) || kind == "delete-picker" {
		return s, nil
	}
	if kind != "network" {
		count := 1
		if kind == "import" || kind == "external" {
			count = 3
		}

		s.fields = make([]textinput.Model, count)
		for i := range s.fields {
			s.fields[i] = textinput.New()
			s.fields[i].CharLimit = 2048
			s.fields[i].Width = 50
		}
		switch kind {
		case "version":
			s.fields[0].SetValue(s.Release.Tag)
		case "import":
			s.fields[1].SetValue(s.Release.Tag)
		case "external":
			cfg, _ := service.Load()
			if cfg != nil {
				s.fields[0].SetValue(cfg.Core.ExternalController)
				s.fields[1].SetValue(cfg.Core.ExternalSecret)
			}
			s.fields[1].EchoMode = textinput.EchoPassword
			s.fields[2].SetValue("7890")
			if cfg != nil && cfg.Core.ExternalMixedPort > 0 {
				s.fields[2].SetValue(strconv.Itoa(cfg.Core.ExternalMixedPort))
			}
		}
		s.fields[0].Focus()
		return s, textinput.Blink
	}
	cfg, err := service.Load()
	if err != nil {
		c := service.DefaultConfig
		cfg = &c
	}
	s.fields = make([]textinput.Model, 3)
	for i := range s.fields {
		s.fields[i] = textinput.New()
		s.fields[i].CharLimit = 2048
		s.fields[i].Width = 50
	}
	s.fields[0].SetValue(cfg.Core.Proxy)
	s.fields[0].EchoMode = textinput.EchoPassword
	gateways := cfg.Core.Accelerators
	if gateways == nil {
		gateways = service.DefaultAccelerators()
	}
	s.networkForm.configured = gateways
	s.networkForm.ctx, s.networkForm.cancel = context.WithCancel(context.Background())
	var urls []string
	for _, a := range gateways {
		urls = append(urls, a.URL)
	}
	s.fields[acceleratorField].SetValue(strings.Join(urls, ","))
	timeout := cfg.Core.DownloadTimeoutSeconds
	if timeout == 0 {
		timeout = 600
	}
	s.fields[2].SetValue(strconv.Itoa(timeout))
	s.fields[0].Focus()
	return s, textinput.Blink
}

func (s State) openDeleteVersion() (State, tea.Cmd) {
	if s.busy() || s.Editing {
		return s, nil
	}
	var versions []string
	for _, version := range s.Status.Installed {
		if version != s.Status.Version {
			versions = append(versions, version)
		}
	}
	if len(versions) == 0 {
		return s, func() tea.Msg {
			return messages.NoticeMsg{Text: i18n.T("core.catalog.delete_empty"), Level: messages.NoticeInfo}
		}
	}
	s, _ = s.editForm("delete-picker")
	s.args = versions
	if index := slices.Index(versions, s.Release.Version()); index >= 0 {
		s.choice = index
	}
	return s, nil
}

func (s State) confirmDeleteVersion(index int) (State, tea.Cmd) {
	version := s.args[index]
	s = s.closeForm()
	s, _ = s.editForm("delete-version")
	s.args = []string{version}
	return s, nil
}

func (s State) submitPicker(index int) (State, tea.Cmd) {
	if s.form == "delete-picker" {
		return s.confirmDeleteVersion(index)
	}
	if s.busy() {
		return s, nil
	}
	if index == s.downloadRouteIndex() {
		return s.closeForm(), nil
	}
	s = s.closeForm()
	s.args = []string{downloadRoutes[index]}
	return s.begin("download-route")
}

func isChoiceForm(kind string) bool {
	switch kind {
	case "configure", "recover", "geo-update", "basic-config", "stop", "restart", "delete-version", "install":
		return true
	default:
		return strings.HasPrefix(kind, "api:")
	}
}

func (s State) updateForm(msg tea.KeyMsg) (State, tea.Cmd) {
	s.networkForm.clicks = common.DoubleClickDetector[struct{}]{}
	if s.form == "delete-picker" || s.form == "download-route" {
		s.formFollowFocus = true
		switch msg.String() {
		case "esc":
			return s.closeForm(), nil
		case "up", "k":
			s.choice = max(0, s.choice-1)
		case "down", "j":
			s.choice = min(len(s.args)-1, s.choice+1)
		case "enter":
			return s.submitPicker(s.choice)
		}
		return s, nil
	}
	if s.form == "details" {
		switch msg.String() {
		case "esc", "enter":
			s.externalLogsMode = false
			return s.closeForm(), nil
		case "L":
			if runtime.GOOS == "linux" && s.Status.Mode == "external" {
				s.externalLogsMode = !s.externalLogsMode
				s.dialogScroll = 0
				if s.externalLogsMode {
					return s, func() tea.Msg {
						out, err := service.FetchServiceLogs(context.Background(), false, "mihomo.service", 200)
						return messages.CoreServiceLogMsg{Unit: "external:mihomo.service", Output: out, Err: err}
					}
				}
			}
		case "up", "k", "down", "j":
			page, _ := s.formDialog(s.viewWidth, s.viewHeight)
			delta := 1
			if msg.String() == "up" || msg.String() == "k" {
				delta = -1
			}
			s.dialogScroll = min(max(0, page.scrollOffset+delta), page.maxScroll)
		}
		return s, nil
	}
	s.formFollowFocus = true
	if s.operationBusy(s.form) && s.form != "network" && msg.String() == "enter" {
		return s, nil
	}
	if isChoiceForm(s.form) {
		switch msg.String() {
		case "esc":
			return s.closeForm(), nil
		case "enter":
			return s.submitChoice()
		}
		return s, nil
	}
	if s.form == "network" && s.focus == acceleratorField {
		index := s.selectedAccelerator()
		switch msg.String() {
		case "up":
			return s.selectAccelerator((max(0, index) + len(acceleratorPresets) - 1) % len(acceleratorPresets)), nil
		case "down":
			return s.selectAccelerator((index + 1) % len(acceleratorPresets)), nil
		case "ctrl+t":
			return s.probeAccelerator(index)
		}
	}
	switch msg.String() {
	case "esc":
		return s.closeForm(), nil
	case "tab", "shift+tab":
		s.fields[s.focus].Blur()
		delta := 1
		if msg.String() == "shift+tab" {
			delta = -1
		}
		s.focus = (s.focus + delta + len(s.fields)) % len(s.fields)
		return s, s.fields[s.focus].Focus()
	case "enter":
		if s.form != "network" {
			args := make([]string, 0, len(s.fields))
			for _, f := range s.fields {
				value := strings.TrimSpace(f.Value())
				if s.form == "external" && len(args) == 1 {
					value = f.Value()
				}

				args = append(args, value)
			}
			action := "release"
			if s.form == "import" {
				action = "import"
			}
			if s.form == "external" {
				if args[0] != "" {
					port, err := strconv.Atoi(args[2])
					if err != nil || port < 1 || port > 65535 {
						s.formErr = errors.New(i18n.T("core.form.invalid_proxy_port"))
						return s, nil
					}
				}
				action = "connect"
			}
			s = s.closeForm()
			s.args = args
			return s.begin(action)
		}
		timeout, err := strconv.Atoi(s.fields[2].Value())
		if err != nil {
			s.formErr = err
			return s, nil
		}
		err = s.svc.SaveNetwork(s.fields[0].Value(), s.configuredAccelerators(), timeout)
		s.formErr = err
		if err == nil {
			s = s.closeForm()
		}
		return s, nil
	}
	var cmd tea.Cmd
	if s.form == "external" && s.focus == 2 {
		s.formErr = nil
	}
	s.fields[s.focus], cmd = s.fields[s.focus].Update(msg)
	return s, cmd
}

func (s State) closeForm() State {
	s.networkForm.close()
	s.selected, s.scroll = s.formSelection, s.formScroll
	s.Editing, s.form = false, ""
	s.formRelease = service.Release{}
	s.fields, s.args, s.formErr = nil, nil, nil
	s.focus, s.choice, s.formSelection, s.formScroll = 0, 0, 0, 0
	s.dialogScroll, s.formFollowFocus = 0, false
	return s
}

func (s State) submitChoice() (State, tea.Cmd) {
	if s.operationBusy(s.form) {
		return s, nil
	}
	action := s.form
	args := append([]string(nil), s.args...)
	release := s.formRelease
	s = s.closeForm()
	if action == "install" {
		if s.releaseInstalled(release.Version()) {
			return s, nil
		}
		s.Release = release
	}
	if action == "geo-update" || action == "delete-version" {
		s.args = args
	}
	if id, ok := strings.CutPrefix(action, "api:"); ok {
		return s.runCoreAPIAction(id)
	}
	return s.begin(action)
}
