package trace

import (
	"context"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// JumpGroupMsg requests navigating to the matched policy group on the Nodes page.
type JumpGroupMsg struct {
	Group string
}

// QuickRuleMsg requests opening a rule creation dialog prefilled with Target.
type QuickRuleMsg struct {
	Target string
}

type traceResultMsg struct {
	id     uint64
	report *service.TraceReport
	err    error
}

type traceUnfixMsg struct {
	group string
	err   error
}

const (
	traceFieldTarget  = 0
	traceFieldType    = 1
	traceFieldPort    = 2
	traceFieldProcess = 3
	traceFieldCount   = 4
)

// State owns the modal state for the full-path routing X-ray diagnostic.
type State struct {
	Open          bool
	input         common.TextInput
	portInput     common.TextInput
	processInput  common.TextInput
	recordTypeIdx int
	editField     int
	editing       bool
	busy          bool
	probing       bool
	report        *service.TraceReport
	errText       string
	scroll        int
	request       uint64
	client        *service.Client
	proxyURL      string
	timeout       int
	readOnly      bool
	remote        bool
}

func (s *State) ensureInputs() {
	if s.input.Model == nil {
		ti := textinput.New()
		ti.Prompt = "> "
		ti.CharLimit = 256
		ti.Placeholder = i18n.T("trace.placeholder")
		s.input = common.TextInput{Model: &ti}
	}
	if s.portInput.Model == nil {
		pi := textinput.New()
		pi.Prompt = ""
		pi.CharLimit = 5
		pi.Placeholder = "443"
		s.portInput = common.TextInput{Model: &pi}
	}
	if s.processInput.Model == nil {
		pr := textinput.New()
		pr.Prompt = ""
		pr.CharLimit = 128
		pr.Placeholder = "curl"
		s.processInput = common.TextInput{Model: &pr}
	}
}

func (s State) currentRecordType() string {
	types := model.DNSRecordTypes
	if len(types) == 0 {
		return "A"
	}
	idx := s.recordTypeIdx
	if idx < 0 || idx >= len(types) {
		idx = 0
	}
	return types[idx]
}

func (s *State) focusField(field int) tea.Cmd {
	s.ensureInputs()
	s.editField = (field + traceFieldCount) % traceFieldCount
	s.input.Blur()
	s.portInput.Blur()
	s.processInput.Blur()
	switch s.editField {
	case traceFieldTarget:
		s.input.Focus()
		return textinput.Blink
	case traceFieldPort:
		s.portInput.Focus()
		return textinput.Blink
	case traceFieldProcess:
		s.processInput.Focus()
		return textinput.Blink
	default:
		return nil
	}
}

func (s *State) blurAll() {
	s.input.Blur()
	s.portInput.Blur()
	s.processInput.Blur()
}

// NewState initializes a closed trace modal state.
func NewState(client *service.Client, proxyURL string, timeout int) State {
	return State{
		client:   client,
		proxyURL: proxyURL,
		timeout:  timeout,
	}
}

// Configure updates controller binding and access guards.
func (s State) Configure(client *service.Client, proxyURL string, timeout int, readOnly, remote bool) State {
	s.client = client
	s.proxyURL = proxyURL
	s.timeout = timeout
	s.readOnly = readOnly
	s.remote = remote
	return s
}

// Show opens the trace modal prefilled with target and runs a read-only trace if target is non-empty.
func (s State) Show(target string) (State, tea.Cmd) {
	s.ensureInputs()
	trimmed := strings.TrimSpace(target)
	s.Open = true
	s.scroll = 0
	s.errText = ""
	s.input.Edit().SetValue(trimmed)
	s.input.Placeholder = i18n.T("trace.placeholder")
	if trimmed == "" {
		s.editing = true
		s.report = nil
		return s, s.focusField(traceFieldTarget)
	}
	s.editing = false
	s.blurAll()
	return s.startTrace(trimmed, false)
}

// Close closes the trace modal and invalidates any in-flight trace request.
func (s State) Close() State {
	s.Open = false
	s.editing = false
	s.busy = false
	s.probing = false
	s.blurAll()
	s.request++
	return s
}

func (s State) startTrace(target string, probe bool) (State, tea.Cmd) {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		s.errText = i18n.T("trace.err_empty")
		return s, nil
	}
	s.request++
	id := s.request
	s.busy = true
	s.probing = probe
	s.errText = ""
	s.scroll = 0
	client := s.client
	proxyURL := s.proxyURL
	timeout := s.timeout
	remote := s.remote
	recordType := s.currentRecordType()
	port := strings.TrimSpace(s.portInput.Value())
	process := strings.TrimSpace(s.processInput.Value())
	return s, func() tea.Msg {
		var chains []service.ProxyChain
		if !remote {
			if edits, err := service.ReadChainEdits(); err == nil {
				chains = edits.Chains
			}
		}
		report, err := service.TraceRoute(context.Background(), client, proxyURL, chains, service.TraceRequest{
			Target:     trimmed,
			RecordType: recordType,
			Port:       port,
			Process:    process,
			Probe:      probe,
			Timeout:    timeout,
		})
		return traceResultMsg{id: id, report: report, err: err}
	}
}

