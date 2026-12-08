// Package storage provides SQLite-backed persistence for AutoFlow workflows,
// executions, per-node execution snapshots, and ordered execution event logs.
package storage

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// SqliteStorage manages the SQLite connection pool and provides repository accessors.
type SqliteStorage struct {
	db *sql.DB
}

// Open connects to a SQLite database (creating the file if missing), configures foreign keys,
// busy timeout, immediate write transactions, WAL journal mode (for non-memory databases),
// and applies embedded SQL migrations idempotently.
func Open(ctx context.Context, dsn string) (*SqliteStorage, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	finalDSN, isMemory, err := prepareDSN(dsn)
	if err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", finalDSN)
	if err != nil {
		return nil, wrapDBErr("open sqlite", err)
	}

	// SQLite `:memory:` databases live per connection, so pin the pool to 1 persistent connection.
	if isMemory {
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)
		db.SetConnMaxLifetime(0)
	} else {
		db.SetMaxOpenConns(5)
		db.SetMaxIdleConns(5)
		db.SetConnMaxLifetime(0)
	}

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, wrapDBErr("ping sqlite", err)
	}

	if !isMemory {
		if _, err := db.ExecContext(ctx, "PRAGMA journal_mode = WAL"); err != nil {
			_ = db.Close()
			return nil, wrapDBErr("enable WAL mode", err)
		}
	}

	if err := runMigrations(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}

	return &SqliteStorage{db: db}, nil
}

// Close closes the underlying database connection pool.
func (s *SqliteStorage) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Workflows returns a repository for persisting and querying workflow definitions.
func (s *SqliteStorage) Workflows() *WorkflowRepository {
	return &WorkflowRepository{db: s.db}
}

// Executions returns a repository for persisting executions, node states, and event logs.
func (s *SqliteStorage) Executions() *ExecutionRepository {
	return &ExecutionRepository{db: s.db}
}

func prepareDSN(rawDSN string) (string, bool, error) {
	dsn := strings.TrimSpace(rawDSN)
	if dsn == "" {
		return "", false, &StorageError{Kind: ErrDatabase, Message: "sqlite dsn must not be empty"}
	}

	if dsn == "sqlite::memory:" {
		dsn = ":memory:"
	} else if strings.HasPrefix(dsn, "sqlite://") {
		dsn = strings.TrimPrefix(dsn, "sqlite://")
		if dsn == "" {
			return "", false, &StorageError{Kind: ErrDatabase, Message: "sqlite dsn must not be empty"}
		}
	}

	base, query, hasQuery := strings.Cut(dsn, "?")
	isMemory := base == ":memory:" || base == "file::memory:"
	if !isMemory && hasQuery {
		if q, parseErr := url.ParseQuery(query); parseErr == nil && strings.EqualFold(q.Get("mode"), "memory") {
			isMemory = true
		}
	}

	// Attach connection-scoped PRAGMAs and immediate tx locking to the DSN so every
	// pooled connection inherits them automatically.
	var extra []string
	lowerQuery := strings.ToLower(query)
	if !strings.Contains(lowerQuery, "busy_timeout") && !strings.Contains(lowerQuery, "_timeout") {
		extra = append(extra, "_pragma=busy_timeout(5000)")
	}
	if !strings.Contains(lowerQuery, "foreign_keys") && !strings.Contains(lowerQuery, "_fk") {
		extra = append(extra, "_pragma=foreign_keys(1)")
	}
	if !strings.Contains(lowerQuery, "_txlock") {
		extra = append(extra, "_txlock=immediate")
	}

	if len(extra) == 0 {
		return dsn, isMemory, nil
	}

	sep := "?"
	if hasQuery {
		if query == "" || strings.HasSuffix(query, "&") {
			sep = ""
		} else {
			sep = "&"
		}
	}
	return dsn + sep + strings.Join(extra, "&"), isMemory, nil
}

