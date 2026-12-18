package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type webdavEntry struct {
	data        []byte
	contentType string
	etag        string
}

type fakeWebDAVServer struct {
	mu          gosync.Mutex
	user        string
	pass        string
	files       map[string]webdavEntry
	dirs        map[string]bool
	seq         int
	tamper      map[string][]byte
	force412    bool
	deleteCalls int
}

func newFakeWebDAVServer(user, pass string) *fakeWebDAVServer {
	return &fakeWebDAVServer{
		user:   user,
		pass:   pass,
		files:  make(map[string]webdavEntry),
		dirs:   map[string]bool{"/": true},
		tamper: make(map[string][]byte),
	}
}

func (f *fakeWebDAVServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f.user != "" || f.pass != "" {
		u, p, ok := r.BasicAuth()
		if !ok || u != f.user || p != f.pass {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()

	p := r.URL.Path
	switch r.Method {
	case http.MethodOptions:
		w.Header().Set("Allow", "OPTIONS, GET, PUT, DELETE, MKCOL")
		w.WriteHeader(http.StatusOK)
	case "MKCOL":
		clean := strings.TrimRight(p, "/")
		if clean == "" {
			clean = "/"
		}
		if f.dirs[clean] {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		f.dirs[clean] = true
		w.WriteHeader(http.StatusCreated)
	case http.MethodGet:
		if override, ok := f.tamper[p]; ok {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(override)
			return
		}
		entry, ok := f.files[p]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if entry.contentType != "" {
			w.Header().Set("Content-Type", entry.contentType)
		}
		if entry.etag != "" {
			w.Header().Set("ETag", entry.etag)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(entry.data)
	case http.MethodPut:
		ifMatch := strings.TrimSpace(r.Header.Get("If-Match"))
		if f.force412 && strings.HasSuffix(p, "/latest.json") {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		if ifMatch != "" {
			existing, ok := f.files[p]
			if !ok || existing.etag != ifMatch {
				w.WriteHeader(http.StatusPreconditionFailed)
				return
			}
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.seq++
		etag := fmt.Sprintf(`"etag-%d"`, f.seq)
		f.files[p] = webdavEntry{
			data:        data,
			contentType: r.Header.Get("Content-Type"),
			etag:        etag,
		}
		w.Header().Set("ETag", etag)
		w.WriteHeader(http.StatusCreated)
	case http.MethodDelete:
		f.deleteCalls++
		delete(f.files, p)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func TestWebDAVStoreRoundTripHistoryAndConflicts(t *testing.T) {
	fake := newFakeWebDAVServer("alice", "s3cr3t")
	srv := httptest.NewServer(fake)
	defer srv.Close()

	authURL := strings.Replace(srv.URL, "http://", "webdav://alice:s3cr3t@", 1) + "/mihosh-sync"
	store, err := OpenStore(context.Background(), authURL)
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	ctx := context.Background()
	_, err = store.Status(ctx, "laptop")
	require.ErrorIs(t, err, ErrSnapshotNotFound)

	payload1 := []byte("tar-gz-payload-1")
	snap1 := Snapshot{
		Meta: SnapshotMeta{
			ProfileKey: "laptop",
			SHA256:     PayloadSHA256(payload1),
			ContentSHA: "content-1",
			Device:     "macbook",
			AppVersion: "v2.0.0",
			Redacted:   true,
			UpdatedAt:  time.Unix(1700000000, 0).UTC(),
		},
		Payload: payload1,
	}
	require.NoError(t, store.Push(ctx, snap1, Revision{}))

	meta, err := store.Status(ctx, "laptop")
	require.NoError(t, err)
	require.Equal(t, int64(1), meta.Revision)
	require.Equal(t, snap1.Meta.SHA256, meta.SHA256)

	pulled1, err := store.Pull(ctx, "laptop")
	require.NoError(t, err)
	require.Equal(t, payload1, pulled1.Payload)
	require.Equal(t, int64(1), pulled1.Meta.Revision)

	// Revision conflict when expected does not match current remote.
	payload2 := []byte("tar-gz-payload-2")
	snap2 := Snapshot{
		Meta: SnapshotMeta{
			ProfileKey: "laptop",
			SHA256:     PayloadSHA256(payload2),
			ContentSHA: "content-2",
			Redacted:   true,
		},
		Payload: payload2,
	}
	err = store.Push(ctx, snap2, Revision{Number: 0, SHA256: ""})
	require.ErrorIs(t, err, ErrRevisionConflict)

	// Correct expected revision succeeds and archives revision 1 in history.
	require.NoError(t, store.Push(ctx, snap2, Revision{Number: 1, SHA256: meta.SHA256}))
	pulled2, err := store.Pull(ctx, "laptop")
	require.NoError(t, err)
	require.Equal(t, int64(2), pulled2.Meta.Revision)
	require.Equal(t, payload2, pulled2.Payload)

	hist1, err := store.PullRevision(ctx, "laptop", 1)
	require.NoError(t, err)
	require.Equal(t, int64(1), hist1.Meta.Revision)
	require.Equal(t, payload1, hist1.Payload)

	// Latest revision can also be fetched by revision number.
	hist2, err := store.PullRevision(ctx, "laptop", 2)
	require.NoError(t, err)
	require.Equal(t, payload2, hist2.Payload)

	// HTTP 412 If-Match failure maps to ErrRevisionConflict and does NOT corrupt active remote state.
	fake.mu.Lock()
	fake.force412 = true
	fake.mu.Unlock()
	err = store.Push(ctx, snap1, Revision{Number: 2, SHA256: pulled2.Meta.SHA256})
	require.ErrorIs(t, err, ErrRevisionConflict)
	fake.mu.Lock()
	fake.force412 = false
	fake.mu.Unlock()

	afterConflict, err := store.Pull(ctx, "laptop")
	require.NoError(t, err)
	require.Equal(t, int64(2), afterConflict.Meta.Revision)
	require.Equal(t, payload2, afterConflict.Payload)

	// Corrupted active archive payload triggers ErrIntegrityMismatch.
	fake.mu.Lock()
	var activeMeta webdavSnapshotMeta
	require.NoError(t, json.Unmarshal(fake.files["/mihosh-sync/laptop/latest.json"].data, &activeMeta))
	require.NotEmpty(t, activeMeta.ArchiveFile)
	fake.tamper["/mihosh-sync/laptop/"+activeMeta.ArchiveFile] = []byte("corrupted")
	fake.mu.Unlock()
	_, err = store.Pull(ctx, "laptop")
	require.ErrorIs(t, err, ErrIntegrityMismatch)
}

func TestWebDAVStoreKeysEscapingLegacyAndO1Pruning(t *testing.T) {
	fake := newFakeWebDAVServer("alice", "s3cr3t")
	srv := httptest.NewServer(fake)
	defer srv.Close()

	authURL := strings.Replace(srv.URL, "http://", "webdav://alice:s3cr3t@", 1) + "/mihosh-sync"
	store, err := OpenStore(context.Background(), authURL)
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	ctx := context.Background()

	// Path traversal / invalid profile keys must be rejected.
	for _, badKey := range []string{"..", ".", "a/b", `a\b`} {
		_, err := store.Status(ctx, badKey)
		require.Error(t, err)
		err = store.Push(ctx, Snapshot{Meta: SnapshotMeta{ProfileKey: badKey}, Payload: []byte("p")}, Revision{})
		require.Error(t, err)
	}

	// Non-ASCII and spaces must be single-encoded (no %2520 double encoding).
	unicodeKey := "家里 my key"
	payload := []byte("unicode-payload")
	require.NoError(t, store.Push(ctx, Snapshot{
		Meta:    SnapshotMeta{ProfileKey: unicodeKey, SHA256: PayloadSHA256(payload)},
		Payload: payload,
	}, Revision{}))
	fake.mu.Lock()
	_, existsUnescaped := fake.files["/mihosh-sync/"+unicodeKey+"/latest.json"]
	fake.mu.Unlock()
	require.True(t, existsUnescaped)
	pulled, err := store.Pull(ctx, unicodeKey)
	require.NoError(t, err)
	require.Equal(t, payload, pulled.Payload)

	// Legacy remote snapshot without archive_file falls back to latest.tar.gz.
	legacyPayload := []byte("legacy-tar-gz")
	legacyMetaBytes, err := json.Marshal(SnapshotMeta{
		ProfileKey: "legacy",
		Revision:   1,
		SHA256:     PayloadSHA256(legacyPayload),
	})
	require.NoError(t, err)
	fake.mu.Lock()
	fake.files["/mihosh-sync/legacy/latest.json"] = webdavEntry{data: legacyMetaBytes, etag: `"legacy-1"`}
	fake.files["/mihosh-sync/legacy/latest.tar.gz"] = webdavEntry{data: legacyPayload}
	fake.mu.Unlock()
	gotLegacy, err := store.Pull(ctx, "legacy")
	require.NoError(t, err)
	require.Equal(t, legacyPayload, gotLegacy.Payload)

	// O(1) pruning: pushing 15 revisions issues bounded DELETEs per push rather than O(N).
	revSHA := ""
	for i := int64(0); i < 15; i++ {
		p := fmt.Appendf(nil, "payload-%d", i)
		sha := PayloadSHA256(p)
		fake.mu.Lock()
		fake.deleteCalls = 0
		fake.mu.Unlock()
		require.NoError(t, store.Push(ctx, Snapshot{
			Meta:    SnapshotMeta{ProfileKey: "prune-test", SHA256: sha},
			Payload: p,
		}, Revision{Number: i, SHA256: revSHA}))
		fake.mu.Lock()
		deletes := fake.deleteCalls
		fake.mu.Unlock()
		require.LessOrEqual(t, deletes, 3)
		revSHA = sha
	}
}

func TestWebDAVStoreAuthAndSizeLimits(t *testing.T) {
	fake := newFakeWebDAVServer("alice", "s3cr3t")
	srv := httptest.NewServer(fake)
	defer srv.Close()

	badAuth := strings.Replace(srv.URL, "http://", "http://alice:wrong@", 1)
	_, err := OpenWebDAV(context.Background(), badAuth)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "wrong")

	goodAuth := strings.Replace(srv.URL, "http://", "http://alice:s3cr3t@", 1)
	store, err := OpenWebDAV(context.Background(), goodAuth)
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	oversized := bytes.Repeat([]byte("a"), MaxArchiveBytes+1)
	err = store.Push(context.Background(), Snapshot{
		Meta:    SnapshotMeta{ProfileKey: "oversize"},
		Payload: oversized,
	}, Revision{})
	require.ErrorIs(t, err, ErrInvalidArchive)

	require.Equal(t, "webdavs://alice:[REDACTED]@dav.example.com/mihosh",
		RedactDSN("webdavs://alice:secret123@dav.example.com/mihosh"))
}
