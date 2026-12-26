package connections

import (
	"strings"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections/components"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestConnsHandleMouseLeft_DoubleClickConnectionEntersDetail(t *testing.T) {
	state := State{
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
		connViewMode: ConnViewActive,
	}

	const width, height = 120, 30
	x, y, ok := findConnMousePoint(state, width, height, MouseTargetConnection, 0)
	if !ok {
		t.Fatalf("failed to locate first connection row mouse point")
	}

	next, cmd := state.HandleMouseLeft(x, y, width, height)
	if cmd != nil {
		t.Fatalf("expected nil cmd on first click, got non-nil")
	}
	if next.connDetailMode {
		t.Fatalf("expected detail mode disabled on first click")
	}

	next, cmd = next.HandleMouseLeft(x, y, width, height)
	if cmd == nil {
		t.Fatalf("expected non-nil cmd on connection double click")
	}
	if !next.connDetailMode {
		t.Fatalf("expected detail mode enabled after double click")
	}
	if next.connDetailSnapshot == nil || next.connDetailSnapshot.ID != "conn-1" {
		t.Fatalf("expected detail snapshot for conn-1, got %#v", next.connDetailSnapshot)
	}
}

func TestConnsHandleMouseLeft_ClickHistoryTabSwitchesView(t *testing.T) {
	state := State{
		Connections:  &model.ConnectionsResponse{},
		connViewMode: ConnViewActive,
	}
	state.filterList = common.NewFilterList()
	state.filterList.SetCursor(5)
	state.filterList.ScrollTop = 3

	const width, height = 120, 30
	x, y, ok := findConnMousePoint(state, width, height, MouseTargetViewHistory, -1)
	if !ok {
		t.Fatalf("failed to locate history tab mouse point")
	}

	next, cmd := state.HandleMouseLeft(x, y, width, height)
	if cmd != nil {
		t.Fatalf("expected nil cmd when switching view tab")
	}
	if next.connViewMode != ConnViewHistory {
		t.Fatalf("expected history view mode, got %d", next.connViewMode)
	}
	if next.filterList.Cursor != 0 || next.filterList.ScrollTop != 0 {
		t.Fatalf("expected selection reset after tab switch, got selected=%d scrollTop=%d", next.filterList.Cursor, next.filterList.ScrollTop)
	}
}

func TestConnsHandleMouseLeft_ClickActiveTabSwitchesView(t *testing.T) {
	state := State{
		Connections:  &model.ConnectionsResponse{},
		connViewMode: ConnViewHistory,
	}
	state.appendClosed(model.Connection{ID: "closed-1", Metadata: model.Metadata{Host: "closed.example"}})
	state.rebuildCachedClosedConns()

	const width, height = 120, 30
	x, y, ok := findConnMousePoint(state, width, height, MouseTargetViewActive, -1)
	if !ok {
		t.Fatalf("failed to locate active tab mouse point")
	}

	next, cmd := state.HandleMouseLeft(x, y, width, height)
	if cmd != nil {
		t.Fatalf("expected nil cmd when switching view tab")
	}
	if next.connViewMode != ConnViewActive {
		t.Fatalf("expected active view mode, got %d", next.connViewMode)
	}
}

func TestConnsHandleMouseLeft_DoubleClickHistoryConnectionEntersDetail(t *testing.T) {
	state := State{
		Connections:  &model.ConnectionsResponse{},
		connViewMode: ConnViewHistory,
	}
	state.appendClosed(model.Connection{
		ID: "closed-1",
		Metadata: model.Metadata{
			Host:          "closed.example.com",
			DestinationIP: "8.8.8.8",
		},
	})
	state.rebuildCachedClosedConns()

	const width, height = 120, 30
	x, y, ok := findConnMousePoint(state, width, height, MouseTargetConnection, 0)
	if !ok {
		t.Fatalf("failed to locate first history connection row mouse point")
	}

	next, cmd := state.HandleMouseLeft(x, y, width, height)
	if cmd != nil {
		t.Fatalf("expected nil cmd on first history click, got non-nil")
	}
	if next.connDetailMode {
		t.Fatalf("expected detail mode disabled on first history click")
	}

	next, cmd = next.HandleMouseLeft(x, y, width, height)
	if cmd == nil {
		t.Fatalf("expected non-nil cmd on history connection double click")
	}
	if !next.connDetailMode {
		t.Fatalf("expected detail mode enabled after history double click")
	}
	if next.connDetailSnapshot == nil || next.connDetailSnapshot.ID != "closed-1" {
		t.Fatalf("expected detail snapshot for closed-1, got %#v", next.connDetailSnapshot)
	}
}

