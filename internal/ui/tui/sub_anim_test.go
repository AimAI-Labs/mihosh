package tui

import (
	"errors"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestSubUpdateNoticesIncludeRequestedRoute(t *testing.T) {
	i18n.Init()
	direct, proxy := false, true
	fetchErr := errors.New("connection refused")
	for _, tc := range []struct {
		name   string
		event  tea.Msg
		route  string
		text   string
		level  messages.NoticeLevel
		detail string
	}{
		{"default", messages.SubFetchDoneMsg{}, "", "sub.updated_toast", messages.NoticeSuccess, ""},
		{"direct", messages.SubFetchDoneMsg{UseProxy: &direct}, "sub.update_route.direct", "sub.updated_toast", messages.NoticeSuccess, ""},
		{"proxy pending", messages.SubFetchDoneMsg{Result: service.ProfileUpdateResult{Stage: service.ProfileFetchPending}, UseProxy: &proxy}, "sub.update_route.proxy", "sub.update.pending", messages.NoticeWarning, ""},
		{"proxy failed", messages.SubFetchErrorMsg{Err: fetchErr, UseProxy: &proxy}, "sub.update_route.proxy", "status.err.refused", messages.NoticeError, fetchErr.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, handled := (Model{}).applySubEvent(tc.event)
			require.True(t, handled)
			text := i18n.T(tc.text)
			if tc.route != "" {
				text = i18n.T(tc.route) + " · " + text
			}
			require.Equal(t, messages.NoticeMsg{Text: text, Level: tc.level, Detail: tc.detail}, m.notice.Message)
		})
	}
}

func TestSubUpdateAnimLifecycleOnPageSub(t *testing.T) {
	i18n.Init()
	m := newTestModel(nil, "", 1000)
	t.Cleanup(m.Close)
	m.width, m.height = 100, 28
	m.currentPage = layout.PageSub
	m.connectionChecked, m.connectionReady = true, true
	m.subState = m.subState.ApplySubs([]profile.Profile{
		{
			UID:    "r1",
			Name:   "RemoteAlpha",
			Source: profile.SubSource{Kind: profile.SourceRemote, URL: "https://example.com/sub"},
		},
	}, "r1")

	before := ansi.Strip(m.renderPage(100, 24))

	// Pressing 'u' starts both update command and a single animation tick.
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	m = next.(Model)
	require.NotNil(t, cmd)
	require.Nil(t, m.subState.StartUpdateAnim(), "a single tick is already pending")
	started := ansi.Strip(m.renderPage(100, 24))
	require.NotEqual(t, before, started)

	// SubUpdateAnimTickMsg advances the animation frame and reschedules while on PageSub.
	next, cmd = m.Update(messages.SubUpdateAnimTickMsg{})
	m = next.(Model)
	require.NotNil(t, cmd)
	frame1 := ansi.Strip(m.renderPage(100, 24))
	require.NotEqual(t, started, frame1)

	// Leaving PageSub pauses tick rescheduling cleanly.
	m.currentPage = layout.PageCore
	next, cmd = m.Update(messages.SubUpdateAnimTickMsg{})
	m = next.(Model)
	require.Nil(t, cmd)

	// Returning to PageSub resumes the animation tick without duplicating timers.
	m.currentPage = layout.PageSub
	require.NotNil(t, m.onPageChange())
	require.Nil(t, m.subState.StartUpdateAnim())

	// Completion stops animation ticks and clears the updating frame state.
	next, _ = m.Update(messages.SubFetchDoneMsg{Result: service.ProfileUpdateResult{UID: "r1", Name: "RemoteAlpha"}})
	m = next.(Model)
	require.Nil(t, m.subState.StartUpdateAnim())
	next, cmd = m.Update(messages.SubUpdateAnimTickMsg{})
	m = next.(Model)
	require.Nil(t, cmd)
}

