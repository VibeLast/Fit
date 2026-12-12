package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"workout-assistant/internal/domain"
)

type HistoryCursor struct {
	Date      string
	StartedAt time.Time
	ID        string
}

func (s *Store) History(ctx context.Context, userID int64, before *HistoryCursor) ([]domain.Workout, bool, error) {
	const pageSize = 50
	var page []domain.Workout
	var more bool
	err := s.write(ctx, func(tx *sql.Tx) error {
		if err := requireAccess(ctx, tx, userID); err != nil {
			return err
		}
		workouts, _, err := listWorkouts(ctx, tx, userID, before, pageSize+1)
		if err != nil {
			return err
		}
		page, more = workouts[:min(pageSize, len(workouts))], len(workouts) > pageSize
		return nil
	})
	return page, more, err
}

func saveWorkout(ctx context.Context, tx *sql.Tx, userID int64, workout domain.Workout, now string) error {
	var status string
	err := tx.QueryRowContext(ctx, `SELECT status FROM workouts WHERE user_id = ? AND id = ?`, userID, workout.ID).Scan(&status)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if status == domain.Completed {
		if workout.Status == domain.Active {
			return nil
		}
		return ErrConflict
	}
	if err := checkTemplate(ctx, tx, userID, workout.TemplateID); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO workouts
		(id, user_id, template_id, title_snapshot, status, workout_date, started_at, finished_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO UPDATE SET template_id = excluded.template_id,
			title_snapshot = excluded.title_snapshot, status = excluded.status, workout_date = excluded.workout_date,
			started_at = excluded.started_at, finished_at = excluded.finished_at, updated_at = excluded.updated_at
		WHERE workouts.user_id = excluded.user_id`,
		workout.ID, userID, workout.TemplateID, workout.TitleSnapshot, workout.Status, workout.WorkoutDate,
		stamp(workout.StartedAt), optionalStamp(workout.FinishedAt), now)
	if unique(err) {
		return ErrConflict
	}
	if err := changed(result, err); err != nil {
		return err
	}
	return replaceWorkoutExercises(ctx, tx, userID, workout.ID, workout.Exercises)
}

func completeWorkout(ctx context.Context, tx *sql.Tx, userID int64, completion domain.Completion, now string) error {
	workout := domain.Workout{Draft: completion.Draft, Status: domain.Completed, FinishedAt: &completion.FinishedAt}
	workout.Exercises = domain.CompletedExercises(workout.Exercises)
	if len(workout.Exercises) == 0 {
		return ErrReference
	}
	if err := saveWorkout(ctx, tx, userID, workout, now); err != nil {
		return err
	}
	if completion.UpdateTemplate && completion.TemplateID != nil {
		id := *completion.TemplateID
		previous, err := templateItems(ctx, tx, userID, id)
		if err != nil {
			return err
		}
		if err := replaceTemplateItems(ctx, tx, userID, id, domain.TemplateItems(completion.Exercises, previous)); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE day_templates SET updated_at = ? WHERE user_id = ? AND id = ?`, now, userID, id)
		return err
	}
	return nil
}

func editWorkout(ctx context.Context, tx *sql.Tx, userID int64, edit domain.WorkoutEdit, now string) error {
	exercises := domain.CompletedExercises(edit.Exercises)
	if len(exercises) == 0 {
		return ErrReference
	}
	result, err := tx.ExecContext(ctx, `UPDATE workouts SET workout_date = ?, updated_at = ?
		WHERE user_id = ? AND id = ? AND status = 'completed'`, edit.WorkoutDate, now, userID, edit.ID)
	if err := changed(result, err); err != nil {
		return err
	}
	return replaceWorkoutExercises(ctx, tx, userID, edit.ID, exercises)
}

func optionalStamp(value *time.Time) any {
	if value == nil {
		return nil
	}
	return stamp(*value)
}

