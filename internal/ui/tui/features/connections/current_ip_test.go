package connections

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections/components"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestTrafficTabRendersCurrentIPBetweenModeSwitchAndChart(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	chart := model.NewChartData(60)
	for i := 0; i < 5; i++ {
		chart.AddSpeedData(int64((i+1)*1024), int64((i+1)*2048))
	}

	s := NewState("http://127.0.0.1:7890", model.DefaultSiteTests(), nil, 1000, chart)
	s = s.SetCurrentIPFetcher(func(_ context.Context, _ string) (*model.IPInfo, error) {
		return &model.IPInfo{
			IP:           "203.0.113.42",
			Country:      "Japan",
			CountryCode:  "JP",
			City:         "Tokyo",
			RegionName:   "Tokyo",
			ASN:          2514,
			AS:           "AS2514",
			Organization: "NTT PC Communications, Inc.",
			Timezone:     "Asia/Tokyo",
			Latitude:     35.68,
			Longitude:    139.68,
		}, nil
	})

	s, cmd := s.EnsureCurrentIP()
	require.NotNil(t, cmd)
	s, _ = s.Update(cmd())

	rendered := RenderConnectionsPage(s.ToPageState(chart, 120, 36))
	lines := strings.Split(ansi.Strip(rendered), "\n")
	require.Greater(t, len(lines), 5)

	// Lines 0..2: mode switch bar (流量监控)
	require.Contains(t, lines[1], i18n.T("conns.tab_traffic"))
	// Line 3: single-line current IP info bar
	require.Contains(t, lines[3], "[JP] Japan")
	require.Contains(t, lines[3], "203.0.113.42")
	require.Contains(t, lines[3], "AS2514")
	require.Contains(t, lines[3], "↻ 300s")
	// Line 4: upload/download speed chart top border
	require.Contains(t, lines[4], i18n.T("conns.chart_title"))

	// Mouse hit on IP toggles masking; mouse hit on refresh triggers a fresh fetch;
	// chart hit still resolves cleanly right below line 3.
	pageState := s.ToPageState(chart, 120, 36)
	ipX, ipY, ok := findConnMousePoint(s, 120, 36, MouseTargetIPMaskToggle, -1)
	require.True(t, ok)
	require.Equal(t, connectionsModeSwitchHeight, ipY)

	s, cmd = s.HandleMouseLeft(ipX, ipY, 120, 36)
	require.Nil(t, cmd)
	require.True(t, s.currentIP.masked)
	maskedLines := strings.Split(ansi.Strip(RenderConnectionsPage(s.ToPageState(chart, 120, 36))), "\n")
	require.NotContains(t, maskedLines[3], "203.0.113.42")
	require.Contains(t, maskedLines[3], "••••••••")

	// Pressing 'i' unmasks IP back to visible.
	s, cmd = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	require.Nil(t, cmd)
	require.False(t, s.currentIP.masked)

	// Clicking refresh button triggers new lookup.
	refX, refY, ok := findConnMousePoint(s, 120, 36, MouseTargetIPRefresh, -1)
	require.True(t, ok)
	require.Equal(t, connectionsModeSwitchHeight, refY)
	s, cmd = s.HandleMouseLeft(refX, refY, 120, 36)
	require.NotNil(t, cmd)
	require.True(t, s.currentIP.loading)

	// Chart hit still lands on line 4+.
	chartHit := ResolveMouseHit(pageState, 10, 4)
	require.Equal(t, MouseTargetChart, chartHit.Target)
}

