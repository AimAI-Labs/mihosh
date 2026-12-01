package connections

import (
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections/components"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
)

type detailJSONSelection struct {
	anchor, span [2]int
	dragging     bool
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
	s.connDetailLeftPanel.Reset()
	s.connDetailRightPanel.Reset()
	s.connDetailFocusPanel = 0
	s.connDetailJSON = components.ConnectionJSONText(&snapshot)
	s.connDetailJSONLineCount = strings.Count(s.connDetailJSON, "\n") + 1
	s.connDetailSelection = detailJSONSelection{}
	s.connDetailRightPanel.SetMaxScroll(max(0, s.connDetailJSONLineCount-5))
	s.connDetailLeftPanel.SetMaxScroll(0)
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
	s.connDetailJSONLineCount = 0
	s.connDetailJSON = ""
	s.connDetailSelection = detailJSONSelection{}
}

func (s *State) toggleDetailGeo() {
	if s.connDetailGeo.CanExpand() {
		s.connDetailGeo.Expanded = !s.connDetailGeo.Expanded
		s.connDetailFocusPanel = 0
	}
}

func (s State) dragDetailJSON(msg messages.PageMouseDragMsg) (State, tea.Cmd) {
	selection := &s.connDetailSelection
	if !s.connDetailMode || !selection.dragging {
		return s, nil
	}
	if msg.X >= 0 && msg.Y >= 0 {
		layout := layoutConnectionDetail(s.ToPageState(s.chartData, msg.Width, msg.Height))
		start, end, ok := layout.detail.JSONCellAt(msg.X, msg.Y-layout.detailY)
		if ok {
			cell := [2]int{start, end}
			selection.span = [2]int{}
			if cell != selection.anchor {
				selection.span = [2]int{min(start, selection.anchor[0]), max(end, selection.anchor[1])}
			}
		}
	}
	if !msg.Release {
		return s, nil
	}
	selection.dragging = false
	text := s.connDetailJSON[selection.span[0]:selection.span[1]]
	if strings.TrimSpace(text) == "" {
		return s, nil
	}
	return s, func() tea.Msg {
		if common.WriteClipboard(text) {
			return messages.NoticeMsg{Text: i18n.T("conns.detail.copied"), Level: messages.NoticeSuccess}
		}
		return messages.NoticeMsg{Text: i18n.T("conns.detail.copy_failed"), Level: messages.NoticeWarning}
	}
}

// clampRightScroll 约束右侧(JSON)滚动偏移上限
func (s *State) clampRightScroll() {
	maxScroll := s.connDetailJSONLineCount - 5
	if maxScroll < 0 {
		maxScroll = 0
	}
	s.connDetailRightPanel.SetMaxScroll(maxScroll)
}
