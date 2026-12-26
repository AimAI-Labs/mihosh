package logs

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/charmbracelet/x/ansi"
)

var coreLogLevel = regexp.MustCompile(`\blevel=(debug|info|warn|warning|error|fatal|panic)\b`)

func (s State) CoreLogCursor() uint64 { return s.coreLogCursor }

func (s State) applyProcessLogs(msg messages.CoreProcessLogsMsg) State {
	end := msg.Start + uint64(len(msg.Output))
	if end < s.coreLogCursor {
		return s
	}
	if msg.Start > s.coreLogCursor {
		s.coreLogPending = ""
	}
	skip := min(uint64(len(msg.Output)), s.coreLogCursor-min(s.coreLogCursor, msg.Start))
	text := s.coreLogPending + msg.Output[skip:]
	s.coreLogCursor = end
	s.coreLogPending = ""
	if !msg.Flush {
		start := strings.LastIndexByte(text, '\n') + 1
		s.coreLogPending = text[start:]
		text = text[:start]
	}
	if len(s.coreLogPending) > 64<<10 {
		s.coreLogPending = strings.Clone(s.coreLogPending[len(s.coreLogPending)-(64<<10):])
	}
	var buf [64]model.LogEntry
	batch := buf[:0]
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(ansi.Strip(line))
		if line == "" {
			continue
		}
		level := "info"
		if match := coreLogLevel.FindStringSubmatch(line); match != nil {
			level = match[1]
			switch level {
			case "warn":
				level = "warning"
			case "fatal", "panic":
				level = "error"
			}
		}
		if _, payload, ok := strings.Cut(line, " msg="); ok {
			if decoded, err := strconv.Unquote(payload); err == nil {
				line = decoded
			}
		}
		batch = append(batch, model.LogEntry{Type: level, Payload: line, Timestamp: time.Now()})
		if len(batch) == cap(batch) {
			s.appendBatch(batch)
			batch = batch[:0]
		}
	}
	if len(batch) > 0 {
		s.appendBatch(batch)
	}
	s.clampLogSelection()
	return s
}
