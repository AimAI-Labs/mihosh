package connections

import (
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections/components"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
)

// ApplyWSConnections 处理 WebSocket 连接推送（含历史记录检测与相邻样本速率估算）
func (s State) ApplyWSConnections(data service.ConnectionsData) State {
	return s.applyWSConnectionsAt(data, time.Now())
}

func (s State) applyWSConnectionsAt(data service.ConnectionsData, now time.Time) State {
	dt := 0.0
	if !s.lastWSAt.IsZero() {
		dt = now.Sub(s.lastWSAt).Seconds()
	}

	currentIDs := make(map[string]model.Connection, len(data.Connections))
	conns := make([]model.Connection, len(data.Connections))
	for i, conn := range data.Connections {
		dlSpeed := conn.DownloadSpeed
		ulSpeed := conn.UploadSpeed
		if dlSpeed == 0 && ulSpeed == 0 && dt > 0 {
			if prev, exists := s.PrevConnIDs[conn.ID]; exists {
				if d := conn.Download - prev.Download; d > 0 {
					dlSpeed = int64(float64(d) / dt)
				}
				if u := conn.Upload - prev.Upload; u > 0 {
					ulSpeed = int64(float64(u) / dt)
				}
			}
		}
		item := model.Connection{
			ID:            conn.ID,
			Upload:        conn.Upload,
			Download:      conn.Download,
			Start:         conn.Start,
			Chains:        conn.Chains,
			Rule:          conn.Rule,
			RulePayload:   conn.RulePayload,
			DownloadSpeed: dlSpeed,
			UploadSpeed:   ulSpeed,
			Metadata: model.Metadata{
				Network:         conn.Metadata.Network,
				Type:            conn.Metadata.Type,
				SourceIP:        conn.Metadata.SourceIP,
				DestinationIP:   conn.Metadata.DestinationIP,
				SourcePort:      conn.Metadata.SourcePort,
				DestinationPort: conn.Metadata.DestinationPort,
				Host:            conn.Metadata.Host,
				Process:         conn.Metadata.Process,
				ProcessPath:     conn.Metadata.ProcessPath,
			},
		}
		currentIDs[conn.ID] = item
		conns[i] = item
	}

	// 检测已关闭的连接写入 Ring Buffer
	if s.PrevConnIDs != nil {
		hasClosed := false
		for id, conn := range s.PrevConnIDs {
			if _, exists := currentIDs[id]; !exists {
				s.appendClosed(conn)
				hasClosed = true
			}
		}
		if hasClosed {
			s.rebuildCachedClosedConns()
		}
	}
	s.PrevConnIDs = currentIDs
	s.lastWSAt = now
	return s.ApplyConnections(&model.ConnectionsResponse{
		DownloadTotal: data.DownloadTotal,
		UploadTotal:   data.UploadTotal,
		Connections:   conns,
	})
}

// ApplyConnections 替换活跃连接快照
func (s State) ApplyConnections(resp *model.ConnectionsResponse) State {
	var selected string
	if !s.paused && !s.pageHidden {
		selected = s.activeSelectionID()
	}
	s.connGen++
	s.Connections = resp
	// 页面不可见时也要释放缓存对旧快照的引用。
	s.queryCache.reset()
	if s.topNCache != nil {
		*s.topNCache = topNCache{}
	}
	if s.paused {
		s.pausedUpdates++
	} else if s.pageHidden {
		if s.hiddenSelectionID != "" && !hasConnectionID(resp, s.hiddenSelectionID) {
			s.hiddenSelectionID = ""
			s.clearActiveSelection()
		}
	} else {
		s.retainActiveSelection(selected)
	}
	return s
}

func hasConnectionID(resp *model.ConnectionsResponse, id string) bool {
	if resp != nil {
		for i := range resp.Connections {
			if resp.Connections[i].ID == id {
				return true
			}
		}
	}
	return false
}

func (s *State) LeavePage() {
	s.hiddenSelectionID = s.activeSelectionID()
	s.pageHidden = true
	s.CancelTest()
}

func (s *State) EnterPage() {
	if !s.pageHidden {
		return
	}
	s.pageHidden = false
	if !s.paused {
		s.retainActiveSelection(s.hiddenSelectionID)
	}
	s.hiddenSelectionID = ""
}

func (s State) activeSelectionID() string {
	if s.connViewMode == ConnViewActive {
		if selected := s.selectedConnection(); selected != nil {
			return selected.ID
		}
	}
	return ""
}

func (s *State) retainActiveSelection(id string) {
	if id == "" {
		s.filterList.SetItemCount(s.filteredConnCount())
		return
	}
	visible := s.filteredConnections()
	s.filterList.SetItemCount(len(visible))
	for i, conn := range visible {
		if conn.ID == id {
			s.filterList.SetCursor(i)
			return
		}
	}
	s.clearActiveSelection()
}

func (s *State) clearActiveSelection() {
	s.selectionCleared = true
	s.lastConnectionClick = ""
	s.inlineDetailPanel.Reset()
}

// ApplyIPInfoMsg 仅在详情仍打开且请求 ID 匹配时应用异步 GeoIP 结果，防止旧请求覆盖新连接。
func (s State) ApplyIPInfoMsg(msg messages.IPInfoMsg) State {
	if s.readOnly || !s.connDetailMode || msg.RequestID != s.connIPRequestID {
		return s
	}
	if s.connDetailSelection.Panel == 0 {
		s.connDetailSelection = detailTextSelection{}
	}
	if msg.Err != nil || msg.Info == nil {
		s.connDetailGeo = components.ConnectionGeoDetail{Failed: true}
		return s
	}
	s.connDetailGeo.Info = msg.Info
	s.connDetailGeo.Failed = false
	return s
}

// UpdateTimeout 更新测速超时（设置页保存后调用）
func (s State) UpdateTimeout(timeout int) State {
	if timeout > 0 {
		s.timeout = timeout
	}
	return s
}

// ResetPrevConnIDs 重置连接快照（切换到连接页时调用）
func (s State) ResetPrevConnIDs() State {
	s.PrevConnIDs = nil
	return s
}

// UpdateProxyAddr 更新代理地址（设置页保存后调用）
func (s State) UpdateProxyAddr(addr string) State {
	s.proxyAddr = addr
	return s
}
