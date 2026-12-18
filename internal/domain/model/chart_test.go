package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestChartDataAddSpeedDataBoundsAndAlignsTimestamps(t *testing.T) {
	c := NewChartData(3)
	base := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

	for i := 1; i <= 5; i++ {
		c.AddSpeedDataAt(int64(i*100), int64(i*200), base.Add(time.Duration(i)*time.Second))
	}

	require.Equal(t, []int64{300, 400, 500}, c.SpeedUpHistory)
	require.Equal(t, []int64{600, 800, 1000}, c.SpeedDownHistory)
	require.Equal(t, []time.Time{
		base.Add(3 * time.Second),
		base.Add(4 * time.Second),
		base.Add(5 * time.Second),
	}, c.SpeedTimestamps)
}

func TestChartDataAddSpeedDataNonPositiveMaxPointsDoesNotPanic(t *testing.T) {
	c := &ChartData{MaxPoints: -1}
	c.AddSpeedData(10, 20)
	c.AddConnCountData(5)
	require.Empty(t, c.SpeedUpHistory)
	require.Empty(t, c.SpeedDownHistory)
	require.Empty(t, c.SpeedTimestamps)
	require.Empty(t, c.ConnCountHistory)
}
