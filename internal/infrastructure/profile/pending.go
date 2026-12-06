package profile

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type pendingUpdate struct {
	Origin    string `json:"origin"`
	AttemptAt int64  `json:"attempt_at"`
	Content   []byte `json:"content"`
}

// PreparePendingUpdate stages a candidate bound to this source and update attempt.
func PreparePendingUpdate(p Profile, attemptAt int64, data []byte) (RawFileUpdate, error) {
	path, err := RawPath(p.UID)
	if err != nil {
		return RawFileUpdate{}, err
	}
	records := []pendingUpdate{{Origin: rawOrigin(p.Source), AttemptAt: attemptAt, Content: data}}
	// Keep the currently recorded candidate usable until its metadata is saved.
	if old, err := ReadPendingUpdate(p); err == nil && len(old) > 0 {
		records = append(records, pendingUpdate{Origin: rawOrigin(p.Source), AttemptAt: p.Update.PendingCandidateAt(), Content: old})
	}
	encoded, err := json.Marshal(records)
	return RawFileUpdate{Path: filepath.Join(filepath.Dir(path), "pending.json"), Data: encoded}, err
}

// ReadPendingUpdate only returns the bytes belonging to the recorded attempt.
func ReadPendingUpdate(p Profile) ([]byte, error) {
	attempt := p.Update.PendingCandidateAt()
	if attempt == 0 {
		return nil, nil
	}
	path, err := rawStoragePath(p.UID)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(path), "pending.json"))
	if err != nil {
		return nil, err
	}
	var records []pendingUpdate
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, errors.New("invalid pending subscription data")
	}
	origin := rawOrigin(p.Source)
	for _, pending := range records {
		if pending.AttemptAt == attempt && pending.Origin == origin && len(pending.Content) > 0 {
			return pending.Content, nil
		}
	}
	return nil, ErrStaleRaw
}
