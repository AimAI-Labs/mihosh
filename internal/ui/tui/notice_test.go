package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/layout"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/sub"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestControllerErrorBodyStaysInTheCurrentSession(t *testing.T) {
	i18n.Init()
	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)
	var m Model
	stop, err := m.OpenNoticeHistory()
	require.NoError(t, err)
	const body = `{"secret":"fixture-secret","token":"fixture-token","details":"fixture-response"}`
	m.publishError(fmt.Errorf("controller request: %w", &api.APIError{StatusCode: 400, Status: "400 Bad Request", Body: body}))
	require.NoError(t, stop())

	require.Contains(t, m.notice.Message.Detail, body)
	require.Equal(t, i18n.T("status.err.history_summary"), m.notice.HistoryAt(0).Text)
	data, err := os.ReadFile(filepath.Join(root, "runtime", "notice-history.json"))
	require.NoError(t, err)
	require.NotContains(t, string(data), "fixture-")
}

func TestActivationMetadataFailureNoticeKeepsRetryAvailable(t *testing.T) {
	i18n.Init()
	m := Model{currentPage: layout.PageSub, subState: sub.NewState(nil)}
	updated, _ := m.Update(messages.SubsLoadedMsg{Subs: []service.Profile{{UID: "pending", Name: "Pending"}}})
	m = updated.(Model)
	detail := i18n.T("sub.err.activation_metadata") + ": write timeout"
	updated, _ = m.Update(messages.SubActivatedMsg{UID: "pending", Err: errors.New(detail), CoreApplied: true})
	m = updated.(Model)
	if m.notice.Message.Text != detail || m.notice.Message.Level != messages.NoticeError || m.subState.ActiveUID() != "" {
		t.Fatalf("activation error or pending state lost: %+v", m.notice.Message)
	}
	_, retry := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if retry == nil {
		t.Fatal("activation shortcut did not retry")
	}
	if attempt, ok := retry().(messages.SubActivatedMsg); !ok || attempt.UID != "pending" {
		t.Fatal("retry did not target the pending subscription")
	}
}