func TestConnsHandleMouseLeft_DoubleClickSiteTestTriggersSiteProbe(t *testing.T) {
	state := State{
		Connections:  &model.ConnectionsResponse{},
		connViewMode: ConnViewTraffic,
		siteTests: []model.SiteTest{
			{Name: "A", URL: "http://a.test"},
			{Name: "B", URL: "http://b.test"},
			{Name: "C", URL: "http://c.test"},
			{Name: "D", URL: "http://d.test"},
		},
	}

	const width, height = 120, 30
	x, y, ok := findConnMousePoint(state, width, height, MouseTargetSiteTest, 1)
	if !ok {
		t.Fatalf("failed to locate second site-test card mouse point")
	}

	next, cmd := state.HandleMouseLeft(x, y, width, height)
	if cmd != nil {
		t.Fatalf("expected nil cmd on first site click, got non-nil")
	}
	if next.selectedSiteTest != 1 {
		t.Fatalf("expected selectedSiteTest=1, got %d", next.selectedSiteTest)
	}
	if next.siteTests[1].Testing {
		t.Fatalf("expected selected site not testing on first click")
	}

	next, cmd = next.HandleMouseLeft(x, y, width, height)
	if cmd == nil {
		t.Fatalf("expected non-nil cmd on site card double click")
	}
	if !next.siteTests[1].Testing {
		t.Fatalf("expected selected site testing state true after double click")
	}
}

func TestConnsHandleMouseLeft_DoubleClickChartOpensTopNModal(t *testing.T) {
	state := State{
		Connections: &model.ConnectionsResponse{
			Connections: []model.Connection{
				{ID: "c1", Upload: 10, Download: 100, Metadata: model.Metadata{Process: "app-1"}},
				{ID: "c2", Upload: 20, Download: 200, Metadata: model.Metadata{Process: "app-2"}},
				{ID: "c3", Upload: 30, Download: 300, Metadata: model.Metadata{Process: "app-3"}},
				{ID: "c4", Upload: 40, Download: 400, Metadata: model.Metadata{Process: "app-4"}},
				{ID: "c5", Upload: 50, Download: 500, Metadata: model.Metadata{Process: "app-5"}},
				{ID: "c6", Upload: 60, Download: 600, Metadata: model.Metadata{Process: "app-6"}},
				{ID: "c7", Upload: 70, Download: 700, Metadata: model.Metadata{Process: "app-7"}},
			},
		},
		connViewMode: ConnViewTraffic,
	}

	chart := model.NewChartData(60)
	for i := 0; i < 10; i++ {
		chart.AddSpeedData(int64(100+i*10), int64(80+i*10))
		chart.AddMemoryData(int64(1024 * 1024))
		chart.AddConnCountData(7)
	}

	const width, height = 120, 30
	before := state.ToPageState(chart, width, height)
	if got := len(before.TopNItems); got != 5 {
		t.Fatalf("expected default top5 items, got %d", got)
	}
	if before.TopNModalMode {
		t.Fatalf("expected topN modal closed by default")
	}

	// 图表区域位于模式切换栏之后，通过 findConnMousePoint 定位实际坐标。
	chartX, chartY, ok := findConnMousePoint(state, width, height, MouseTargetChart, -1)
	if !ok {
		// chart 需要 chartData，使用带 chartData 的 pageState 查找
		pageStateWithChart := state.ToPageState(chart, width, height)
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				hit := ResolveMouseHit(pageStateWithChart, x, y)
				if hit.Target == MouseTargetChart {
					chartX, chartY, ok = x, y, true
					break
				}
			}
			if ok {
				break
			}
		}
	}
	if !ok {
		t.Fatalf("failed to locate chart area mouse point")
	}
	next, cmd := state.HandleMouseLeft(chartX, chartY, width, height)
	if cmd != nil {
		t.Fatalf("expected nil cmd on first chart click, got non-nil")
	}
	next, cmd = next.HandleMouseLeft(chartX, chartY, width, height)
	if cmd != nil {
		t.Fatalf("expected nil cmd on chart double click, got non-nil")
	}

	after := next.ToPageState(chart, width, height)
	if !after.TopNModalMode {
		t.Fatalf("expected topN modal opened after chart double click")
	}
	if got := len(after.TopNItems); got != 5 {
		t.Fatalf("expected page topN keep top5, got %d items", got)
	}
	if got := len(after.TopNModalItems); got != 7 {
		t.Fatalf("expected full ranking in modal after chart double click, got %d items", got)
	}
}

