package connections

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections/components"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestConnectionListRenderedRowsAndInlineBounds(t *testing.T) {
	for _, width := range []int{99, 100} {
		for _, height := range []int{18, 32} {
			for _, inline := range []bool{false, true} {
				for _, mode := range []int{ConnViewActive, ConnViewHistory} {
					for _, filter := range []string{"", "inactive", "editing", "empty-input"} {
						t.Run(fmt.Sprintf("%d/%d/inline=%t/mode=%d/%s", width, height, inline, mode, filter), func(t *testing.T) {
							var conns []model.Connection
							for i := 0; i < 40; i++ {
								conns = append(conns, model.Connection{ID: fmt.Sprint(i), Metadata: model.Metadata{Host: fmt.Sprintf("example-%02d.test", i)}})
							}
							state := PageState{
								Width: width, Height: height, ViewMode: mode, InlineMode: inline,
								Connections: &model.ConnectionsResponse{Connections: conns}, ClosedConnections: conns,
								SelectedIndex: 24, ScrollTop: 18,
							}
							if filter != "" {
								state.FilterText = "example"
							}
							if filter == "editing" || filter == "empty-input" {
								state.FilterMode = true
							}
							if filter == "editing" {
								state.FilterInput = "search: example"
							}
							found := 0
							for y, raw := range strings.Split(RenderConnectionsPage(state), "\n") {
								line := ansi.Strip(raw)
								if inline && strings.Contains(line, "╭") && strings.Contains(line, i18n.T("conns.detail.title")) {
									hit := ResolveMouseHit(state, 1, y)
									if hit.Target != MouseTargetInlineDetail {
										t.Fatalf("inline border y=%d: got %+v", y, hit)
									}
									if hit := ResolveMouseHit(state, 1, y-1); hit.Target == MouseTargetInlineDetail {
										t.Fatalf("row before inline detail y=%d belongs to the list", y-1)
									}
									break
								}
								for i := range conns {
									if strings.Contains(line, conns[i].Metadata.Host) {
										found++
										hit := ResolveMouseHit(state, 0, y)
										if hit.Target != MouseTargetConnection || hit.Index != i {
											t.Fatalf("rendered connection[%d] at y=%d: got %+v", i, y, hit)
										}
									}
								}
							}
							if found == 0 {
								t.Fatal("no rendered connection rows checked")
							}
						})
					}
				}
			}
		}
	}
}

func TestDetailWheelUsesRenderedPanel(t *testing.T) {
	i18n.Init()
	for _, width := range []int{99, 100} {
		for _, height := range []int{20, 36} {
			for _, focus := range []int{0, 1} {
				t.Run(fmt.Sprintf("%d/%d/focus=%d", width, height, focus), func(t *testing.T) {
					conn := &model.Connection{ID: "detail"}
					for range 40 {
						conn.Chains = append(conn.Chains, "example-node")
					}
					state, _ := (State{}).openConnectionDetail(conn)
					state.connDetailFocusPanel = focus
					state.connDetailLeftPanel.ScrollTop = 2
					state.connDetailRightPanel.ScrollTop = 2
					wantPanel, title := 1, i18n.T("conns.detail.title_json")
					if width < components.ConnectionDetailWideWidth && focus == 0 {
						wantPanel, title = 0, i18n.T("conns.detail.title_overview")
					}
					lines := strings.Split(RenderConnectionsPage(state.ToPageState(nil, width, height)), "\n")
					for y, raw := range lines {
						line := ansi.Strip(raw)
						if offset := strings.Index(line, title); offset >= 0 {
							x := ansi.StringWidth(line[:offset])
							got, _ := state.HandleMouseScroll(true, x, y, width, height)
							if got.detailScrollPanel(wantPanel).ScrollTop != 1 || got.detailScrollPanel(1-wantPanel).ScrollTop != 2 || got.connDetailFocusPanel != wantPanel {
								t.Fatalf("wheel at %q (%d,%d) scrolled wrong panel: left=%d right=%d focus=%d", title, x, y, got.connDetailLeftPanel.ScrollTop, got.connDetailRightPanel.ScrollTop, got.connDetailFocusPanel)
							}
							return
						}
					}
					t.Fatalf("panel title %q not rendered", title)
				})
			}
		}
	}
}

