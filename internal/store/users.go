package store

import (
	"context"
	"crypto/hmac"
	"database/sql"
	"errors"
	"time"

	"workout-assistant/internal/auth"
)

type AllowedUser struct {
	ID        int64
	Label     string
	IsAdmin   bool
	CreatedAt string
}

type Session struct {
	UserID    int64
	CSRFToken string
}

func (s *Store) Allowed(ctx context.Context, userID int64) (bool, error) {
	return allowed(ctx, s.db, userID)
}

func (s *Store) Users(ctx context.Context) ([]AllowedUser, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT user_id, label, is_admin, created_at FROM allowed_users ORDER BY is_admin DESC, user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := make([]AllowedUser, 0)
	for rows.Next() {
		var user AllowedUser
		if err := rows.Scan(&user.ID, &user.Label, &user.IsAdmin, &user.CreatedAt); err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func (s *Store) Allow(ctx context.Context, adminID, userID int64, label string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO allowed_users (user_id, label, added_by, created_at)
		VALUES (?, ?, ?, ?) ON CONFLICT(user_id) DO UPDATE SET label = excluded.label`,
		userID, label, adminID, stamp(time.Now()))
	return err
}

func (s *Store) Revoke(ctx context.Context, userID int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `DELETE FROM allowed_users WHERE user_id = ? AND is_admin = 0`, userID)
		return changed(result, err) // Dependent sessions and codes are deleted by the foreign keys.
	})
}

func (s *Store) SaveCode(ctx context.Context, userID int64, hash []byte, now time.Time) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := requireAccess(ctx, tx, userID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM pwa_login_codes WHERE expires_at <= ?`, stamp(now)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO pwa_login_codes (user_id, code_hash, expires_at, created_at) VALUES (?, ?, ?, ?)
			ON CONFLICT(user_id) DO UPDATE SET code_hash = excluded.code_hash, expires_at = excluded.expires_at,
				created_at = excluded.created_at, failed_attempts = 0`, userID, hash, stamp(now.Add(5*time.Minute)), stamp(now))
		if unique(err) {
			return ErrConflict
		}
		return err
	})
}

func (s *Store) ExchangeCode(ctx context.Context, hash []byte, agent string, now time.Time, ttl time.Duration) (Session, string, error) {
	var session Session
	var token string
	err := s.write(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT c.user_id, c.code_hash FROM pwa_login_codes c
			JOIN allowed_users u ON u.user_id = c.user_id WHERE c.expires_at > ? AND c.failed_attempts < 5`, stamp(now))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var candidate []byte
			if err := rows.Scan(&id, &candidate); err != nil {
				return err
			}
			if hmac.Equal(hash, candidate) {
				session.UserID = id
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if session.UserID == 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE pwa_login_codes SET failed_attempts = failed_attempts + 1 WHERE expires_at > ?`, stamp(now)); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `DELETE FROM pwa_login_codes WHERE failed_attempts >= 5 OR expires_at <= ?`, stamp(now))
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM pwa_login_codes WHERE user_id = ?`, session.UserID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM pwa_sessions WHERE user_id = ? AND expires_at <= ?`, session.UserID, stamp(now)); err != nil {
			return err
		}
		token, session.CSRFToken = auth.Token(), auth.Token()
		_, err = tx.ExecContext(ctx, `INSERT INTO pwa_sessions (id, user_id, token_hash, csrf_token, user_agent,
			expires_at, last_seen_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, auth.UUID(), session.UserID,
			auth.Hash(token), session.CSRFToken, agent, stamp(now.Add(ttl)), stamp(now), stamp(now))
		return err
	})
	if err == nil && session.UserID == 0 {
		err = ErrCode
	}
	return session, token, err
}

func (s *Store) Session(ctx context.Context, hash []byte, now time.Time) (Session, error) {
	var session Session
	err := s.db.QueryRowContext(ctx, `UPDATE pwa_sessions SET last_seen_at = ?
		WHERE token_hash = ? AND expires_at > ?
		AND EXISTS (SELECT 1 FROM allowed_users u WHERE u.user_id = pwa_sessions.user_id)
		RETURNING user_id, csrf_token`, stamp(now), hash, stamp(now)).Scan(&session.UserID, &session.CSRFToken)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return session, err
}

func (s *Store) DeleteSession(ctx context.Context, userID int64, hash []byte) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM pwa_sessions WHERE user_id = ? AND token_hash = ?`, userID, hash)
	return err
}