func replaceWorkoutExercises(ctx context.Context, tx *sql.Tx, userID int64, id string, exercises []domain.WorkoutExercise) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM workout_exercises WHERE user_id = ? AND workout_id = ?`, userID, id); err != nil {
		return err
	}
	for position, exercise := range exercises {
		if err := checkExercise(ctx, tx, userID, exercise.ExerciseID); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO workout_exercises (workout_id, user_id, exercise_id, position)
			VALUES (?, ?, ?, ?)`, id, userID, exercise.ExerciseID, position)
		if err != nil {
			return err
		}
		linkID, err := result.LastInsertId()
		if err != nil {
			return err
		}
		for position, set := range exercise.Sets {
			_, err := tx.ExecContext(ctx, `INSERT INTO workout_sets
				(workout_exercise_id, position, is_warmup, weight_kg, reps, completed, completed_at)
				VALUES (?, ?, ?, ?, ?, ?, ?)`, linkID, position, set.IsWarmup, set.WeightKg, set.Reps, set.Completed, optionalStamp(set.CompletedAt))
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func listWorkouts(ctx context.Context, tx *sql.Tx, userID int64, before *HistoryCursor, limit int) ([]domain.Workout, *domain.Workout, error) {
	query := `WITH selected AS (SELECT * FROM workouts WHERE user_id = ?`
	args := []any{userID}
	if limit > 0 {
		query += ` AND status = 'completed'`
		if before != nil {
			query += ` AND (workout_date, started_at, id) < (?, ?, ?)`
			args = append(args, before.Date, stamp(before.StartedAt), before.ID)
		}
		query += ` ORDER BY workout_date DESC, started_at DESC, id DESC LIMIT ?`
		args = append(args, limit)
	}
	query += `) SELECT w.id, w.template_id, w.title_snapshot, w.status, w.workout_date,
		w.started_at, w.finished_at, e.exercise_id, e.position, s.is_warmup, s.weight_kg, s.reps, s.completed, s.completed_at
		FROM selected w JOIN workout_exercises e ON e.workout_id = w.id AND e.user_id = w.user_id
		JOIN workout_sets s ON s.workout_exercise_id = e.id
		ORDER BY w.workout_date DESC, w.started_at DESC, w.id DESC, e.position, s.position`
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	workouts := make([]domain.Workout, 0)
	var active *domain.Workout
	var current *domain.Workout
	exercisePosition := -1
	for rows.Next() {
		var workout domain.Workout
		var set domain.Set
		var started, exerciseID string
		var finished, completed sql.NullString
		var position int
		if err := rows.Scan(&workout.ID, &workout.TemplateID, &workout.TitleSnapshot, &workout.Status,
			&workout.WorkoutDate, &started, &finished, &exerciseID, &position, &set.IsWarmup,
			&set.WeightKg, &set.Reps, &set.Completed, &completed); err != nil {
			return nil, nil, err
		}
		if current == nil || current.ID != workout.ID {
			workout.StartedAt, err = time.Parse(time.RFC3339Nano, started)
			if err != nil {
				return nil, nil, err
			}
			workout.FinishedAt, err = parseOptionalStamp(finished)
			if err != nil {
				return nil, nil, err
			}
			workout.Exercises = make([]domain.WorkoutExercise, 0)
			if workout.Status == domain.Active {
				active = &workout
				current = active
			} else {
				workouts = append(workouts, workout)
				current = &workouts[len(workouts)-1]
			}
			exercisePosition = -1
		}
		if exercisePosition != position {
			current.Exercises = append(current.Exercises, domain.WorkoutExercise{ExerciseID: exerciseID, Sets: make([]domain.Set, 0)})
			exercisePosition = position
		}
		set.CompletedAt, err = parseOptionalStamp(completed)
		if err != nil {
			return nil, nil, err
		}
		exercise := &current.Exercises[len(current.Exercises)-1]
		exercise.Sets = append(exercise.Sets, set)
	}
	for i := range workouts {
		domain.NormalizeWorkout(&workouts[i])
	}
	if active != nil {
		domain.NormalizeWorkout(active)
	}
	return workouts, active, rows.Err()
}

func parseOptionalStamp(value sql.NullString) (*time.Time, error) {
	if !value.Valid {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value.String)
	return &parsed, err
}
