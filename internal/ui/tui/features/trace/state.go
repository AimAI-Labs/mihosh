package trace

import (
	"context"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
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

// State owns the modal state for the full-path routing X-ray diagnostic.
type State struct {
	Open     bool
	input    textinput.Model
	editing  bool
	busy     bool
	probing  bool
	report   *service.TraceReport
	errText  string
	scroll   int
	request  uint64
	client   *service.Client
	proxyURL string
	timeout  int
	readOnly bool
	remote   bool
}

// NewState initializes a closed trace modal state.
func NewState(client *service.Client, proxyURL string, timeout int) State {
	ti := textinput.New()
	ti.Prompt = "> "
	ti.CharLimit = 256
	ti.Placeholder = i18n.T("trace.placeholder")
	return State{
		input:    ti,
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
	if s.input.Prompt == "" {
		s.input = textinput.New()
		s.input.Prompt = "> "
		s.input.CharLimit = 256
		s.input.Placeholder = i18n.T("trace.placeholder")
	}
	trimmed := strings.TrimSpace(target)
	s.Open = true
	s.scroll = 0
	s.errText = ""
	s.input.SetValue(trimmed)
	s.input.Placeholder = i18n.T("trace.placeholder")
	if trimmed == "" {
		s.editing = true
		s.input.Focus()
		s.report = nil
		return s, textinput.Blink
	}
	s.editing = false
	s.input.Blur()
	return s.startTrace(trimmed, false)
}

// Close closes the trace modal and invalidates any in-flight trace request.
func (s State) Close() State {
	s.Open = false
	s.editing = false
	s.busy = false
	s.probing = false
	s.input.Blur()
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
	return s, func() tea.Msg {
		var chains []profile.ProxyChain
		if !remote {
			if edits, err := service.ReadChainEdits(); err == nil {
				chains = edits.Chains
			}
		}
		report, err := service.TraceRoute(context.Background(), client, proxyURL, chains, service.TraceRequest{
			Target:  trimmed,
			Probe:   probe,
			Timeout: timeout,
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
		s.input, cmd = s.input.Update(msg)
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
				s.input.Blur()
				return s, nil
			}
			return s.Close(), nil
		case tea.KeyEnter:
			s.editing = false
			s.input.Blur()
			return s.startTrace(s.input.Value(), false)
		}
		var cmd tea.Cmd
		s.input, cmd = s.input.Update(msg)
		return s, cmd
	}

	switch msg.String() {
	case "esc", "q":
		return s.Close(), nil
	case "/":
		s.editing = true
		s.input.Focus()
		return s, textinput.Blink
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
