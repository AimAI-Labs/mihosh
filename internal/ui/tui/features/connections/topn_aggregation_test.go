package connections

import (
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/features/connections/components"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestTopNMultiDimensionalAggregationAndDeviceAliases(t *testing.T) {
	i18n.Init()
	s := NewState("", nil, nil, 1000, model.NewChartData(10))
	s = s.SetDeviceAliases(map[string]string{
		"192.168.1.10": "MacBook",
	})
	s = s.ApplyConnections(&model.ConnectionsResponse{
		Connections: []model.Connection{
			{
				ID:       "1",
				Download: 600,
				Upload:   100,
				Chains:   []string{"HK-01", "Proxy"},
				Metadata: model.Metadata{
					Process:  "curl",
					SourceIP: "192.168.1.10",
					Host:     "api.openai.com",
				},
			},
			{
				ID:       "2",
				Download: 300,
				Upload:   100,
				Chains:   []string{"HK-01", "Proxy"},
				Metadata: model.Metadata{
					Process:  "node",
					SourceIP: "192.168.1.10",
					Host:     "github.com",
				},
			},
			{
				ID:       "3",
				Download: 200,
				Upload:   50,
				Chains:   []string{"DIRECT"},
				Metadata: model.Metadata{
					Process:  "curl",
					SourceIP: "192.168.1.50",
					Host:     "api.openai.com",
				},
			},
		},
	})

	// 1. Default dimension: Process
	procItems := s.CalculateTopN(0, 5*time.Minute)
	require.Len(t, procItems, 2)
	require.Equal(t, "curl", procItems[0].Name)
	require.Equal(t, int64(950), procItems[0].TotalBytes)
	require.Equal(t, 2, procItems[0].ConnCount)

	// 2. Device dimension resolves alias + aggregates by source IP
	s = s.CycleTopNDim(1)
	require.Equal(t, components.TopNByDevice, s.topNDim)
	devItems := s.CalculateTopN(0, 5*time.Minute)
	require.Len(t, devItems, 2)
	require.Equal(t, "MacBook (192.168.1.10)", devItems[0].Name)
	require.Equal(t, int64(1100), devItems[0].TotalBytes)
	require.Equal(t, 2, devItems[0].ConnCount)
	require.Equal(t, "192.168.1.50", devItems[1].Name)

	// 3. Domain dimension aggregates across processes/devices
	s = s.CycleTopNDim(1)
	require.Equal(t, components.TopNByDomain, s.topNDim)
	domItems := s.CalculateTopN(0, 5*time.Minute)
	require.Len(t, domItems, 2)
	require.Equal(t, "api.openai.com", domItems[0].Name)
	require.Equal(t, int64(950), domItems[0].TotalBytes)
	require.Equal(t, 2, domItems[0].ConnCount)

	// 4. Exit node dimension uses leaf node (Chains[0])
	s = s.CycleTopNDim(1)
	require.Equal(t, components.TopNByExitNode, s.topNDim)
	nodeItems := s.CalculateTopN(0, 5*time.Minute)
	require.Len(t, nodeItems, 2)
	require.Equal(t, "HK-01", nodeItems[0].Name)
	require.Equal(t, int64(1100), nodeItems[0].TotalBytes)
	require.Equal(t, 2, nodeItems[0].ConnCount)

	// 5. Modal dimension switching via Tab & rendering
	s.topNModalMode = true
	next, _ := s.Update(tea.KeyMsg{Type: tea.KeyTab})
	require.Equal(t, components.TopNByProcess, next.topNDim)
	rendered := ansi.Strip(RenderConnectionsPage(next.ToPageState(model.NewChartData(10), 100, 30)))
	require.Contains(t, rendered, "["+i18n.T("conns.topn.dim_process")+"]")
	require.Contains(t, rendered, "curl (2)")
}
