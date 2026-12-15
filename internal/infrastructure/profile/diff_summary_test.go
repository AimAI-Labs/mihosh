package profile

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSummarizeSubscriptionDiff(t *testing.T) {
	oldYAML := []byte(`
proxies:
  - { name: HK-1, type: ss }
  - { name: JP-1, type: ss }
proxy-groups:
  - { name: Proxy, type: select }
`)
	newYAML := []byte(`
proxies:
  - { name: HK-1, type: ss }
  - { name: US-1, type: ss }
  - { name: SG-1, type: ss }
proxy-groups:
  - { name: Proxy, type: select }
  - { name: AI, type: select }
`)

	// First fetch with empty oldRaw treats all nodes as added.
	initial := SummarizeSubscriptionDiff(nil, oldYAML)
	require.NotNil(t, initial)
	require.Equal(t, 2, initial.AddedNodes)
	require.Equal(t, 0, initial.RemovedNodes)
	require.Equal(t, 2, initial.TotalNodes)
	require.Equal(t, 1, initial.AddedGroups)
	require.True(t, initial.Changed)

	// Update computes additions and removals accurately.
	diff := SummarizeSubscriptionDiff(oldYAML, newYAML)
	require.NotNil(t, diff)
	require.Equal(t, 2, diff.AddedNodes)
	require.Equal(t, 1, diff.RemovedNodes)
	require.Equal(t, 3, diff.TotalNodes)
	require.Equal(t, 1, diff.AddedGroups)
	require.Equal(t, 0, diff.RemovedGroups)
	require.True(t, diff.Changed)

	// Unchanged fetch marks Changed=false.
	same := SummarizeSubscriptionDiff(newYAML, newYAML)
	require.NotNil(t, same)
	require.False(t, same.Changed)
	require.False(t, same.HasDelta())

	// Non-mapping YAML returns nil.
	require.Nil(t, SummarizeSubscriptionDiff(oldYAML, []byte("not: [valid")))
}

func TestEvaluateSubscriptionHealth(t *testing.T) {
	now := time.Unix(1700000000, 0)
	require.Nil(t, EvaluateSubscriptionHealth(nil, now))

	// Healthy subscription
	healthy := EvaluateSubscriptionHealth(&SubscriptionUsage{
		UsedBytes:  50,
		TotalBytes: 100,
		ExpiresAt:  now.Add(10 * 24 * time.Hour).Unix(),
	}, now)
	require.False(t, healthy.HasAlert())
	require.Equal(t, 50.0, healthy.UsedPercent)
	require.Equal(t, 10, healthy.DaysLeft)

	// Low quota + expiring soon
	warn := EvaluateSubscriptionHealth(&SubscriptionUsage{
		UsedBytes:  92,
		TotalBytes: 100,
		ExpiresAt:  now.Add(36 * time.Hour).Unix(),
	}, now)
	require.True(t, warn.HasAlert())
	require.True(t, warn.QuotaLow)
	require.False(t, warn.QuotaExhausted)
	require.True(t, warn.ExpiringSoon)
	require.False(t, warn.Expired)
	require.Equal(t, 2, warn.DaysLeft)

	// Exhausted + expired
	crit := EvaluateSubscriptionHealth(&SubscriptionUsage{
		UsedBytes:  100,
		TotalBytes: 100,
		ExpiresAt:  now.Add(-time.Hour).Unix(),
	}, now)
	require.True(t, crit.HasAlert())
	require.True(t, crit.QuotaExhausted)
	require.True(t, crit.Expired)
}
