package logs

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
)

func TestLogWindowMatchesFullFilterAcrossEvictions(t *testing.T) {
	s := NewState(nil)
	var live, frozen []model.LogEntry
	queries := []common.SearchQuery{
		{}, {Text: "节点 s"}, {Text: "s[13]$", Engine: common.SearchRegex},
		{Text: "节3", Engine: common.SearchFuzzy}, {Text: "[", Engine: common.SearchRegex},
	}
	for step := range 60 {
		if step == 31 {
			s = s.ClearLogs()
			live, frozen = nil, nil
		}
		if step%6 == 2 || step%6 == 5 {
			s = s.TogglePause()
			if s.Paused() {
				frozen = slices.Clone(live)
			}
		}
		q := queries[step/4%len(queries)]
		if step%4 == 0 {
			s.logFilter, s.filterEngine, s.logLevel = q.Text, q.Engine, (step/4)%4
			s.updateFilteredLogs()
		}
		batch := make([]model.LogEntry, []int{0, 1, 62, 137, common.LogsCap + 22}[step%5])
		for i := range batch {
			batch[i] = model.LogEntry{Type: logLevels[(step+i)%4], Payload: fmt.Sprintf("节点 %d S%d", step, i%7)}
		}
		s = s.AppendLogs(batch, 1)
		slices.Reverse(batch)
		live = append(batch, live...)
		live = live[:min(len(live), common.LogsCap)]
		want := live
		if s.Paused() {
			want = frozen
		}
		if !slices.Equal(s.Logs(), want) {
			t.Fatalf("window diverged at step %d", step)
		}
		match := q.Matcher(common.MatchAllKeywords)
		var indices []int
		for i, log := range want {
			if getLogLevelIndex(log.Type) >= s.logLevel && match(log.Payload) {
				indices = append(indices, i)
			}
		}
		if !slices.Equal(s.filteredLogIndices, indices) {
			t.Fatalf("filter diverged at step %d: got %d indices, want %d", step, len(s.filteredLogIndices), len(indices))
		}
	}
}

func TestProcessLogSelectionClampedOnlyAfterWholeBatch(t *testing.T) {
	s := NewState(nil)
	entries := make([]model.LogEntry, common.LogsCap)
	for i := range entries {
		entries[i].Type = "debug"
		if i < 64 {
			entries[i].Type = "info"
		}
	}
	s = s.AppendLogs(entries, 0)
	s.selectedLog, s.logScrollTop = 50, 40
	output := strings.Repeat("level=debug msg=\"first\"\n", 64) + strings.Repeat("level=info msg=\"second\"\n", 64)
	s = s.applyProcessLogs(messages.CoreProcessLogsMsg{Output: output})
	if s.selectedLog != 50 || s.logScrollTop != 40 || len(s.filteredLogIndices) != 64 {
		t.Fatal("selection changed while processing a single message")
	}
}