func TestNarrowConnectionDetailTabsUseAvailableHeight(t *testing.T) {
	i18n.Init()
	for _, size := range [][2]int{{20, 5}, {42, 18}, {99, 30}} {
		width, height := size[0], size[1]
		t.Run(fmt.Sprintf("%dx%d", width, height), func(t *testing.T) {
			state, _ := (State{}).openConnectionDetail(&model.Connection{ID: "example"})
			state, _ = state.Update(messages.PageResizeMsg{Width: width, Height: height})
			state, _ = state.Update(tea.KeyMsg{Type: tea.KeyDown})
			overviewScroll := state.connDetailLeftPanel.ScrollTop
			current := func() connectionDetailLayout {
				return layoutConnectionDetail(state.ToPageState(nil, width, height))
			}
			layout := current()
			if lipgloss.Height(layout.content) != height || layout.detail.PanelAt(0, height-layout.detailY-2) != 0 {
				t.Fatal("overview did not fill the available detail area")
			}
			if panel, _, _, ok := layout.detail.TextCellAt(2, 1); ok && panel == 1 {
				t.Fatal("hidden JSON reported a selectable cell")
			}

			row := strings.Split(ansi.Strip(layout.content), "\n")[layout.detailY-1]
			jsonLabel := strings.Index(row, "JSON")
			if jsonLabel < 0 || !strings.Contains(row, i18n.T("conns.detail.tab_overview")) {
				t.Fatalf("both tabs should fit: %q", row)
			}
			state, _ = state.HandleMouseLeft(ansi.StringWidth(row[:jsonLabel]), layout.detailY-1, width, height)
			layout = current()
			if !state.DetailMode() || state.connDetailFocusPanel != 1 ||
				lipgloss.Height(layout.content) != height || layout.detail.PanelAt(0, height-layout.detailY-2) != 1 {
				t.Fatal("clicking the JSON tab did not give it the available detail area")
			}
			if panel, _, _, ok := layout.detail.TextCellAt(2, 1); !ok || panel != 1 {
				t.Fatal("JSON text was not selectable on the active tab")
			}
			state, _ = state.Update(tea.KeyMsg{Type: tea.KeyDown})
			state, _ = state.Update(tea.KeyMsg{Type: tea.KeyTab})
			if state.connDetailFocusPanel != 0 || state.connDetailLeftPanel.ScrollTop != overviewScroll || state.connDetailRightPanel.ScrollTop != 1 {
				t.Fatal("keyboard tab switch did not preserve each panel's scroll position")
			}
		})
	}
}

