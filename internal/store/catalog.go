package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"workout-assistant/internal/domain"
)

func upsertExercise(ctx context.Context, tx *sql.Tx, userID int64, exercise domain.Exercise, now string) error {
	result, err := tx.ExecContext(ctx, `INSERT INTO exercises (id, user_id, name, name_key, is_archived, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO UPDATE SET name = excluded.name, name_key = excluded.name_key,
			is_archived = excluded.is_archived, updated_at = excluded.updated_at WHERE exercises.user_id = excluded.user_id`,
		exercise.ID, userID, exercise.Name, strings.ToLower(exercise.Name), exercise.IsArchived, now, now)
	if unique(err) {
		return ErrConflict
	}
	return changed(result, err)
}

func deleteExercise(ctx context.Context, tx *sql.Tx, userID int64, id, now string) error {
	var referenced bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM day_template_items WHERE user_id = ? AND exercise_id = ?)
		OR EXISTS (SELECT 1 FROM workout_exercises WHERE user_id = ? AND exercise_id = ?)`, userID, id, userID, id).Scan(&referenced)
	if err != nil {
		return err
	}
	if referenced {
		result, err := tx.ExecContext(ctx, `UPDATE exercises SET is_archived = 1, updated_at = ? WHERE user_id = ? AND id = ?`, now, userID, id)
		return changed(result, err)
	}
	return changed(tx.ExecContext(ctx, `DELETE FROM exercises WHERE user_id = ? AND id = ?`, userID, id))
}

func checkExercise(ctx context.Context, tx *sql.Tx, userID int64, id string) error {
	var owned bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM exercises WHERE user_id = ? AND id = ?)`, userID, id).Scan(&owned)
	if err == nil && !owned {
		return ErrReference
	}
	return err
}

func upsertTemplate(ctx context.Context, tx *sql.Tx, userID int64, template domain.Template, now string) error {
	result, err := tx.ExecContext(ctx, `INSERT INTO day_templates (id, user_id, name, position, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO UPDATE SET name = excluded.name, position = excluded.position,
			updated_at = excluded.updated_at WHERE day_templates.user_id = excluded.user_id`,
		template.ID, userID, template.Name, template.Position, now, now)
	if err := changed(result, err); err != nil {
		return err
	}
	return replaceTemplateItems(ctx, tx, userID, template.ID, template.Items)
}

func replaceTemplateItems(ctx context.Context, tx *sql.Tx, userID int64, id string, items []domain.TemplateItem) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM day_template_items WHERE user_id = ? AND template_id = ?`, userID, id); err != nil {
		return err
	}
	for position, item := range items {
		if err := checkExercise(ctx, tx, userID, item.ExerciseID); err != nil {
			return err
		}
		if item.WorkingSetsCount < 1 || item.WorkingSetsCount > 20 {
			return ErrReference
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO day_template_items
			(template_id, user_id, exercise_id, position, working_sets_count, target_reps) VALUES (?, ?, ?, ?, ?, ?)`,
			id, userID, item.ExerciseID, position, item.WorkingSetsCount, item.TargetReps)
		if err != nil {
			return err
		}
	}
	return nil
}

func templateItems(ctx context.Context, tx *sql.Tx, userID int64, id string) ([]domain.TemplateItem, error) {
	rows, err := tx.QueryContext(ctx, `SELECT exercise_id, working_sets_count, target_reps FROM day_template_items
		WHERE user_id = ? AND template_id = ? ORDER BY position`, userID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.TemplateItem, 0)
	for rows.Next() {
		var item domain.TemplateItem
		if err := rows.Scan(&item.ExerciseID, &item.WorkingSetsCount, &item.TargetReps); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func readCatalog(ctx context.Context, tx *sql.Tx, userID int64, state *domain.State) error {
	var err error
	state.Exercises, err = listExercises(ctx, tx, userID)
	if err != nil {
		return err
	}
	state.Templates, err = listTemplates(ctx, tx, userID)
	return err
}

func listExercises(ctx context.Context, tx *sql.Tx, userID int64) ([]domain.Exercise, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, name, is_archived FROM exercises
		WHERE user_id = ? ORDER BY is_archived, name_key, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	exercises := make([]domain.Exercise, 0)
	for rows.Next() {
		var exercise domain.Exercise
		if err := rows.Scan(&exercise.ID, &exercise.Name, &exercise.IsArchived); err != nil {
			return nil, err
		}
		exercises = append(exercises, exercise)
	}
	return exercises, rows.Err()
}

func listTemplates(ctx context.Context, tx *sql.Tx, userID int64) ([]domain.Template, error) {
	rows, err := tx.QueryContext(ctx, `SELECT t.id, t.name, t.position, i.exercise_id, i.working_sets_count, i.target_reps
		FROM day_templates t LEFT JOIN day_template_items i ON i.template_id = t.id AND i.user_id = t.user_id
		WHERE t.user_id = ? ORDER BY t.position, t.created_at, t.id, i.position`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	templates := make([]domain.Template, 0)
	for rows.Next() {
		var template domain.Template
		var exerciseID sql.NullString
		var count, target sql.NullInt64
		if err := rows.Scan(&template.ID, &template.Name, &template.Position, &exerciseID, &count, &target); err != nil {
			return nil, err
		}
		if len(templates) == 0 || templates[len(templates)-1].ID != template.ID {
			template.Items = make([]domain.TemplateItem, 0)
			templates = append(templates, template)
		}
		if exerciseID.Valid {
			current := &templates[len(templates)-1]
			current.Items = append(current.Items, domain.TemplateItem{
				ExerciseID: exerciseID.String, WorkingSetsCount: int(count.Int64), TargetReps: int(target.Int64),
			})
		}
	}
	return templates, rows.Err()
}

func checkTemplate(ctx context.Context, tx *sql.Tx, userID int64, id *string) error {
	if id == nil {
		return nil
	}
	var found string
	err := tx.QueryRowContext(ctx, `SELECT id FROM day_templates WHERE user_id = ? AND id = ?`, userID, *id).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrReference
	}
	return err
}
