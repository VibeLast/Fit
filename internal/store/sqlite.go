package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite"
)

var (
	ErrNotFound  = errors.New("record not found")
	ErrReference = errors.New("invalid reference")
	ErrConflict  = errors.New("conflict")
	ErrForbidden = errors.New("user not allowed")
	ErrCode      = errors.New("invalid login code")
)

const utcLayout = "2006-01-02T15:04:05.000000000Z"

//go:embed migrations/*.sql
var migrations embed.FS

type Store struct {
	db       *sql.DB
	location *time.Location
}

func Open(ctx context.Context, path string, adminID int64, location *time.Location) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(absolute, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	dsn := url.URL{Scheme: "file", Path: absolute}
	dsn.RawQuery = url.Values{"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "foreign_keys(1)"}}.Encode()
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	store := &Store{db: db, location: location}
	if err := store.migrate(ctx, adminID); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error                   { return s.db.Close() }
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

func (s *Store) migrate(ctx context.Context, adminID int64) error {
	found, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY)`); err != nil {
			return err
		}
		for _, migration := range found {
			prefix, _, _ := strings.Cut(migration.Name(), "_")
			version, err := strconv.Atoi(prefix)
			if err != nil {
				return err
			}
			var applied bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = ?)`, version).Scan(&applied); err != nil {
				return err
			}
			if applied {
				continue
			}
			query, err := migrations.ReadFile("migrations/" + migration.Name())
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, string(query)); err != nil {
				return fmt.Errorf("migration %d: %w", version, err)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES (?)`, version); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE allowed_users SET is_admin = 0 WHERE is_admin = 1 AND user_id != ?`, adminID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO allowed_users (user_id, is_admin, added_by, created_at)
			VALUES (?, 1, ?, ?) ON CONFLICT(user_id) DO UPDATE SET is_admin = 1`, adminID, adminID, stamp(time.Now()))
		return err
	})
}

func (s *Store) write(ctx context.Context, apply func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := apply(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func stamp(t time.Time) string { return t.UTC().Format(utcLayout) }

func changed(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err == nil && rows == 0 {
		return ErrNotFound
	}
	return err
}

func unique(err error) bool {
	var sqliteError *sqlite.Error
	return errors.As(err, &sqliteError) && sqliteError.Code() == 2067 // SQLITE_CONSTRAINT_UNIQUE
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func allowed(ctx context.Context, db queryer, userID int64) (bool, error) {
	var inList bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM allowed_users WHERE user_id = ?)`, userID).Scan(&inList)
	return inList, err
}

func requireAccess(ctx context.Context, db queryer, userID int64) error {
	ok, err := allowed(ctx, db, userID)
	if err == nil && !ok {
		return ErrForbidden
	}
	return err
}