func TestGlobalNoticeRendersAboveInlineHelpAndHandlesDetails(t *testing.T) {
	i18n.Init()
	for _, width := range []int{40, 120} {
		m := Model{width: width, height: 24, currentPage: layout.PageCore}
		m.nodesState.Testing = true
		m.nodesState.TestingTarget = "HK-01"
		assertNoticeRow(t, m, i18n.T("status.testing")+": HK-01")
		m.nodesState.Testing = false

		next, cmd := m.Update(messages.NoticeMsg{Text: "configuration saved", Level: messages.NoticeSuccess})
		if cmd == nil {
			t.Fatal("success notification did not request expiration")
		}
		m = next.(Model)
		assertNoticeRow(t, m, "configuration saved")
		next, _ = m.Update(messages.ErrMsg{Err: errors.New("connection refused from the core")})
		m = next.(Model)
		assertNoticeRow(t, m, i18n.T("status.err.refused"))
		if width == 120 {
			x := 0
			for x < width && layout.GetClickedTopNavPage(x, 1, width) != layout.PageLogs {
				x++
			}
			next, _ = m.Update(tea.MouseMsg{X: x, Y: 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
			m = next.(Model)
			if m.currentPage != layout.PageLogs {
				t.Fatal("navigation did not reach logs")
			}
			assertNoticeRow(t, m, i18n.T("status.err.refused"))
		}

		next, _ = m.Update(tea.MouseMsg{X: 1, Y: m.mainPageLayout().noticeRow(), Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		m = next.(Model)
		if !m.notice.DetailsOpen || !strings.Contains(ansi.Strip(m.View()), "connection refused from the core") {
			t.Fatal("clicking the notification did not open its error details")
		}
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
		m = next.(Model)
		if m.notice.DetailsOpen || m.notice.Message.Text != "" {
			t.Fatal("dismissing details did not clear the error")
		}
	}
}

func assertNoticeRow(t *testing.T, m Model, text string) {
	t.Helper()
	view := ansi.Strip(m.View())
	rows := strings.Split(view, "\n")
	visible := ansi.Truncate(text, m.width-1, "…")
	helpY := m.mainPageLayout().noticeRow() + 1
	if len(rows) != m.height || strings.TrimSpace(rows[helpY-1]) != visible || strings.Count(view, visible) != 1 {
		t.Fatalf("expected %q once above the inline help, got %q", visible, view)
	}
	_, pageY, _, _, ok := m.resolveMainPageMouseHit(1, layout.TopNavHeight)
	if !ok || pageY != 0 {
		t.Fatal("the first page row should start directly after the navigation")
	}
	_, pageY, _, pageHeight, ok := m.resolveMainPageMouseHit(1, helpY)
	if !ok || pageY != pageHeight-1 {
		t.Fatal("the first inline help row should use the final page coordinate")
	}
	if _, _, _, _, ok := m.resolveMainPageMouseHit(1, helpY-1); ok {
		t.Fatal("the notice row should not dispatch page clicks")
	}
}

func TestNodeResultsUseNoticeRowAndOpenDetails(t *testing.T) {
	i18n.Init()
	m := Model{width: 100, height: 25, currentPage: layout.PageNodes}
	state, cmd := m.nodesState.StartSingleTest("fixture-node")
	m.nodesState = state
	updated, _ := m.Update(messages.ErrMsg{Err: errors.New("unrelated request failed")})
	if !updated.(Model).nodesState.Testing {
		t.Fatal("unrelated request interrupted the node test")
	}
	next, _ := m.Update(cmd())
	m = next.(Model)

	summary := i18n.Tf("nodes.result_badge", 1) + " " + i18n.Tf("nodes.result_fail_count", 1) + " " + i18n.T("nodes.view_detail")
	assertNoticeRow(t, m, summary)
	if m.visibleNotice().Level != messages.NoticeWarning {
		t.Fatal("a failed test must use the theme warning color")
	}
	next, _ = m.Update(tea.MouseMsg{X: 2, Y: m.mainPageLayout().noticeRow(),
		Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = next.(Model)
	if !m.nodesState.ShowTestDetail {
		t.Fatal("clicking the test result notice did not open the node test details")
	}
}

func TestEveryPageWrapsInlineHelpBelowNotice(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	for _, language := range []string{"en-US", "zh-CN"} {
		i18n.SetLanguageOverride(language)
		for page := layout.PageType(0); page < layout.PageCount; page++ {
			m := Model{width: 32, height: 26, currentPage: page}
			if page == layout.PageConnections {
				m.connsState = connections.NewState("", []model.SiteTest{{Name: "Fixture"}}, nil, 0, nil)
			}
			m.notice.Message = messages.NoticeMsg{Text: "footer fixture", Level: messages.NoticeInfo}
			arrangement := m.mainPageLayout()
			if len(arrangement.help) < 2 {
				t.Fatalf("%s page %d did not wrap its footer: %+v", language, page, arrangement.help)
			}
			assertNoticeRow(t, m, "footer fixture")
			view := strings.Split(ansi.Strip(m.View()), "\n")
			seenAction := false
			for i, hints := range arrangement.help {
				for _, hint := range hints {
					if strings.ContainsAny(hint.Key, "↑↓←→") {
						if seenAction {
							t.Errorf("%s page %d: direction hint %q follows an action", language, page, hint.Key)
						}
					} else {
						seenAction = true
					}
				}
				y := arrangement.noticeRow() + 1 + i
				want := ansi.Strip(common.FormatInlineHintRow(hints))
				if !strings.HasSuffix(strings.TrimRight(view[y], " "), strings.TrimRight(want, " ")) {
					t.Fatalf("%s page %d row %d missing shortcuts %q: %q", language, page, y, want, view[y])
				}
			}
			if arrangement.statusRow() != m.height-common.StatusBarHeight {
				t.Fatalf("%s page %d status bar moved", language, page)
			}
		}
	}
}

func TestMouseCanClickEarlierWrappedHelpRow(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("en-US")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	m := Model{width: 36, height: 24, currentPage: layout.PageRules}
	page := m.mainPageLayout()
	label := "/ " + i18n.T("help.rules.hint_search")
	view := strings.Split(ansi.Strip(m.View()), "\n")
	for y := page.noticeRow() + 1; y < page.statusRow()-1; y++ {
		if at := strings.Index(view[y], label); at >= 0 {
			next, _ := m.Update(tea.MouseMsg{X: lipgloss.Width(view[y][:at]), Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
			if !next.(Model).rulesState.FilterMode() {
				t.Fatal("clicking the wrapped search hint did not enter filter mode")
			}
			return
		}
	}
	t.Fatal("search hint did not appear above the last footer row")
}

func TestCoreOperationErrorsRenderInGlobalNoticeRowWithDetails(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	m := Model{width: 90, height: 24, currentPage: layout.PageCore}
	longErr := errors.New("GNOME system proxy requires gsettings (GNOME desktop); on headless or non-GNOME Linux, use terminal proxy (mihosh proxy on/off) or TUN instead")
	next, _ := m.Update(messages.CoreOperationMsg{ID: m.coreState.OperationID(), Action: "system-proxy", Err: longErr})
	m = next.(Model)

	want := i18n.T("core.action.system-proxy") + " · " + longErr.Error()
	assertNoticeRow(t, m, want)
	if m.notice.Message.Level != messages.NoticeError {
		t.Fatalf("expected error notice level, got %v", m.notice.Message.Level)
	}
	rows := strings.Split(ansi.Strip(m.View()), "\n")
	helpRow := rows[m.mainPageLayout().noticeRow()+1]
	if strings.Contains(helpRow, "GNOME") || strings.Contains(helpRow, i18n.T("core.action.system-proxy")) {
		t.Fatalf("core error leaked onto inline help row: %q", helpRow)
	}
	aboveNotice := strings.Join(rows[:m.mainPageLayout().noticeRow()], "\n")
	if strings.Contains(aboveNotice, "gsettings") || strings.Contains(aboveNotice, "mihosh proxy on/off") {
		t.Fatalf("core error leaked above global notice row: %q", aboveNotice)
	}

	next, _ = m.Update(tea.MouseMsg{X: 2, Y: m.mainPageLayout().noticeRow(), Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = next.(Model)
	if !m.notice.DetailsOpen || !strings.Contains(ansi.Strip(m.View()), "mihosh proxy on/off") {
		t.Fatal("clicking the core error notice did not open full error details")
	}

	next, cmd := m.Update(messages.CoreOperationMsg{ID: m.coreState.OperationID(), Action: "system-proxy", Err: nil})
	m = next.(Model)
	if cmd == nil || m.notice.Message.Level != messages.NoticeSuccess {
		t.Fatalf("subsequent success did not replace previous error notice: %+v", m.notice.Message)
	}
}

func TestRollbackReflectsApplicationScope(t *testing.T) {
	i18n.Init()
	for _, tc := range []struct {
		msg   messages.SubRollbackDoneMsg
		key   string
		level messages.NoticeLevel
	}{
		{messages.SubRollbackDoneMsg{AffectsActive: true, ConfigWritten: true, NeedsRestart: true}, "settings.toast.mihomo_override_needs_restart", messages.NoticeWarning},
		{messages.SubRollbackDoneMsg{AffectsActive: true, CoreApplied: true, Remote: true}, "settings.toast.mihomo_override_remote_applied", messages.NoticeSuccess},
		{messages.SubRollbackDoneMsg{AffectsActive: true, CoreApplied: true, Remote: true, NeedsRestart: true}, "settings.toast.mihomo_override_remote_restart", messages.NoticeWarning},
	} {
		m, cmd, _ := Model{}.applySubEvent(tc.msg)
		require.Equal(t, tc.level, m.notice.Message.Level)
		require.Equal(t, i18n.T(tc.key), m.notice.Message.Text)
		require.NotNil(t, cmd)
	}
}

func TestGlobalNonErrorNoticeClickOpensUnifiedDetailModal(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	m := Model{width: 48, height: 24, currentPage: layout.PageCore}
	longWarning := "配置已写入磁盘，但当前运行中的内核需要重启后才能完整应用所有监听端口变更"
	next, cmd := m.Update(messages.NoticeMsg{Text: longWarning, Level: messages.NoticeWarning})
	require.NotNil(t, cmd)
	m = next.(Model)

	next, _ = m.Update(tea.MouseMsg{X: 1, Y: m.mainPageLayout().noticeRow(), Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = next.(Model)
	require.True(t, m.notice.DetailsOpen)
	view := ansi.Strip(m.View())
	require.Contains(t, view, i18n.T("status.notice.detail_title"))
	require.Contains(t, view, i18n.T("status.notice.level.warning"))
	require.Contains(t, view, "监听端口变更")

	// Expiry must not dismiss an open live notice detail modal.
	next, _ = m.Update(messages.NoticeExpiredMsg{ID: m.notice.ID})
	m = next.(Model)
	require.True(t, m.notice.DetailsOpen)
	require.Equal(t, longWarning, m.notice.Message.Text)

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	require.False(t, m.notice.DetailsOpen)
	require.Empty(t, m.notice.Message.Text)

	// Clicking a transient stream notice opens a detached modal without setting m.notice.Message.
	ws := api.NewWSClient("127.0.0.1:9090", "")
	m.wsClient = ws
	m.wsFailures[service.WSTraffic] = errors.New("stream closed")
	streamText := m.streamNotice().Text
	require.NotEmpty(t, streamText)
	next, _ = m.Update(tea.MouseMsg{X: 1, Y: m.mainPageLayout().noticeRow(), Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = next.(Model)
	require.True(t, m.notice.DetailsOpen)
	require.True(t, m.notice.Detail.FromHistory)
	require.Contains(t, ansi.Strip(m.View()), streamText)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	require.False(t, m.notice.DetailsOpen)
	require.Empty(t, m.notice.Message.Text)
}
