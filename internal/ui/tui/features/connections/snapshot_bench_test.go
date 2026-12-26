package connections

import (
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/stretchr/testify/require"
)

func BenchmarkWSConnections(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		d := api.ConnectionsData{Connections: make([]api.ConnectionData, n)}
		for i := range d.Connections {
			d.Connections[i].ID = strconv.Itoa(i)
			d.Connections[i].DownloadSpeed = int64(i%43 + 1)
		}
		for _, mode := range []string{"hidden", "speed", "unsorted", "churn", "pause"} {
			b.Run(fmt.Sprintf("N=%d/%s", n, mode), func(b *testing.B) {
				s := NewState("", nil, nil, 1000, nil)
				s.connViewMode = ConnViewActive
				s.sortField = ConnSortSpeed
				s.pageHidden = mode == "hidden"
				if mode == "unsorted" {
					s.sortField = ConnSortDefault
				}
				alt := api.ConnectionsData{Connections: append([]api.ConnectionData(nil), d.Connections...)}
				for i := range alt.Connections {
					alt.Connections[i].ID = "alt" + alt.Connections[i].ID
				}
				now := time.Unix(0, 0)
				s = s.applyWSConnectionsAt(d, now)
				b.ReportAllocs()
				for b.Loop() {
					if mode == "churn" {
						d, alt = alt, d
					}
					if mode == "pause" {
						s = s.TogglePause()
					}
					now = now.Add(time.Second)
					s = s.applyWSConnectionsAt(d, now)
					if mode == "pause" {
						s = s.TogglePause()
					}
				}
			})
		}
	}
}
func TestWSConnectionMetadataMatchesREST(t *testing.T) {
	body := []byte(`{"connections":[{"id":"1","metadata":{"dnsMode":"fake-ip","sniffHost":"sample.invalid","inboundName":"sample","uid":24}}]}`)
	var rest model.ConnectionsResponse
	var ws api.ConnectionsData
	require.NoError(t, json.Unmarshal(body, &rest))
	require.NoError(t, json.Unmarshal(body, &ws))
	s := NewState("", nil, nil, 100, nil).ApplyWSConnections(ws)
	require.Equal(t, rest.Connections, s.Connections.Connections)
	require.Equal(t, "sample.invalid", s.Connections.Connections[0].Metadata.SniffHost)
}

func BenchmarkConnectionSearch(b *testing.B) {
	conns := make([]model.Connection, 10000)
	for i := range conns {
		conns[i] = model.Connection{ID: strconv.Itoa(i), Metadata: model.Metadata{Process: "TestClient", Network: "tcp", Host: "unit.invalid"}, DownloadSpeed: int64(i % 43)}
	}
	query := ConnQuery{Text: "proc:client net:tcp unit", SortBy: ConnSortSpeed}
	b.ReportAllocs()
	for b.Loop() {
		_ = queryConnections(conns, query, time.Now())
	}
}

func BenchmarkConnectionHistory(b *testing.B) {
	data := api.ConnectionsData{Connections: make([]api.ConnectionData, 1000)}
	for i := range data.Connections {
		data.Connections[i].ID = strconv.Itoa(i)
	}
	b.ReportAllocs()
	for b.Loop() {
		s := NewState("", nil, nil, 0, nil)
		for i := 0; i < 1000; i += 10 {
			s = s.ApplyWSConnections(api.ConnectionsData{Connections: data.Connections[i : i+10]})
		}
	}
}
