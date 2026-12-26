package model

import (
	"testing"
	"time"
)

func BenchmarkChartWindow(b *testing.B) {
	c := NewChartData(ChartPoints)
	sample := func() {
		c.AddSpeedDataAt(10, 20, time.Unix(100, 0))
		c.AddConnCountData(42)
		c.AddMemoryData(512)
	}
	for range ChartPoints {
		sample()
	}
	b.ReportAllocs()
	for b.Loop() {
		sample()
	}
}

func TestChartWindowReusesStorageAndKeepsNewestSamples(t *testing.T) {
	for _, limit := range []int{1, 3, 32, 60, ChartPoints} {
		c := NewChartData(limit)
		n := 0
		sample := func() {
			n++
			c.AddSpeedDataAt(int64(n), int64(-n), time.Unix(int64(n), 0))
			c.AddConnCountData(n)
			c.AddMemoryData(int64(n * 3))
		}
		for range limit * 3 {
			sample()
		}
		if a := testing.AllocsPerRun(256, sample); a != 0 {
			t.Fatalf("limit %d allocated %v times per sample", limit, a)
		}
		if len(c.SpeedUpHistory) != limit || len(c.SpeedDownHistory) != limit || len(c.SpeedTimestamps) != limit ||
			len(c.MemoryHistory) != limit || len(c.ConnCountHistory) != limit {
			t.Fatalf("window length differs from limit %d", limit)
		}
		for i := range limit {
			want := int64(n - limit + i + 1)
			if c.SpeedUpHistory[i] != want || c.SpeedDownHistory[i] != -want || c.SpeedTimestamps[i].Unix() != want ||
				c.MemoryHistory[i] != 3*want || c.ConnCountHistory[i] != int(want) {
				t.Fatalf("samples misaligned at %d of %d", i, limit)
			}
		}
	}
}