func TestCurrentIPCountdownAutoRefreshAndStaleDrop(t *testing.T) {
	calls := 0
	s := NewState("http://127.0.0.1:7890", nil, nil, 1000, nil).
		SetCurrentIPFetcher(func(_ context.Context, proxyAddr string) (*model.IPInfo, error) {
			calls++
			if proxyAddr != "http://127.0.0.1:7890" {
				return nil, errors.New("unexpected proxy")
			}
			return &model.IPInfo{IP: "198.51.100.1", CountryCode: "US"}, nil
		})

	s, firstCmd := s.RefreshCurrentIP()
	require.NotNil(t, firstCmd)
	firstMsg := firstCmd().(messages.CurrentIPInfoMsg)

	// Trigger a second refresh before the first finishes -> first response must be ignored.
	s, secondCmd := s.RefreshCurrentIP()
	require.NotNil(t, secondCmd)
	s, _ = s.Update(firstMsg)
	require.True(t, s.currentIP.loading)
	require.Nil(t, s.currentIP.info)

	s, _ = s.Update(secondCmd())
	require.False(t, s.currentIP.loading)
	require.NotNil(t, s.currentIP.info)
	require.Equal(t, currentIPRefreshInterval, s.currentIP.countdown)

	// Tick decrements countdown on Traffic tab, but pauses on Active tab.
	s, cmd := s.Update(messages.ConnTickMsg(time.Now()))
	require.Nil(t, cmd)
	require.Equal(t, currentIPRefreshInterval-1, s.currentIP.countdown)

	s.setConnViewMode(ConnViewActive)
	s, cmd = s.Update(messages.ConnTickMsg(time.Now()))
	require.Nil(t, cmd)
	require.Equal(t, currentIPRefreshInterval-1, s.currentIP.countdown)

	// Reaching 0 triggers auto-refresh.
	s.setConnViewMode(ConnViewTraffic)
	s.currentIP.countdown = 1
	s, cmd = s.Update(messages.ConnTickMsg(time.Now()))
	require.NotNil(t, cmd)
	require.True(t, s.currentIP.loading)
	s, _ = s.Update(cmd())
	require.Equal(t, 3, calls)

	// CoreTargetChangedMsg invalidates cached IP.
	s, _ = s.Update(messages.CoreTargetChangedMsg{Invalidate: true, ProxyURL: "http://127.0.0.1:7891"})
	require.Nil(t, s.currentIP.info)
	require.True(t, s.currentIP.dirty)
}

func TestCurrentIPErrorSetsRetryCountdown(t *testing.T) {
	s := NewState("http://127.0.0.1:7890", nil, nil, 1000, nil).
		SetCurrentIPFetcher(func(_ context.Context, _ string) (*model.IPInfo, error) {
			return nil, errors.New("dial tcp timeout")
		})

	s, cmd := s.RefreshCurrentIP()
	require.NotNil(t, cmd)
	s, _ = s.Update(cmd())
	require.False(t, s.currentIP.loading)
	require.Nil(t, s.currentIP.info)
	require.Contains(t, s.currentIP.err, "dial tcp timeout")
	require.Equal(t, currentIPRetryInterval, s.currentIP.countdown)
}

