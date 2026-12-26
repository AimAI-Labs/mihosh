package rules

import (
	"fmt"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
)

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
