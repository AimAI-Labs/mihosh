package sync

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	_ "github.com/lib/pq"
)

var (
	// ErrSnapshotNotFound indicates no remote sync snapshot exists for the given profile key.
	ErrSnapshotNotFound = errors.New("remote sync snapshot not found")
	// ErrIntegrityMismatch indicates the downloaded payload hash does not match stored metadata.
	ErrIntegrityMismatch = errors.New("remote sync snapshot checksum mismatch")
	// ErrRevisionConflict indicates the remote snapshot changed since the local sync.
	ErrRevisionConflict = revisionConflict{}
)

type revisionConflict struct{}

func (revisionConflict) Error() string { return i18n.T("sync.revision_conflict") }

// SnapshotMeta describes a remote sync snapshot stored in PostgreSQL.
type SnapshotMeta struct {
	ProfileKey string    `json:"profile_key"`
	Revision   int64     `json:"revision"`
	SHA256     string    `json:"sha256"`
	ContentSHA string    `json:"content_sha256,omitempty"`
	Device     string    `json:"device"`
	AppVersion string    `json:"app_version"`
	Redacted   bool      `json:"redacted"`
	SizeBytes  int       `json:"size_bytes"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type Revision struct {
	Number int64
	SHA256 string
}

// Snapshot carries both snapshot metadata and the compressed archive payload.
type Snapshot struct {
	Meta    SnapshotMeta
	Payload []byte
}

// Store abstracts PostgreSQL cloud sync persistence for production and offline testing.
type Store interface {
	Push(ctx context.Context, snap Snapshot, expected Revision) error
	Pull(ctx context.Context, profileKey string) (Snapshot, error)
	PullRevision(ctx context.Context, profileKey string, revision int64) (Snapshot, error)
	Status(ctx context.Context, profileKey string) (SnapshotMeta, error)
	Close() error
}

const createSyncTableSQL = `
CREATE TABLE IF NOT EXISTS mihosh_sync_snapshots (
	profile_key TEXT PRIMARY KEY,
	payload BYTEA NOT NULL,
	sha256 TEXT NOT NULL,
	content_sha256 TEXT NOT NULL DEFAULT '',
	device TEXT NOT NULL DEFAULT '',
	app_version TEXT NOT NULL DEFAULT '',
	redacted BOOLEAN NOT NULL DEFAULT TRUE,
	updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
	revision BIGINT NOT NULL DEFAULT 1
);
`

const addSyncContentSHAColumnSQL = `ALTER TABLE mihosh_sync_snapshots ADD COLUMN IF NOT EXISTS content_sha256 TEXT NOT NULL DEFAULT ''`
const addSyncRevisionColumnSQL = `ALTER TABLE mihosh_sync_snapshots ADD COLUMN IF NOT EXISTS revision BIGINT NOT NULL DEFAULT 1`

const createSyncHistorySQL = `
CREATE TABLE IF NOT EXISTS mihosh_sync_history (
	profile_key TEXT NOT NULL,
	revision BIGINT NOT NULL,
	payload BYTEA NOT NULL,
	sha256 TEXT NOT NULL,
	content_sha256 TEXT NOT NULL,
	device TEXT NOT NULL,
	app_version TEXT NOT NULL,
	redacted BOOLEAN NOT NULL,
	updated_at TIMESTAMPTZ NOT NULL,
	PRIMARY KEY (profile_key, revision)
);
`

const (
	postgresUndefinedTable  = "42P01"
	postgresUndefinedColumn = "42703"
	postgresDuplicateTable  = "42P07"
	postgresUniqueViolation = "23505"
)

const insertSyncSnapshotSQL = `
INSERT INTO mihosh_sync_snapshots (profile_key, payload, sha256, content_sha256, device, app_version, redacted, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (profile_key) DO NOTHING
`

const syncHistoryRetention = 10

const replaceSyncSnapshotSQL = `
WITH previous AS (
	SELECT profile_key, revision, payload, sha256, content_sha256, device, app_version, redacted, updated_at
	FROM mihosh_sync_snapshots
	WHERE profile_key = $1 AND revision = $9 AND sha256 = $10
	FOR UPDATE
), changed AS (
	UPDATE mihosh_sync_snapshots AS snapshot
	SET payload = $2, sha256 = $3, content_sha256 = $4, device = $5,
		app_version = $6, redacted = $7, updated_at = $8, revision = snapshot.revision + 1
	FROM previous
	WHERE snapshot.profile_key = previous.profile_key AND snapshot.revision = previous.revision
		AND snapshot.sha256 = previous.sha256
	RETURNING snapshot.profile_key
), pruned AS (
	DELETE FROM mihosh_sync_history WHERE profile_key IN (SELECT profile_key FROM changed)
		AND revision <= $9 - $11
)
INSERT INTO mihosh_sync_history (profile_key, revision, payload, sha256, content_sha256, device, app_version, redacted, updated_at)
SELECT previous.profile_key, revision, payload, sha256, content_sha256, device, app_version, redacted, updated_at
FROM previous INNER JOIN changed ON changed.profile_key = previous.profile_key
`

const selectSyncSnapshotSQL = `
SELECT profile_key, payload, sha256, content_sha256, device, app_version, redacted, updated_at, revision
FROM mihosh_sync_snapshots
WHERE profile_key = $1
`

const selectSyncStatusSQL = `
SELECT profile_key, octet_length(payload), sha256, content_sha256, device, app_version, redacted, updated_at, revision
FROM mihosh_sync_snapshots
WHERE profile_key = $1
`

const selectSyncHistorySQL = `
SELECT profile_key, payload, sha256, content_sha256, device, app_version, redacted, updated_at, revision
FROM mihosh_sync_history
WHERE profile_key = $1 AND revision = $2
`

// PostgresStore implements Store backed by PostgreSQL via database/sql + lib/pq.
type PostgresStore struct {
	db *sql.DB
}

// OpenPostgres opens and pings a PostgreSQL connection using the given DSN.
func OpenPostgres(ctx context.Context, dsn string) (Store, error) {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return nil, errors.New("PostgreSQL DSN is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, postgresConnectionError("open", dsn, err)
	}
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(2 * time.Minute)

	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, postgresConnectionError("connect", dsn, err)
	}
	return &PostgresStore{db: db}, nil
}

func postgresConnectionError(stage, dsn string, cause error) error {
	var parseError *url.Error
	if errors.As(cause, &parseError) {
		// A driver URL error can contain the entire unredacted DSN.
		cause = errors.New("invalid PostgreSQL connection URI")
	}
	return fmt.Errorf("%s postgres (%s): %w", stage, RedactDSN(dsn), cause)
}

func postgresSQLState(err error) string {
	var pgError interface{ SQLState() string }
	if errors.As(err, &pgError) {
		return pgError.SQLState()
	}
	return ""
}

func (s *PostgresStore) createTable(ctx context.Context, query string) error {
	_, err := s.db.ExecContext(ctx, query)
	// Concurrent CREATE TABLE IF NOT EXISTS can race in the type catalog.
	switch postgresSQLState(err) {
	case postgresDuplicateTable, postgresUniqueViolation:
		return nil
	default:
		return err
	}
}

// Push creates revision 1 or atomically replaces the expected revision and archives it.
func (s *PostgresStore) Push(ctx context.Context, snap Snapshot, expected Revision) error {
	if s == nil || s.db == nil {
		return errors.New("postgres store is closed")
	}
	key := NormalizeProfileKey(snap.Meta.ProfileKey)
	if len(snap.Payload) == 0 {
		return errors.New("sync snapshot payload is empty")
	}
	sum := PayloadSHA256(snap.Payload)
	updatedAt := snap.Meta.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	query := insertSyncSnapshotSQL
	args := []any{key, snap.Payload, sum, snap.Meta.ContentSHA, snap.Meta.Device, snap.Meta.AppVersion, snap.Meta.Redacted, updatedAt}
	if expected.Number > 0 {
		query = replaceSyncSnapshotSQL
		args = append(args, expected.Number, expected.SHA256, syncHistoryRetention)
	}
	writeSnapshot := func() error {
		res, err := s.db.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		count, err := res.RowsAffected()
		if err == nil && count == 0 {
			return ErrRevisionConflict
		}
		return err
	}
	err := writeSnapshot()
	for range 2 {
		switch postgresSQLState(err) {
		case postgresUndefinedTable:
			if createErr := s.createTable(ctx, createSyncTableSQL); createErr != nil {
				return fmt.Errorf("create sync snapshot table: %w", createErr)
			}
			if expected.Number > 0 {
				if createErr := s.createTable(ctx, createSyncHistorySQL); createErr != nil {
					return fmt.Errorf("create sync history table: %w", createErr)
				}
			}
		case postgresUndefinedColumn:
			if _, migrateErr := s.db.ExecContext(ctx, addSyncContentSHAColumnSQL); migrateErr != nil {
				return fmt.Errorf("migrate sync snapshot table: %w", migrateErr)
			}
			if expected.Number > 0 {
				if _, migrateErr := s.db.ExecContext(ctx, addSyncRevisionColumnSQL); migrateErr != nil {
					return fmt.Errorf("migrate sync revision column: %w", migrateErr)
				}
			}
		default:
			if err == nil || errors.Is(err, ErrRevisionConflict) {
				return err
			}
			return fmt.Errorf("push sync snapshot: %w", err)
		}
		err = writeSnapshot()
	}
	if err != nil {
		return fmt.Errorf("push sync snapshot: %w", err)
	}
	return nil
}

// Pull fetches the latest sync snapshot for profileKey and verifies its payload checksum.
func (s *PostgresStore) Pull(ctx context.Context, profileKey string) (Snapshot, error) {
	return s.pull(ctx, profileKey, 0)
}

func (s *PostgresStore) PullRevision(ctx context.Context, profileKey string, revision int64) (Snapshot, error) {
	return s.pull(ctx, profileKey, revision)
}

func (s *PostgresStore) pull(ctx context.Context, profileKey string, revision int64) (Snapshot, error) {
	if s == nil || s.db == nil {
		return Snapshot{}, errors.New("postgres store is closed")
	}
	key := NormalizeProfileKey(profileKey)
	var snap Snapshot
	dest := []any{
		&snap.Meta.ProfileKey,
		&snap.Payload,
		&snap.Meta.SHA256,
		&snap.Meta.ContentSHA,
		&snap.Meta.Device,
		&snap.Meta.AppVersion,
		&snap.Meta.Redacted,
		&snap.Meta.UpdatedAt,
		&snap.Meta.Revision,
	}
	var err error
	if revision == 0 {
		err = s.scanSnapshot(ctx, selectSyncSnapshotSQL, key, dest...)
	} else {
		err = s.db.QueryRowContext(ctx, selectSyncHistorySQL, key, revision).Scan(dest...)
		if errors.Is(err, sql.ErrNoRows) || postgresSQLState(err) == postgresUndefinedTable {
			err = ErrSnapshotNotFound
		}
	}
	if errors.Is(err, ErrSnapshotNotFound) {
		return Snapshot{}, ErrSnapshotNotFound
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("pull sync snapshot: %w", err)
	}
	snap.Meta.SizeBytes = len(snap.Payload)
	if snap.Meta.SHA256 != "" && PayloadSHA256(snap.Payload) != snap.Meta.SHA256 {
		return Snapshot{}, ErrIntegrityMismatch
	}
	return snap, nil
}

// Status returns remote metadata for profileKey without transferring the full payload bytes.
func (s *PostgresStore) Status(ctx context.Context, profileKey string) (SnapshotMeta, error) {
	if s == nil || s.db == nil {
		return SnapshotMeta{}, errors.New("postgres store is closed")
	}
	key := NormalizeProfileKey(profileKey)
	var meta SnapshotMeta
	err := s.scanSnapshot(ctx, selectSyncStatusSQL, key,
		&meta.ProfileKey,
		&meta.SizeBytes,
		&meta.SHA256,
		&meta.ContentSHA,
		&meta.Device,
		&meta.AppVersion,
		&meta.Redacted,
		&meta.UpdatedAt,
		&meta.Revision,
	)
	if errors.Is(err, ErrSnapshotNotFound) {
		return SnapshotMeta{}, ErrSnapshotNotFound
	}
	if err != nil {
		return SnapshotMeta{}, fmt.Errorf("query sync status: %w", err)
	}
	return meta, nil
}

func (s *PostgresStore) scanSnapshot(ctx context.Context, query, key string, dest ...any) error {
	err := s.db.QueryRowContext(ctx, query, key).Scan(dest...)
	if postgresSQLState(err) == postgresUndefinedColumn {
		// On legacy schemas, both columns can be read with defaults without DDL.
		legacyQuery := strings.Replace(query, "updated_at, revision", "updated_at, 1", 1)
		err = s.db.QueryRowContext(ctx, legacyQuery, key).Scan(dest...)
		if postgresSQLState(err) == postgresUndefinedColumn {
			err = s.db.QueryRowContext(ctx, strings.Replace(legacyQuery, "content_sha256", "''", 1), key).Scan(dest...)
		}
	}
	if errors.Is(err, sql.ErrNoRows) || postgresSQLState(err) == postgresUndefinedTable {
		return ErrSnapshotNotFound
	}
	return err
}

// Close closes the underlying PostgreSQL connection pool.
func (s *PostgresStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// NormalizeProfileKey trims key and defaults empty keys to "default".
func NormalizeProfileKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return "default"
	}
	return key
}

// PayloadSHA256 returns lowercase hex SHA-256 of payload bytes.
func PayloadSHA256(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}