func TestClickCurrentIPBarOpensModalAndSupportsInteractions(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	chart := model.NewChartData(60)
	chart.AddSpeedData(1024, 2048)

	fetchCount := 0
	s := NewState("http://127.0.0.1:7890", model.DefaultSiteTests(), nil, 1000, chart).
		SetCurrentIPFetcher(func(_ context.Context, _ string) (*model.IPInfo, error) {
			fetchCount++
			return &model.IPInfo{
				IP:           "203.0.113.42",
				Country:      "Japan",
				CountryCode:  "JP",
				City:         "Tokyo",
				RegionName:   "Tokyo",
				ASN:          2514,
				AS:           "AS2514",
				ISP:          "NTT Communications",
				Organization: "NTT PC Communications, Inc.",
				Timezone:     "Asia/Tokyo",
				Latitude:     35.68,
				Longitude:    139.68,
			}, nil
		})

	s, cmd := s.EnsureCurrentIP()
	require.NotNil(t, cmd)
	s, _ = s.Update(cmd())

	const width, height = 52, 26
	// Narrow single-line bar clips organization/timezone/coordinates.
	narrowBar := strings.Split(ansi.Strip(RenderConnectionsPage(s.ToPageState(chart, width, height))), "\n")[connectionsModeSwitchHeight]
	require.NotContains(t, narrowBar, "Asia/Tokyo")
	require.NotContains(t, narrowBar, "35.68, 139.68")

	// Clicking the IP row (outside eye icon & refresh button) opens the IP info modal.
	detailX, detailY, ok := findConnMousePoint(s, width, height, MouseTargetIPDetail, -1)
	require.True(t, ok)
	require.Equal(t, connectionsModeSwitchHeight, detailY)

	s, cmd = s.HandleMouseLeft(detailX, detailY, width, height)
	require.Nil(t, cmd)
	require.True(t, s.CurrentIPModalOpen())
	require.True(t, s.InputCapture().Active)

	// Modal overlay displays the complete fields that were clipped in the bar.
	modalView := ansi.Strip(RenderConnectionsPage(s.ToPageState(chart, width, height)))
	require.Contains(t, modalView, "IP 信息")
	require.Contains(t, modalView, "NTT PC Communications, Inc.")
	require.Contains(t, modalView, "Asia/Tokyo")
	require.Contains(t, modalView, "JP, 35.68, 139.68")

	// Clicking IP inside modal toggles masking while keeping modal open.
	layout := components.LayoutCurrentIPModal(s.currentIPBarState(), width, height, s.currentIP.modalScroll)
	left, top, _, _ := layout.Dialog.Bounds()
	require.GreaterOrEqual(t, layout.MaskX, 0)
	s, cmd = s.HandleMouseLeft(left+layout.MaskX, top+layout.MaskY, width, height)
	require.Nil(t, cmd)
	require.True(t, s.CurrentIPModalOpen())
	require.True(t, s.currentIP.masked)

	// Pressing 'i' inside modal unmasks IP.
	s, cmd = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	require.Nil(t, cmd)
	require.False(t, s.currentIP.masked)

	// Clicking refresh button inside modal triggers refresh while keeping modal open.
	layout = components.LayoutCurrentIPModal(s.currentIPBarState(), width, height, s.currentIP.modalScroll)
	left, top, _, _ = layout.Dialog.Bounds()
	require.GreaterOrEqual(t, layout.RefreshX, 0)
	s, cmd = s.HandleMouseLeft(left+layout.RefreshX, top+layout.RefreshY, width, height)
	require.NotNil(t, cmd)
	require.True(t, s.CurrentIPModalOpen())
	s, _ = s.Update(cmd())
	require.Equal(t, 2, fetchCount)

	// Clicking neutral area inside modal keeps it open.
	s, cmd = s.HandleMouseLeft(left+1, top+1, width, height)
	require.Nil(t, cmd)
	require.True(t, s.CurrentIPModalOpen())

	// Clicking outside modal closes it.
	s, cmd = s.HandleMouseLeft(0, 0, width, height)
	require.Nil(t, cmd)
	require.False(t, s.CurrentIPModalOpen())
	require.False(t, s.InputCapture().Active)

	// Pressing 'I' opens modal; pressing 'r' refreshes; pressing 'Esc' closes it.
	s, cmd = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'I'}})
	require.Nil(t, cmd)
	require.True(t, s.CurrentIPModalOpen())

	s, cmd = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	require.NotNil(t, cmd)
	s, _ = s.Update(cmd())
	require.Equal(t, 3, fetchCount)

	s, cmd = s.Update(tea.KeyMsg{Type: tea.KeyEsc})
	require.Nil(t, cmd)
	require.False(t, s.CurrentIPModalOpen())
}

func TestCurrentIPRejectsPreviousTarget(t *testing.T) {
	s := NewState("a", nil, nil, 100, nil).ToggleCurrentIPMask()
	s = s.SetCurrentIPFetcher(func(_ context.Context, addr string) (*model.IPInfo, error) { return &model.IPInfo{IP: addr}, nil })
	s, first := s.RefreshCurrentIP()
	old := first().(messages.CurrentIPInfoMsg)
	for _, target := range []string{"b", "a", "readonly"} {
		s, _ = s.Update(messages.CoreTargetChangedMsg{Reset: true, ProxyURL: target, ReadOnly: target == "readonly"})
		var cmd tea.Cmd
		s, cmd = s.RefreshCurrentIP()
		if target != "readonly" {
			s = s.ApplyCurrentIPInfo(cmd().(messages.CurrentIPInfoMsg))
		} else {
			require.Nil(t, cmd)
		}
		s = s.ApplyCurrentIPInfo(old)
		s = s.ApplyCurrentIPInfo(messages.CurrentIPInfoMsg{RequestID: old.RequestID, Err: errors.New("stale")})
		require.True(t, s.currentIP.masked)
		require.Empty(t, s.currentIP.err)
		if target != "readonly" {
			require.Equal(t, target, s.currentIP.info.IP)
		} else {
			require.Nil(t, s.currentIP.info)
		}
	}
}
