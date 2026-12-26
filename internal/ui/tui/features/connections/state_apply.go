package connections

import (
	"slices"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections/components"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
)

// ApplyWSConnections 处理 WebSocket 连接推送（含历史记录检测与相邻样本速率估算）
func (s State) ApplyWSConnections(data service.ConnectionsData) State {
	data.Connections = slices.Clone(data.Connections)
	return s.ConsumeWSConnections(data)
}

// ConsumeWSConnections 接收收件箱独占的解码结果。调用方交出切片所有权，之后不再读写。
func (s State) ConsumeWSConnections(data service.ConnectionsData) State {
	return s.applyWSConnectionsAt(data, time.Now())
}

func (s State) applyWSConnectionsAt(data service.ConnectionsData, now time.Time) State {
	conns := data.Connections
	// ID 顺序稳定时复用只读索引。重复 ID 仍按上一帧的最后一条记录估速。
	sameOrder := len(conns) == len(s.prevWS) && len(conns) == len(s.prevConnIDs)
	if sameOrder {
		for i := range conns {
			if conns[i].ID != s.prevWS[i].ID {
				sameOrder = false
				break
			}
		}
	}
	currentIDs := s.prevConnIDs
	if !sameOrder {
		currentIDs = make(map[string]int, len(conns))
		for i := range conns {
			currentIDs[conns[i].ID] = i
		}
		s.recordClosed(currentIDs, now)
	}
	if dt := now.Sub(s.lastWSAt).Seconds(); dt > 0 && !s.lastWSAt.IsZero() && len(s.prevConnIDs) != 0 {
		for i := range conns {
			conn := &conns[i]
			if conn.DownloadSpeed != 0 || conn.UploadSpeed != 0 {
				continue
			}
			idx := i
			if !sameOrder {
				var exists bool
				idx, exists = s.prevConnIDs[conn.ID]
				if !exists {
					continue
				}
			}
			prev := &s.prevWS[idx]
			if d := conn.Download - prev.Download; d > 0 {
				conn.DownloadSpeed = int64(float64(d) / dt)
			}
			if u := conn.Upload - prev.Upload; u > 0 {
				conn.UploadSpeed = int64(float64(u) / dt)
			}
		}
	}
	s.prevWS = conns
	s.prevConnIDs = currentIDs
	s.lastWSAt = now
	return s.ApplyConnections(&model.ConnectionsResponse{
		DownloadTotal: data.DownloadTotal,
		UploadTotal:   data.UploadTotal,
		Connections:   conns,
	})
}

// 同一帧关闭的连接只移动一次历史窗口。先收集下标，避免复制即将被淘汰的元数据。
func (s *State) recordClosed(current map[string]int, now time.Time) {
	var closed [common.ClosedConnCap]int
	n := 0
	for id, i := range s.prevConnIDs {
		if _, ok := current[id]; !ok {
			closed[n] = i
			n++
			if n == len(closed) {
				break
			}
		}
	}
	if n == 0 {
		return
	}
	size := min(len(s.closedConns)+n, common.ClosedConnCap)
	if cap(s.closedConns) < size {
		buf := make([]model.Connection, size, min(common.ClosedConnCap, max(size, 2*cap(s.closedConns), 16)))
		copy(buf[n:], s.closedConns)
		s.closedConns = buf
	} else {
		s.closedConns = s.closedConns[:size]
		copy(s.closedConns[n:], s.closedConns)
	}
	for i, idx := range closed[:n] {
		s.closedConns[i] = s.prevWS[idx]
		s.closedConns[i].ClosedAt = now
	}
}

// ApplyConnections 替换活跃连接快照
func (s State) ApplyConnections(resp *model.ConnectionsResponse) State {
	var selected string
	if !s.paused && !s.pageHidden {
		selected = s.activeSelectionID()
	}
	s.Connections = resp
	// 暂停期间查询的仍是冻结快照，无需为每帧重新排序。
	if !s.paused {
		s.connGen++
		s.queryCache.reset()
	}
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
	if s.connViewMode == ConnViewActive && !s.selectionCleared {
		rows := s.filteredConnections()
		if i := s.filterList.Cursor; i >= 0 && i < rows.Len() {
			return rows.at(i).ID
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
	s.filterList.SetItemCount(visible.Len())
	for i := range visible.Len() {
		if visible.at(i).ID == id {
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
	s.prevConnIDs = nil
	s.prevWS = nil
	return s
}

// UpdateProxyAddr 更新代理地址（设置页保存后调用）
func (s State) UpdateProxyAddr(addr string) State {
	s.proxyAddr = addr
	return s
}
