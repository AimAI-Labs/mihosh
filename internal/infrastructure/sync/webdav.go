package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

const (
	webdavLatestMetaFile    = "latest.json"
	webdavLatestArchiveFile = "latest.tar.gz"
	webdavHistoryDir        = "history"
	webdavMetaLimitBytes    = 1 << 20
	webdavDefaultTimeout    = 30 * time.Second
)

// IsWebDAVDSN reports whether dsn uses an HTTP/WebDAV URL scheme.
func IsWebDAVDSN(dsn string) bool {
	trimmed := strings.TrimSpace(dsn)
	scheme, _, ok := strings.Cut(trimmed, "://")
	if !ok {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case "http", "https", "webdav", "webdavs":
		return true
	default:
		return false
	}
}

// OpenStore opens a cloud sync Store based on the DSN scheme
// (http/https/webdav/webdavs -> WebDAV; otherwise -> PostgreSQL).
func OpenStore(ctx context.Context, dsn string) (Store, error) {
	if IsWebDAVDSN(dsn) {
		return OpenWebDAV(ctx, dsn)
	}
	return OpenPostgres(ctx, dsn)
}

// WebDAVStore implements Store over standard HTTP/WebDAV endpoints.
type WebDAVStore struct {
	baseURL  *url.URL
	username string
	password string
	hasAuth  bool
	client   *http.Client
}

// OpenWebDAV validates the endpoint URL and verifies basic connectivity.
func OpenWebDAV(ctx context.Context, rawURL string) (Store, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, errors.New("webdav URL is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Hostname() == "" {
		return nil, errors.New("invalid webdav URL")
	}
	switch strings.ToLower(u.Scheme) {
	case "webdav":
		u.Scheme = "http"
	case "webdavs":
		u.Scheme = "https"
	case "http", "https":
		u.Scheme = strings.ToLower(u.Scheme)
	default:
		return nil, fmt.Errorf("unsupported webdav scheme %q", u.Scheme)
	}

	var username, password string
	var hasAuth bool
	if u.User != nil {
		username = u.User.Username()
		password, _ = u.User.Password()
		hasAuth = true
		u.User = nil
	}
	u.RawQuery = ""
	u.Fragment = ""
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""

	store := &WebDAVStore{
		baseURL:  u,
		username: username,
		password: password,
		hasAuth:  hasAuth,
		client:   &http.Client{Timeout: webdavDefaultTimeout},
	}
	if err := store.probe(ctx); err != nil {
		return nil, err
	}
	return store, nil
}

