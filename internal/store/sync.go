package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"workout-assistant/internal/domain"
)

type (
	DeleteExercise   string
	DeleteTemplate   string
	DeleteWorkout    string
	DeleteBodyWeight string
)

type Mutation struct {
	ID      string
	Type    string
	Payload any
}

type OperationError struct {
	ID  string
	Err error
}

func (e OperationError) Error() string { return e.Err.Error() }
func (e OperationError) Unwrap() error { return e.Err }

func (s *Store) State(ctx context.Context, userID int64, now time.Time) (domain.State, error) {
	var state domain.State
	err := s.write(ctx, func(tx *sql.Tx) error {
		if err := requireAccess(ctx, tx, userID); err != nil {
			return err
		}
		var err error
		state, err = s.readState(ctx, tx, userID, now)
		return err
	})
	return state, err
}

func (s *Store) Sync(ctx context.Context, userID int64, ops []Mutation, now time.Time) ([]string, domain.State, error) {
	applied := make([]string, 0, len(ops))
	var state domain.State
	err := s.write(ctx, func(tx *sql.Tx) error {
		if err := requireAccess(ctx, tx, userID); err != nil {
			return err
		}
		for _, op := range ops {
			result, err := tx.ExecContext(ctx, `INSERT INTO sync_operations (user_id, op_id, op_type, applied_at)
				VALUES (?, ?, ?, ?) ON CONFLICT(user_id, op_id) DO NOTHING`, userID, op.ID, op.Type, stamp(now))
			if err != nil {
				return err
			}
			rows, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if rows > 0 {
				if err := s.apply(ctx, tx, userID, op.Payload, stamp(now)); err != nil {
					return OperationError{ID: op.ID, Err: err}
				}
			}
			applied = append(applied, op.ID)
		}
		var err error
		state, err = s.readState(ctx, tx, userID, now)
		return err
	})
	return applied, state, err
}

func (s *Store) apply(ctx context.Context, tx *sql.Tx, userID int64, payload any, now string) error {
	switch draft := payload.(type) {
	case domain.Exercise:
		return upsertExercise(ctx, tx, userID, draft, now)
	case DeleteExercise:
		return deleteExercise(ctx, tx, userID, string(draft), now)
	case domain.Template:
		return upsertTemplate(ctx, tx, userID, draft, now)
	case DeleteTemplate:
		return changed(tx.ExecContext(ctx, `DELETE FROM day_templates WHERE user_id = ? AND id = ?`, userID, string(draft)))
	case domain.Draft:
		return saveWorkout(ctx, tx, userID, domain.Workout{Draft: draft, Status: domain.Active}, now)
	case domain.Completion:
		return completeWorkout(ctx, tx, userID, draft, now)
	case domain.WorkoutEdit:
		return editWorkout(ctx, tx, userID, draft, now)
	case DeleteWorkout:
		return changed(tx.ExecContext(ctx, `DELETE FROM workouts WHERE user_id = ? AND id = ?`, userID, string(draft)))
	case domain.BodyWeight:
		return upsertBodyWeight(ctx, tx, userID, draft, now)
	case DeleteBodyWeight:
		return changed(tx.ExecContext(ctx, `DELETE FROM body_weight_logs WHERE user_id = ? AND id = ?`, userID, string(draft)))
	case domain.Settings:
		if draft.TimeZone == "" {
			settings, err := s.settings(ctx, tx, userID)
			if err != nil {
				return err
			}
			draft.TimeZone = settings.TimeZone
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO user_settings (user_id, rest_seconds, time_zone, updated_at)
			VALUES (?, ?, ?, ?) ON CONFLICT(user_id) DO UPDATE SET rest_seconds = excluded.rest_seconds,
				time_zone = excluded.time_zone, updated_at = excluded.updated_at`, userID, draft.RestSeconds, draft.TimeZone, now)
		return err
	default:
		return errors.New("unknown mutation payload")
	}
}

func (s *Store) settings(ctx context.Context, tx *sql.Tx, userID int64) (domain.Settings, error) {
	settings := domain.Settings{RestSeconds: 90, TimeZone: s.location.String()}
	err := tx.QueryRowContext(ctx, `SELECT rest_seconds, time_zone FROM user_settings WHERE user_id = ?`, userID).
		Scan(&settings.RestSeconds, &settings.TimeZone)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return settings, err
}

func (s *Store) readState(ctx context.Context, tx *sql.Tx, userID int64, now time.Time) (domain.State, error) {
	var state domain.State
	var err error
	state.Settings, err = s.settings(ctx, tx, userID)
	if err != nil {
		return state, err
	}
	location, err := domain.LoadTimeZone(state.Settings.TimeZone)
	if err != nil {
		return state, err
	}
	today := now.In(location)
	state.Today = today.Format(domain.DateLayout)
	if err := readCatalog(ctx, tx, userID, &state); err != nil {
		return state, err
	}
	state.BodyWeights, err = listBodyWeights(ctx, tx, userID)
	if err != nil {
		return state, err
	}
	workouts, active, err := listWorkouts(ctx, tx, userID, nil, 0)
	if err != nil {
		return state, err
	}
	const visibleCount = 200
	state.ActiveWorkout = active
	state.Workouts = workouts[:min(len(workouts), visibleCount)]
	state.Summary = domain.Summarize(workouts, visibleCount, today)
	return state, nil
}