func (s State) firstFixedGroup() string {
	if s.report == nil {
		return ""
	}
	for _, hop := range s.report.Chain {
		if hop.Fixed != "" {
			return hop.Name
		}
	}
	return ""
}

func (s State) matchedGroup() string {
	if s.report == nil || len(s.report.Chain) == 0 {
		return ""
	}
	return s.report.Chain[0].Name
}

// Update handles trace modal async messages.
func (s State) Update(msg tea.Msg) (State, tea.Cmd) {
	switch msg := msg.(type) {
	case traceResultMsg:
		if !s.Open || msg.id != s.request {
			return s, nil
		}
		s.busy = false
		s.probing = false
		if msg.err != nil {
			s.errText = msg.err.Error()
			return s, nil
		}
		s.report = msg.report
		s.errText = ""
		return s, nil

	case traceUnfixMsg:
		if !s.Open {
			return s, nil
		}
		if msg.err != nil {
			return s, func() tea.Msg {
				return messages.NoticeMsg{Text: msg.err.Error(), Level: messages.NoticeWarning}
			}
		}
		next, cmd := s.startTrace(s.input.Value(), false)
		return next, tea.Batch(cmd, func() tea.Msg {
			return messages.NoticeMsg{Text: i18n.Tf("nodes.unfix.success", msg.group), Level: messages.NoticeSuccess}
		})
	}
	if s.editing && s.Open {
		var cmd tea.Cmd
		switch s.editField {
		case traceFieldTarget:
			s.input, cmd = s.input.Update(msg)
		case traceFieldPort:
			s.portInput, cmd = s.portInput.Update(msg)
		case traceFieldProcess:
			s.processInput, cmd = s.processInput.Update(msg)
		}
		return s, cmd
	}
	return s, nil
}

// Key handles keyboard input while the trace modal is open.
func (s State) Key(msg tea.KeyMsg) (State, tea.Cmd) {
	if s.editing {
		switch msg.Type {
		case tea.KeyEsc:
			if s.report != nil {
				s.editing = false
				s.blurAll()
				return s, nil
			}
			return s.Close(), nil
		case tea.KeyTab:
			return s, s.focusField(s.editField + 1)
		case tea.KeyShiftTab:
			return s, s.focusField(s.editField - 1)
		case tea.KeyEnter:
			s.editing = false
			s.blurAll()
			return s.startTrace(s.input.Value(), false)
		}
		if s.editField == traceFieldType {
			if len(model.DNSRecordTypes) > 0 {
				switch msg.String() {
				case "left", "h":
					s.recordTypeIdx = (s.recordTypeIdx - 1 + len(model.DNSRecordTypes)) % len(model.DNSRecordTypes)
				case "right", "l", " ":
					s.recordTypeIdx = (s.recordTypeIdx + 1) % len(model.DNSRecordTypes)
				}
			}
			return s, nil
		}
		var cmd tea.Cmd
		switch s.editField {
		case traceFieldTarget:
			s.input, cmd = s.input.Update(msg)
		case traceFieldPort:
			s.portInput, cmd = s.portInput.Update(msg)
		case traceFieldProcess:
			s.processInput, cmd = s.processInput.Update(msg)
		}
		return s, cmd
	}

	switch msg.String() {
	case "esc", "q":
		return s.Close(), nil
	case "/":
		s.editing = true
		return s, s.focusField(traceFieldTarget)
	case "t":
		if len(model.DNSRecordTypes) > 0 {
			s.recordTypeIdx = (s.recordTypeIdx + 1) % len(model.DNSRecordTypes)
		}
		if !s.busy && strings.TrimSpace(s.input.Value()) != "" {
			return s.startTrace(s.input.Value(), false)
		}
	case "enter":
		if !s.busy {
			return s.startTrace(s.input.Value(), false)
		}
	case "p":
		if !s.busy && strings.TrimSpace(s.input.Value()) != "" {
			return s.startTrace(s.input.Value(), true)
		}
	case "up", "k":
		if s.scroll > 0 {
			s.scroll--
		}
	case "down", "j":
		s.scroll++
	case "g":
		if grp := s.matchedGroup(); grp != "" {
			s = s.Close()
			return s, func() tea.Msg { return JumpGroupMsg{Group: grp} }
		}
	case "u":
		if !s.readOnly && s.client != nil {
			if grp := s.firstFixedGroup(); grp != "" {
				client := s.client
				return s, func() tea.Msg {
					return traceUnfixMsg{group: grp, err: client.UnfixProxy(grp)}
				}
			}
		}
	case "a":
		if !s.readOnly && !s.remote && strings.TrimSpace(s.input.Value()) != "" {
			target := strings.TrimSpace(s.input.Value())
			if s.report != nil {
				if s.report.Host != "" {
					target = s.report.Host
				} else if s.report.IP != "" {
					target = s.report.IP
				}
			}
			s = s.Close()
			return s, func() tea.Msg { return QuickRuleMsg{Target: target} }
		}
	}
	return s, nil
}

// Click handles mouse left clicks inside or outside the trace modal.
func (s State) Click(x, y, width, height int) (State, tea.Cmd) {
	lay := layoutTraceModal(s, width, height)
	if keyMsg, ok := lay.HitHint(x, y); ok {
		return s.Key(keyMsg)
	}
	if lay.ClickOutside(x, y) {
		return s.Close(), nil
	}
	return s, nil
}