func TestConnsHandleMouseLeft_DoubleClickTopNOpensTopNModal(t *testing.T) {
	state := State{
		Connections: &model.ConnectionsResponse{
			Connections: []model.Connection{
				{ID: "c1", Upload: 10, Download: 100, Metadata: model.Metadata{Process: "app-1"}},
				{ID: "c2", Upload: 20, Download: 200, Metadata: model.Metadata{Process: "app-2"}},
			},
		},
		connViewMode: ConnViewTraffic,
	}

	const width, height = 120, 30
	// 找到 Top N 区域的坐标
	x, y, ok := findConnMousePoint(state, width, height, MouseTargetTopN, -1)
	if !ok {
		t.Fatalf("failed to locate TopN section mouse point")
	}

	next, cmd := state.HandleMouseLeft(x, y, width, height)
	if cmd != nil {
		t.Fatalf("expected nil cmd on first topN click")
	}
	next, cmd = next.HandleMouseLeft(x, y, width, height)
	if cmd != nil {
		t.Fatalf("expected nil cmd on topN double click")
	}

	after := next.ToPageState(nil, width, height)
	if !after.TopNModalMode {
		t.Fatalf("expected topN modal opened after TopN double click")
	}
}

func TestConnsHandleMouseLeft_DoubleClickTopNModalItemEntersDetail(t *testing.T) {
	state := State{
		topNModalMode: true,
		Connections: &model.ConnectionsResponse{
			Connections: []model.Connection{
				{
					ID: "conn-top-1",
					Metadata: model.Metadata{
						Host: "top.example.com",
					},
					Download: 1000,
				},
			},
		},
	}

	const width, height = 120, 30
	// 找到 Top N 弹窗中第一项的坐标
	x, y, ok := findConnMousePoint(state, width, height, MouseTargetTopNModalItem, 0)
	if !ok {
		t.Fatalf("failed to locate TopN modal item mouse point")
	}

	next, cmd := state.HandleMouseLeft(x, y, width, height)
	if cmd != nil {
		t.Fatalf("expected nil cmd on first click")
	}
	if !next.topNModalMode {
		t.Fatalf("expected topN modal still open after first click")
	}

	next, cmd = next.HandleMouseLeft(x, y, width, height)
	if cmd != nil {
		t.Fatalf("expected no lookup command for a connection with no destination IP")
	}
	if !next.topNModalMode {
		t.Fatalf("expected topN modal retained after double click to allow returning")
	}
	if !next.connDetailMode {
		t.Fatalf("expected detail mode enabled after double click")
	}
	if next.connDetailSnapshot == nil || next.connDetailSnapshot.ID != "conn-top-1" {
		t.Fatalf("expected detail snapshot for conn-top-1, got %#v", next.connDetailSnapshot)
	}

	// 模拟双击详情页面区域以关闭它
	// 双击 (10, 10)
	next, _ = next.HandleMouseLeft(10, 10, width, height)
	next, _ = next.HandleMouseLeft(10, 10, width, height)
	if next.connDetailMode {
		t.Fatalf("expected detail mode closed after double click")
	}
	if !next.topNModalMode {
		t.Fatalf("expected topN modal still active after closing detail")
	}
}

