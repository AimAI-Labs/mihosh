package nodes

import (
	"fmt"
	"slices"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
)

func BenchmarkProxySort(b *testing.B) {
	s := NewState(nil, "", 0)
	s.Proxies = make(map[string]model.Proxy, 5000)
	for i := range 5000 {
		name := fmt.Sprintf("Node-%04d", i*43%5000)
		s.Proxies[name] = model.Proxy{Name: name, History: []model.Delay{{Delay: i * 11 % 150}}}
		s.OriginalProxies = append(s.OriginalProxies, name)
	}
	for _, tc := range []struct {
		name  string
		order ProxySortOrder
	}{{"name", SortOrderNameAsc}, {"delay", SortOrderDelayAsc}, {"delayChanged", SortOrderDelayAsc}} {
		b.Run(tc.name, func(b *testing.B) {
			s.ProxySortOrder = tc.order
			b.ReportAllocs()
			for b.Loop() {
				if tc.name == "delayChanged" {
					sample := &s.Proxies[s.OriginalProxies[0]].History[0]
					sample.Delay = (sample.Delay + 1) % 150
				}
				s.applySortOrder()
			}
		})
	}
}

func TestProxySortAndFilterPreserveEqualKeys(t *testing.T) {
	s := NewState(nil, "", 0)
	s.OriginalProxies = []string{"B", "a", "A", "D", "C"}
	s.Proxies = map[string]model.Proxy{
		"B": {History: []model.Delay{{Delay: 10}}},
		"a": {History: []model.Delay{{Delay: 5}}},
		"A": {History: []model.Delay{{Delay: 5}}},
		"D": {History: []model.Delay{{Delay: -1}}},
	}
	for _, tc := range []struct {
		order ProxySortOrder
		want  []string
	}{
		{SortOrderNameAsc, []string{"a", "A", "B", "C", "D"}},
		{SortOrderAvailable, []string{"a", "A", "B"}},
		{SortOrderDelayAsc, []string{"a", "A", "B", "C", "D"}},
		{SortOrderOriginal, []string{"B", "a", "A", "D", "C"}},
	} {
		s.ProxySortOrder = tc.order
		s.applySortOrder()
		if !slices.Equal(s.CurrentProxies, tc.want) {
			t.Fatalf("sort %d returned %v", tc.order, s.CurrentProxies)
		}
		for _, q := range []string{"a", "missing", ""} {
			s.NodeFilter = q
			s.updateFilteredProxies()
			want := tc.want
			switch q {
			case "a":
				want = []string{"a", "A"}
			case "missing":
				want = nil
			}
			if !slices.Equal(s.displayProxies(), want) {
				t.Fatalf("filter %q after sort %d returned %v", q, tc.order, s.displayProxies())
			}
		}
	}
}
