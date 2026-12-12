package store

import (
	"context"
	"database/sql"
	"errors"

	"workout-assistant/internal/domain"

	"modernc.org/sqlite"
)

func upsertBodyWeight(ctx context.Context, tx *sql.Tx, userID int64, weight domain.BodyWeight, now string) error {
	var existing string
	err := tx.QueryRowContext(ctx, `SELECT measured_date FROM body_weight_logs WHERE user_id = ? AND id = ?`,
		userID, weight.ID).Scan(&existing)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if existing != "" && existing != weight.MeasuredDate {
		return ErrReference
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO body_weight_logs (id, user_id, measured_date, weight_kg, updated_at)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT(user_id, measured_date) DO UPDATE SET id = excluded.id,
			weight_kg = excluded.weight_kg, updated_at = excluded.updated_at`,
		weight.ID, userID, weight.MeasuredDate, weight.WeightKg, now)
	var sqliteError *sqlite.Error
	if errors.As(err, &sqliteError) && sqliteError.Code() == 1555 { // SQLITE_CONSTRAINT_PRIMARYKEY
		return ErrNotFound
	}
	return err
}

func listBodyWeights(ctx context.Context, tx *sql.Tx, userID int64) ([]domain.BodyWeight, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, measured_date, weight_kg FROM body_weight_logs
		WHERE user_id = ? ORDER BY measured_date DESC LIMIT 365`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	weights := make([]domain.BodyWeight, 0)
	for rows.Next() {
		var weight domain.BodyWeight
		if err := rows.Scan(&weight.ID, &weight.MeasuredDate, &weight.WeightKg); err != nil {
			return nil, err
		}
		weights = append(weights, weight)
	}
	return weights, rows.Err()
}
