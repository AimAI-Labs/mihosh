package rules

import (
	"fmt"
	"slices"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
)

func BenchmarkLargeRuleList(b *testing.B) {
	i18n.Init()
	rows := make([]model.Rule, 24000)
	s := NewState(nil, nil, nil)
	for i := range rows {
		r := model.Rule{Type: "DomainSuffix", Payload: fmt.Sprintf("domain-%d.invalid", i), Proxy: "DIRECT"}
		if i%17 == 0 {
			s.recordSingleRuleHit(r.Type, r.Payload)
		}
		rows[i] = r
	}
	s = s.ApplyRules(rows)
	s.selectedRule = 18000
	b.Run("view", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = RenderRulesPage(s.ToPageState(120, 32))
		}
	})
	b.Run("filter", func(b *testing.B) {
		s.ruleFilter = "domain-1 direct"
		b.ReportAllocs()
		for b.Loop() {
			s.updateFilteredRules()
		}
	})
	b.Run("hits", func(b *testing.B) {
		s.ruleFilter = ""
		s.hitSortMode = 1
		b.ReportAllocs()
		for b.Loop() {
			s.updateFilteredRules()
		}
	})
}

func TestRuleSearchAndHitOrderKeepOriginalIndices(t *testing.T) {
	s := NewState(nil, nil, nil).ApplyRules([]model.Rule{
		{Type: "DomainSuffix", Payload: "Ä.example", Proxy: "节点"},
		{Type: "DomainSuffix", Payload: "b.example", Proxy: "节点", NoResolve: true},
		{Type: "DomainSuffix", Payload: "c.example", Proxy: "DIRECT"},
	})
	s.recordSingleRuleHit("DomainSuffix", " b.example ")
	s.recordSingleRuleHit("DomainSuffix", "c.example")
	for _, tc := range []struct {
		text string
		mode int
		want []int
	}{
		{"SUFFIX ä. 节点 1", 0, []int{0}},
		{"节点 2 NO-RESOLVE", 0, []int{1}},
		{"", 1, []int{1, 2, 0}},
		{"", 2, []int{1, 2}},
		{"Ä", 2, nil},
	} {
		s.ruleFilter, s.hitSortMode = tc.text, tc.mode
		s.updateFilteredRules()
		if !slices.Equal(s.filteredRuleIndices, tc.want) {
			t.Fatalf("filter %q mode %d got %v, want %v", tc.text, tc.mode, s.filteredRuleIndices, tc.want)
		}
	}
	page := s.ToPageState(80, 20)
	page.FilteredRuleIndices = []int{-1, 1, 99}
	got := RenderRulesPage(page)
	if !slices.Equal(page.FilteredRuleIndices, []int{-1, 1, 99}) {
		t.Fatal("render modified the input index")
	}
	page.FilteredRuleIndices = []int{1}
	if got != RenderRulesPage(page) {
		t.Fatal("stale indices changed the visible rule")
	}
}

func TestRuleHitDeduplicationEvictsOldestID(t *testing.T) {
	s := NewState(nil, nil, nil)
	const limit = 4096
	rows := make([]model.Connection, limit+2)
	for i := range rows {
		rows[i] = model.Connection{ID: fmt.Sprint(i), Rule: "Match"}
	}
	s = s.RecordConnectionHits(rows)
	s = s.RecordConnectionHits([]model.Connection{rows[1], rows[3], rows[limit]})
	if len(s.seenConnIDs) != limit || len(s.seenConnSet) != limit || s.hitCounts[ruleHitKey("Match", "")] != limit+3 {
		t.Fatal("rule hits must count evicted IDs once and ignore recent duplicates")
	}
}