func TestDetailGeoLookupStatusAndVisibleFields(t *testing.T) {
	i18n.Init()
	const width, height = 120, 37
	view := func(s State) string {
		return ansi.Strip(RenderConnectionsPage(s.ToPageState(nil, width, height)))
	}
	state, cmd := (State{}).openConnectionDetail(&model.Connection{})
	if cmd != nil || !strings.Contains(view(state), i18n.T("conns.detail.geo_no_address")) {
		t.Fatal("a missing destination should render immediately without requesting IP info")
	}

	conn := &model.Connection{Metadata: model.Metadata{DestinationIP: "192.0.2.10"}}
	for _, address := range []string{"192.0.2.10", "10.0.0.1"} {
		remote, cmd := (State{readOnly: true}).openConnectionDetail(&model.Connection{Metadata: model.Metadata{DestinationIP: address}})
		remote = remote.ApplyIPInfoMsg(messages.IPInfoMsg{RequestID: remote.connIPRequestID, Info: &model.IPInfo{Country: "Exampleland"}})
		if cmd != nil || !strings.Contains(view(remote), i18n.T("conns.detail.geo_disabled")) {
			t.Fatalf("read-only detail should open without a lookup for %s\n%s", address, view(remote))
		}
	}
	state, cmd = state.openConnectionDetail(conn)
	if cmd == nil || !strings.Contains(view(state), i18n.T("conns.detail.loading_geo")) {
		t.Fatal("opening a connection with an IP did not show lookup progress")
	}
	oldRequest := state.connIPRequestID
	state = state.ApplyIPInfoMsg(messages.IPInfoMsg{RequestID: oldRequest, Err: errors.New("lookup error")})
	if !strings.Contains(view(state), i18n.T("conns.detail.geo_failed")) {
		t.Fatal("a failed lookup did not replace the loading state")
	}

	state, _ = state.openConnectionDetail(conn)
	info := &model.IPInfo{
		Country: "Exampleland", Region: "North", City: "City", ASN: 64512, ISP: "ExampleNet",
		Timezone: "Europe/Paris", Latitude: 48.855, Longitude: 2.346,
	}
	state = state.ApplyIPInfoMsg(messages.IPInfoMsg{RequestID: oldRequest, Info: info})
	if !strings.Contains(view(state), i18n.T("conns.detail.loading_geo")) {
		t.Fatal("a stale lookup replaced the current loading state")
	}
	state = state.ApplyIPInfoMsg(messages.IPInfoMsg{RequestID: state.connIPRequestID, Info: info})
	body := view(state)
	if !strings.Contains(body, "Exampleland · North · City") || !strings.Contains(body, "AS64512 · ExampleNet") ||
		!strings.Contains(body, info.Timezone) || !strings.Contains(body, "48.855, 2.346") ||
		strings.Contains(body, "[e]") || strings.Contains(body, i18n.T("conns.detail.title_geo")) {
		t.Fatalf("unexpected IP overview: %s", body)
	}
	state, _ = state.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	if view(state) != body {
		t.Fatal("the former shortcut changed the IP overview")
	}
	state, _ = state.openConnectionDetail(conn)
	state = state.ApplyIPInfoMsg(messages.IPInfoMsg{RequestID: state.connIPRequestID, Info: &model.IPInfo{Country: info.Country}})
	body = view(state)
	if !strings.Contains(body, info.Country) || strings.Contains(body, i18n.T("conns.detail.label.timezone")) ||
		strings.Contains(body, i18n.T("conns.detail.label.coordinates")) {
		t.Fatalf("unexpected IP overview for a partial result: %s", body)
	}
}

func TestDetailOverviewDragsAcrossUnicodeAndRows(t *testing.T) {
	i18n.Init()
	for _, width := range []int{42, 120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			const height = 32
			const host = "汉👩‍💻.test"
			state, _ := (State{}).openConnectionDetail(&model.Connection{Metadata: model.Metadata{Host: host}})
			lines := strings.Split(ansi.Strip(RenderConnectionsPage(state.ToPageState(nil, width, height))), "\n")
			target := i18n.T("conns.detail.label.target") + ": -"
			for y, line := range lines {
				if hostX := strings.Index(line, host); hostX >= 0 && strings.Contains(line, i18n.T("conns.detail.label.host")+": ") {
					targetX := strings.Index(lines[y+1], target)
					if targetX < 0 {
						t.Fatalf("destination row not found: %q", lines[y+1])
					}
					x := ansi.StringWidth(line[:hostX]) + 1
					endX := ansi.StringWidth(lines[y+1][:targetX]) + ansi.StringWidth(target) - 1
					state, _ = state.HandleMouseLeft(x, y, width, height)
					drag := messages.PageMouseDragMsg{X: endX, Y: y + 1, Width: width, Height: height}
					state, moveCmd := state.Update(drag)
					drag.Release = true
					state, copyCmd := state.Update(drag)
					sel := state.connDetailSelection
					if got := sel.Text[sel.Span[0]:sel.Span[1]]; moveCmd != nil || copyCmd == nil || sel.Panel != 0 || got != host+"\n"+target {
						t.Fatalf("unexpected overview selection: %q", got)
					}
					state, _ = state.HandleMouseLeft(x, y, width, height)
					if !state.DetailMode() || !state.connDetailSelection.dragging {
						t.Fatal("a rapid second drag was treated as a double-click")
					}
					return
				}
			}
			t.Fatal("host row not visible")
		})
	}
}