func TestConnsHandleMouseLeft_ClickOutsideTopNModalCloses(t *testing.T) {
	state := State{
		topNModalMode: true,
		Connections: &model.ConnectionsResponse{
			Connections: []model.Connection{
				{ID: "c1", Upload: 10, Download: 100, Metadata: model.Metadata{Process: "app-1"}},
				{ID: "c2", Upload: 20, Download: 200, Metadata: model.Metadata{Process: "app-2"}},
				{ID: "c3", Upload: 30, Download: 300, Metadata: model.Metadata{Process: "app-3"}},
				{ID: "c4", Upload: 40, Download: 400, Metadata: model.Metadata{Process: "app-4"}},
				{ID: "c5", Upload: 50, Download: 500, Metadata: model.Metadata{Process: "app-5"}},
				{ID: "c6", Upload: 60, Download: 600, Metadata: model.Metadata{Process: "app-6"}},
			},
		},
	}

	const width, height = 120, 30
	items := state.CalculateTopN(0, 5*time.Minute)
	left, top, right, bottom := components.ResolveTopNModalBounds(items, width, height, 0)
	if right <= left || bottom <= top {
		t.Fatalf("invalid topN modal bounds: left=%d top=%d right=%d bottom=%d", left, top, right, bottom)
	}

	clickX := 0
	clickY := 0
	if left > 0 {
		clickX = left - 1
		clickY = top
	}

	next, cmd := state.HandleMouseLeft(clickX, clickY, width, height)
	if cmd != nil {
		t.Fatalf("expected nil cmd when closing topN modal by outside click")
	}
	if next.topNModalMode {
		t.Fatalf("expected topN modal closed by outside click")
	}
}

func TestConnsHandleMouseLeft_ClickTabClosesDetail(t *testing.T) {
	state := State{
		connDetailMode: true,
		connDetailSnapshot: &model.Connection{
			ID: "conn-1",
			Metadata: model.Metadata{
				Host:          "example.com",
				DestinationIP: "1.1.1.1",
			},
		},
	}
	state.connDetailGeo.Info = &model.IPInfo{Country: "TW"}
	state.connDetailLeftPanel.ScrollTop = 2
	state.connDetailRightPanel.ScrollTop = 3
	state.connDetailFocusPanel = 1

	const width, height = 120, 30
	// 找到模式切换栏的某个按钮（例如历史记录按钮）
	x, y, ok := findConnMousePoint(state, width, height, MouseTargetViewHistory, -1)
	if !ok {
		t.Fatalf("failed to locate history tab mouse point")
	}

	next, cmd := state.HandleMouseLeft(x, y, width, height)
	if cmd != nil {
		t.Fatalf("expected nil cmd when closing detail by tab click")
	}
	if next.connDetailMode {
		t.Fatalf("expected detail mode closed by tab click")
	}
	if next.connDetailSnapshot != nil {
		t.Fatalf("expected detail snapshot cleared after close")
	}
	if next.connDetailGeo.Info != nil {
		t.Fatalf("expected ip info cleared after close")
	}
	if next.connDetailLeftPanel.ScrollTop != 0 || next.connDetailRightPanel.ScrollTop != 0 {
		t.Fatalf("expected detail scroll reset after close, got left=%d right=%d", next.connDetailLeftPanel.ScrollTop, next.connDetailRightPanel.ScrollTop)
	}
	if next.connDetailFocusPanel != 0 {
		t.Fatalf("expected detail focus reset after close, got %d", next.connDetailFocusPanel)
	}
}

func TestConnsHandleMouseLeft_DoubleClickDetailClosesModal(t *testing.T) {
	state := State{
		connDetailMode: true,
		connDetailSnapshot: &model.Connection{
			ID: "conn-1",
			Metadata: model.Metadata{
				Host:          "example.com",
				DestinationIP: "1.1.1.1",
			},
		},
	}

	const width, height = 120, 30
	// 点击详情区域（在模式切换栏下方），y = 10
	clickX := 10
	clickY := 10

	next, cmd := state.HandleMouseLeft(clickX, clickY, width, height)
	if cmd != nil {
		t.Fatalf("expected nil cmd when clicking inside detail")
	}
	if !next.connDetailMode {
		t.Fatalf("expected detail mode keep open on single click")
	}
	if next.connDetailSnapshot == nil || next.connDetailSnapshot.ID != "conn-1" {
		t.Fatalf("expected detail snapshot retained, got %#v", next.connDetailSnapshot)
	}

	// 双击退出
	next, cmd = next.HandleMouseLeft(clickX, clickY, width, height)
	if cmd != nil {
		t.Fatalf("expected nil cmd on double click")
	}
	if next.connDetailMode {
		t.Fatalf("expected detail mode close on double click")
	}
}

