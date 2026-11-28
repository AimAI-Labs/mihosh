package sync

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

type postgresTestStep struct {
	query    string
	err      error
	row      []driver.Value
	conflict bool
}

type postgresTestConnection struct{ steps []postgresTestStep }

func (c *postgresTestConnection) Connect(context.Context) (driver.Conn, error) { return c, nil }
func (*postgresTestConnection) Driver() driver.Driver                          { return nil }
func (*postgresTestConnection) Close() error                                   { return nil }
func (*postgresTestConnection) Begin() (driver.Tx, error) {
	return nil, errors.New("unexpected database transaction")
}
func (*postgresTestConnection) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepared statement")
}

func (c *postgresTestConnection) next(query string) (postgresTestStep, error) {
	if len(c.steps) == 0 {
		return postgresTestStep{}, fmt.Errorf("unexpected SQL: %s", query)
	}
	step := c.steps[0]
	c.steps = c.steps[1:]
	if step.query != query {
		return postgresTestStep{}, fmt.Errorf("unexpected SQL: %s, want %s", query, step.query)
	}
	return step, step.err
}

func (c *postgresTestConnection) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	step, err := c.next(query)
	if step.conflict {
		return driver.RowsAffected(0), err
	}
	return driver.RowsAffected(1), err
}

func (c *postgresTestConnection) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	step, err := c.next(query)
	if err != nil {
		return nil, err
	}
	return &postgresTestRows{row: step.row}, nil
}

type postgresTestRows struct {
	row  []driver.Value
	read bool
}

func (r *postgresTestRows) Columns() []string { return make([]string, len(r.row)) }
func (*postgresTestRows) Close() error        { return nil }
func (r *postgresTestRows) Next(dest []driver.Value) error {
	if r.read {
		return io.EOF
	}
	copy(dest, r.row)
	r.read = true
	return nil
}

func newPostgresTestStore(t *testing.T, steps ...postgresTestStep) *PostgresStore {
	t.Helper()
	conn := &postgresTestConnection{steps: steps}
	store := &PostgresStore{db: sql.OpenDB(conn)}
	t.Cleanup(func() {
		require.NoError(t, store.Close())
		require.Empty(t, conn.steps, "unused SQL expectations")
	})
	return store
}

func TestPostgresPushUsesDDLOnlyForMissingSchema(t *testing.T) {
	write := postgresTestStep{query: insertSyncSnapshotSQL}
	for _, tc := range []struct {
		name  string
		steps []postgresTestStep
	}{
		{"ready", []postgresTestStep{write}},
		{"absent table", []postgresTestStep{
			{query: insertSyncSnapshotSQL, err: &pq.Error{Code: "42P01"}},
			{query: createSyncTableSQL},
			write,
		}},
		{"legacy table", []postgresTestStep{
			{query: insertSyncSnapshotSQL, err: &pq.Error{Code: "42703"}},
			{query: addSyncContentSHAColumnSQL},
			write,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newPostgresTestStore(t, tc.steps...)
			require.NoError(t, store.Push(context.Background(), Snapshot{Payload: []byte("test")}, Revision{}))
		})
	}
}

func TestPostgresPushMigratesRevisionAndRejectsConflict(t *testing.T) {
	store := newPostgresTestStore(t,
		postgresTestStep{query: replaceSyncSnapshotSQL, err: &pq.Error{Code: "42703"}},
		postgresTestStep{query: addSyncContentSHAColumnSQL},
		postgresTestStep{query: addSyncRevisionColumnSQL},
		postgresTestStep{query: replaceSyncSnapshotSQL, err: &pq.Error{Code: "42P01"}},
		postgresTestStep{query: createSyncTableSQL},
		postgresTestStep{query: createSyncHistorySQL},
		postgresTestStep{query: replaceSyncSnapshotSQL, conflict: true},
	)
	err := store.Push(t.Context(), Snapshot{Payload: []byte("fixture")}, Revision{Number: 1, SHA256: "stale"})
	require.ErrorIs(t, err, ErrRevisionConflict)
}

func TestPostgresPullHistoricalRevision(t *testing.T) {
	payload := []byte("fixture")
	row := []driver.Value{"default", payload, PayloadSHA256(payload), "content", "", "", true, time.Now(), int64(3)}
	store := newPostgresTestStore(t, postgresTestStep{query: selectSyncHistorySQL, row: row})
	got, err := store.PullRevision(t.Context(), "default", 3)
	require.NoError(t, err)
	require.Equal(t, payload, got.Payload)
	require.EqualValues(t, 3, got.Meta.Revision)
}