func TestDetailJSONSelectionUsesSourceText(t *testing.T) {
	for _, width := range []int{42, 120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			const height = 32
			id := "汉👩‍💻" + strings.Repeat("字", 60)
			state, _ := (State{}).openConnectionDetail(&model.Connection{ID: id})
			if width < components.ConnectionDetailWideWidth {
				state, _ = state.Update(tea.KeyMsg{Type: tea.KeyTab})
			}
			// Exercise hit testing after scrolling, with the first JSON line offscreen.
			state.connDetailRightPanel.ScrollTop = 1
			var x, y, tailX int
			for row, rendered := range strings.Split(RenderConnectionsPage(state.ToPageState(nil, width, height)), "\n") {
				line := ansi.Strip(rendered)
				if field := strings.Index(line, `"id": "`); field >= 0 {
					index := field + len(`"id": "`)
					tail := strings.Index(line[index:], "...")
					if tail < 0 || !strings.HasPrefix(line[index:], "汉👩‍💻") {
						t.Fatalf("unexpected JSON preview: %q", line)
					}
					x, y = ansi.StringWidth(line[:index]), row
					tailX = ansi.StringWidth(line[:index+tail])
					break
				}
			}
			if x == 0 {
				t.Fatal("missing visible JSON text")
			}
			state, _ = state.HandleMouseLeft(tailX, y, width, height)
			drag := messages.PageMouseDragMsg{X: x + 1, Y: y, Width: width, Height: height}
			state, cmd := state.Update(drag)
			if cmd != nil {
				t.Fatal("copy started before release")
			}
			span := state.connDetailSelection.Span
			if got := state.connDetailJSON[span[0]:span[1]]; got != id+`",` {
				t.Fatalf("selected source text = %q", got)
			}
			drag.Release = true
			state, cmd = state.Update(drag)
			if cmd == nil || state.connDetailSelection.dragging {
				t.Fatal("release did not finish and queue the copy")
			}
			state, _ = state.HandleMouseLeft(x, y, width, height)
			drag.X = x
			state, cmd = state.Update(drag)
			if cmd != nil || state.connDetailSelection.Span != [2]int{} {
				t.Fatal("a click should clear selection without copying")
			}
			state, _ = state.HandleMouseLeft(x, y, width, height)
			drag.X, drag.Y = x-len(`"id": "`), y+1
			state, cmd = state.Update(drag)
			span = state.connDetailSelection.Span
			if got := state.connDetailJSON[span[0]:span[1]]; cmd == nil || got != id+"\",\n  \"" {
				t.Fatalf("selected multiline source text = %q", got)
			}
		})
	}
}

func TestConnectionWheelFollowsPointerInsteadOfInlineFocus(t *testing.T) {
	state := NewState("", nil, nil, 0, nil)
	state.connViewMode = ConnViewActive
	state.inlineDetailMode = true
	state.Connections = &model.ConnectionsResponse{Connections: []model.Connection{
		{ID: "one", Metadata: model.Metadata{Host: "wheel-one.test"}},
		{ID: "two", Metadata: model.Metadata{Host: "wheel-two.test"}},
	}}
	state.filterList.Cursor = 1
	state.inlineDetailPanel.ScrollTop = 2
	const width, height = 100, 32
	var rowY, inlineY int
	for y, line := range strings.Split(RenderConnectionsPage(state.ToPageState(nil, width, height)), "\n") {
		if strings.Contains(line, "wheel-two.test") && rowY == 0 {
			rowY = y
		}
		if strings.Contains(line, "╭") && strings.Contains(line, i18n.T("conns.detail.title")) {
			inlineY = y
		}
	}
	if rowY == 0 || inlineY == 0 {
		t.Fatal("missing rendered list or inline detail")
	}
	got, _ := state.HandleMouseScroll(true, 1, inlineY, width, height)
	if got.inlineDetailPanel.ScrollTop != 1 || got.filterList.Cursor != 1 {
		t.Fatalf("wheel over inline detail moved list: %+v", got.filterList)
	}
	state.inlineDetailFocused = true
	got, _ = state.HandleMouseScroll(true, 1, rowY, width, height)
	if got.filterList.Cursor != 0 || got.inlineDetailFocused {
		t.Fatalf("wheel over list stayed in inline detail: cursor=%d focused=%t", got.filterList.Cursor, got.inlineDetailFocused)
	}
}

