package connections

import (
	"strconv"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
)

func TestSnapshotReorderAndFrozenRows(t *testing.T) {
	s := NewState("", nil, nil, 0, nil)
	s.connViewMode, s.sortField = ConnViewActive, ConnSortTraffic
	now := time.Unix(100, 0)
	s = s.applyWSConnectionsAt(api.ConnectionsData{Connections: []model.Connection{
		{ID: "a", Download: 50}, {ID: "b", Download: 100},
	}}, now)
	s = s.TogglePause()
	s.removeFrozenConnection("b")
	if len(s.prevWS) != 2 || s.prevWS[1].ID != "b" {
		t.Fatal("editing frozen rows changed the live speed baseline")
	}
	s = s.applyWSConnectionsAt(api.ConnectionsData{Connections: []model.Connection{
		{ID: "b", Download: 110}, {ID: "a", Download: 250},
	}}, now.Add(2*time.Second))
	if got := s.filteredConnections(); got.Len() != 1 || got.at(0).ID != "a" || got.at(0).Download != 50 {
		t.Fatal("paused list did not keep its snapshot")
	}
	s = s.TogglePause()
	if got := s.filteredConnections(); got.Len() != 2 || got.at(0).ID != "a" ||
		got.at(0).DownloadSpeed != 100 || got.at(1).DownloadSpeed != 5 || len(s.ClosedConnections()) != 0 {
		t.Fatal("reordered connection speeds or selection are incorrect")
	}
	input := api.ConnectionsData{Connections: []model.Connection{{ID: "b", Download: 400}}}
	s = s.ApplyWSConnections(input)
	input.Connections[0].ID = "changed"
	if input.Connections[0].DownloadSpeed != 0 || s.Connections.Connections[0].ID != "b" {
		t.Fatal("public snapshot API aliased its input")
	}
	if history := s.ClosedConnections(); len(history) != 1 || history[0].ID != "a" {
		t.Fatal("missing closed connection")
	}
}

func TestConnectionHistoryBoundsBulkClosuresAndFreezes(t *testing.T) {
	s := NewState("", nil, nil, 0, nil)
	s.connViewMode = ConnViewHistory
	conns := make([]model.Connection, common.ClosedConnCap+100)
	for i := range conns {
		conns[i].ID = strconv.Itoa(i)
	}
	s = s.ConsumeWSConnections(api.ConnectionsData{Connections: conns})
	s = s.ConsumeWSConnections(api.ConnectionsData{})
	if len(s.closedConns) != common.ClosedConnCap || cap(s.closedConns) > common.ClosedConnCap {
		t.Fatal("history window exceeded its limit")
	}
	s = s.TogglePause()
	s = s.ConsumeWSConnections(api.ConnectionsData{Connections: []model.Connection{{ID: "next"}}})
	s = s.ConsumeWSConnections(api.ConnectionsData{})
	if s.visibleClosedConnections()[0].ID == "next" || s.closedConns[0].ID != "next" || len(s.closedConns) != common.ClosedConnCap {
		t.Fatal("frozen history changed or latest closure was not kept")
	}
}
