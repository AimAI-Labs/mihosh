package sync

import (
	"bytes"
	"context"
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
	mu       gosync.Mutex
	user     string
	pass     string
	files    map[string]webdavEntry
	dirs     map[string]bool
	seq      int
	tamper   map[string][]byte
	force412 bool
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

	// HTTP 412 If-Match failure maps to ErrRevisionConflict.
	fake.mu.Lock()
	fake.force412 = true
	fake.mu.Unlock()
	err = store.Push(ctx, snap1, Revision{Number: 2, SHA256: pulled2.Meta.SHA256})
	require.ErrorIs(t, err, ErrRevisionConflict)
	fake.mu.Lock()
	fake.force412 = false
	fake.mu.Unlock()

	// Corrupted payload triggers ErrIntegrityMismatch.
	fake.mu.Lock()
	fake.tamper["/mihosh-sync/laptop/latest.tar.gz"] = []byte("corrupted")
	fake.mu.Unlock()
	_, err = store.Pull(ctx, "laptop")
	require.ErrorIs(t, err, ErrIntegrityMismatch)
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