func TestSubConcurrentUpdatesKeepAnimatingUntilLastCompletes(t *testing.T) {
	i18n.Init()
	m := newTestModel(nil, "", 1000)
	t.Cleanup(m.Close)
	m.width, m.height = 120, 28
	m.currentPage = layout.PageSub
	m.connectionChecked, m.connectionReady = true, true
	m.subState = m.subState.ApplySubs([]profile.Profile{
		{
			UID:    "r1",
			Name:   "RemoteAlpha",
			Source: profile.SubSource{Kind: profile.SourceRemote, URL: "https://example.com/a"},
		},
		{
			UID:    "r2",
			Name:   "RemoteBeta",
			Source: profile.SubSource{Kind: profile.SourceRemote, URL: "https://example.com/b"},
		},
	}, "r1")

	// Trigger concurrent updates on r1 then r2.
	next, cmd1 := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	m = next.(Model)
	require.NotNil(t, cmd1)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	next, cmd2 := next.(Model).Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	m = next.(Model)
	require.NotNil(t, cmd2)
	require.True(t, m.subState.IsUpdatingUID("r1"))
	require.True(t, m.subState.IsUpdatingUID("r2"))

	// Advance animation tick and confirm both cards render updating badges.
	next, tickCmd := m.Update(messages.SubUpdateAnimTickMsg{})
	m = next.(Model)
	require.NotNil(t, tickCmd)
	page := ansi.Strip(m.renderPage(120, 24))
	require.Contains(t, page, "RemoteAlpha "+i18n.T("sub.card.remote")+" [")
	require.Contains(t, page, "RemoteBeta "+i18n.T("sub.card.remote")+" [")

	// Completing r1 leaves r2 updating and keeps animation ticks active.
	next, _ = m.Update(messages.SubFetchDoneMsg{Result: service.ProfileUpdateResult{UID: "r1", Name: "RemoteAlpha"}})
	m = next.(Model)
	require.False(t, m.subState.IsUpdatingUID("r1"))
	require.True(t, m.subState.IsUpdatingUID("r2"))
	next, tickCmd = m.Update(messages.SubUpdateAnimTickMsg{})
	m = next.(Model)
	require.NotNil(t, tickCmd)

	// Completing r2 with error clears the last active update and stops animation ticks.
	next, _ = m.Update(messages.SubFetchErrorMsg{UID: "r2", Err: errors.New("boom")})
	m = next.(Model)
	require.False(t, m.subState.IsUpdatingUID("r2"))
	next, tickCmd = m.Update(messages.SubUpdateAnimTickMsg{})
	m = next.(Model)
	require.Nil(t, tickCmd)
}

func TestSubUpdateAnimResumesWhenUpdatingCardReturnsToView(t *testing.T) {
	m := newTestModel(nil, "", 1000)
	t.Cleanup(m.Close)
	m.width, m.height = 80, 19
	m.currentPage = layout.PageSub
	m.connectionChecked, m.connectionReady = true, true
	m.subState = m.subState.ApplySubs([]profile.Profile{
		{UID: "a", Name: "Alpha", Source: profile.SubSource{Kind: profile.SourceRemote}},
		{UID: "b", Name: "Beta", Source: profile.SubSource{Kind: profile.SourceLocal}},
	}, "").SetUpdating("a")
	m.onPageChange()

	update := func(msg tea.Msg) tea.Cmd {
		next, cmd := m.Update(msg)
		m = next.(Model)
		return cmd
	}
	require.Nil(t, update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}}))
	require.Nil(t, update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("Beta"), Paste: true}))
	require.Nil(t, update(messages.SubUpdateAnimTickMsg{}), "search hid the updating card")
	require.Nil(t, update(tea.KeyMsg{Type: tea.KeyEnter}))
	require.NotNil(t, update(tea.KeyMsg{Type: tea.KeyEsc}), "clearing search should restart ticks")

	pWidth, pHeight := m.getPageSize()
	scroll := func(up bool) tea.Cmd {
		next, cmd := m.dispatchToPage(messages.PageMouseScrollMsg{Up: up, Width: pWidth, Height: pHeight})
		m = next.(Model)
		return cmd
	}
	require.Nil(t, scroll(false))
	require.Nil(t, update(messages.SubUpdateAnimTickMsg{}), "scrolling hid the updating card")
	require.NotNil(t, scroll(true), "scrolling back should restart ticks")

	require.Nil(t, scroll(false))
	require.Nil(t, update(messages.SubUpdateAnimTickMsg{}))
	require.NotNil(t, update(tea.WindowSizeMsg{Width: 100, Height: 19}))
	require.NotNil(t, update(messages.SubUpdateAnimTickMsg{}), "a second card column should bring the update back into view")
	require.NotNil(t, update(tea.WindowSizeMsg{Width: 100, Height: 6}))
	require.Nil(t, update(messages.SubUpdateAnimTickMsg{}), "the footer occupies the last row")
}