func TestConnsDetailInputTakesPriorityOverTopNModal(t *testing.T) {
	state := State{
		topNModalMode: true,
		Connections: &model.ConnectionsResponse{
			Connections: []model.Connection{
				{ID: "conn-1", Download: 100, Metadata: model.Metadata{Host: "example.com"}},
			},
		},
		connDetailMode: true,
		connDetailSnapshot: &model.Connection{
			ID: "conn-1",
			Metadata: model.Metadata{
				Host:        "example.com",
				ProcessPath: strings.Repeat("C:/very/long/path/", 20),
			},
			Chains: []string{"a", "b", "c", "d", "e", "f", "g", "h"},
		},
		connDetailFocusPanel: 1,
	}
	state.connDetailRightPanel.MaxScroll = 40

	next, cmd := state.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if cmd != nil {
		t.Fatalf("expected nil cmd while scrolling detail, got non-nil")
	}
	if next.connDetailRightPanel.ScrollTop != 1 {
		t.Fatalf("expected right detail scroll to advance, got %d", next.connDetailRightPanel.ScrollTop)
	}
	if next.topNModalPanel.ScrollTop != 0 {
		t.Fatalf("expected hidden topN modal scroll unchanged, got %d", next.topNModalPanel.ScrollTop)
	}

	next, _ = next.HandleMouseScroll(false, 90, 10, 120, 30)
	if next.connDetailRightPanel.ScrollTop != 2 {
		t.Fatalf("expected mouse wheel to advance right detail scroll, got %d", next.connDetailRightPanel.ScrollTop)
	}
	if next.topNModalPanel.ScrollTop != 0 {
		t.Fatalf("expected hidden topN modal scroll unchanged after mouse wheel, got %d", next.topNModalPanel.ScrollTop)
	}
}

func TestConnsChartDoubleClickThreshold_Allows500msGap(t *testing.T) {
	var state State
	base := time.Unix(1000, 0)

	if state.doubleClickDetector.IsDoubleClickWithThreshold(MouseTargetChart, 0, base, connsChartDoubleClickMax) {
		t.Fatalf("first click should not be treated as double click")
	}

	second := base.Add(500 * time.Millisecond)
	if !state.doubleClickDetector.IsDoubleClickWithThreshold(MouseTargetChart, 0, second, connsChartDoubleClickMax) {
		t.Fatalf("expected chart second click within 500ms to be treated as double click")
	}
}

func findConnMousePoint(
	state State,
	width int,
	height int,
	target MouseTarget,
	index int,
) (int, int, bool) {
	pageState := state.ToPageState(nil, width, height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			hit := ResolveMouseHit(pageState, x, y)
			if hit.Target != target {
				if (target == MouseTargetChart || target == MouseTargetTopN) && (hit.Target == MouseTargetChart || hit.Target == MouseTargetTopN) {
					// chart and topN are overlapping or related
				} else {
					continue
				}
			}
			if index >= 0 && hit.Index != index {
				continue
			}
			return x, y, true
		}
	}
	return 0, 0, false
}

func TestConnectionMouseSelectsThirdRowBeforeKeyboardInput(t *testing.T) {
	for _, source := range []string{"REST", "WebSocket", "history"} {
		t.Run(source, func(t *testing.T) {
			state := NewState("", nil, nil, 0, nil)
			state.setConnViewMode(ConnViewActive)
			conns := []model.Connection{{ID: "one"}, {ID: "two"}, {ID: "three"}}
			switch source {
			case "REST":
				state = state.ApplyConnections(&model.ConnectionsResponse{Connections: conns})
			case "WebSocket":
				state = state.ApplyWSConnections(api.ConnectionsData{Connections: []api.ConnectionData{{ID: "one"}, {ID: "two"}, {ID: "three"}}})
			case "history":
				for _, conn := range conns {
					state.appendClosed(conn)
				}
				state.rebuildCachedClosedConns()
				state.setConnViewMode(ConnViewHistory)
			}
			initialCount := state.filterList.ItemCount
			want := state.filteredConnections().at(2).ID
			const width, height = 120, 30
			x, y, ok := findConnMousePoint(state, width, height, MouseTargetConnection, 2)
			if !ok {
				t.Fatal("failed to find the third connection")
			}
			state, cmd := state.HandleMouseLeft(x, y, width, height)
			if cmd != nil || state.filterList.Cursor != 2 {
				t.Fatalf("first click cursor = %d, want 2", state.filterList.Cursor)
			}
			state, _ = state.HandleMouseLeft(x, y, width, height)
			if state.connDetailSnapshot == nil || state.connDetailSnapshot.ID != want {
				t.Fatalf("double click opened %+v, want connection %q", state.connDetailSnapshot, want)
			}
			if initialCount != len(conns) {
				t.Fatalf("list size before first click = %d, want %d", initialCount, len(conns))
			}
		})
	}
}

