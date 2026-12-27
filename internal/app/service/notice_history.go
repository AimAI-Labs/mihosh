package service

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	coreinfra "github.com/AimAI-Labs/mihosh/internal/infrastructure/core"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/fsutil"
)

const NoticeHistoryLimit = 256
const maxNoticeHistoryBytes = 2 << 20

type NoticeHistoryEntry struct {
	Time  time.Time `json:"time"`
	Text  string    `json:"text"`
	Level uint8     `json:"level"`
}

// NoticeHistory writes local TUI summaries outside the event loop.
type NoticeHistory struct {
	path    string
	mu      sync.Mutex
	pending []NoticeHistoryEntry
	wake    chan struct{}
	stop    chan struct{}
	done    chan error
}

func OpenNoticeHistory() (*NoticeHistory, []NoticeHistoryEntry, error) {
	root, err := config.GetConfigDir()
	if err != nil {
		return nil, nil, err
	}
	path := filepath.Join(root, "runtime", "notice-history.json")
	entries, err := readNoticeHistory(path)
	if err != nil {
		return nil, nil, err
	}
	h := &NoticeHistory{path: path, wake: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan error, 1)}
	go h.run()
	return h, entries, nil
}

func (h *NoticeHistory) Append(entry NoticeHistoryEntry) {
	h.mu.Lock()
	if len(h.pending) == NoticeHistoryLimit {
		copy(h.pending, h.pending[1:])
		h.pending = h.pending[:NoticeHistoryLimit-1]
	}
	h.pending = append(h.pending, entry)
	h.mu.Unlock()
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

func (h *NoticeHistory) Close() error {
	close(h.stop)
	return <-h.done
}

func (h *NoticeHistory) run() {
	for {
		select {
		case <-h.wake:
			// Coalesce bursts while keeping the last few messages recoverable after a crash.
			timer := time.NewTimer(250 * time.Millisecond)
			select {
			case <-timer.C:
				_ = h.flush()
			case <-h.stop:
				timer.Stop()
				h.done <- h.flush()
				return
			}
		case <-h.stop:
			h.done <- h.flush()
			return
		}
	}
}

func (h *NoticeHistory) flush() error {
	h.mu.Lock()
	entries := h.pending
	h.pending = nil
	h.mu.Unlock()
	if len(entries) == 0 {
		return nil
	}
	if err := appendNoticeHistory(h.path, entries); err != nil {
		h.mu.Lock()
		h.pending = slices.Clone(recentNoticeHistory(append(entries, h.pending...)))
		h.mu.Unlock()
		return err
	}
	return nil
}

func appendNoticeHistory(path string, added []NoticeHistoryEntry) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	deadline := time.Now().Add(250 * time.Millisecond)
	for {
		unlock, err := coreinfra.LockRuntime(path + ".lock")
		if err == nil {
			defer unlock()
			break
		}
		if !errors.Is(err, coreinfra.ErrRuntimeLocked) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
	entries, err := readNoticeHistory(path)
	if err != nil {
		return err
	}
	entries = append(entries, added...)
	slices.SortStableFunc(entries, func(a, b NoticeHistoryEntry) int { return a.Time.Compare(b.Time) })
	return fsutil.WriteStreamAtomic(path, fsutil.WriteOptions{Perm: 0600}, func(w io.Writer) error {
		return json.NewEncoder(w).Encode(recentNoticeHistory(entries))
	})
}

func readNoticeHistory(path string) ([]NoticeHistoryEntry, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxNoticeHistoryBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxNoticeHistoryBytes {
		return nil, errors.New("notice history exceeds size limit")
	}
	var entries []NoticeHistoryEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, err
	}
	return slices.Clone(recentNoticeHistory(entries)), nil
}

func recentNoticeHistory(entries []NoticeHistoryEntry) []NoticeHistoryEntry {
	return entries[max(0, len(entries)-NoticeHistoryLimit):]
}