func TestEmptyConnectionListHasNoInlineHits(t *testing.T) {
	state := PageState{Width: 99, Height: 24, ViewMode: ConnViewActive, InlineMode: true, Connections: &model.ConnectionsResponse{}}
	for y := 0; y < state.Height; y++ {
		hit := ResolveMouseHit(state, 1, y)
		if hit.Target == MouseTargetConnection || hit.Target == MouseTargetInlineDetail {
			t.Fatalf("empty list has content hit at y=%d: %+v", y, hit)
		}
	}
}

func TestResolveConnectionsMouseHit_FindsSiteTargetInTrafficTab(t *testing.T) {
	state := PageState{
		Width:    120,
		Height:   30,
		ViewMode: ConnViewTraffic,
		SiteTests: []model.SiteTest{
			{Name: "A", URL: "http://a.test"},
			{Name: "B", URL: "http://b.test"},
			{Name: "C", URL: "http://c.test"},
			{Name: "D", URL: "http://d.test"},
		},
	}

	siteFound := false
	for y := 0; y < state.Height; y++ {
		for x := 0; x < state.Width; x++ {
			hit := ResolveMouseHit(state, x, y)
			if hit.Target == MouseTargetSiteTest && hit.Index == 2 {
				siteFound = true
			}
		}
	}

	if !siteFound {
		t.Fatalf("expected to find site-test hit for index 2 in traffic tab")
	}
}

func TestResolveConnectionsMouseHit_FindsConnectionTargetInActiveTab(t *testing.T) {
	state := PageState{
		Connections: &model.ConnectionsResponse{
			Connections: []model.Connection{
				{
					ID: "conn-1",
					Metadata: model.Metadata{
						Host:          "example.com",
						DestinationIP: "1.1.1.1",
					},
				},
			},
		},
		Width:    120,
		Height:   30,
		ViewMode: ConnViewActive,
	}

	connFound := false
	for y := 0; y < state.Height; y++ {
		for x := 0; x < state.Width; x++ {
			hit := ResolveMouseHit(state, x, y)
			if hit.Target == MouseTargetConnection && hit.Index == 0 {
				connFound = true
			}
		}
	}

	if !connFound {
		t.Fatalf("expected to find connection-row hit for index 0 in active tab")
	}
}

func TestResolveConnectionsMouseHit_FindsViewModeTabs(t *testing.T) {
	state := PageState{
		Connections: &model.ConnectionsResponse{},
		Width:       120,
		Height:      30,
		ViewMode:    ConnViewActive,
	}

	trafficFound := false
	activeFound := false
	historyFound := false

	for y := 0; y < state.Height; y++ {
		for x := 0; x < state.Width; x++ {
			hit := ResolveMouseHit(state, x, y)
			if hit.Target == MouseTargetViewTraffic {
				trafficFound = true
			}
			if hit.Target == MouseTargetViewActive {
				activeFound = true
			}
			if hit.Target == MouseTargetViewHistory {
				historyFound = true
			}
		}
	}

	if !trafficFound {
		t.Fatalf("expected to find traffic-view tab hit")
	}
	if !activeFound {
		t.Fatalf("expected to find active-view tab hit")
	}
	if !historyFound {
		t.Fatalf("expected to find history-view tab hit")
	}
}