func TestPostgresRevisionHistoryIntegration(t *testing.T) {
	dsn := os.Getenv("MIHOSH_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set MIHOSH_TEST_POSTGRES_DSN to a disposable PostgreSQL database")
	}
	ctx := t.Context()
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = admin.Close() })
	schema := fmt.Sprintf("mihosh_test_%d", time.Now().UnixNano())
	_, err = admin.ExecContext(ctx, "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = admin.Exec("DROP SCHEMA " + schema + " CASCADE") })
	target, err := url.Parse(dsn)
	require.NoError(t, err)
	opts := target.Query()
	opts.Set("search_path", schema)
	target.RawQuery = opts.Encode()
	db, err := sql.Open("postgres", target.String())
	require.NoError(t, err)
	store := &PostgresStore{db: db}
	t.Cleanup(func() { _ = store.Close() })

	// Begin with a deployment predating both checksum and revision columns.
	legacy := strings.Replace(createSyncTableSQL, "\tcontent_sha256 TEXT NOT NULL DEFAULT '',\n", "", 1)
	legacy = strings.Replace(legacy, ",\n\trevision BIGINT NOT NULL DEFAULT 1", "", 1)
	_, err = db.ExecContext(ctx, legacy)
	require.NoError(t, err)
	first := Snapshot{Payload: []byte("revision one")}
	require.NoError(t, store.Push(ctx, first, Revision{}))
	head, err := store.Pull(ctx, "default")
	require.NoError(t, err)
	require.EqualValues(t, 1, head.Meta.Revision)
	base := Revision{Number: head.Meta.Revision, SHA256: head.Meta.SHA256}

	results := make(chan error, 2)
	var pushes sync.WaitGroup
	for _, payload := range []string{"revision two from A", "revision two from B"} {
		pushes.Go(func() { results <- store.Push(ctx, Snapshot{Payload: []byte(payload)}, base) })
	}
	pushes.Wait()
	close(results)
	var successes, conflicts int
	for err := range results {
		if err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, ErrRevisionConflict)
			conflicts++
		}
	}
	require.Equal(t, 1, successes)
	require.Equal(t, 1, conflicts)
	archived, err := store.PullRevision(ctx, "default", 1)
	require.NoError(t, err)
	require.Equal(t, first.Payload, archived.Payload)
	meta, err := store.Status(ctx, "default")
	require.NoError(t, err)
	require.EqualValues(t, 2, meta.Revision)
	for range syncHistoryRetention + 1 {
		require.NoError(t, store.Push(ctx, Snapshot{Payload: []byte("latest payload")}, Revision{Number: meta.Revision, SHA256: meta.SHA256}))
		meta, err = store.Status(ctx, "default")
		require.NoError(t, err)
	}
	_, err = store.PullRevision(ctx, "default", meta.Revision-int64(syncHistoryRetention)-1)
	require.ErrorIs(t, err, ErrSnapshotNotFound)
	_, err = store.PullRevision(ctx, "default", meta.Revision-int64(syncHistoryRetention))
	require.NoError(t, err)
}

func TestPostgresReadsDoNotRequireDDL(t *testing.T) {
	ctx := context.Background()
	payload := []byte("fixture")
	for _, useStatus := range []bool{false, true} {
		query, name := selectSyncSnapshotSQL, "pull"
		var second driver.Value = payload
		read := func(store *PostgresStore) (SnapshotMeta, error) {
			snap, err := store.Pull(ctx, "default")
			return snap.Meta, err
		}
		if useStatus {
			query, name = selectSyncStatusSQL, "status"
			second = int64(len(payload))
			read = func(store *PostgresStore) (SnapshotMeta, error) { return store.Status(ctx, "default") }
		}
		t.Run(name+"/ready", func(t *testing.T) {
			row := []driver.Value{"default", second, PayloadSHA256(payload), "content", "", "", true, time.Now(), int64(2)}
			meta, err := read(newPostgresTestStore(t, postgresTestStep{query: query, row: row}))
			require.NoError(t, err)
			require.Equal(t, "content", meta.ContentSHA)
		})
		t.Run(name+"/legacy", func(t *testing.T) {
			row := []driver.Value{"default", second, PayloadSHA256(payload), "", "", "", true, time.Now(), int64(1)}
			withoutRevision := strings.Replace(query, "updated_at, revision", "updated_at, 1", 1)
			store := newPostgresTestStore(t,
				postgresTestStep{query: query, err: &pq.Error{Code: "42703"}},
				postgresTestStep{query: withoutRevision, err: &pq.Error{Code: "42703"}},
				postgresTestStep{query: strings.Replace(withoutRevision, "content_sha256", "''", 1), row: row})
			meta, err := read(store)
			require.NoError(t, err)
			require.Empty(t, meta.ContentSHA)
		})
		t.Run(name+"/absent", func(t *testing.T) {
			_, err := read(newPostgresTestStore(t, postgresTestStep{query: query, err: &pq.Error{Code: "42P01"}}))
			require.ErrorIs(t, err, ErrSnapshotNotFound)
		})
	}
}
