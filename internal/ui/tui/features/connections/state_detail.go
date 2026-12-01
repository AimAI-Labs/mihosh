package connections

import (
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections/components"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

type detailTextSelection struct {
	components.ConnectionDetailSelection
	anchor   [2]int
	dragging bool
	duration string
}

// DetailMode 返回是否处于详情模式
func (s State) DetailMode() bool { return s.connDetailMode }

func (s State) openSelectedConnectionDetail() (State, tea.Cmd) {
	conn := s.selectedConnection()
	if conn == nil {
		return s, nil
	}
	return s.openConnectionDetail(conn)
}

func (s State) openConnectionDetail(conn *model.Connection) (State, tea.Cmd) {
	if conn == nil {
		return s, nil
	}
	snapshot := *conn
	s.connDetailSnapshot = &snapshot
	s.connDetailMode = true
	s.connDetailGeo = components.ConnectionGeoDetail{}
	s.connIPRequestID++
	s.connDetailLeftPanel = common.ScrollablePanel{}
	s.connDetailRightPanel = common.ScrollablePanel{}
	s.connDetailFocusPanel = 0
	s.connDetailJSON = components.ConnectionJSONText(&snapshot)
	s.connDetailSelection = detailTextSelection{}
	return s, fetchIPInfoWithID(s.connIPRequestID, strings.TrimSpace(snapshot.Metadata.DestinationIP))
}

func (s *State) closeConnectionDetail() {
	s.connDetailMode = false
	s.routePending = false
	s.connDetailSnapshot = nil
	s.connDetailGeo = components.ConnectionGeoDetail{}
	s.connDetailLeftPanel.Reset()
	s.connDetailRightPanel.Reset()
	s.connDetailFocusPanel = 0
	s.connDetailJSON = ""
	s.connDetailSelection = detailTextSelection{}
}

func (s State) handleDetailKey(msg tea.KeyMsg) (State, tea.Cmd) {
	switch {
	case msg.String() == "r":
		return s.locateRoute(false)
	case msg.String() == "g":
		return s.locateRoute(true)
	case msg.String() == "e":
		s.toggleDetailGeo()
	case key.Matches(msg, common.Keys.Escape, common.Keys.Enter), msg.String() == "q":
		s.closeConnectionDetail()
	case key.Matches(msg, common.Keys.Left), msg.String() == "h":
		s.setDetailPanel(0)
	case key.Matches(msg, common.Keys.Right), msg.String() == "l":
		s.setDetailPanel(1)
	case msg.Type == tea.KeyTab, msg.Type == tea.KeyShiftTab:
		s.setDetailPanel(1 - s.connDetailFocusPanel)
	case key.Matches(msg, common.Keys.Up, common.Keys.Down), msg.String() == "j", msg.String() == "k":
		panel := s.detailScrollPanel(s.connDetailFocusPanel)
		if s.connDetailWidth > 0 && s.connDetailHeight > 0 {
			layout := layoutConnectionDetail(s.ToPageState(s.chartData, s.connDetailWidth, s.connDetailHeight))
			panel.SetMaxScroll(layout.detail.MaxScroll(s.connDetailFocusPanel))
		}
		panel.Update(msg)
	}
	return s, nil
}

func (s *State) setDetailPanel(panel int) {
	if panel != s.connDetailFocusPanel {
		if s.connDetailSelection.dragging {
			s.connDetailSelection = detailTextSelection{}
		}
		s.connDetailFocusPanel = panel
	}
}

func (s *State) detailScrollPanel(panel int) *common.ScrollablePanel {
	if panel == 0 {
		return &s.connDetailLeftPanel
	}
	return &s.connDetailRightPanel
}

func (s *State) toggleDetailGeo() {
	if s.connDetailGeo.CanExpand() {
		if s.connDetailSelection.Panel == 0 {
			s.connDetailSelection = detailTextSelection{}
		}
		s.connDetailGeo.Expanded = !s.connDetailGeo.Expanded
		s.setDetailPanel(0)
	}
}

func (s State) dragDetailText(msg messages.PageMouseDragMsg) (State, tea.Cmd) {
	selection := &s.connDetailSelection
	if !s.connDetailMode || !selection.dragging {
		return s, nil
	}
	if msg.Width > 0 && msg.Height > 0 {
		layout := layoutConnectionDetail(s.ToPageState(s.chartData, msg.Width, msg.Height))
		if layout.detail.Text(selection.Panel) != selection.Text {
			s.connDetailSelection = detailTextSelection{}
			return s, nil
		}
		panel, start, end, ok := layout.detail.TextCellAt(msg.X, msg.Y-layout.detailY)
		if ok && panel == selection.Panel {
			cell := [2]int{start, end}
			selection.Span = [2]int{}
			if cell != selection.anchor {
				selection.Span = [2]int{min(start, selection.anchor[0]), max(end, selection.anchor[1])}
				s.doubleClickDetector = common.DoubleClickDetector[MouseTarget]{}
			}
		}
	}
	if !msg.Release {
		return s, nil
	}
	selection.dragging = false
	text := selection.Text[selection.Span[0]:selection.Span[1]]
	if strings.TrimSpace(text) == "" {
		s.connDetailSelection = detailTextSelection{}
		return s, nil
	}
	return s, func() tea.Msg {
		if common.WriteClipboard(text) {
			return messages.NoticeMsg{Text: i18n.T("conns.detail.copied"), Level: messages.NoticeSuccess}
		}
		return messages.NoticeMsg{Text: i18n.T("conns.detail.copy_failed"), Level: messages.NoticeWarning}
	}
}