func runMigrations(ctx context.Context, db *sql.DB) error {
	const createMigrationsTable = `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY NOT NULL,
			applied_at TEXT NOT NULL
		);`
	if _, err := db.ExecContext(ctx, createMigrationsTable); err != nil {
		return &StorageError{Kind: ErrMigration, Message: "create schema_migrations", Err: err}
	}

	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return &StorageError{Kind: ErrMigration, Message: "read embedded migrations", Err: err}
	}

	var versions []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			versions = append(versions, entry.Name())
		}
	}
	slices.Sort(versions)

	for _, version := range versions {
		sqlBytes, err := migrationsFS.ReadFile(path.Join("migrations", version))
		if err != nil {
			return &StorageError{Kind: ErrMigration, Message: fmt.Sprintf("read %s", version), Err: err}
		}

		err = withTx(ctx, db, func(tx *sql.Tx) error {
			var applied int
			if err := tx.QueryRowContext(
				ctx,
				"SELECT COUNT(*) FROM schema_migrations WHERE version = ?",
				version,
			).Scan(&applied); err != nil {
				return &StorageError{Kind: ErrMigration, Message: fmt.Sprintf("check %s", version), Err: err}
			}
			if applied > 0 {
				return nil
			}

			if _, err := tx.ExecContext(ctx, string(sqlBytes)); err != nil {
				return &StorageError{Kind: ErrMigration, Message: fmt.Sprintf("apply %s", version), Err: err}
			}
			if _, err := tx.ExecContext(
				ctx,
				"INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)",
				version,
				formatTimestamp(time.Now()),
			); err != nil {
				return &StorageError{Kind: ErrMigration, Message: fmt.Sprintf("record %s", version), Err: err}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	return nil
}

func withTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return wrapDBErr("begin transaction", err)
	}
	defer func() {
		// Safe after Commit because sql.ErrTxDone is ignored.
		_ = tx.Rollback()
	}()

	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return wrapDBErr("commit transaction", err)
	}
	return nil
}

func formatTimestamp(t time.Time) string {
	return t.UTC().Round(0).Format(time.RFC3339Nano)
}

func parseUUID(raw, field string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, newInvalidStoredDataError(fmt.Sprintf("invalid uuid in %q: %v", field, err))
	}
	return id, nil
}

func parseTimestamp(raw, field string) (time.Time, error) {
	ts, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, newInvalidStoredDataError(fmt.Sprintf("invalid timestamp in %q: %v", field, err))
	}
	return ts.UTC(), nil
}

func parseOptionalTimestamp(raw sql.NullString, field string) (*time.Time, error) {
	if !raw.Valid {
		return nil, nil
	}
	ts, err := parseTimestamp(raw.String, field)
	if err != nil {
		return nil, err
	}
	return &ts, nil
}

func parseOptionalJSON(raw sql.NullString, field string) (json.RawMessage, error) {
	if !raw.Valid {
		return nil, nil
	}
	if !json.Valid([]byte(raw.String)) {
		return nil, newInvalidStoredDataError(fmt.Sprintf("invalid json in %q", field))
	}
	return json.RawMessage(raw.String), nil
}

func parseRequiredJSON(raw, field string) (json.RawMessage, error) {
	if !json.Valid([]byte(raw)) {
		return nil, newInvalidStoredDataError(fmt.Sprintf("invalid json in %q", field))
	}
	return json.RawMessage(raw), nil
}

func nullStringFromPtr(s *string) sql.NullString {
	if s == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *s, Valid: true}
}

func ptrFromNullString(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	s := ns.String
	return &s
}

func nullTimeFromPtr(t *time.Time) sql.NullString {
	if t == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: formatTimestamp(*t), Valid: true}
}

func validateJSONOrDefault(raw json.RawMessage, defaultJSON, field string) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return defaultJSON, nil
	}
	if !json.Valid(trimmed) {
		return "", &StorageError{Kind: ErrSerialization, Message: fmt.Sprintf("invalid json for %s", field)}
	}
	return string(raw), nil
}

func nullableJSONString(raw json.RawMessage, field string) (sql.NullString, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return sql.NullString{}, nil
	}
	if !json.Valid(trimmed) {
		return sql.NullString{}, &StorageError{Kind: ErrSerialization, Message: fmt.Sprintf("invalid json for %s", field)}
	}
	return sql.NullString{String: string(raw), Valid: true}, nil
}