func (s *WebDAVStore) probe(ctx context.Context) error {
	req, err := s.newRequest(ctx, http.MethodOptions, s.endpointURL(""), nil)
	if err != nil {
		return err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("connect webdav sync store: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("webdav authentication failed: HTTP %d", resp.StatusCode)
	}
	return nil
}

// Push uploads a snapshot to WebDAV with revision and ETag optimistic concurrency checks.
func (s *WebDAVStore) Push(ctx context.Context, snap Snapshot, expected Revision) error {
	if s == nil || s.client == nil || s.baseURL == nil {
		return errors.New("webdav store is closed")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	key := NormalizeProfileKey(snap.Meta.ProfileKey)
	if len(snap.Payload) == 0 {
		return errors.New("sync payload is empty")
	}
	if len(snap.Payload) > MaxArchiveBytes {
		return fmt.Errorf("sync payload exceeds %d byte limit: %w", MaxArchiveBytes, ErrInvalidArchive)
	}
	if snap.Meta.SHA256 == "" {
		snap.Meta.SHA256 = PayloadSHA256(snap.Payload)
	}
	if snap.Meta.SizeBytes == 0 {
		snap.Meta.SizeBytes = len(snap.Payload)
	}
	if snap.Meta.UpdatedAt.IsZero() {
		snap.Meta.UpdatedAt = time.Now().UTC().Truncate(time.Second)
	}
	snap.Meta.ProfileKey = key

	if err := s.ensureDir(ctx, key, ""); err != nil {
		return err
	}

	current, etag, found, err := s.getMeta(ctx, key, webdavLatestMetaFile)
	if err != nil {
		return err
	}
	if !found {
		if expected.Number != 0 {
			return ErrRevisionConflict
		}
		snap.Meta.Revision = 1
	} else {
		if current.Revision != expected.Number || (expected.SHA256 != "" && current.SHA256 != expected.SHA256) {
			return ErrRevisionConflict
		}
		if archiveErr := s.archivePreviousRevision(ctx, key, current); archiveErr != nil {
			return archiveErr
		}
		snap.Meta.Revision = current.Revision + 1
	}

	if err := s.putBytes(ctx, key, webdavLatestArchiveFile, "application/gzip", snap.Payload, ""); err != nil {
		return fmt.Errorf("upload webdav snapshot payload: %w", err)
	}

	metaBytes, err := json.MarshalIndent(snap.Meta, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal webdav snapshot metadata: %w", err)
	}
	ifMatch := ""
	if found {
		ifMatch = etag
	}
	if err := s.putBytes(ctx, key, webdavLatestMetaFile, "application/json", metaBytes, ifMatch); err != nil {
		if errors.Is(err, ErrRevisionConflict) {
			return ErrRevisionConflict
		}
		return fmt.Errorf("upload webdav snapshot metadata: %w", err)
	}
	return nil
}

// Pull downloads the latest snapshot for profileKey from WebDAV and verifies its SHA-256 digest.
func (s *WebDAVStore) Pull(ctx context.Context, profileKey string) (Snapshot, error) {
	return s.PullRevision(ctx, profileKey, 0)
}

// PullRevision downloads the requested revision (or latest when revision <= 0) from WebDAV.
func (s *WebDAVStore) PullRevision(ctx context.Context, profileKey string, revision int64) (Snapshot, error) {
	if s == nil || s.client == nil || s.baseURL == nil {
		return Snapshot{}, errors.New("webdav store is closed")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	key := NormalizeProfileKey(profileKey)
	if revision <= 0 {
		meta, _, found, err := s.getMeta(ctx, key, webdavLatestMetaFile)
		if err != nil {
			return Snapshot{}, err
		}
		if !found {
			return Snapshot{}, ErrSnapshotNotFound
		}
		payload, foundPayload, err := s.getBytes(ctx, key, webdavLatestArchiveFile, MaxArchiveBytes)
		if err != nil {
			return Snapshot{}, err
		}
		if !foundPayload {
			return Snapshot{}, ErrSnapshotNotFound
		}
		return verifySnapshot(meta, payload)
	}

	histMeta := path.Join(webdavHistoryDir, fmt.Sprintf("rev-%d.json", revision))
	histArchive := path.Join(webdavHistoryDir, fmt.Sprintf("rev-%d.tar.gz", revision))
	meta, _, found, err := s.getMeta(ctx, key, histMeta)
	if err != nil {
		return Snapshot{}, err
	}
	if found {
		payload, foundPayload, err := s.getBytes(ctx, key, histArchive, MaxArchiveBytes)
		if err != nil {
			return Snapshot{}, err
		}
		if !foundPayload {
			return Snapshot{}, ErrSnapshotNotFound
		}
		return verifySnapshot(meta, payload)
	}

	latest, _, foundLatest, err := s.getMeta(ctx, key, webdavLatestMetaFile)
	if err != nil {
		return Snapshot{}, err
	}
	if foundLatest && latest.Revision == revision {
		payload, foundPayload, err := s.getBytes(ctx, key, webdavLatestArchiveFile, MaxArchiveBytes)
		if err != nil {
			return Snapshot{}, err
		}
		if !foundPayload {
			return Snapshot{}, ErrSnapshotNotFound
		}
		return verifySnapshot(latest, payload)
	}
	return Snapshot{}, ErrSnapshotNotFound
}

// Status returns remote metadata for profileKey without transferring the archive payload.
func (s *WebDAVStore) Status(ctx context.Context, profileKey string) (SnapshotMeta, error) {
	if s == nil || s.client == nil || s.baseURL == nil {
		return SnapshotMeta{}, errors.New("webdav store is closed")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	key := NormalizeProfileKey(profileKey)
	meta, _, found, err := s.getMeta(ctx, key, webdavLatestMetaFile)
	if err != nil {
		return SnapshotMeta{}, err
	}
	if !found {
		return SnapshotMeta{}, ErrSnapshotNotFound
	}
	return meta, nil
}

// Close releases idle HTTP connections held by the WebDAV client.
func (s *WebDAVStore) Close() error {
	if s != nil && s.client != nil {
		s.client.CloseIdleConnections()
	}
	return nil
}

func verifySnapshot(meta SnapshotMeta, payload []byte) (Snapshot, error) {
	meta.SizeBytes = len(payload)
	if meta.SHA256 != "" && PayloadSHA256(payload) != meta.SHA256 {
		return Snapshot{}, ErrIntegrityMismatch
	}
	return Snapshot{Meta: meta, Payload: payload}, nil
}

func (s *WebDAVStore) archivePreviousRevision(ctx context.Context, key string, current SnapshotMeta) error {
	if current.Revision <= 0 {
		return nil
	}
	oldPayload, found, err := s.getBytes(ctx, key, webdavLatestArchiveFile, MaxArchiveBytes)
	if err != nil || !found {
		return err
	}
	if err := s.ensureDir(ctx, key, webdavHistoryDir); err != nil {
		return err
	}
	revName := "rev-" + strconv.FormatInt(current.Revision, 10)
	if err := s.putBytes(ctx, key, path.Join(webdavHistoryDir, revName+".tar.gz"), "application/gzip", oldPayload, ""); err != nil {
		return fmt.Errorf("archive previous webdav snapshot payload: %w", err)
	}
	metaBytes, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal previous webdav snapshot metadata: %w", err)
	}
	if err := s.putBytes(ctx, key, path.Join(webdavHistoryDir, revName+".json"), "application/json", metaBytes, ""); err != nil {
		return fmt.Errorf("archive previous webdav snapshot metadata: %w", err)
	}
	// Best-effort pruning of revisions older than syncHistoryRetention.
	for pruneRev := current.Revision - syncHistoryRetention; pruneRev >= 1; pruneRev-- {
		prefix := "rev-" + strconv.FormatInt(pruneRev, 10)
		_ = s.deletePath(ctx, key, path.Join(webdavHistoryDir, prefix+".json"))
		_ = s.deletePath(ctx, key, path.Join(webdavHistoryDir, prefix+".tar.gz"))
	}
	return nil
}

func (s *WebDAVStore) ensureDir(ctx context.Context, key, subDir string) error {
	parts := []string{url.PathEscape(key)}
	if subDir != "" {
		for _, seg := range strings.Split(strings.Trim(subDir, "/"), "/") {
			if seg != "" {
				parts = append(parts, seg)
			}
		}
	}
	// Also ensure base path directories exist when nested under a prefix.
	baseTrimmed := strings.Trim(s.baseURL.Path, "/")
	if baseTrimmed != "" {
		var prefix []string
		for _, seg := range strings.Split(baseTrimmed, "/") {
			prefix = append(prefix, seg)
			target := s.rootURL("/" + strings.Join(prefix, "/") + "/")
			if err := s.mkcol(ctx, target); err != nil {
				return err
			}
		}
	}
	rel := ""
	for _, seg := range parts {
		rel = path.Join(rel, seg)
		if err := s.mkcol(ctx, s.endpointURL(rel+"/")); err != nil {
			return err
		}
	}
	return nil
}

func (s *WebDAVStore) mkcol(ctx context.Context, targetURL string) error {
	req, err := s.newRequest(ctx, "MKCOL", targetURL, nil)
	if err != nil {
		return err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("create webdav directory: %w", err)
	}
	_ = resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent,
		http.StatusMovedPermanently, http.StatusMethodNotAllowed, http.StatusConflict:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("webdav authentication failed: HTTP %d", resp.StatusCode)
	default:
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil
		}
		return fmt.Errorf("create webdav directory failed: HTTP %d", resp.StatusCode)
	}
}

func (s *WebDAVStore) getMeta(ctx context.Context, key, rel string) (SnapshotMeta, string, bool, error) {
	req, err := s.newRequest(ctx, http.MethodGet, s.profileURL(key, rel), nil)
	if err != nil {
		return SnapshotMeta{}, "", false, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return SnapshotMeta{}, "", false, fmt.Errorf("fetch webdav metadata: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return SnapshotMeta{}, "", false, nil
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return SnapshotMeta{}, "", false, fmt.Errorf("webdav authentication failed: HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return SnapshotMeta{}, "", false, fmt.Errorf("fetch webdav metadata failed: HTTP %d", resp.StatusCode)
	}
	data, err := readLimitedWebDAVBody(resp.Body, webdavMetaLimitBytes)
	if err != nil {
		return SnapshotMeta{}, "", false, fmt.Errorf("read webdav metadata: %w", err)
	}
	var meta SnapshotMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return SnapshotMeta{}, "", false, fmt.Errorf("decode webdav metadata: %w", err)
	}
	return meta, strings.TrimSpace(resp.Header.Get("ETag")), true, nil
}

func (s *WebDAVStore) getBytes(ctx context.Context, key, rel string, limit int64) ([]byte, bool, error) {
	req, err := s.newRequest(ctx, http.MethodGet, s.profileURL(key, rel), nil)
	if err != nil {
		return nil, false, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, false, fmt.Errorf("fetch webdav payload: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return nil, false, nil
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, false, fmt.Errorf("webdav authentication failed: HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false, fmt.Errorf("fetch webdav payload failed: HTTP %d", resp.StatusCode)
	}
	data, err := readLimitedWebDAVBody(resp.Body, limit)
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

func (s *WebDAVStore) putBytes(ctx context.Context, key, rel, contentType string, data []byte, ifMatch string) error {
	req, err := s.newRequest(ctx, http.MethodPut, s.profileURL(key, rel), bytes.NewReader(data))
	if err != nil {
		return err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusPreconditionFailed:
		return ErrRevisionConflict
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("webdav authentication failed: HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

func (s *WebDAVStore) deletePath(ctx context.Context, key, rel string) error {
	req, err := s.newRequest(ctx, http.MethodDelete, s.profileURL(key, rel), nil)
	if err != nil {
		return err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

func (s *WebDAVStore) newRequest(ctx context.Context, method, targetURL string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, targetURL, body)
	if err != nil {
		return nil, err
	}
	if s.hasAuth {
		req.SetBasicAuth(s.username, s.password)
	}
	return req, nil
}

func (s *WebDAVStore) rootURL(fullPath string) string {
	u := *s.baseURL
	u.Path = fullPath
	u.RawPath = ""
	return u.String()
}

func (s *WebDAVStore) endpointURL(rel string) string {
	u := *s.baseURL
	trimmed := strings.TrimRight(u.Path, "/")
	if rel == "" {
		u.Path = trimmed
		if u.Path == "" {
			u.Path = "/"
		}
	} else {
		u.Path = trimmed + "/" + strings.TrimLeft(rel, "/")
	}
	u.RawPath = ""
	return u.String()
}

func (s *WebDAVStore) profileURL(key, rel string) string {
	return s.endpointURL(path.Join(url.PathEscape(key), strings.TrimLeft(rel, "/")))
}

func readLimitedWebDAVBody(body io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("webdav response exceeds %d byte limit: %w", limit, ErrInvalidArchive)
	}
	return data, nil
}
