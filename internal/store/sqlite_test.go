package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"workout-assistant/internal/auth"
	"workout-assistant/internal/domain"
)

func testStore(t *testing.T) (*Store, context.Context) {
	t.Helper()
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "data", "workout.db"), 1, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Allow(ctx, 1, 2, "Друг"); err != nil {
		t.Fatal(err)
	}
	return db, ctx
}

func op(kind string, payload any) Mutation {
	return Mutation{ID: auth.UUID(), Type: kind, Payload: payload}
}

func exercise(name string) domain.Exercise {
	return domain.Exercise{ID: auth.UUID(), Name: name}
}

func draft(now time.Time, template *string, exerciseID string) domain.Draft {
	return domain.Draft{
		ID: auth.UUID(), TemplateID: template, TitleSnapshot: "День А",
		WorkoutDate: now.Format(domain.DateLayout), StartedAt: now,
		Exercises: []domain.WorkoutExercise{{ExerciseID: exerciseID, Sets: []domain.Set{
			{IsWarmup: true, WeightKg: 20, Reps: 10, Completed: true},
			{WeightKg: 40, Reps: 8, Completed: true}, {WeightKg: 45, Reps: 8},
		}}},
	}
}

func TestSyncIsolationAndReplay(t *testing.T) {
	db, ctx := testStore(t)
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	lift := exercise("Жим")
	template := domain.Template{ID: auth.UUID(), Name: "День А", Items: []domain.TemplateItem{
		{ExerciseID: lift.ID, WorkingSetsCount: 2, TargetReps: 8},
	}}
	completed := domain.Completion{Draft: draft(now, &template.ID, lift.ID), FinishedAt: now.Add(time.Hour)}
	completed.Exercises[0].Sets[2].Completed = true
	weight := domain.BodyWeight{ID: auth.UUID(), WeightKg: 75.5, MeasuredDate: completed.WorkoutDate}
	batch := []Mutation{op("exercise_upsert", lift), op("template_upsert", template),
		op("workout_complete", completed), op("body_weight_upsert", weight)}
	firstIDs, first, err := db.Sync(ctx, 1, batch, now)
	if err != nil {
		t.Fatal(err)
	}
	replayedIDs, replayed, err := db.Sync(ctx, 1, batch, now)
	if err != nil || !reflect.DeepEqual(first, replayed) || !reflect.DeepEqual(firstIDs, replayedIDs) {
		t.Fatalf("replay changed result: %v", err)
	}
	if len(first.Exercises) != 1 || len(first.Workouts) != 1 ||
		len(first.Workouts[0].Exercises[0].Sets) != 2 || len(first.BodyWeights) != 1 || first.Summary.TonnageLast30Days != 720 {
		t.Fatalf("incorrect state: %+v", first)
	}
	for _, set := range first.Workouts[0].Exercises[0].Sets {
		if set.IsWarmup || set.WeightKg != 45 {
			t.Fatalf("incorrect normalized set: %+v", set)
		}
	}
	second, err := db.State(ctx, 2, now)
	if err != nil || len(second.Exercises)+len(second.Workouts)+len(second.Templates)+len(second.BodyWeights) != 0 {
		t.Fatalf("user B saw A's data: %+v, %v", second, err)
	}
	invalid := []struct {
		op   Mutation
		want error
	}{
		{op("exercise_upsert", lift), ErrNotFound},
		{op("exercise_delete", DeleteExercise(lift.ID)), ErrNotFound},
		{op("template_upsert", template), ErrNotFound},
		{op("template_delete", DeleteTemplate(template.ID)), ErrNotFound},
		{op("workout_update_completed", domain.WorkoutEdit{
			ID: completed.ID, WorkoutDate: completed.WorkoutDate, Exercises: completed.Exercises,
		}), ErrNotFound},
		{op("workout_delete", DeleteWorkout(completed.ID)), ErrNotFound},
		{op("body_weight_delete", DeleteBodyWeight(weight.ID)), ErrNotFound},
		{op("body_weight_upsert", weight), ErrNotFound},
		{op("workout_save_active", draft(now, &template.ID, lift.ID)), ErrReference},
		{op("workout_save_active", draft(now, nil, lift.ID)), ErrReference},
		{op("template_upsert", domain.Template{ID: auth.UUID(), Name: "Чужая ссылка", Items: template.Items}), ErrReference},
	}
	for _, tt := range invalid {
		if _, _, err := db.Sync(ctx, 2, []Mutation{tt.op}, now); !errors.Is(err, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.op.Type, err, tt.want)
		}
	}
	own, err := db.State(ctx, 1, now)
	if err != nil || !reflect.DeepEqual(own, first) {
		t.Fatalf("foreign mutations changed own data: %v", err)
	}
}

