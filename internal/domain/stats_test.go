package domain

import (
	"math"
	"testing"
	"time"
)

func TestTonnageAndWorkingMetrics(t *testing.T) {
	warmup := Set{IsWarmup: true, WeightKg: 40, Reps: 10, Completed: true}
	working := Set{WeightKg: 80, Reps: 8, Completed: true}
	sets := []Set{warmup, working, working, working, {WeightKg: 500, Reps: 30}}
	if got := ExerciseMetrics(sets).TonnageKg; got != 1920 {
		t.Fatalf("tonnage: got %g, want 1920", got)
	}
	sets[0].WeightKg, sets[0].Reps = 100, 1
	metrics := ExerciseMetrics(sets)
	if metrics.MaxWorkingWeightKg == nil || *metrics.MaxWorkingWeightKg != 80 ||
		metrics.Estimated1RMKg == nil || math.Abs(*metrics.Estimated1RMKg-101.3333333333) > 1e-8 {
		t.Fatalf("invalid working metrics: %+v", metrics)
	}
	workout := completed("record", "2026-03-16", sets)
	record := Summarize([]Workout{workout}, 200, day(t, workout.WorkoutDate)).Records[0]
	if record.BestWeightPR.WeightKg != 80 || record.BestWeightPR.Reps != 8 || *record.Best1RMPR != *metrics.Estimated1RMKg {
		t.Fatalf("invalid records: %+v", record)
	}
	metrics = ExerciseMetrics([]Set{warmup, {WeightKg: 500, Reps: 30}})
	if metrics.MaxWorkingWeightKg != nil || metrics.Estimated1RMKg != nil || metrics.TonnageKg != 0 {
		t.Fatalf("warm-up only metrics: %+v", metrics)
	}
	if Estimated1RM(55, 1) != 55 || Estimated1RM(0, 15) != 0 {
		t.Fatal("1RM edge cases failed")
	}
}

func TestAutofillUsesLatestCompletedExercise(t *testing.T) {
	newer := completed("newer", "2026-03-17", []Set{{IsWarmup: true}})
	prior := completed("other-day", "2026-03-16", []Set{
		{IsWarmup: true, WeightKg: 40, Reps: 10, Completed: true},
		{WeightKg: 75, Reps: 8, Completed: true},
		{WeightKg: 80, Reps: 7, Completed: true},
	})
	item := TemplateItem{ExerciseID: "lift", WorkingSetsCount: 3, TargetReps: 12}
	sets := Autofill(item, PreviousSets([]Workout{newer, prior}, item.ExerciseID))
	if len(sets) != 3 {
		t.Fatalf("got %d working sets, want 3", len(sets))
	}
	for index, reps := range []int{8, 7, 7} {
		if sets[index].WeightKg != 80 || sets[index].Reps != reps || sets[index].Completed || sets[index].IsWarmup {
			t.Fatalf("invalid set %d: %+v", index, sets[index])
		}
	}
	if Autofill(item, nil)[0].Reps != 12 {
		t.Fatal("reps were not copied or defaulted")
	}
}

func TestActivityAcrossCalendarWeeks(t *testing.T) {
	workouts := []Workout{
		completed("most-recent", "2025-12-31", []Set{{WeightKg: 80, Reps: 8, Completed: true}}),
		completed("earlier", "2025-12-24", []Set{{WeightKg: 90, Reps: 8, Completed: true}}),
		completed("outside", "2025-12-06", []Set{{WeightKg: 95, Reps: 8, Completed: true}}),
	}
	summary := Summarize(workouts, 1, day(t, "2026-01-05"))
	if summary.WorkoutsThisWeek != 0 || summary.WorkoutsLast30Days != 2 || summary.TonnageLast30Days != 1360 || summary.StreakWeeks != 2 {
		t.Fatalf("activity after Monday: %+v", summary)
	}
	if len(summary.EarlierRecords) != 1 || summary.Records[0].BestWeightPR.WeightKg != 95 ||
		summary.EarlierExerciseSets[0].Sets[0].WeightKg != 90 || len(summary.RecordWorkoutIDs) != 0 {
		t.Fatalf("records outside visible history lost: %+v", summary)
	}
	if got := Summarize(workouts, 200, day(t, "2026-01-12")).StreakWeeks; got != 0 {
		t.Fatalf("streak after missed week: %d", got)
	}
}

func day(t *testing.T, value string) time.Time {
	t.Helper()
	date, err := time.Parse(DateLayout, value)
	if err != nil {
		t.Fatal(err)
	}
	return date
}

func completed(id, date string, sets []Set) Workout {
	return Workout{Status: Completed, Draft: Draft{ID: id, WorkoutDate: date, Exercises: []WorkoutExercise{{ExerciseID: "lift", Sets: sets}}}}
}