func TestResolveConnectionsMouseHit_ActiveTab_ConnectionAlignment(t *testing.T) {
	state := PageState{
		Connections: &model.ConnectionsResponse{
			Connections: []model.Connection{
				{ID: "c1", Metadata: model.Metadata{Host: "alpha.example.com", DestinationIP: "1.1.1.1"}},
				{ID: "c2", Metadata: model.Metadata{Host: "beta.example.com", DestinationIP: "2.2.2.2"}},
				{ID: "c3", Metadata: model.Metadata{Host: "gamma.example.com", DestinationIP: "3.3.3.3"}},
				{ID: "c4", Metadata: model.Metadata{Host: "delta.example.com", DestinationIP: "4.4.4.4"}},
			},
		},
		Width:    120,
		Height:   32,
		ViewMode: ConnViewActive,
	}

	rendered := RenderConnectionsPage(state)
	lines := strings.Split(rendered, "\n")

	firstRowY := -1
	for i, line := range lines {
		if strings.Contains(line, "alpha.example.com") {
			firstRowY = i
			break
		}
	}
	if firstRowY < 0 {
		t.Fatalf("failed to find first connection row in rendered output")
	}

	hit := ResolveMouseHit(state, 0, firstRowY)
	if hit.Target != MouseTargetConnection || hit.Index != 0 {
		t.Fatalf("expected first row hit => connection[0], got target=%v index=%d (y=%d)", hit.Target, hit.Index, firstRowY)
	}
}

func TestResolveConnectionsMouseHit_TrafficTab_TopNAndChart(t *testing.T) {
	chart := model.NewChartData(60)
	for i := 0; i < 10; i++ {
		chart.AddSpeedData(int64(i*100), int64(i*90))
		chart.AddMemoryData(int64(1000000 + i*1000))
		chart.AddConnCountData(i)
	}

	state := PageState{
		Width:     120,
		Height:    40,
		ViewMode:  ConnViewTraffic,
		ChartData: chart,
		SiteTests: model.DefaultSiteTests(),
		TopNItems: []components.TopNItem{
			{Name: "p1", TotalBytes: 1000},
			{Name: "p2", TotalBytes: 900},
			{Name: "p3", TotalBytes: 800},
		},
	}

	chartFound := false
	topNFound := false

	for y := 0; y < state.Height; y++ {
		for x := 0; x < state.Width; x++ {
			hit := ResolveMouseHit(state, x, y)
			if hit.Target == MouseTargetChart {
				chartFound = true
			}
			if hit.Target == MouseTargetTopN {
				topNFound = true
			}
		}
	}

	if !chartFound {
		t.Fatalf("expected to find chart hit in traffic tab")
	}
	if !topNFound {
		t.Fatalf("expected to find topN hit in traffic tab")
	}
}

func TestTrafficHitBoundsFollowRenderedChartStyles(t *testing.T) {
	chart := model.NewChartData(60)
	for _, width := range []int{30, 120} {
		for _, height := range []int{12, 26, 40} {
			for style := components.ChartStyleSmooth; style < components.ChartStyleCount; style++ {
				state := PageState{
					Width: width, Height: height, ViewMode: ConnViewTraffic,
					ChartData: chart, ChartStyle: style,
					TopNItems: []components.TopNItem{{Name: "multi\nline", TotalBytes: 1}},
				}
				body := components.RenderChartsSectionWithOptions(chart, width, calcMaxChartHeight(state), components.ChartRenderOptions{Style: style})
				line := connectionsModeSwitchHeight + 1
				if body != "" {
					lastChartRow := line + strings.Count(body, "\n")
					if hit := ResolveMouseHit(state, 0, lastChartRow); hit.Target != MouseTargetChart {
						t.Fatalf("width %d height %d style %d: last chart row returned %+v", width, height, style, hit)
					}
					line = lastChartRow + 2
				}
				lastTopNRow := line + strings.Count(components.RenderTopNSection(state.TopNItems, width), "\n")
				if hit := ResolveMouseHit(state, 0, lastTopNRow); hit.Target != MouseTargetTopN {
					t.Fatalf("width %d height %d style %d: last TopN row returned %+v", width, height, style, hit)
				}
				if hit := ResolveMouseHit(state, 0, lastTopNRow+1); hit.Target == MouseTargetTopN {
					t.Errorf("width %d height %d style %d: TopN hit extends beyond the panel", width, height, style)
				}
			}
		}
	}
}