func TestCompletionUpdatesTemplateOnlyWhenRequested(t *testing.T) {
	db, ctx := testStore(t)
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	first, second := exercise("Жим"), exercise("Тяга")
	template := domain.Template{ID: auth.UUID(), Name: "Спина", Items: []domain.TemplateItem{
		{ExerciseID: first.ID, WorkingSetsCount: 3, TargetReps: 15},
	}}
	operations := []Mutation{op("exercise_upsert", first), op("exercise_upsert", second), op("template_upsert", template)}
	if _, _, err := db.Sync(ctx, 1, operations, now); err != nil {
		t.Fatal(err)
	}
	for _, update := range []bool{false, true} {
		active := draft(now, &template.ID, second.ID)
		completion := domain.Completion{Draft: active, FinishedAt: now.Add(time.Hour), UpdateTemplate: update}
		_, state, err := db.Sync(ctx, 1, []Mutation{op("workout_save_active", active), op("workout_complete", completion)}, now)
		if err != nil {
			t.Fatal(err)
		}
		item := state.Templates[0].Items[0]
		if !update && item != template.Items[0] {
			t.Fatalf("template changed without instruction: %+v", item)
		}
		if update && (item.ExerciseID != second.ID || item.WorkingSetsCount != 2) {
			t.Fatalf("template lost the planned working sets: %+v", item)
		}
		if state.ActiveWorkout != nil || len(state.Workouts[0].Exercises[0].Sets) != 1 {
			t.Fatal("completion did not drop pending sets or close active workout")
		}
		_, state, err = db.Sync(ctx, 1, []Mutation{op("workout_save_active", active)}, now)
		if err != nil || state.ActiveWorkout != nil {
			t.Fatalf("stale draft reopened completed workout: %v", err)
		}
	}
}

func TestFailedBatchRollsBackAndOnlyOneDraftIsActive(t *testing.T) {
	db, ctx := testStore(t)
	now := time.Now()
	lift := exercise("Тяга")
	first := op("exercise_upsert", lift)
	conflict := op("exercise_upsert", exercise("тяга"))
	if _, _, err := db.Sync(ctx, 1, []Mutation{first, conflict}, now); !errors.Is(err, ErrConflict) {
		t.Fatalf("want conflict, got %v", err)
	}
	state, err := db.State(ctx, 1, now)
	if err != nil || len(state.Exercises) != 0 {
		t.Fatalf("batch partially committed: %v", err)
	}
	if _, _, err := db.Sync(ctx, 1, []Mutation{first}, now); err != nil {
		t.Fatal(err)
	}
	drafts := make(chan error, 2)
	for range 2 {
		go func() {
			_, _, err := db.Sync(ctx, 1, []Mutation{op("workout_save_active", draft(now, nil, lift.ID))}, now)
			drafts <- err
		}()
	}
	successes, failures := 0, 0
	for range 2 {
		switch err := <-drafts; {
		case err == nil:
			successes++
		case errors.Is(err, ErrConflict):
			failures++
		default:
			t.Fatal(err)
		}
	}
	if successes != 1 || failures != 1 {
		t.Fatalf("active draft constraint: %d successes, %d conflicts", successes, failures)
	}
}
