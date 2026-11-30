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

// WritePendingUpdate saves a candidate beside the verified copy, bound to this
// source and update attempt. The caller must hold the profile configuration lock.
func WritePendingUpdate(p Profile, attemptAt int64, data []byte) error {
	path, err := RawPath(p.UID)
	if err != nil {
		return err
	}
	records := []pendingUpdate{{Origin: rawOrigin(p.Source), AttemptAt: attemptAt, Content: data}}
	// Keep the currently recorded candidate usable until its metadata is saved.
	if old, err := ReadPendingUpdate(p); err == nil && len(old) > 0 {
		records = append(records, pendingUpdate{Origin: rawOrigin(p.Source), AttemptAt: p.Update.AttemptAt, Content: old})
	}
	encoded, err := json.Marshal(records)
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(filepath.Dir(path), "pending.json"), encoded, 0600)
}

// ReadPendingUpdate only returns the bytes belonging to the recorded attempt.
func ReadPendingUpdate(p Profile) ([]byte, error) {
	if p.Update.Fetch != FetchPending {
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
		if pending.AttemptAt == p.Update.AttemptAt && pending.Origin == origin && len(pending.Content) > 0 {
			return pending.Content, nil
		}
	}
	return nil, ErrStaleRaw
}