func TestTopNModalHitTestAlignsWithRenderedRowsAndDimensions(t *testing.T) {
	state := NewState("", nil, nil, 0, nil)
	state.topNModalMode = true
	state.Connections = &model.ConnectionsResponse{
		Connections: []model.Connection{
			{ID: "c1", Download: 1000, Metadata: model.Metadata{Host: "alpha.example"}},
			{ID: "c2", Download: 500, Metadata: model.Metadata{Host: "beta.example"}},
		},
	}
	const width, height = 120, 30
	ps := state.ToPageState(nil, width, height)
	rendered := strings.Split(ansi.Strip(components.RenderTopNModalForDim(ps.TopNModalItems, ps.TopNDim, width, height, ps.TopNModalScroll)), "\n")

	row0Y := -1
	row0X := -1
	for y, line := range rendered {
		if idx := strings.Index(line, "alpha.example"); idx >= 0 {
			row0Y = y
			row0X = ansi.StringWidth(line[:idx])
			break
		}
	}
	if row0Y < 0 {
		t.Fatalf("failed to locate rendered TopN row 0")
	}

	// Blank spacer line directly above row0 must not hit item 0.
	if hit := ResolveMouseHit(ps, row0X, row0Y-1); hit.Target != ConnectionsMouseTargetNone {
		t.Fatalf("expected blank spacer above row 0 to miss, got %+v", hit)
	}
	// Exact rendered row0 Y must hit item 0.
	if hit := ResolveMouseHit(ps, row0X, row0Y); hit.Target != MouseTargetTopNModalItem || hit.Index != 0 {
		t.Fatalf("expected item 0 at rendered row %d, got %+v", row0Y, hit)
	}
	// Exact rendered row1 Y must hit item 1.
	if hit := ResolveMouseHit(ps, row0X, row0Y+1); hit.Target != MouseTargetTopNModalItem || hit.Index != 1 {
		t.Fatalf("expected item 1 at rendered row %d, got %+v", row0Y+1, hit)
	}
	// Blank/hint line below row1 must not hit an item.
	if hit := ResolveMouseHit(ps, row0X, row0Y+2); hit.Target != ConnectionsMouseTargetNone {
		t.Fatalf("expected line below last item to miss, got %+v", hit)
	}

	// Double-clicking TopN items under Device, ExitNode, and SniffHost-only Domain opens details.
	for _, tc := range []struct {
		name string
		dim  components.TopNDimension
		conn model.Connection
	}{
		{"device", components.TopNByDevice, model.Connection{ID: "dev-1", Download: 900, Metadata: model.Metadata{SourceIP: "192.168.1.50"}}},
		{"exit_node", components.TopNByExitNode, model.Connection{ID: "exit-1", Download: 900, Chains: []string{"HK-Edge"}}},
		{"sniff_host", components.TopNByDomain, model.Connection{ID: "sniff-1", Download: 900, Metadata: model.Metadata{SniffHost: "sniffed.example"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := NewState("", nil, nil, 0, nil)
			st.topNModalMode = true
			st.topNDim = tc.dim
			if tc.dim == components.TopNByDevice {
				st.deviceAliases = map[string]string{"192.168.1.50": "Laptop"}
			}
			st.Connections = &model.ConnectionsResponse{Connections: []model.Connection{tc.conn}}
			x, y, ok := findConnMousePoint(st, width, height, MouseTargetTopNModalItem, 0)
			if !ok {
				t.Fatalf("failed to find TopN item 0 for dim %v", tc.dim)
			}
			st, _ = st.HandleMouseLeft(x, y, width, height)
			st, _ = st.HandleMouseLeft(x, y, width, height)
			if !st.connDetailMode || st.connDetailSnapshot == nil || st.connDetailSnapshot.ID != tc.conn.ID {
				t.Fatalf("expected detail opened for %s, got %+v", tc.conn.ID, st.connDetailSnapshot)
			}
		})
	}
}
